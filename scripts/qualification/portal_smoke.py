#!/usr/bin/env python3
"""Read-only, unauthenticated HTTP checks for an approved Commerce deployment."""

import argparse
from datetime import datetime, timezone
from html.parser import HTMLParser
from http.client import HTTPException
from http.cookies import SimpleCookie, CookieError
import json
import ssl
from urllib.error import HTTPError, URLError
from urllib.parse import urlsplit
from urllib.request import (
    HTTPRedirectHandler, HTTPSHandler, Request, build_opener,
)
from xml.etree import ElementTree

PRODUCTION = "https://commerce.ploos.no"
MAX_BYTES = 2 * 1024 * 1024
NAMESPACE = "{http://www.sitemaps.org/schemas/sitemap/0.9}"
PUBLIC_PAGES = (
    "/", "/stores", "/products", "/collections", "/about",
    "/how-purchasing-works", "/shopping-and-delivery",
    "/returns-and-refunds", "/contact", "/terms", "/privacy",
)
ADMIN_PAGES = (
    "/admin", "/admin/stores", "/admin/products", "/admin/collections",
    "/admin/imports", "/admin/merchant", "/admin/business",
    "/admin/settings", "/admin/system", "/admin/audit",
)


def valid_origin(value, local_http=False):
    try:
        parsed = urlsplit(value)
        port = parsed.port
    except ValueError as exc:
        raise argparse.ArgumentTypeError("invalid origin") from exc
    if (not parsed.hostname or parsed.username is not None
            or parsed.password is not None or parsed.path not in ("", "/")
            or parsed.query or parsed.fragment or any(c.isspace() for c in value)
            or value != f"{parsed.scheme}://{parsed.netloc}" or port == 0):
        raise argparse.ArgumentTypeError("use a bare origin, without credentials, path or query")
    if parsed.scheme == "https":
        return value
    if (local_http and parsed.scheme == "http"
            and parsed.hostname in ("127.0.0.1", "::1")):
        return value
    raise argparse.ArgumentTypeError("HTTPS required (HTTP permitted only on explicit loopback)")


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class Page(HTMLParser):
    def __init__(self, body):
        super().__init__(convert_charrefs=True)
        self.canonicals = []
        self.password_form = False
        self.csrf = False
        self.login_action = False
        self.feed(body.decode("utf-8"))

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        if tag == "link" and "canonical" in (attrs.get("rel") or "").split():
            self.canonicals.append(attrs.get("href"))
        if tag == "form" and attrs.get("action") == "/admin/login":
            self.login_action = (attrs.get("method") or "").lower() == "post"
        if tag == "input" and attrs.get("name") == "password":
            self.password_form = attrs.get("type") == "password"
        if tag == "input" and attrs.get("name") == "csrf":
            self.csrf = attrs.get("type") == "hidden" and bool(attrs.get("value"))


def require(condition, message):
    if not condition:
        raise ValueError(message)


def status(expected, response):
    require(response[0] == expected, f"expected HTTP {expected}, got {response[0]}")


def public_page(canonical, path, response):
    status(200, response)
    require(response[1].get_content_type() == "text/html", "expected HTML")
    require(Page(response[2]).canonicals == [canonical + path], "canonical mismatch")


def plain(expected, response):
    status(200, response)
    require(response[1].get_content_type() == "text/plain", "expected plain text")
    require(response[2].strip() == expected, "unexpected response body")


def sitemap(canonical, kind, required, response):
    status(200, response)
    require(response[1].get_content_type() in ("application/xml", "text/xml"), "expected XML")
    root = ElementTree.fromstring(response[2])
    require(root.tag == NAMESPACE + kind, "unexpected sitemap root")
    tag = "url" if kind == "urlset" else "sitemap"
    locations = [node.findtext(NAMESPACE + "loc") for node in root.findall(NAMESPACE + tag)]
    for location in locations:
        require(location and location.startswith(canonical + "/"), "non-canonical sitemap URL")
        path = urlsplit(location).path
        require(path != "/admin" and not path.startswith("/admin/"), "admin URL in public sitemap")
    require(len(set(locations)) == len(locations), "duplicate sitemap URL")
    require(all(canonical + path in locations for path in required), "required sitemap URL missing")


def admin_headers(headers):
    cache = {item.strip().lower() for item in headers.get("Cache-Control", "").split(",")}
    robots = {item.strip().lower() for item in headers.get("X-Robots-Tag", "").split(",")}
    require("no-store" in cache, "admin response not marked no-store")
    require({"noindex", "nofollow"} <= robots, "admin indexing headers missing")
    require(headers.get("X-Frame-Options", "").lower() == "deny", "admin frame protection missing")


def protected_admin(response):
    status(303, response)
    admin_headers(response[1])
    require(response[1].get("Location") == "/admin/login", "unexpected authentication redirect")


def admin_login(response):
    status(200, response)
    admin_headers(response[1])
    require(response[1].get_content_type() == "text/html", "expected HTML login")
    page = Page(response[2])
    require(page.login_action and page.password_form and page.csrf, "login form incomplete")
    cookies = SimpleCookie()
    for header in response[1].get_all("Set-Cookie", []):
        cookies.load(header)
    cookie = cookies.get("__Host-ploos-admin-login")
    require(cookie is not None and bool(cookie.value) and cookie["secure"] and cookie["httponly"]
            and cookie["samesite"].lower() == "strict" and cookie["path"] == "/"
            and not cookie["domain"], "login cookie security attributes missing")


def run(origin, canonical, admin, private_pinterest, timeout):
    opener = build_opener(NoRedirect(), HTTPSHandler(context=ssl.create_default_context()))
    checks = []

    def check(path, verify):
        result = {"path": path, "result": "FAIL"}
        try:
            req = Request(origin + path, headers={"User-Agent": "Ploos-Commerce-Qualification/1"})
            try:
                response = opener.open(req, timeout=timeout)
            except HTTPError as exc:
                response = exc  # A redirect or HTTP error is evidence, not a network failure.
            with response:
                result["http_status"] = response.code
                body = response.read(MAX_BYTES + 1)
                require(len(body) <= MAX_BYTES, "response exceeds 2 MiB")
                verify((response.code, response.headers, body))
            result["result"] = "PASS"
        except (URLError, OSError, HTTPException) as exc:
            # Do not emit raw response text, headers, cookies or exception URLs.
            result["reason"] = f"transport failure ({type(exc).__name__})"
        except (UnicodeError, ElementTree.ParseError, CookieError):
            result["reason"] = "malformed response"
        except ValueError as exc:
            result["reason"] = str(exc)
        checks.append(result)

    check("/healthz", lambda response: plain(b"ok", response))
    check("/readyz", lambda response: plain(b"ready", response))
    for path in PUBLIC_PAGES:
        check(path, lambda response, path=path: public_page(canonical, path, response))
    check("/sitemap.xml", lambda response: sitemap(canonical, "urlset", PUBLIC_PAGES, response))
    check("/sitemaps/products.xml", lambda response: sitemap(canonical, "sitemapindex", (), response))
    if admin == "enabled":
        for path in ADMIN_PAGES:
            check(path, protected_admin)
        check("/admin/login", admin_login)
    else:
        for path in (*ADMIN_PAGES, "/admin/login"):
            check(path, lambda response: status(404, response))
    if private_pinterest:
        check("/feeds/pinterest/cattees.csv", lambda response: status(404, response))

    failures = sum(item["result"] == "FAIL" for item in checks)
    return {
        "schema_version": 1,
        "checked_at": datetime.now(timezone.utc).isoformat(),
        "origin": origin,
        "canonical_origin": canonical,
        "expected_admin": admin,
        "private_pinterest_requested": private_pinterest,
        "passed": len(checks) - failures,
        "failed": failures,
        "checks": checks,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--origin", default=PRODUCTION, help="HTTPS origin (no path)")
    parser.add_argument("--canonical-origin", default=PRODUCTION, help="expected canonical HTTPS origin")
    parser.add_argument("--expect-admin", required=True, choices=("enabled", "disabled"))
    parser.add_argument("--expect-private-pinterest", action="store_true")
    parser.add_argument("--allow-http-loopback", action="store_true", help="local fixture or proxy upstream only")
    parser.add_argument("--timeout", type=float, default=5, help="socket timeout in seconds (max 30)")
    args = parser.parse_args()
    try:
        origin = valid_origin(args.origin, args.allow_http_loopback)
        canonical = valid_origin(args.canonical_origin)
    except argparse.ArgumentTypeError as exc:
        parser.error(str(exc))
    if not 0 < args.timeout <= 30:
        parser.error("timeout must be between 0 and 30 seconds")
    report = run(origin, canonical, args.expect_admin, args.expect_private_pinterest, args.timeout)
    print(json.dumps(report, indent=2))
    return 1 if report["failed"] else 0


if __name__ == "__main__":
    raise SystemExit(main())
