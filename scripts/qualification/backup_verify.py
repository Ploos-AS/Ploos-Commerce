#!/usr/bin/env python3
"""Validate an offline Commerce tar.gz backup without restoring into a live volume."""

import argparse
from contextlib import closing
from datetime import datetime, timezone
import gzip
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import sqlite3
import stat
import tarfile
import tempfile

CHUNK = 1024 * 1024
MAX_MEMBERS = 100_000
STORE = re.compile(r"[a-z0-9][a-z0-9-]{0,39}")


class InvalidBackup(Exception):
    """Fixed, redacted diagnostic suitable for an operator report."""


def require(condition, reason):
    if not condition:
        raise InvalidBackup(reason)


def relative_path(name):
    if name.startswith("./"):
        name = name[2:]
    require(bool(name) and not name.startswith("/") and "\\" not in name
            and not any(ord(c) < 32 or ord(c) == 127 for c in name)
            and all(part not in ("", ".", "..") for part in name.split("/")),
            "unsafe archive or database path")
    return name


def parse_checksum(path, archive_name):
    metadata = path.stat()
    require(stat.S_ISREG(metadata.st_mode) and metadata.st_size <= 4096,
            "checksum must be a small regular file")
    text = path.read_text(encoding="ascii")
    # Exact sha256sum format used by the operator runbook; never resolve its filename.
    match = re.fullmatch(r"([0-9a-fA-F]{64}) [ *]([^\r\n]+)\n?", text)
    require(match and match.group(2) == archive_name, "checksum must name precisely the selected archive")
    return match.group(1).lower()


def stage_verified(archive, target, expected, limit):
    digest = hashlib.sha256()
    size = 0
    require(stat.S_ISREG(archive.stat().st_mode), "archive must be a regular file")
    with archive.open("rb") as source, target.open("xb") as dest:
        require(stat.S_ISREG(os.fstat(source.fileno()).st_mode),
                "archive must be a regular file")
        while chunk := source.read(CHUNK):
            size += len(chunk)
            require(size <= limit, "compressed archive exceeds byte limit")
            digest.update(chunk)
            dest.write(chunk)
    require(digest.hexdigest() == expected, "archive SHA-256 does not match")
    return size


class BoundedReader:
    def __init__(self, source, limit):
        self.source, self.limit, self.total = source, limit, 0

    def read(self, size):
        data = self.source.read(min(size, self.limit - self.total + 1))
        self.total += len(data)
        require(self.total <= self.limit, "expanded archive exceeds byte limit")
        return data


def inspect_archive(staged, work, catalog, require_admin, credential, limit):
    admin = catalog + ".admin/admin.sqlite3"
    # Only SQLite files and WAL are staged individually. A stale SHM file is
    # checked as a member but deliberately not reused: SQLite rebuilds it.
    targets = {catalog: work / "catalog.sqlite3", admin: work / "admin.sqlite3"}
    targets.update({name + "-wal": path.with_name(path.name + "-wal")
                    for name, path in list(targets.items())})
    entries, root_seen = {}, False
    with gzip.open(staged, "rb") as expanded:
        bounded = BoundedReader(expanded, limit)
        # One-block buffering lets us verify the end marker and reject a
        # concatenated/hidden tar stream rather than trusting tarfile's first EOF.
        with tarfile.open(fileobj=bounded, mode="r|", bufsize=512) as archive:
            for member in archive:
                require(len(entries) < MAX_MEMBERS, "too many archive members")
                require(not member.issparse() and (member.isdir() or member.isreg()),
                        "archive contains a link or special file")
                if member.name in (".", "./"):
                    require(member.isdir() and not root_seen, "invalid duplicate archive root")
                    root_seen = True
                    continue
                name = relative_path(member.name.rstrip("/") if member.isdir() else member.name)
                require(name not in entries, "duplicate archive member")
                require(member.size >= 0 and member.size <= limit, "invalid archive member size")
                entries[name] = (member.isdir(), member.size, member.mode)
                if name in targets:
                    require(member.isreg() and member.size >= 0, "database member must be a regular file")
                    with archive.extractfile(member) as source, targets[name].open("xb") as dest:
                        while chunk := source.read(CHUNK):
                            dest.write(chunk)
            # tar normally ends with two zero blocks followed by zero padding.
            # tarfile consumes the first zero block; verify the rest and gzip CRC.
            trailing = 0
            while chunk := bounded.read(CHUNK):
                require(not any(chunk), "nonzero data after tar end marker")
                trailing += len(chunk)
            require(trailing >= 512, "archive is missing complete tar end markers")
    for name in entries:
        for parent in PurePosixPath(name).parents:
            if str(parent) in entries:
                require(entries[str(parent)][0], "archive member has a non-directory parent")
    require(catalog in entries and not entries[catalog][0] and entries[catalog][1] > 0,
            "catalog database is missing or empty")
    if require_admin:
        require(admin in entries and not entries[admin][0] and entries[admin][1] > 0,
                "required admin database is missing or empty")
    for database in (catalog, admin):
        if database + "-wal" in entries or database + "-shm" in entries:
            require(database in entries, "orphaned SQLite sidecar")
        require(database + "-journal" not in entries, "rollback journal requires manual recovery review")
    if credential:
        entry = entries.get(credential)
        require(entry and not entry[0] and entry[1] > 0 and not entry[2] & 0o037,
                "required admin credential file is missing, empty or not private")
    return len(entries), bounded.total


def baseline_counts(path):
    metadata = path.stat()
    require(stat.S_ISREG(metadata.st_mode) and metadata.st_size <= CHUNK,
            "baseline statistics must be a small regular file")
    data = json.loads(path.read_text(encoding="utf-8"))
    require(isinstance(data, list) and len(data) <= 1000, "invalid baseline statistics")
    result = {}
    for row in data:
        require(isinstance(row, dict), "invalid baseline statistics entry")
        store = row.get("store")
        variants, groups = row.get("product_count"), row.get("item_group_count")
        require(isinstance(store, str) and STORE.fullmatch(store) and store not in result
                and type(variants) is int and variants >= 0
                and type(groups) is int and 0 <= groups <= variants,
                "invalid baseline store or count")
        result[store] = (variants, groups)
    return result


def open_database(path, version, required_tables):
    require(path.is_file() and path.stat().st_size > 0, "database copy is missing or empty")
    # Read-only mode includes committed WAL frames. Do not use immutable=1.
    db = sqlite3.connect(path.as_uri() + "?mode=ro", uri=True, timeout=5)
    try:
        db.execute("PRAGMA query_only=ON")
        db.execute("PRAGMA trusted_schema=OFF")
        require(db.execute("PRAGMA user_version").fetchone() == (version,), "unsupported database schema version")
        tables = {row[0] for row in db.execute("SELECT name FROM sqlite_master WHERE type='table'")}
        require(required_tables <= tables, "required database tables are missing")
        require(db.execute("PRAGMA integrity_check").fetchall() == [("ok",)],
                "SQLite integrity check failed")
        return db, tables
    except Exception:
        db.close()
        raise


def catalog_report(path, baseline):
    db, tables = open_database(path, 2, {"products", "import_status", "product_index", "catalog_groups"})
    with closing(db):
        actual = {store: (variants, groups) for store, variants, groups in db.execute(
            "SELECT store, COUNT(*), COUNT(DISTINCT NULLIF(item_group_id,'')) FROM products GROUP BY store")}
        declared = {store: (variants, groups) for store, variants, groups in db.execute(
            "SELECT store,product_count,group_count FROM import_status WHERE imported_at>0")}
        indexed = dict(db.execute("SELECT store,COUNT(*) FROM product_index GROUP BY store"))
        expected_index = {store: counts[0] for store, counts in actual.items()}
        expected_groups = dict(db.execute(
            "SELECT store,COUNT(*) FROM (SELECT store,item_group_id<>'',"
            "CASE WHEN item_group_id='' THEN id ELSE item_group_id END "
            "FROM products GROUP BY 1,2,3) GROUP BY store"))
        indexed_groups = dict(db.execute("SELECT store,COUNT(*) FROM catalog_groups GROUP BY store"))
        require(actual == declared == baseline, "catalog counts do not match recorded successful imports and baseline")
        require(indexed == expected_index and indexed_groups == expected_groups,
                "catalog index/group row counts do not match source products")
        return {"schema_version": 2,
                "stores": [{"store": store, "product_count": counts[0], "item_group_count": counts[1]}
                           for store, counts in sorted(actual.items())],
                "overrides": db.execute("SELECT COUNT(*) FROM catalog_overrides").fetchone()[0]
                if "catalog_overrides" in tables else None}


def admin_report(path):
    if not path.exists():
        return {"present": False}
    db, _ = open_database(path, 1, {"setting", "audit", "job", "collection"})
    with closing(db):
        # Only counts, never setting values, audit messages, jobs or credentials.
        return {"present": True, "schema_version": 1,
                **{name + "_count": db.execute("SELECT COUNT(*) FROM " + name).fetchone()[0]
                   for name in ("setting", "audit", "job", "collection")}}


def verify(args):
    report = {"schema_version": 1, "checked_at": datetime.now(timezone.utc).isoformat(),
              "scope": "offline archive and isolated SQLite copy", "result": "FAIL"}
    try:
        limit = args.max_expanded_mib * CHUNK
        catalog = relative_path(args.catalog_db)
        credential = relative_path(args.admin_credential) if args.admin_credential else None
        require(not credential or credential not in (catalog, catalog + ".admin/admin.sqlite3"),
                "credential file must not identify a database")
        expected = parse_checksum(args.checksum, args.archive.name)
        baseline = baseline_counts(args.baseline_stats)
        with tempfile.TemporaryDirectory(prefix="ploos-backup-verify-") as directory:
            work = Path(directory)
            staged = work / "verified.tar.gz"
            report["compressed_bytes"] = stage_verified(args.archive, staged, expected, limit)
            report["archive_sha256"] = expected
            report["members"], report["expanded_bytes"] = inspect_archive(
                staged, work, catalog, args.require_admin_state, credential, limit)
            report["catalog"] = catalog_report(work / "catalog.sqlite3", baseline)
            report["admin"] = admin_report(work / "admin.sqlite3")
        report["result"] = "PASS"
    except InvalidBackup as exc:
        report["reason"] = str(exc)
    except (OSError, EOFError, ValueError, tarfile.TarError, sqlite3.Error):
        # Exception text can contain private archive paths or database contents.
        report["reason"] = "unable to read or validate backup, statistics or SQLite data"
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--archive", type=Path, required=True)
    parser.add_argument("--checksum", type=Path, required=True)
    parser.add_argument("--baseline-stats", type=Path, required=True)
    parser.add_argument("--catalog-db", default="commerce.sqlite3", help="relative path inside the volume")
    parser.add_argument("--require-admin-state", action="store_true")
    parser.add_argument("--admin-credential", help="optional relative credential file to verify")
    parser.add_argument("--max-expanded-mib", type=int, default=2048,
                        help="limit compressed and expanded bytes (1–16384 MiB)")
    args = parser.parse_args()
    if not 1 <= args.max_expanded_mib <= 16384:
        parser.error("max-expanded-mib must be 1–16384")
    report = verify(args)
    print(json.dumps(report, indent=2, ensure_ascii=True))
    return 0 if report["result"] == "PASS" else 1


if __name__ == "__main__":
    raise SystemExit(main())
