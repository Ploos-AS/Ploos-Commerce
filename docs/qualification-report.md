# Production qualification report v0.1

**Target** `commerce.ploos.no` on proposed host `forseti`  
**Assessment** Production deployment is blocked. The application has local fixture evidence and a reproducible container acceptance suite. Storefront qualification, target-host operation and merchant approval are separate gates.

| Status | Meaning |
| --- | --- |
| PASS | Confirmed within the stated test scope. |
| WARNING | Evidence is partial, or an operator decision remains. |
| BLOCKER | A required prerequisite is missing or a check prevented completion. |
| NOT TESTED | No test result is available for that scope. |

## Application and infrastructure

| Status | Finding | Evidence |
| --- | --- | --- |
| PASS | Application behavior with fixture data | Existing tests cover storefront pages, lookup and filters, merchant formats and atomic import replacement. The reviewed qualification changes add configuration tests and a disposable container acceptance suite. |
| PASS | Caddy configuration syntax | The production candidate adapted and validated locally. This did not check Forseti network membership, upstream reachability or certificate issuance. |
| PASS | Ploos Deploy read-only compatibility | Built the merged revision `90c9ac1ece10675d6c9d5fa51c9a08eb77a0a17e` from a clean source archive. `app plan` and checksum-verified `app render` passed with the corrected v1 manifest and zero host ports. That revision rejects the previous inline `ingress` field, so the ingress handoff is separate. |
| BLOCKER | Production apply through Ploos Deploy | The tested revision reports `execution_supported: false` for production planning. Its executor is a dedicated internal-network pilot, which rejects the external proxy network. Hard runtime limits, restart, log driver and ingress also sit outside its current apply contract. |
| WARNING | Runtime contract | CPU, memory, process limits, graceful shutdown, restart and log settings are specified. The disposable suite inspects its container settings and tests restarting and rolling back fixture data. The approved production runner still needs to apply and verify those settings. |
| NOT TESTED | Docker acceptance on Forseti | The workspace sandbox could not access Docker. Run the disposable suite on a suitable runner and retain the target-host acceptance evidence separately. |
| NOT TESTED | Target host and public service | No authenticated Forseti access, DNS change, Caddy reload, listener allocation, systemd worker installation or production TLS test was performed. Host resource capacity and the actual Edge upstream alias remain to be confirmed. |
| NOT TESTED | Production backup, restore and rollback | The fixture suite exercises archive restore and data rollback. No production backup, prior-release migration or production lifecycle rollback was exercised. |

## Storefront qualification

All nine brands are present in the existing registry. Cacotopia retains its science-fiction, dystopian and futuristic designs. Only CatTees has a supplied source URL. A working source URL alone does not establish a verified storefront destination or seller terms.

| Brand | Verified source configuration | Missing before activation |
| --- | --- | --- |
| BackSwing | None supplied | Storefront, seller, terms and feed |
| FreshTeez | None supplied | Storefront, seller, terms and feed |
| DiveSite | None supplied | Storefront, seller, terms and feed |
| HackShop | None supplied | Storefront, seller, terms and feed |
| Cacotopia | None supplied | Storefront, seller, terms and feed |
| CatTees | Host `cattees.myspreadshop.no`, feed ID `1351016` | Verified storefront destination, seller and terms |
| DogTees | None supplied | Storefront, seller, terms and feed |
| DinoTees | None supplied | Storefront, seller, terms and feed |
| FunShirt | None supplied | Storefront, seller, terms and feed |

## Live CatTees evidence

| Status | Finding | Evidence |
| --- | --- | --- |
| BLOCKER | Reachability from the qualification workspace | A direct curl request with `Accept-Encoding: gzip` failed with exit code 6. The opt-in Go test independently failed DNS resolution for `cattees.myspreadshop.no` before receiving an HTTP response. This does not prove that the service is unavailable outside the workspace. |
| NOT TESTED | GZIP response and XML parsing | No response headers or XML bytes were obtained. |
| NOT TESTED | Entry count, variant count and identifier stability | Both require successful live imports. Earlier observed counts were not treated as current measurements. |
| NOT TESTED | Image and purchase destinations, price and currency | No live records or sample pages were obtained. Verified storefront settings and approved image hosts are needed for the optional sample requests. |
| NOT TESTED | Live SQLite catalog and merchant feed generation | The first import failed before writing catalog rows. After a successful import and verified market settings, the separate test can generate a private generic feed. |

## Merchant platform eligibility and approval

| Status | Platform | Open condition |
| --- | --- | --- |
| BLOCKER | Google Merchant Center | Confirm the seller-controlled store claim and direct checkout on the permitted domain. The portal domain and offsite checkout do not establish eligibility. |
| BLOCKER | Pinterest Catalogs | Confirm storefront ownership or authorisation, merchant guidelines and applicability of the intended catalog program to the Spreadshop flow. |
| BLOCKER | Microsoft Merchant Center | Verify destination ownership and scope, actual seller and any aggregator obligations. |
| BLOCKER | Meta Commerce Manager | Confirm business and storefront domain authorisation, availability of the intended commerce feature and seller identity. |
| NOT TESTED | All platforms | No account submission, feed registration, appeal or approval verification was performed. Fixture-format success does not indicate platform approval. |

## Remaining work

- Obtain the exact approved Forseti runtime and Ploos Deploy release supporting production network, ingress, resource and recovery policies. Confirm capacity, listener ownership, volumes, actual proxy alias, deploy and worker permissions, log retention, and a verified rollback target.
- Confirm the commerce and privacy contacts, collect all missing storefront/seller records, and validate the source and target-market scope of each feed. Run the live CatTees test on a network-enabled qualification machine.
- Run the [acceptance suite and host preflight](production-qualification.md) with the approved image and preserve the CI and host evidence. Rehearse the worker service, backup, isolated restore and prior-release rollback.
- Review and approve DNS and ingress separately. Verify public TLS and compare imported data against representative checkout pages. Run merchant readiness for each intended platform and review eligibility directly with the seller and platform before any submission.
