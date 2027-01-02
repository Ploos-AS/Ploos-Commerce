"""Offline onboarding evidence tests."""
import copy
import json
from pathlib import Path
import unittest

from onboarding_status import evaluate, GATES, STORES, unique_object

TEMPLATE = Path(__file__).resolve().parents[2] / "deploy" / "onboarding-evidence.example.json"


class OnboardingStatusTests(unittest.TestCase):
    def setUp(self):
        self.record = json.loads(TEMPLATE.read_text(encoding="utf-8"))

    def complete(self, store):
        self.record["stores"][store] = {gate: "private-ref-" + gate for gate in GATES}

    def test_template_pending(self):
        result = evaluate(self.record)
        self.assertEqual(result["complete_records"], 0)
        self.assertEqual(len(result["stores"]), 9)
        self.assertTrue(all(row["next_gate"] == "deployment" for row in result["stores"]))

    def test_pilot_first(self):
        self.record["deployment"] = "deployment-review"
        self.assertEqual(evaluate(self.record)["stores"][1]["next_gate"], "cattees_pilot")
        self.complete("cattees")
        result = evaluate(self.record)
        self.assertEqual(result["complete_records"], 1)
        self.assertEqual(result["stores"][1]["next_gate"], "source")
        self.assertNotIn("private-ref", json.dumps(result))

    def test_premature_signoff(self):
        self.record["deployment"] = "deployment-review"
        self.complete("dogtees")
        with self.assertRaises(ValueError):
            evaluate(self.record)
        self.complete("cattees")
        self.assertEqual(evaluate(self.record)["complete_records"], 2)

    def test_missing_gate(self):
        self.record["deployment"] = "deployment-review"
        self.complete("cattees")
        self.record["stores"]["cattees"]["snapshot"] = None
        with self.assertRaises(ValueError):
            evaluate(self.record)

    def test_invalid_store_or_reference(self):
        for change in ("unknown", "url", "boolean"):
            record = copy.deepcopy(self.record)
            if change == "unknown":
                record["stores"]["aiexhibition"] = {}
            else:
                record["deployment"] = "https://example.test" if change == "url" else True
            with self.subTest(change=change), self.assertRaises(ValueError):
                evaluate(record)

    def test_duplicate_keys(self):
        with self.assertRaises(ValueError):
            json.loads('{"source":null,"source":"ref"}', object_pairs_hook=unique_object)

    def test_all_complete(self):
        self.record["deployment"] = "deployment-review"
        for store in STORES:
            self.complete(store)
        self.assertEqual(evaluate(self.record)["complete_records"], 9)
