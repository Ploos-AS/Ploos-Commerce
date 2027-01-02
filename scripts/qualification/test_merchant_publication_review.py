"""Merchant publication review fixtures; no external services."""
import copy
import json
from pathlib import Path
import unittest

from merchant_publication_review import evaluate, GATES
from onboarding_status import GATES as STORE_GATES

DEPLOY = Path(__file__).resolve().parents[2] / "deploy"


class MerchantReviewTests(unittest.TestCase):
    def setUp(self):
        self.onboarding = json.loads((DEPLOY / "onboarding-evidence.example.json").read_text())
        self.evidence = json.loads((DEPLOY / "merchant-review-evidence.example.json").read_text())
        self.config = {"directory": "/catalog/merchant", "brands": {}, "feeds": []}

    def candidate(self, store="cattees", platform="pinterest"):
        self.config["brands"][store] = {"enabled": True, "country": "NO", "language": "nb",
                                         "currency": "NOK", "brand": "Fixture"}
        self.config["feeds"].append({"name": store, "platform": platform, "brands": [store],
                                     "enabled": True, "public": True, "approved": True,
                                     "country": "NO", "language": "nb", "currency": "NOK",
                                     "seller": "Fixture", "verified_host": "shop.example.test"})

    def onboard(self, store="cattees"):
        self.onboarding["deployment"] = "deployment-ref"
        self.onboarding["stores"][store] = {gate: "private-store-ref" for gate in STORE_GATES}

    def report(self):
        return evaluate(self.onboarding, self.evidence, self.config)

    def row(self, store="cattees", platform="pinterest"):
        return next(r for r in self.report()["profiles"]
                    if r["store"] == store and r["platform"] == platform)

    def authorize(self):
        self.onboard()
        self.candidate()
        record = self.evidence["stores"]["cattees"]["pinterest"]
        record["scope_sha256"] = self.row()["candidate_sha256"]
        record.update({gate: "private-merchant-ref" for gate in GATES})
        return record

    def test_empty_template(self):
        report = self.report()
        self.assertEqual(len(report["profiles"]), 36)
        self.assertEqual(report["publication_blockers"], 0)

    def test_public_without_onboarding(self):
        self.candidate()
        self.assertTrue(self.row()["publication_blocker"])

    def test_approved_config_is_not_evidence(self):
        self.onboard()
        self.candidate()
        self.assertEqual(self.row()["status"], "account_review")
        self.assertTrue(self.row()["publication_blocker"])

    def test_authorization_and_acceptance_distinct(self):
        record = self.authorize()
        self.assertEqual(self.row()["status"], "publication_authorized")
        self.assertFalse(self.row()["publication_blocker"])
        record["platform_acceptance"] = "acceptance-ref"
        self.assertEqual(self.row()["status"], "platform_acceptance_recorded")
        self.assertNotIn("private-merchant-ref", json.dumps(self.report()))

    def test_scope_changes_invalidate(self):
        self.authorize()
        for change in ("profile", "brand", "deployment", "store"):
            with self.subTest(change=change):
                original = copy.deepcopy((self.config, self.onboarding))
                if change == "profile":
                    self.config["feeds"][0]["verified_host"] = "other.example.test"
                elif change == "brand":
                    self.config["brands"]["cattees"]["brand"] = "Other"
                elif change == "deployment":
                    self.onboarding["deployment"] = "other-deployment"
                else:
                    self.onboarding["stores"]["cattees"]["snapshot"] = "other-snapshot"
                self.assertEqual(self.row()["status"], "scope_review_required")
                self.assertTrue(self.row()["publication_blocker"])
                self.config, self.onboarding = original

    def test_other_platform_not_authorized(self):
        self.authorize()
        self.candidate(platform="google")
        self.assertFalse(self.row()["publication_blocker"])
        self.assertTrue(self.row(platform="google")["publication_blocker"])

    def test_blocked_platform(self):
        self.onboard()
        self.candidate()
        self.evidence["stores"]["cattees"]["pinterest"]["blocked"] = "rejection-ref"
        self.assertEqual(self.row()["status"], "blocked")
        self.assertTrue(self.row()["publication_blocker"])

    def test_inconsistent_acceptance(self):
        self.evidence["stores"]["cattees"]["pinterest"]["platform_acceptance"] = "ref"
        with self.assertRaises(ValueError):
            self.report()

    def test_private_candidate_does_not_publish(self):
        self.candidate()
        self.config["feeds"][0]["public"] = False
        self.assertEqual(self.report()["publication_blockers"], 0)

    def test_unsupported_scope_and_case(self):
        self.candidate()
        for field, value in (("brands", ["cattees", "dogtees"]), ("Public", True),
                             ("public", "true"), ("platform", "json")):
            with self.subTest(field=field):
                original = copy.deepcopy(self.config)
                self.config["feeds"][0][field] = value
                with self.assertRaises(ValueError):
                    self.report()
                self.config = original
