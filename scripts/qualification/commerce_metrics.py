#!/usr/bin/env python3
"""Read-only catalog and merchant metrics for a private node_exporter textfile."""
import argparse
from contextlib import closing
from datetime import datetime, timezone
import json
from pathlib import Path
import re
import sqlite3
import time

from onboarding_status import STORES, unique_object

FEED = re.compile(r"(?:google|pinterest|microsoft|meta|json)/[a-z0-9][a-z0-9-]{0,39}")
MAX_BYTES = 1 << 20


def require(condition):
    if not condition:
        raise ValueError("invalid monitoring input")


def load(path):
    with path.open("rb") as source:
        data = source.read(MAX_BYTES + 1)
    require(len(data) <= MAX_BYTES)
    return json.loads(data, object_pairs_hook=unique_object)


def timestamp(value, now, future=False):
    require(isinstance(value, str) and len(value) <= 40)
    dt = datetime.fromisoformat(value.replace("Z", "+00:00"))
    require(dt.tzinfo is not None)
    stamp = int(dt.timestamp())
    require(stamp > 0 and (future or stamp <= now + 60))
    return stamp


def catalog(path, now):
    # No migrations or creation; mode=ro observes committed WAL frames.
    with closing(sqlite3.connect(path.resolve().as_uri() + "?mode=ro", uri=True, timeout=2)) as db:
        db.execute("PRAGMA query_only=ON")
        db.execute("PRAGMA trusted_schema=OFF")
        require(db.execute("PRAGMA user_version").fetchone() == (2,))
        rows = db.execute("SELECT store, product_count, group_count, imported_at, "
                          "last_report FROM import_status LIMIT 100").fetchall()
    result = {}
    for store, count, groups, imported, raw in rows:
        # Historical disabled stores are not monitored.
        if store not in STORES:
            continue
        require(store not in result and type(count) is int and type(groups) is int
                and 0 <= groups <= count and type(imported) is int and imported >= 0)
        stamp = imported // 1_000_000_000
        require(stamp <= now + 60 and (stamp > 0) == (count > 0))
        require(isinstance(raw, str) and len(raw) <= MAX_BYTES)
        report = json.loads(raw, object_pairs_hook=unique_object)
        require(isinstance(report, dict) and report.get("store") == store
                and report.get("outcome") in ("imported", "failed", "superseded"))
        result[store] = (count, groups, stamp, int(report["outcome"] == "failed"))
    return result


def merchant(data, expected, now):
    require(isinstance(data, list) and len(data) <= 256)
    seen, result, unexpected = set(), {}, 0
    for row in data:
        require(isinstance(row, dict))
        key = row.get("feed")
        require(isinstance(key, str) and FEED.fullmatch(key) and key not in seen)
        seen.add(key)
        require(all(type(row.get(k)) is bool for k in ("enabled", "public", "serving")))
        public = row["enabled"] and row["public"]
        unexpected += int(public and key not in expected)
        if key not in expected:
            continue
        good, attempt = row.get("last_good"), row.get("last_attempt")
        expiry, failed = 0, 0
        if good is not None:
            require(isinstance(good, dict) and good.get("feed") == key
                    and good.get("status") == "generated")
            expiry = timestamp(good.get("valid_until"), now, future=True)
        if attempt is not None:
            require(isinstance(attempt, dict) and attempt.get("feed") == key
                    and attempt.get("status") in ("generated", "failed", "superseded"))
            failed = int(attempt["status"] == "failed" or bool(attempt.get("error")))
        result[key] = (int(public and row["serving"] and expiry > now), expiry, failed)
    return result, unexpected


def backup(report, captured_at, now):
    if report is None and captured_at is None:
        return 0, 0
    require(isinstance(report, dict) and captured_at is not None
            and type(report.get("schema_version")) is int and report["schema_version"] == 1
            and report.get("scope") == "offline archive and isolated SQLite copy"
            and report.get("result") in ("PASS", "FAIL"))
    capture = timestamp(captured_at, now)
    checked = timestamp(report.get("checked_at"), now)
    require(capture <= checked)
    if report["result"] == "PASS":
        digest = report.get("archive_sha256")
        require(isinstance(digest, str) and re.fullmatch(r"[a-f0-9]{64}", digest))
        return 1, capture
    return 0, 0


def render(now, snapshots, diagnostics, expected_stores, expected_feeds,
           backup_state, catalog_age, backup_age):
    require(set(expected_stores) <= set(STORES) and len(expected_stores) == len(set(expected_stores)))
    require(len(expected_feeds) <= 36 and len(expected_feeds) == len(set(expected_feeds))
            and all(FEED.fullmatch(f) for f in expected_feeds))
    require(60 <= catalog_age <= 31 * 86400 and 60 <= backup_age <= 366 * 86400)
    feeds, unexpected = merchant(diagnostics, set(expected_feeds), now)
    metrics = {}

    def emit(name, value, labels=""):
        metrics.setdefault("ploos_commerce_" + name, []).append((labels, value))

    emit("collector_timestamp_seconds", now)
    emit("catalog_max_age_seconds", catalog_age)
    emit("backup_max_age_seconds", backup_age)
    emit("backup_verified", backup_state[0])
    emit("backup_capture_timestamp_seconds", backup_state[1])
    emit("unexpected_public_feeds", unexpected)
    for store in STORES:
        label = '{store="' + store + '"}'
        count, groups, stamp, failed = snapshots.get(store, (0, 0, 0, 0))
        emit("store_expected", int(store in expected_stores), label)
        emit("catalog_products", count, label)
        emit("catalog_groups", groups, label)
        emit("catalog_import_timestamp_seconds", stamp, label)
        emit("catalog_last_import_failed", failed, label)
    for key in sorted(expected_feeds):
        platform, name = key.split("/")
        label = '{platform="' + platform + '",feed="' + name + '"}'
        serving, expiry, failed = feeds.get(key, (0, 0, 0))
        emit("merchant_public_serving", serving, label)
        emit("merchant_valid_until_timestamp_seconds", expiry, label)
        emit("merchant_last_generation_failed", failed, label)
    lines = []
    for name, samples in sorted(metrics.items()):
        lines.append("# TYPE " + name + " gauge")
        lines.extend(name + labels + " " + str(value) for labels, value in samples)
    return "\n".join(lines) + "\n"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--catalog-db", type=Path, required=True)
    parser.add_argument("--merchant-diagnostics", type=Path, required=True)
    parser.add_argument("--expected-store", action="append", default=[])
    parser.add_argument("--expected-public-feed", action="append", default=[])
    parser.add_argument("--backup-report", type=Path)
    parser.add_argument("--backup-captured-at")
    parser.add_argument("--catalog-max-age-seconds", type=int, default=172800)
    parser.add_argument("--backup-max-age-seconds", type=int, default=604800)
    args = parser.parse_args()
    try:
        now = int(time.time())
        output = render(now, catalog(args.catalog_db, now), load(args.merchant_diagnostics),
                        args.expected_store, args.expected_public_feed,
                        backup(load(args.backup_report) if args.backup_report else None,
                               args.backup_captured_at, now),
                        args.catalog_max_age_seconds, args.backup_max_age_seconds)
    except (OSError, ValueError, OverflowError, RecursionError, sqlite3.Error):
        # Never expose database paths, raw reports, feed URLs or exception text.
        parser.exit(1, "Commerce monitoring collection failed\n")
    print(output, end="")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
