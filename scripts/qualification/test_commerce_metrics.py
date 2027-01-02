"""Deterministic monitoring fixtures."""
from datetime import datetime, timezone
import json
from pathlib import Path
import sqlite3
import tempfile
import unittest

from commerce_metrics import backup, catalog, render

NOW = 1800000000


def iso(stamp):
    return datetime.fromtimestamp(stamp, timezone.utc).isoformat()


class MetricsTests(unittest.TestCase):
    def metrics(self, snapshots=None, diagnostics=None, stores=(), feeds=(), state=(0, 0)):
        return render(NOW, snapshots or {}, diagnostics or [], stores, feeds,
                      state, 172800, 604800)

    def test_pending_stores_are_not_expected(self):
        result = self.metrics()
        self.assertIn('ploos_commerce_store_expected{store="cattees"} 0', result)
        self.assertIn('ploos_commerce_backup_verified 0', result)
        self.assertIn('ploos_commerce_collector_timestamp_seconds 1800000000', result)

    def test_failed_import_retains_snapshot(self):
        result = self.metrics({"cattees": (3730, 386, NOW - 3600, 1)}, stores=("cattees",))
        self.assertIn('ploos_commerce_catalog_products{store="cattees"} 3730', result)
        self.assertIn('ploos_commerce_catalog_last_import_failed{store="cattees"} 1', result)
        self.assertIn('ploos_commerce_store_expected{store="cattees"} 1', result)

    def test_missing_expected_public_feed(self):
        result = self.metrics(feeds=("pinterest/cattees",))
        self.assertIn('ploos_commerce_merchant_public_serving{platform="pinterest",feed="cattees"} 0', result)

    def test_public_feed_and_failure(self):
        row = {"feed": "pinterest/cattees", "enabled": True, "public": True, "serving": True,
               "url": "https://private.example.test", "last_good": {
                   "feed": "pinterest/cattees", "status": "generated", "valid_until": iso(NOW + 600)},
               "last_attempt": {"feed": "pinterest/cattees", "status": "failed", "error": "private"}}
        result = self.metrics(diagnostics=[row], feeds=("pinterest/cattees",))
        self.assertIn('ploos_commerce_merchant_public_serving{platform="pinterest",feed="cattees"} 1', result)
        self.assertIn('ploos_commerce_merchant_last_generation_failed{platform="pinterest",feed="cattees"} 1', result)
        self.assertNotIn("private", result)
        row["last_good"]["valid_until"] = iso(NOW - 1)
        self.assertIn('ploos_commerce_merchant_public_serving{platform="pinterest",feed="cattees"} 0',
                      self.metrics(diagnostics=[row], feeds=("pinterest/cattees",)))

    def test_unexpected_public_feed(self):
        row = {"feed": "google/cattees", "enabled": True, "public": True, "serving": False}
        self.assertIn("ploos_commerce_unexpected_public_feeds 1", self.metrics(diagnostics=[row]))
        row["public"] = False
        self.assertIn("ploos_commerce_unexpected_public_feeds 0", self.metrics(diagnostics=[row]))

    def test_invalid_labels_and_duplicates(self):
        for feeds in (('bad"label',), ("google/cattees", "google/cattees")):
            with self.assertRaises(ValueError):
                self.metrics(feeds=feeds)
        row = {"feed": "google/cattees", "enabled": True, "public": True, "serving": False}
        with self.assertRaises(ValueError):
            self.metrics(diagnostics=[row, row])

    def test_backup_age_uses_capture_not_verification(self):
        report = {"schema_version": 1, "scope": "offline archive and isolated SQLite copy",
                  "result": "PASS", "checked_at": iso(NOW), "archive_sha256": "a" * 64}
        self.assertEqual(backup(report, iso(NOW - 800000), NOW), (1, NOW - 800000))
        report["result"] = "FAIL"
        self.assertEqual(backup(report, iso(NOW - 800000), NOW), (0, 0))

    def test_catalog_readonly_including_wal(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "catalog.sqlite3"
            with sqlite3.connect(path) as db:
                db.execute("PRAGMA journal_mode=WAL")
                db.execute("PRAGMA user_version=2")
                db.execute("CREATE TABLE import_status(store TEXT, product_count INTEGER, "
                           "group_count INTEGER, imported_at INTEGER, last_report TEXT)")
                db.execute("INSERT INTO import_status VALUES(?,?,?,?,?)",
                           ("cattees", 10, 3, (NOW - 100) * 10**9,
                            json.dumps({"store": "cattees", "outcome": "failed"})))
                db.commit()
                self.assertEqual(catalog(path, NOW)["cattees"], (10, 3, NOW - 100, 1))
                db.execute("PRAGMA user_version=1")
                with self.assertRaises(ValueError):
                    catalog(path, NOW)
            missing = Path(directory) / "missing.sqlite3"
            with self.assertRaises(sqlite3.Error):
                catalog(missing, NOW)
            self.assertFalse(missing.exists())
