import copy
import tempfile
import unittest
from pathlib import Path

from prepare import DEPLOY, load, prepare


class ProductionConfiguration(unittest.TestCase):
    def fixture_values(self):
        values = copy.deepcopy(load(DEPLOY / "production-values.example.json"))
        values.update(
            image="ghcr.io/ploos-as/ploos-commerce@sha256:" + "1" * 64,
            host_port=28431,
        )
        return values

    def test_snapshot_leaves_unverified_stores_empty(self):
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "release"
            prepare(self.fixture_values(), output)
            report = load(output / "qualification.json")
            self.assertEqual(len(report["missing_store_fields"]), 9)
            self.assertEqual(report["missing_store_fields"]["cattees"], ["url", "seller", "terms_url"])
            self.assertEqual(report["production_deploy"], "BLOCKER")
            config = load(output / "commerce-production.json")
            portal = config["services"]["commerce-portal"]
            self.assertNotIn("ports", portal)
            self.assertNotIn("ingress", config)
            self.assertEqual(config["networks"], {"frontend": {}})
            runtime = load(output / "compose.production.override.json")["services"]["commerce-portal"]
            self.assertEqual(runtime["ports"], [{"host_ip": "127.0.0.1", "published": "28431", "target": 8080}])
            self.assertEqual(runtime["mem_limit"], runtime["memswap_limit"])
            self.assertEqual(runtime["pids_limit"], 128)
            self.assertEqual(portal["environment"]["PORTAL_ORIGIN"], "https://commerce.ploos.no")
            self.assertIn("127.0.0.1:28431", (output / "Caddyfile").read_text())
            settings = (output / "worker.env").read_text()
            self.assertIn("FEED_TRUSTED_HOSTS=cattees.myspreadshop.no", settings)
            self.assertIn("1351016/products.rss?pushState=false&targetPlatform=google", settings)
            self.assertNotIn("STORE_CATTEES_URL=", settings)
            with self.assertRaises(FileExistsError):
                prepare(self.fixture_values(), output)

    def test_rejects_unsafe_or_partial_settings(self):
        for key, invalid in (("image", None), ("host_port", None), ("host_port", "28431"), ("host_port", True), ("host_port", 0), ("host_port", 65536), ("feed_import_interval", "0h")):
            with self.subTest(key=key), tempfile.TemporaryDirectory() as directory:
                values = self.fixture_values()
                values[key] = invalid
                with self.assertRaises(ValueError):
                    prepare(values, Path(directory) / "release")
        with tempfile.TemporaryDirectory() as directory:
            values = self.fixture_values()
            values["stores"]["cattees"]["url"] = "https://fixture.example.test/"
            with self.assertRaisesRegex(ValueError, "set together"):
                prepare(values, Path(directory) / "release")
            values["stores"]["aiexhibition"] = {}
            with self.assertRaisesRegex(ValueError, "nine active"):
                prepare(values, Path(directory) / "release")
