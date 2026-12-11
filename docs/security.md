# Commerce Admin security

Expose the admin through the existing HTTPS proxy and keep the backend on loopback. The application does not need Docker, host shell access or root. Initial credential provisioning is an operator action. Rotate the password using the [authentication procedure](admin-authentication.md).

The console uses opaque, Secure, HttpOnly, SameSite=Strict cookies and an eight-hour server-side session. Signing in rotates the session and revokes the previous one. Logout and process restart invalidate it. POST requests require a same-origin browser header and a session CSRF token. Login uses a signed, expiring CSRF challenge. The rate limit is shared across clients because the service does not trust forwarded address headers. At most one Argon2 verification runs concurrently.

Downloads use the existing HTTPS fetcher. Exact host allowlists apply to the initial request and each redirect. DNS is resolved and checked at connection time. Private and non-global destinations are rejected. The importer bounds both encoded and decoded bytes, validates local files, and checks snapshot hashes before replacing a catalog. Keep deployment egress controls in place alongside application source validation.

Audit events contain timestamps, actor labels, stable application subjects and event types. They omit submitted passwords, URLs, tags, seller details and raw upstream errors. Protect admin state and offline copies as operator data. Public merchant feeds and scheduled imports remain disabled for the production activation described here. Account submissions, purchase eligibility and marketplace validation remain operator responsibilities.
