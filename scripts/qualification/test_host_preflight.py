"""Synthetic Docker inspect and systemd fixtures for host qualification."""
from argparse import Namespace
from copy import deepcopy
from contextlib import redirect_stdout
import io
import json
import unittest
from unittest.mock import patch

from host_preflight import POLICY_PATH, collect, evaluate, main, worker_disabled

ARGS = Namespace(expect_host="forseti", expect_image_id="sha256:" + "a" * 64,
                 expect_revision="b" * 40, catalog_volume="commerce_catalog",
                 port=18093, expect_admin="enabled")
POLICY = json.loads(POLICY_PATH.read_text(encoding="utf-8"))
INACTIVE = {"LoadState": "loaded", "ActiveState": "inactive", "UnitFileState": "disabled"}


def fixture():
    return {
        "hostname": "forseti", "engine": "28.5.1",
        "caddy": {"LoadState": "loaded", "ActiveState": "active"},
        "worker_service": deepcopy(INACTIVE), "worker_timer": deepcopy(INACTIVE),
        "worker_process": "",
        "network": {"Driver": "bridge", "Internal": False, "Options": {}},
        "container": {
            "Image": ARGS.expect_image_id,
            "Config": {
                "User": "portal", "StopTimeout": 30,
                "Labels": {"org.opencontainers.image.revision": ARGS.expect_revision},
                "Env": ["PORTAL_ORIGIN=https://commerce.ploos.no",
                        "COMMERCE_CATALOG_DB=/catalog/commerce.sqlite3",
                        "COMMERCE_ADMIN_PASSWORD_FILE=/catalog/.commerce-admin-password",
                        "PRIVATE_TOKEN=secret-test-value"],
            },
            "State": {"Running": True, "Health": {"Status": "healthy"}},
            "HostConfig": {
                "Privileged": False, "NetworkMode": "project_frontend",
                "NanoCpus": POLICY["nano_cpus"], "Memory": POLICY["memory_bytes"],
                "MemorySwap": POLICY["memory_bytes"], "PidsLimit": POLICY["pids_limit"],
                "RestartPolicy": {"Name": POLICY["restart"]},
                "LogConfig": {"Type": POLICY["log_driver"], "Config": {
                    "max-size": POLICY["log_max_size"], "max-file": POLICY["log_max_files"]}},
            },
            "NetworkSettings": {
                "Ports": {"8080/tcp": [{"HostIp": "127.0.0.1", "HostPort": "18093"}]},
                "Networks": {"project_frontend": {}},
            },
            "Mounts": [{"Type": "volume", "Name": ARGS.catalog_volume,
                        "Destination": "/catalog", "RW": True}],
        },
    }


def failures(data, args=ARGS):
    result = evaluate(data, args, POLICY)
    return {row["check"] for row in result if row["result"] == "FAIL"}


class HostPreflightTests(unittest.TestCase):
    def test_expected_deployment(self):
        report = evaluate(fixture(), ARGS, POLICY)
        self.assertTrue(all(row["result"] == "PASS" for row in report), report)
        self.assertNotIn("secret-test-value", json.dumps(report))
        self.assertEqual(len(report), 23)

    def test_wrong_image_exposure_and_workers(self):
        data = fixture()
        c = data["container"]
        c["Image"] = "sha256:" + "f" * 64
        c["Config"]["Labels"] = {}
        c["Config"]["User"] = "0"
        c["Config"]["Env"].append("MERCHANT_FEED_CONFIG=/catalog/private-config.json")
        c["NetworkSettings"]["Ports"]["8080/tcp"][0]["HostIp"] = "0.0.0.0"
        c["NetworkSettings"]["Ports"]["9090/tcp"] = [{"HostIp": "::", "HostPort": "9090"}]
        c["HostConfig"]["Privileged"] = True
        c["HostConfig"]["MemorySwap"] = -1
        c["Mounts"][0]["Name"] = "wrong-volume"
        data["engine"] = "26.1.5"
        data["worker_service"]["ActiveState"] = "active"
        data["worker_timer"]["UnitFileState"] = "enabled"
        data["worker_process"] = "ploos-commerce-feeds"
        self.assertEqual(failures(data), {
            "docker_engine", "scheduled_worker_service", "scheduled_worker_timer",
            "scheduled_worker_container", "image_identity", "source_revision",
            "container_user", "loopback_port", "container_isolation", "catalog_volume",
            "public_merchant_configuration", "resource_limits",
        })

    def test_setting_drift(self):
        data = fixture()
        c = data["container"]
        c["State"]["Health"]["Status"] = "unhealthy"
        c["Config"]["Env"] = ["COMMERCE_CATALOG_DB=/catalog/../other.db",
                             "PORTAL_ORIGIN=https://elsewhere.example"]
        c["Config"]["StopTimeout"] = 10
        c["HostConfig"]["LogConfig"]["Config"] = {}
        data["network"]["Options"] = {"com.docker.network.bridge.gateway_mode_ipv4": "routed"}
        self.assertEqual(failures(data), {
            "container_health", "catalog_path", "origin", "admin_configuration",
            "restart_and_stop", "bounded_container_logs", "bridge_network",
        })

    def test_credential_path_and_import_interval(self):
        data = fixture()
        env = data["container"]["Config"]["Env"]
        env[:] = [v for v in env if not v.startswith("COMMERCE_ADMIN_PASSWORD_FILE=")]
        env.extend(["COMMERCE_ADMIN_PASSWORD_FILE=/tmp/private", "FEED_IMPORT_INTERVAL=6h"])
        self.assertEqual(failures(data), {"admin_configuration", "import_interval"})
        env[-2:] = ["COMMERCE_ADMIN_PASSWORD_FILE=/catalog/../private", "FEED_IMPORT_INTERVAL=0s"]
        self.assertEqual(failures(data), {"admin_configuration"})
        env[-2] = "COMMERCE_ADMIN_PASSWORD_FILE=/catalog/.commerce-admin-password"
        self.assertEqual(failures(data), set())

    def test_missing_inspection_does_not_pass(self):
        data = fixture()
        data["container"] = None
        data["worker_timer"] = None
        self.assertEqual(failures(data), {"container_inspection", "scheduled_worker_timer"})

    def test_worker_unit_state(self):
        self.assertTrue(worker_disabled({"LoadState": "not-found", "ActiveState": "inactive"}))
        self.assertTrue(worker_disabled({"LoadState": "masked", "ActiveState": "inactive",
                                         "UnitFileState": "masked"}))
        self.assertFalse(worker_disabled({"LoadState": "loaded", "ActiveState": "active",
                                          "UnitFileState": "disabled"}))
        self.assertFalse(worker_disabled({}))

    def test_collect_uses_read_only_local_commands(self):
        calls = []
        data = fixture()

        def fake_command(*args, **kwargs):
            calls.append(args)
            if args[0] == "systemctl":
                return "LoadState=loaded\nActiveState=inactive\nUnitFileState=disabled\n"
            self.assertEqual(args[:3], ("docker", "--host", "unix:///var/run/docker.sock"))
            action = args[3]
            if action == "version":
                return "28.5.1"
            if action == "inspect":
                return json.dumps([data["container"]])
            if action == "network":
                self.assertEqual(args[4], "inspect")
                return json.dumps([data["network"]])
            if action == "ps":
                return ""
            self.fail(f"Unexpected command: {action}")

        with patch("host_preflight.command", side_effect=fake_command):
            report = collect("approved-container")
        self.assertEqual(report["container"]["Image"], ARGS.expect_image_id)
        self.assertEqual(len(calls), 7)
        self.assertIn(("docker", "--host", "unix:///var/run/docker.sock",
                       "inspect", "--type", "container", "approved-container"), calls)

    def test_unavailable_command_is_redacted(self):
        from host_preflight import Unavailable
        with patch("host_preflight.command", side_effect=Unavailable("secret-test-value")):
            snapshot = collect("approved-container")
        result = evaluate(snapshot, ARGS, POLICY)
        self.assertIn("container_inspection", {r["check"] for r in result if r["result"] == "FAIL"})
        self.assertNotIn("secret-test-value", json.dumps(result))

    def test_cli_reports_pass_and_failure_without_secrets(self):
        argv = ["host_preflight.py", "--container", "approved-container",
                "--catalog-volume", ARGS.catalog_volume, "--expect-image-id",
                ARGS.expect_image_id, "--expect-revision", ARGS.expect_revision,
                "--port", str(ARGS.port), "--expect-admin", "enabled"]
        data = fixture()
        for expected in (0, 1):
            if expected:
                data["container"]["State"]["Health"]["Status"] = "unhealthy"
            with patch("sys.argv", argv), patch("host_preflight.collect", return_value=data):
                output = io.StringIO()
                with redirect_stdout(output):
                    self.assertEqual(main(), expected)
            report = json.loads(output.getvalue())
            self.assertEqual(report["failed"], expected)
            self.assertNotIn("secret-test-value", output.getvalue())
