#!/usr/bin/env python3
"""Report recorded onboarding evidence; never activate a store or verify evidence itself."""
import argparse
import json
from pathlib import Path
import re

STORES = ("cattees", "dogtees", "dinotees", "funshirt", "freshteez",
          "backswing", "divesite", "hackshop", "cacotopia")
GATES = ("source", "snapshot", "catalog", "storefront", "offer_parity", "operator_signoff")
REFERENCE = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]{0,127}")
MAX_BYTES = 65536


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate JSON key")
        result[key] = value
    return result


def reference(value):
    if value is not None and (not isinstance(value, str) or not REFERENCE.fullmatch(value)):
        raise ValueError("expected null or an opaque evidence reference")
    return value is not None


def evaluate(data):
    if not isinstance(data, dict) or set(data) != {"schema_version", "deployment", "stores"}:
        raise ValueError("invalid record fields")
    if type(data["schema_version"]) is not int or data["schema_version"] != 1:
        raise ValueError("unsupported schema version")
    deployment = reference(data["deployment"])
    stores = data["stores"]
    if not isinstance(stores, dict) or set(stores) != set(STORES):
        raise ValueError("record must contain exactly the nine active stores")
    rows = []
    pilot_complete = False
    for store in STORES:
        record = stores[store]
        if not isinstance(record, dict) or set(record) != set(GATES):
            raise ValueError("invalid store gate fields")
        completed = [gate for gate in GATES if reference(record[gate])]
        missing = [gate for gate in GATES if gate not in completed]
        if "operator_signoff" in completed:
            if missing or not deployment or (store != "cattees" and not pilot_complete):
                raise ValueError("sign-off recorded before required evidence")
        complete = not missing and deployment
        if store == "cattees":
            pilot_complete = complete
        if not deployment:
            next_gate = "deployment"
        elif store != "cattees" and not pilot_complete:
            next_gate = "cattees_pilot"
        else:
            next_gate = missing[0] if missing else None
        rows.append({"store": store, "recorded_gates": len(completed),
                     "required_gates": len(GATES), "next_gate": next_gate,
                     "status": "evidence_recorded" if complete else "pending"})
    return {"schema_version": 1, "scope": "recorded references only; not live verification",
            "deployment_recorded": deployment, "stores": rows,
            "complete_records": sum(row["status"] == "evidence_recorded" for row in rows)}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("record", type=Path)
    parser.add_argument("--require-complete", action="store_true")
    args = parser.parse_args()
    try:
        with args.record.open("rb") as source:
            raw = source.read(MAX_BYTES + 1)
        if len(raw) > MAX_BYTES:
            raise ValueError("record exceeds size limit")
        report = evaluate(json.loads(raw, object_pairs_hook=unique_object))
    except (OSError, ValueError, RecursionError):
        print(json.dumps({"result": "invalid_record",
                          "reason": "invalid or inconsistent onboarding evidence record"}))
        return 2
    print(json.dumps(report, indent=2))
    return int(args.require_complete and report["complete_records"] != len(STORES))


if __name__ == "__main__":
    raise SystemExit(main())
