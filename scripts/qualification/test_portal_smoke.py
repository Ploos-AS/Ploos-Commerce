"""Deterministic HTTP fixtures for the external portal smoke checker."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import argparse
import json
import subprocess
import sys
import threading
import unittest

from portal_smoke import ADMIN_PAGES, PRODUCTION, PUBLIC_PAGES, run, valid_origin


class Fixture(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        server = self.server
        server.seen.append(self.path)
        path = self.path
        headers = {}
        status = 200
        kind = "text/html"
        body = f'<link rel="canonical" href="{PRODUCTION}{path}">'
        if path in ("/healthz", "/readyz"):
            kind = "text/plain"
            body = "ok\n" if path == "/healthz" else "ready\n"
        elif path == "/sitemap.xml":
            kind = "application/xml"
            body = '<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">'
            body += "".join(f"<url><loc>{PRODUCTION}{p}</loc></url>" for p in PUBLIC_PAGES)
            if server.leak:
                body += f"<url><loc>{PRODUCTION}/admin</loc></url>"
            body += "</urlset>"
        elif path == "/sitemaps/products.xml":
            kind = "application/xml"
            body = '<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"/>'
        elif path in (*ADMIN_PAGES, "/admin/login"):
            if not server.enabled:
                status, body = 404, "Not found"
            else:
                headers.update({
                    "Cache-Control": "no-store", "X-Robots-Tag": "noindex, nofollow",
                    "X-Frame-Options": "DENY",
                })
                if path == "/admin/login":
                    body = ('<form action="/admin/login" method="post">'
                            '<input type="password" name="password">'
                            '<input type="hidden" name="csrf" value="secret-fixture"></form>')
                    cookie = "__Host-ploos-admin-login=secret-fixture; Path=/; Secure; HttpOnly; SameSite=Strict"
                    headers["Set-Cookie"] = cookie if not server.bad_cookie else cookie.replace("; Secure", "")
                elif server.leak and path == "/admin/stores":
                    body = "private data"
                else:
                    status = 303
                    headers["Location"] = "/admin/login"
        elif path == "/feeds/pinterest/cattees.csv":
            status, body = (200, "published data") if server.leak else (404, "Not found")
        if server.leak and path == "/products":
            status, body = 302, ""
            headers["Location"] = "/not-requested"
        if server.leak and path == "/":
            body = '<link rel="canonical" href="https://wrong.example/">'
        self.send_response(status)
        self.send_header("Content-Type", kind)
        for key, value in headers.items():
            self.send_header(key, value)
        self.end_headers()
        self.wfile.write(body.encode())


class PortalSmokeTests(unittest.TestCase):
    def setUp(self):
        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Fixture)
        self.server.enabled = True
        self.server.leak = False
        self.server.bad_cookie = False
        self.server.seen = []
        thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(thread.join)
        self.addCleanup(self.server.server_close)
        self.addCleanup(self.server.shutdown)
        self.origin = f"http://127.0.0.1:{self.server.server_port}"

    def report(self, admin="enabled"):
        return run(self.origin, PRODUCTION, admin, True, 2)

    def test_enabled_and_disabled(self):
        report = self.report()
        self.assertEqual(report["failed"], 0, report)
        self.assertEqual(report["passed"], 27)
        self.assertNotIn("secret-fixture", json.dumps(report))
        self.server.enabled = False
        report = self.report("disabled")
        self.assertEqual(report["failed"], 0, report)

    def test_fail_closed(self):
        self.server.leak = True
        self.server.bad_cookie = True
        report = self.report()
        failures = {row["path"] for row in report["checks"] if row["result"] == "FAIL"}
        self.assertEqual(failures, {
            "/", "/products", "/sitemap.xml", "/admin/stores",
            "/admin/login", "/feeds/pinterest/cattees.csv",
        })
        self.assertNotIn("/not-requested", self.server.seen)
        self.assertNotIn("private data", json.dumps(report))
        self.assertNotIn("secret-fixture", json.dumps(report))

    def test_wrong_admin_mode(self):
        self.assertEqual(self.report("disabled")["failed"], len(ADMIN_PAGES) + 1)

    def test_cli_exit_status_and_json(self):
        command = [sys.executable, "scripts/qualification/portal_smoke.py",
                   "--origin", self.origin, "--allow-http-loopback",
                   "--expect-admin", "enabled", "--expect-private-pinterest"]
        result = subprocess.run(command, capture_output=True, text=True, check=False)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout)["failed"], 0)
        self.server.bad_cookie = True
        result = subprocess.run(command, capture_output=True, text=True, check=False)
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(json.loads(result.stdout)["failed"], 1)

    def test_origin_validation(self):
        self.assertEqual(valid_origin(PRODUCTION), PRODUCTION)
        self.assertEqual(valid_origin(self.origin, True), self.origin)
        for invalid in (self.origin, "http://example.com", "https://user:pass@example.com",
                        "https://example.com/a", "https://example.com?x=1",
                        "https://example.com#hash", "https://example.com/"):
            with self.subTest(invalid=invalid), self.assertRaises(argparse.ArgumentTypeError):
                valid_origin(invalid)
