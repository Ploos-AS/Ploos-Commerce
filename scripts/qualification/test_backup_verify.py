"""Disposable archives and SQLite fixtures for backup qualification."""
from argparse import Namespace
from contextlib import closing
import gzip
import hashlib
import io
import json
from pathlib import Path
import sqlite3
import tarfile
import tempfile
import unittest

from backup_verify import verify


class BackupVerifyTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.archive = self.root / "catalog.tgz"
        self.checksum = self.root / "catalog.tgz.sha256"
        self.stats = self.root / "stats.json"
        self.stats.write_text(json.dumps([{"store": "cattees", "product_count": 2,
                                           "item_group_count": 1}]))
        self.args = Namespace(archive=self.archive, checksum=self.checksum,
                              baseline_stats=self.stats, catalog_db="commerce.sqlite3",
                              require_admin_state=False, admin_credential=None, max_expanded_mib=16)

    def digest(self):
        self.checksum.write_text(hashlib.sha256(self.archive.read_bytes()).hexdigest()
                                 + "  " + self.archive.name + "\n")

    def catalog(self, wal=False):
        path = self.root / "db.sqlite3"
        db = sqlite3.connect(path)
        self.addCleanup(db.close)
        db.executescript("""
            PRAGMA user_version=2;
            CREATE TABLE products(store TEXT,id TEXT,item_group_id TEXT,payload TEXT);
            CREATE TABLE import_status(store TEXT,product_count INTEGER,group_count INTEGER,imported_at INTEGER);
            CREATE TABLE product_index(row_key INTEGER PRIMARY KEY,store TEXT,title TEXT);
            CREATE TABLE catalog_groups(store TEXT,grouped INTEGER,group_key TEXT);
            CREATE VIRTUAL TABLE product_search USING fts5(title,content='product_index',content_rowid='row_key');
            CREATE TABLE catalog_overrides(store TEXT,group_key TEXT);
        """)
        if wal:
            db.execute("PRAGMA journal_mode=WAL")
            db.execute("PRAGMA wal_autocheckpoint=0")
        db.executescript("""
            INSERT INTO products VALUES('cattees','p1','g1','private-fixture-payload'),
                                       ('cattees','p2','','private-fixture-payload');
            INSERT INTO import_status VALUES('cattees',2,1,1);
            INSERT INTO product_index VALUES(1,'cattees','private fixture'),(2,'cattees','private fixture');
            INSERT INTO product_search(product_search) VALUES('rebuild');
            INSERT INTO catalog_groups VALUES('cattees',1,'g1'),('cattees',0,'p2');
            INSERT INTO catalog_overrides VALUES('cattees','g1');
        """)
        db.commit()
        if not wal:
            db.close()
        return path

    def admin(self):
        path = self.root / "admin.sqlite3"
        with closing(sqlite3.connect(path)) as db:
            db.executescript("""
                PRAGMA user_version=1;
                CREATE TABLE setting(name TEXT,value TEXT);
                CREATE TABLE audit(event TEXT);
                CREATE TABLE job(id TEXT);
                CREATE TABLE collection(slug TEXT);
                INSERT INTO setting VALUES('secret','private-fixture-setting');
                INSERT INTO audit VALUES('test');
                INSERT INTO job VALUES('test');
                INSERT INTO collection VALUES('test');
            """)
            db.commit()
        return path

    def write_archive(self, db, extra=(), include_wal=False):
        with tarfile.open(self.archive, "w:gz") as archive:
            archive.add(db, arcname="./commerce.sqlite3")
            if include_wal:
                archive.add(Path(str(db) + "-wal"), arcname="./commerce.sqlite3-wal")
            for name, payload, kind, mode in extra:
                info = tarfile.TarInfo(name)
                info.type = kind
                info.mode = mode
                if kind == tarfile.REGTYPE:
                    info.size = len(payload)
                    archive.addfile(info, io.BytesIO(payload))
                else:
                    info.linkname = "/outside"
                    archive.addfile(info)
        self.digest()

    def assert_failure(self, reason=None):
        report = verify(self.args)
        self.assertEqual(report["result"], "FAIL", report)
        if reason:
            self.assertIn(reason, report["reason"])
        self.assertNotIn("private-fixture", json.dumps(report))
        return report

    def test_catalog_and_admin(self):
        db = self.catalog()
        admin = self.admin()
        self.args.require_admin_state = True
        self.args.admin_credential = ".commerce-admin-password"
        self.write_archive(db, [
            ("./commerce.sqlite3.admin/admin.sqlite3", admin.read_bytes(), tarfile.REGTYPE, 0o600),
            ("./.commerce-admin-password", b"private-fixture-hash", tarfile.REGTYPE, 0o400),
            ("./merchant/export.json", b"private-fixture-export", tarfile.REGTYPE, 0o600),
        ])
        first = self.archive.read_bytes()
        report = verify(self.args)
        self.assertEqual(report["result"], "PASS", report)
        self.assertEqual(report["catalog"]["overrides"], 1)
        self.assertEqual(report["admin"]["setting_count"], 1)
        self.assertNotIn("private-fixture", json.dumps(report))
        self.assertEqual(self.archive.read_bytes(), first)

    def test_wal_frames_are_included(self):
        db = self.catalog(wal=True)
        self.write_archive(db, include_wal=True)
        report = verify(self.args)
        self.assertEqual(report["result"], "PASS", report)
        self.write_archive(db)
        self.assert_failure("catalog counts")

    def test_wrong_checksum(self):
        self.write_archive(self.catalog())
        self.checksum.write_text("0" * 64 + "  catalog.tgz\n")
        self.assert_failure("SHA-256")

    def test_reject_foreign_checksum_name(self):
        self.write_archive(self.catalog())
        self.checksum.write_text(hashlib.sha256(self.archive.read_bytes()).hexdigest()
                                 + "  other.tgz\n")
        self.assert_failure("precisely")

    def test_reject_traversal_links_duplicates_and_collisions(self):
        db = self.catalog()
        malformed = [
            ([("../outside", b"x", tarfile.REGTYPE, 0o600)], "unsafe"),
            ([("/outside", b"x", tarfile.REGTYPE, 0o600)], "unsafe"),
            ([("link", b"", tarfile.SYMTYPE, 0o600)], "link or special"),
            ([("hard", b"", tarfile.LNKTYPE, 0o600)], "link or special"),
            ([("commerce.sqlite3", b"x", tarfile.REGTYPE, 0o600)], "duplicate"),
            ([("parent", b"x", tarfile.REGTYPE, 0o600),
              ("parent/file", b"x", tarfile.REGTYPE, 0o600)], "non-directory parent"),
        ]
        for extra, reason in malformed:
            with self.subTest(reason=reason):
                self.write_archive(db, extra)
                self.assert_failure(reason)
        self.assertFalse((self.root.parent / "outside").exists())

    def test_baseline_mismatch(self):
        self.write_archive(self.catalog())
        self.stats.write_text('[{"store":"cattees","product_count":1,"item_group_count":1}]')
        self.assert_failure("catalog counts")

    def test_missing_admin_and_insecure_credential(self):
        db = self.catalog()
        self.write_archive(db)
        self.args.require_admin_state = True
        self.assert_failure("required admin database")
        self.args.require_admin_state = False
        self.args.admin_credential = ".commerce-admin-password"
        self.write_archive(db, [(".commerce-admin-password", b"secret", tarfile.REGTYPE, 0o644)])
        self.assert_failure("not private")

    def test_broken_sqlite(self):
        path = self.root / "invalid.sqlite3"
        path.write_bytes(b"not a database")
        self.write_archive(path)
        self.assert_failure()

    def test_truncated_gzip_even_with_new_checksum(self):
        self.write_archive(self.catalog())
        self.archive.write_bytes(self.archive.read_bytes()[:-8])
        self.digest()
        self.assert_failure()

    def test_expansion_budget(self):
        self.write_archive(self.catalog(), [(f"large-{i}", b"0" * (600 * 1024),
                                            tarfile.REGTYPE, 0o600) for i in range(2)])
        self.args.max_expanded_mib = 1
        self.assert_failure("expanded archive")

    def test_hidden_tar_after_end_marker(self):
        self.write_archive(self.catalog())
        with self.archive.open("ab") as output:
            output.write(gzip.compress(b"hidden archive content"))
        self.digest()
        self.assert_failure("after tar end")

    def test_index_drift(self):
        db = self.catalog()
        with closing(sqlite3.connect(db)) as conn:
            conn.execute("DELETE FROM catalog_groups")
            conn.commit()
        self.write_archive(db)
        self.assert_failure("index/group")
