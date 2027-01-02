#!/usr/bin/env python3
"""Offline review of merchant publication candidates; never changes configuration."""
import argparse
import hashlib
import json
from pathlib import Path
import re

from onboarding_status import STORES, evaluate as onboarding_evaluate, reference, unique_object

PLATFORMS = ("pinterest", "google", "microsoft", "meta")
GATES = ("account_review", "seller_domain_review", "private_export", "publication_authorization")
FIELDS = set(GATES) | {"platform_acceptance", "blocked", "scope_sha256"}
SHA = re.compile(r"[a-f0-9]{64}")
TOKEN = re.compile(r"[a-z0-9][a-z0-9-]{0,39}")
MAX_BYTES = 1 << 20


def require(condition):
    if not condition:
        raise ValueError("invalid or inconsistent review input")


def load(path):
    with path.open("rb") as source:
        raw = source.read(MAX_BYTES + 1)
    require(len(raw) <= MAX_BYTES)
    return json.loads(raw, object_pairs_hook=unique_object,
                      parse_constant=lambda _: require(False))


def object_fields(obj, allowed):
    require(isinstance(obj, dict) and set(obj) <= allowed)


def flag(obj, key):
    value = obj.get(key, False)
    require(type(value) is bool)
    return value


def profiles(config):
    object_fields(config, {"directory", "base_path", "max_age", "brands", "feeds"})
    require(isinstance(config.get("directory"), str) and bool(config["directory"]))
    brands = config.get("brands", {})
    feeds = config.get("feeds", [])
    require(isinstance(brands, dict) and set(brands) <= set(STORES))
    require(isinstance(feeds, list) and len(feeds) <= 256)
    for brand in brands.values():
        object_fields(brand, {"country", "language", "currency", "enabled", "brand",
                              "no_identifiers", "categories"})
        flag(brand, "enabled")
    result, seen = {}, set()
    for feed in feeds:
        object_fields(feed, {"country", "language", "currency", "name", "platform",
                             "brands", "enabled", "public", "approved", "verified_host",
                             "seller", "shipping_price", "extension"})
        platform, name = feed.get("platform"), feed.get("name")
        require(isinstance(platform, str) and platform in PLATFORMS + ("json",))
        require(isinstance(name, str) and TOKEN.fullmatch(name))
        require((platform, name) not in seen)
        seen.add((platform, name))
        public, enabled, approved = (flag(feed, k) for k in ("public", "enabled", "approved"))
        slugs = feed.get("brands", [])
        require(isinstance(slugs, list) and all(isinstance(s, str) and s in STORES for s in slugs))
        require(len(slugs) == len(set(slugs)))
        if platform == "json":
            # Initial rollout policy: generic exports remain private.
            require(not public)
            continue
        if not enabled and not public:
            continue
        # Deliberately qualify one store and market per platform in this rollout.
        require(len(slugs) == 1 and slugs[0] in brands)
        key = (slugs[0], platform)
        require(key not in result)
        result[key] = feed
    return result


def scope_hash(config, feed, store, onboarding):
    # Includes exact candidate profile, relevant brand settings, shared export
    # settings and current store/deployment evidence references. No raw values
    # are emitted. Not a signature or a substitute for reviewing evidence.
    scope = {"profile": feed, "brand": config["brands"][store],
             "shared": {k: v for k, v in config.items() if k not in ("feeds", "brands")},
             "deployment": onboarding["deployment"], "store": onboarding["stores"][store]}
    raw = json.dumps(scope, sort_keys=True, separators=(",", ":"), ensure_ascii=True,
                     allow_nan=False).encode("ascii")
    return hashlib.sha256(raw).hexdigest()


def evaluate(onboarding, evidence, config):
    ready = {r["store"] for r in onboarding_evaluate(onboarding)["stores"]
             if r["status"] == "evidence_recorded"}
    require(isinstance(evidence, dict) and set(evidence) == {"schema_version", "stores"})
    require(type(evidence["schema_version"]) is int and evidence["schema_version"] == 1)
    records = evidence["stores"]
    require(isinstance(records, dict) and set(records) == set(STORES))
    candidates = profiles(config)
    rows = []
    for store in STORES:
        require(isinstance(records[store], dict) and set(records[store]) == set(PLATFORMS))
        for platform in PLATFORMS:
            record = records[store][platform]
            require(isinstance(record, dict) and set(record) == FIELDS)
            for field in FIELDS - {"scope_sha256"}:
                reference(record[field])
            recorded_hash = record["scope_sha256"]
            require(recorded_hash is None or
                    (isinstance(recorded_hash, str) and SHA.fullmatch(recorded_hash)))
            missing = [gate for gate in GATES if record[gate] is None]
            authorized = record["publication_authorization"] is not None
            accepted = record["platform_acceptance"] is not None
            blocked = record["blocked"] is not None
            require(not accepted or authorized)
            require(not authorized or (not missing and recorded_hash is not None and not blocked))
            feed = candidates.get((store, platform))
            digest = scope_hash(config, feed, store, onboarding) if feed else None
            public = bool(feed and flag(feed, "public"))
            if blocked:
                status = "blocked"
            elif store not in ready:
                status = "store_onboarding_pending"
            elif missing:
                status = missing[0]
            elif digest is None or digest != recorded_hash:
                status = "scope_review_required"
            elif not (flag(feed, "enabled") and flag(feed, "approved")
                      and flag(config["brands"][store], "enabled")):
                status = "configuration_review_required"
            else:
                status = "platform_acceptance_recorded" if accepted else "publication_authorized"
            permitted = status in ("publication_authorized", "platform_acceptance_recorded")
            rows.append({"store": store, "platform": platform, "status": status,
                         "public_requested": public, "candidate_sha256": digest,
                         "publication_blocker": public and not permitted})
    blockers = sum(row["publication_blocker"] for row in rows)
    return {"schema_version": 1, "scope": "offline candidate and recorded references only",
            "result": "BLOCKED" if blockers else "NO_PUBLICATION_BLOCKERS",
            "publication_blockers": blockers, "profiles": rows}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--onboarding", type=Path, required=True)
    parser.add_argument("--evidence", type=Path, required=True)
    parser.add_argument("--config", type=Path, required=True)
    args = parser.parse_args()
    try:
        report = evaluate(load(args.onboarding), load(args.evidence), load(args.config))
    except (OSError, ValueError, RecursionError, OverflowError):
        print(json.dumps({"result": "INVALID_INPUT", "reason": "invalid review input or unsupported rollout scope"}))
        return 2
    print(json.dumps(report, indent=2))
    return int(report["publication_blockers"] > 0)


if __name__ == "__main__":
    raise SystemExit(main())
