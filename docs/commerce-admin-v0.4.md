# Commerce Admin v0.4

Commerce Admin puts the nine active Spreadshop brands and their catalog operations behind an authenticated web console at `/admin`. It is disabled until a password credential file is configured. Once the console is activated, store onboarding, feed approvals, product display, business settings and verification metadata can be managed in the browser. CatTees retains its existing catalog and deployment settings on first activation.

| Page | Operations |
| --- | --- |
| Dashboard | Store configuration, catalog counts, last success, failed attempts, stale snapshots, readiness links and system status |
| Stores | Feed hosts, brand details, public store slug, seller and policies, source market and operator confirmation |
| Products | Search and filter grouped listings, inspect imported variants, hide or restore groups, order homepage features |
| Collections | Ordered product and brand references, a cover image, and draft or published status |
| Imports | Validate an HTTPS or authorized local snapshot, approve the recorded SHA-256, and inspect job results |
| Merchant Center | Four platform readiness reports, website metadata, and private Pinterest CSV generation, validation, preview and download |
| Business | Legal identity, contact details, company website, support and public legal and privacy notes |
| Settings, System and Audit Log | Freshness threshold, resource and integrity checks, versions, and administrative events |

Set featured position 1 for the first product and 0 to remove a selection. Positions sort ascending. Equal positions use stable store and group keys. A hidden group stays hidden even when featured. Automatic homepage selection favors distinct stores, then unused imported product categories, and shows each selected group once. A source category is used as a product-type proxy where available. Separate source groups can share artwork.

For collections, enter stable catalog URLs in display order, one per line. Add brand slugs for a bounded preview of each brand. Published collections use `/collections/<slug>`. Hidden products and disabled brands are excluded from collection pages. Product references survive successful feed replacement and become displayable again if the same source groups return.

Read the [authentication guide](admin-authentication.md), [store onboarding](store-onboarding.md), [import management](import-management.md), [configuration precedence](configuration-precedence.md), [security model](security.md), and [upgrade and rollback procedure](production-upgrade-v0.4.md).

## Local qualification

The disposable Alpine run used 0.5 vCPU, a 512 MiB memory and swap ceiling, and 128 PIDs. An operator-style upload, checksum approval and import produced 50,000 variants across 12,500 groups. The dashboard returned in 2 ms and grouped search in 266 ms. Approval to reported completion took 4.2 seconds, including status polling. Peak container cgroup memory was 209 MiB, including file cache. Catalog growth including WAL was 88 MiB. These measurements reflect the local host and synthetic feed.

To repeat with a locally tested image, run `PLOOS_ACCEPT_DISPOSABLE=1 bash scripts/qualification/admin-scale.sh LOCAL_IMAGE`. Browser-route integration tests use a deterministic upstream response for the remote validation flow. The real store URLs, seller records, platform acceptance and production capacity need separate operator confirmation.
