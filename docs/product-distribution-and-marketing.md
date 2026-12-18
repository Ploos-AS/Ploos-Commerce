# Product distribution and marketing channels

Status: proposed standalone workstream. No account changes, publication or advertising spend authorized.

## Objectives
Prioritize free product discovery and organic search for the nine planned Spreadshop niches and future Fourthwall brands. Keep the tenth Spreadshop slot reserved. Printify and Lyzey are later candidates subject to their own feasibility gates.

## Channels
P0: Google Merchant Center free listings, Google Search Console and organic SEO.
P1: Pinterest, Meta Commerce Manager and Facebook/Instagram product discovery.
P2: YouTube Shopping and paid advertising, only after eligibility and economics are verified.
Channel support, country eligibility and account requirements must be verified individually; no universal compatibility assumed.

## Spreadshirt Marketplace — active sales channel
- Public Ploos showroom: https://www.spreadshirt.no/shop/user/ploos
- Separate marketplace sales channel, not a tenth Spreadshop brand or a merchant advertising feed.
- Link from the public portal home page and store directory.
- Initial status reported on 2026-12-18: Pilot (star class 2), 4 published designs out of 50 slots.
- Curate selected designs across brands; use English metadata and automatic translation for international designs, Norwegian for Norwegian-language humor.
- Track marketplace sales separately where reporting permits. No automated catalog import or API integration is assumed.

## Provider feeds
Spreadshop: Norwegian help documentation describes Google product feeds and manual shipping configuration:
- https://help.spreadshop.support/hc/no/articles/4406235033874-Laste-opp-produktfeed-hos-Google
- https://help.spreadshop.support/hc/no/articles/4405241410322-Sette-opp-frakt-for-produktene-dine-p%C3%A5-Google
Verify actual account menu, feed URL, target market, currency and landing-page behavior.
Fourthwall: candidate XML feed at /.well-known/merchant-center/rss.xml; verify on actual storefront before relying on it. Do not assume Meta, Pinterest or YouTube integration is supported.
Printify: evaluate Pop-Up and API-driven storefronts separately.
Lyzey: future feed only for eligible products with accurate prices and purchase paths; never expose private customer images or projects.

## Google account strategy
Evaluate separate Merchant Center accounts versus an eligible advanced account with subaccounts. Confirm domain verification/claiming, seller identity, checkout ownership, shipping, returns, tax and country requirements. Do not claim domains or create accounts without approval. Use https://merchants.google.com/ and https://support.google.com/merchants/ for current requirements.

## Divesite pilot
1. Inspect actual Spreadshop Google marketing settings and retrieve feed privately.
2. Validate sample entries: stable IDs, titles, descriptions, images, variants, availability, price/currency, landing URLs and required identifiers. Never fabricate GTINs.
3. Confirm seller-of-record, shipping and return policies and target country.
4. Verify domain and landing page eligibility; test embedded storefront and checkout before switching external website setting. Do not assume embedded pages are automatically eligible.
5. With approval, submit feed and enable free listings; resolve diagnostics before scaling.
6. Measure approved/disapproved products, impressions, clicks, organic orders and contribution where available. Review after 30 days; insufficient data is inconclusive.

## SEO and future automation
Unique localized titles, descriptions and collection pages; crawlable links, canonical URLs, sitemap and structured data matching visible prices and availability. Verify actual indexing; JavaScript embedding alone does not guarantee it. Prefer native feeds first. Later consider feed validation, diagnostics and reporting via supported APIs (evaluate Merchant API, not deprecated integrations), with least-privilege credentials and no customer data in public Git.

## Acceptance
One pilot feed verified; account and domain structure approved; product diagnostics reviewed; tracking and privacy requirements documented; no paid ads until margin and budget approval. Add this standalone workstream before scaling storefronts, without renumbering existing PR documents.
