#!/usr/bin/env python3
"""Render review files locally. This script does not contact a host or Docker."""

import argparse
import json
import re
from pathlib import Path
from urllib.parse import urlsplit

ROOT = Path(__file__).resolve().parents[2]
DEPLOY = ROOT / "deploy"
PLATFORMS = ("google", "pinterest", "microsoft", "meta")
STORE_FIELDS = ("url", "seller", "terms_url", "feed_url")
OPTIONAL_STORE_URLS = ("logo_url", "shipping_url", "returns_url", "support_url")
OPTIONAL_STORE_FIELDS = (*OPTIONAL_STORE_URLS, "market", "language", "currency", "enabled", "verification_reference")
OPTIONAL_PORTAL_FIELDS = ("company_website", "support_information")


def load(path):
    return json.loads(path.read_text(encoding="utf-8"))


def clean_string(value, field):
    if not isinstance(value, str) or not value or value != value.strip() or any(
        ch in value for ch in "\r\n\0$"
    ):
        raise ValueError(f"{field} requires a nonempty literal value")
    return value


def verify_url(value, field):
    parsed = urlsplit(clean_string(value, field))
    if (
        parsed.scheme != "https"
        or not parsed.hostname
        or "." not in parsed.hostname
        or parsed.username is not None
        or parsed.fragment
        or parsed.port not in (None, 443)
    ):
        raise ValueError(f"{field} requires a public HTTPS URL")
    return parsed.hostname


def validate_token(value, field, pattern):
    if not re.fullmatch(pattern, clean_string(value, field)):
        raise ValueError(f"invalid {field}")
    return value


def prepare(values, output):
    reference = load(DEPLOY / "production-values.example.json")
    if not set(reference) <= set(values) or set(values) - set(reference) - set(OPTIONAL_PORTAL_FIELDS):
        raise ValueError("values must have the same top-level fields as the example")
    if set(values["stores"]) != set(reference["stores"]):
        raise ValueError("include exactly the nine active store slugs")
    if set(values["verification"]) != set(PLATFORMS):
        raise ValueError("include all four verification entries")
    if not isinstance(values["merchant_config_on_volume"], bool):
        raise ValueError("merchant_config_on_volume must be a boolean")
    image = validate_token(values["image"], "image", r"[a-z0-9][a-z0-9./:_-]+@sha256:[a-f0-9]{64}")
    if image.endswith("0" * 64):
        raise ValueError("replace the sample image digest with the reviewed digest")
    host_port = values["host_port"]
    if type(host_port) is not int or not 1024 <= host_port <= 65535:
        raise ValueError("host_port requires an integer between 1024 and 65535")
    interval = validate_token(values["feed_import_interval"], "feed import interval", r"[1-9][0-9]*(m|h)")
    extra = values["additional_trusted_feed_hosts"]
    if not isinstance(extra, list):
        raise ValueError("additional_trusted_feed_hosts must be an array")
    approved_hosts = {
        validate_token(host, "trusted feed host", r"[a-z0-9-]+(?:\.[a-z0-9-]+)+")
        for host in extra
    }

    manifest = load(DEPLOY / "ploos-deploy.production.example.json")
    service = manifest["services"]["commerce-portal"]
    service["image"] = image
    env = service["environment"]
    missing = {}
    notes = []
    for field, key in {
        "contact_email": "PORTAL_CONTACT_EMAIL",
        "privacy_email": "PORTAL_PRIVACY_EMAIL",
        "request_log_retention": "PORTAL_LOG_RETENTION",
    }.items():
        if value := values[field]:
            if field.endswith("email"):
                env[key] = validate_token(value, field, r"[^\s<>@]+@[^\s<>@]+\.[^\s<>@]+")
            else:
                env[key] = validate_token(value, field, r"[1-9][0-9]*(m|h)")
        else:
            notes.append(f"Missing verified {field}")
    if value := values.get("company_website"):
        verify_url(value, "company website")
        env["PORTAL_COMPANY_WEBSITE"] = value
    if value := values.get("support_information"):
        env["PORTAL_SUPPORT_INFORMATION"] = clean_string(value, "support information")
    for platform in PLATFORMS:
        if token := values["verification"][platform]:
            env[f"{platform.upper()}_SITE_VERIFICATION"] = validate_token(
                token, f"{platform} verification content", r"[A-Za-z0-9_-]{1,256}"
            )
        else:
            notes.append(f"{platform} portal verification tag not configured")
    for slug, store in values["stores"].items():
        if not set(STORE_FIELDS) <= set(store) or set(store) - set(STORE_FIELDS) - set(OPTIONAL_STORE_FIELDS):
            raise ValueError(f"{slug} requires exactly {', '.join(STORE_FIELDS)}")
        missing[slug] = [field for field in STORE_FIELDS if not store[field]]
        storefront = STORE_FIELDS[:3]
        if any(store[field] for field in storefront) and any(not store[field] for field in storefront):
            raise ValueError(f"{slug} storefront URL, seller and terms must be set together")
        for field in STORE_FIELDS:
            if not (value := store[field]):
                continue
            if field != "seller":
                host = verify_url(value, f"{slug} {field}")
                if field == "feed_url":
                    approved_hosts.add(host)
            elif clean_string(value, field).casefold() in ("ploos as", "ploos commerce"):
                raise ValueError(f"{slug} requires its contractual seller")
            env[f"STORE_{slug.upper()}_{field.upper()}"] = value
        for field in OPTIONAL_STORE_FIELDS:
            value = store.get(field)
            if value is None:
                continue
            if field == "enabled":
                if not isinstance(value, bool):
                    raise ValueError(f"{slug} enabled must be a boolean")
                value = str(value).lower()
            elif field in OPTIONAL_STORE_URLS:
                verify_url(value, f"{slug} {field}")
            else:
                value = clean_string(value, f"{slug} {field}")
            env[f"STORE_{slug.upper()}_{field.upper()}"] = value
    if values["merchant_config_on_volume"]:
        env["MERCHANT_FEED_CONFIG"] = "/catalog/merchant-config.json"
    worker = {
        key: value
        for key, value in env.items()
        if key.startswith("STORE_") or key in ("PORTAL_ORIGIN", "COMMERCE_CATALOG_DB", "MERCHANT_FEED_CONFIG")
    }
    env["FEED_TRUSTED_HOSTS"] = ",".join(sorted(approved_hosts))
    worker.update(
        FEED_TRUSTED_HOSTS=env["FEED_TRUSTED_HOSTS"],
        FEED_IMPORT_INTERVAL=interval,
        FEED_TIMEOUT="45s",
        FEED_MAX_BYTES="33554432",
        FEED_MAX_PRODUCTS="50000",
        FEED_ATTEMPTS="3",
        GOMAXPROCS="1",
        GOMEMLIMIT="384MiB",
    )
    runtime = {"COMMERCE_IMAGE": image, "COMMERCE_CATALOG_VOLUME": "ploos-app-ploos-commerce_catalog"}
    report = {
        "domain": "commerce.ploos.no",
        "production_deploy": "BLOCKER",
        "reason": "Production requires approval of the operator-managed Compose and host Caddy lifecycle",
        "missing_store_fields": missing,
        "notes": notes,
    }
    output.mkdir(mode=0o700, parents=False, exist_ok=False)
    policy = load(DEPLOY / "portal-container-policy.json")
    override = {
        "networks": {"frontend": {"internal": False}},
        "services": {
            "commerce-portal": {
                "ports": [{"host_ip": "127.0.0.1", "published": str(host_port), "target": 8080}],
                "cpus": policy["nano_cpus"] / 1_000_000_000,
                "mem_limit": policy["memory_bytes"],
                "memswap_limit": policy["memory_bytes"],
                "pids_limit": policy["pids_limit"],
                "restart": policy["restart"],
                "stop_grace_period": f"{policy['stop_timeout_seconds']}s",
                "logging": {
                    "driver": policy["log_driver"],
                    "options": {"max-size": policy["log_max_size"], "max-file": policy["log_max_files"]},
                },
            }
        }
    }
    for name, doc in (
        ("commerce-production.json", manifest),
        ("compose.production.override.json", override),
        ("qualification.json", report),
    ):
        (output / name).write_text(json.dumps(doc, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    for name, settings in (("worker.env", worker), ("worker-runtime.env", runtime)):
        (output / name).write_text("".join(f"{key}={value}\n" for key, value in settings.items()), encoding="utf-8")
    caddy = (DEPLOY / "Caddyfile.production.example").read_text(encoding="utf-8")
    (output / "Caddyfile").write_text(caddy.replace("{$COMMERCE_HOST_PORT}", str(host_port)), encoding="utf-8")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("values", type=Path)
    parser.add_argument("new_output_directory", type=Path)
    args = parser.parse_args()
    try:
        prepare(load(args.values), args.new_output_directory)
    except (OSError, ValueError, KeyError, TypeError) as error:
        parser.exit(1, f"production configuration: {error}\n")


if __name__ == "__main__":
    main()
