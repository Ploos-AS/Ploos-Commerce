# Editorial catalog API v1

GET /api/v1/editorial/products is a read-only projection of the existing public
product catalog. It does not expose admin data, hidden groups, inactive stores,
supplier feeds, price, stock, image URLs or asset rights. The public HTML
catalog remains authoritative for the reader's shopping experience.

Optional query parameters: q (literal search, max 160 bytes), store (active
internal store slug), limit (1–24, default 24), offset (0–2400, default 0).
Unknown or repeated parameters return 400. Results use title ordering and the
same grouped product keys as the portal. A three-second query timeout and
bounded result size apply. No catalog or database failure returns 503.
Pagination is best effort across changing catalog snapshots; next_offset is
omitted when no more results are available within the supported window.
Invalid or hidden records are omitted, so a page can be short.

Example response (synthetic):

```json
{"schema_version":1,"items":[{"store":"dogtees","product_id":"a/b","grouped":true,"title":"Fixture","path":"/products/dogtees/g-YS9i","imported_at":"2027-01-01T00:00:00Z","stale":false}]}
```

Paths are relative to the configured portal origin and have no query or
fragment. Staleness uses PORTAL_CATALOG_MAX_AGE (default 48h); future and
missing import timestamps are stale. A result is a reference, not a promise
of availability or permission to publish. Content Studio should refuse stale
references for new selection and recheck before publication. No private
Asset Studio integration is provided here.

The endpoint is public because it returns a subset of already public catalog
metadata. No CORS or credentials are required; clients should call it
server-side. Responses are no-store and noindex. Use existing reverse proxy
request limits for public deployment; production rollout remains separate.
