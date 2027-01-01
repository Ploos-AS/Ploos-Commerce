# v0.5 — Production Readiness & Store Activation

This is the next development milestone after Commerce Admin v0.4. It does not
declare the portal production-ready or change production configuration.

| Step | Scope | Completion evidence |
| --- | --- | --- |
| 1. External smoke check | Public pages, canonical URLs, sitemaps, health, readiness, unauthenticated admin protection, optional private Pinterest route | Unit fixtures, container CI and a retained JSON report from the actual deployment |
| 2. Verified rollout | Forseti runtime and image identity, Caddy and existing volume, pre-upgrade backup and isolated restore | Operator-approved [upgrade and rollback procedure](production-upgrade-v0.4.md), live report and signed-off rollback evidence |
| 3. CatTees pilot | Confirm seller, source, market, checkout and actual catalog before enabling public offers | Approved snapshot, counts, representative price/availability comparison |
| 4. Remaining stores | Onboard DogTees, DinoTees, FunShirt, FreshTeez, BackSwing, DiveSite, HackShop and Cacotopia individually | Verified store settings and approved import per store; no assumed feed URL |
| 5. Merchant readiness | Separately record account/platform approval and test private exports before publication | Current readiness evidence and explicit operator authorization per platform |
| 6. Operational monitoring | Catalog age and failures, backup health, availability and alert routing | Tested alerts, recovery rehearsal and recorded operator ownership |

The portal is a discovery and administration layer, not the checkout seller.
Keep automated imports and public merchant feeds disabled until their separate
activation gates are satisfied. No account approval is inferred from a local
catalog or a syntactically valid export.

## External smoke check

From an independent network with ordinary TLS trust, after confirming whether
Commerce Admin should be enabled:

```sh
python3 scripts/qualification/portal_smoke.py \
  --expect-admin enabled --expect-private-pinterest > portal-smoke.json
```

Use `--expect-admin disabled` before enabling the admin credential. The optional
Pinterest assertion checks only the documented CatTees public CSV route; it
does not certify that every other merchant feed is disabled. Omit it only for
an explicitly approved public export deployment. A nonzero exit means at
least one check failed (or the command was invalid); inspect the JSON before
proceeding.

For a disposable local container or an approved loopback upstream, supply the
actual local port, e.g. `--origin http://127.0.0.1:18093 --allow-http-loopback`.
The canonical origin is still the production HTTPS origin unless explicitly
overridden. The script uses GET only, does not follow redirects, verifies TLS
on HTTPS, limits response bytes, and does not send credentials or save raw
bodies/cookies. It does not test authenticated actions, checkout, real feeds,
database contents, target-host backup, merchant eligibility, or product
prices. A passing report must not be substituted for those checks.

Run the deterministic tests with:

```sh
python3 -B -m unittest discover -s scripts/qualification -v
```
