# Merchant readiness v0.2

## Pinterest decision

**Hold the Ploos Commerce submission.** Pinterest requires a business account, a claimed website, the Pinterest Tag and a merchant site with accessible contact, shipping and return information. Product links must lead directly to the specific item with matching price, stock and variant data. Pinterest prohibits affiliate marketers from participating as merchants. The Commerce portal is a discovery site that sends shoppers to a separately operated Spreadshop checkout. The portal claim does not establish control of that checkout or eligibility for the seller’s catalog. [Merchant Guidelines](https://policy.pinterest.com/en/merchant-guidelines) · [Retail catalog requirements and product specifications](https://help.pinterest.com/en/business/article/before-you-get-started-with-catalogs) · [Claim a website](https://help.pinterest.com/en/business/article/claim-your-website)

Ploos Commerce presents these brands and designs in its store directory. Registrar control and the contractual arrangements for each storefront require operator confirmation. Spreadshop’s European partner terms describe a commercial arrangement in which Spreadshirt enters the customer contract, and its European customer terms identify sprd.net AG for orders covered by those terms. Pinterest’s published rules reviewed here give no blanket approval for this arrangement. Before any future submission, obtain a Pinterest decision covering the actual seller, account, product URLs, claimed storefront and target market. Confirm with the seller that the account can claim the product destination and run approved conversion tracking with consent. The branded redirect alone does not resolve either question. [Spreadshirt European partner terms](https://www.spreadshirt.co.uk/terms) · [European customer terms](https://service.spreadshirt.com/hc/en-gb/articles/115000991325-Terms-Conditions)

`PINTEREST_SITE_VERIFICATION` renders the account-issued `p:domain_verify` token in the portal head. It is separate from the Pinterest Tag. The portal has no Pinterest conversion script or access to Spreadshop checkout events. Pinterest documents additional account, ingestion and conversion event requirements for the Verified Merchant Program. [Install the Pinterest Tag](https://help.pinterest.com/en/business/article/install-the-pinterest-tag) · [Verified Merchant Program](https://help.pinterest.com/en/business/article/verified-merchant-program)

## Verification record

Sources and domain observations were checked on **2026-12-11**. The Brønnøysund Register Centre lists Ploos AS, organisation number 931 173 723 and Nedre Høgåsen 2, 4440 Tonstad, Norway. [Company register record](https://data.brreg.no/enhetsregisteret/api/enheter/931173723) [The company website](https://www.ploos.no/) responded successfully and displayed the same company name and number. Dedicated commerce and privacy inboxes, portal support information and deployed log retention require operator confirmation.

Public DNS resolved all nine intended domains. Their public [Norid RDAP records](https://rdap.norid.no/domain/backswing.no) showed Domeneshop as registrar and `ns1.hyp.net`, `ns2.hyp.net` and `ns3.hyp.net` as nameservers. The public records retrieved did not identify the registrant. Verify account ownership with registrar access or a DNS claim challenge.

| Brand domain | Observed HTTPS redirect destination |
| --- | --- |
| backswing.no | backswing.myspreadshop.no |
| freshteez.no | freshteez.myspreadshop.no |
| divesite.no | divesite.myspreadshop.no |
| hackshop.no | hackshop.myspreadshop.no |
| cacotopia.no | cacotopia.myspreadshop.no |
| cattees.no | cattees.myspreadshop.no |
| dogtees.no | dogtees.myspreadshop.no |
| dinotees.no | dinotees.myspreadshop.no |
| funshirt.no | funshirt-no.myspreadshop.no |

Each final response returned HTTP 403 from the verification environment. The redirect targets are observations, and storefront availability, checkout, seller and applicable customer policies remain unverified. The existing CatTees feed fixture remains a separate import observation. AIExhibition is outside the active directory.

## Runtime configuration

Use `PORTAL_CONTACT_EMAIL`, `PORTAL_PRIVACY_EMAIL`, `PORTAL_SUPPORT_INFORMATION` and `PORTAL_LOG_RETENTION` for verified portal details. `PORTAL_COMPANY_WEBSITE` can override the verified website default.

For each `STORE_<SLUG>_` prefix, configure the existing `URL`, `SELLER`, `TERMS_URL` and `FEED_URL` settings. Add `SHIPPING_URL`, `RETURNS_URL`, `SUPPORT_URL` and `LOGO_URL` using verified HTTPS URLs. `MARKET`, `LANGUAGE` and `CURRENCY` describe that storefront's source market using ISO country, BCP 47 language and ISO currency codes. `ENABLED` defaults to true for the nine brands and can be set to false to remove a brand from public routes, import selection and merchant exports. Record a dated `VERIFICATION_REFERENCE` after confirming registrar control, the live storefront, seller, policies and market. Keep policy links tied to the specific seller and market.

The qualification renderer accepts corresponding optional lowercase keys in the production values file, including `company_website` and `support_information` at the top level. The directory models the sales-channel provider separately from its seller and policies. Spreadshop remains the sole supported feed and checkout integration in this release. A future Fourthwall adapter can reuse the catalog types and provide its own verified source, purchase destinations and policy links.

## Readiness checks

```sh
go run ./cmd/ploos-commerce merchant readiness --platform pinterest --json
go run ./cmd/ploos-commerce merchant readiness --platform pinterest --pinterest-csv /path/to/catalog.csv
```

The CSV check validates the header and rows, HTTPS product and image URLs, price and currency, stock values, duplicate identifiers and variant attributes. It assumes Pinterest’s USD default when a CSV price omits currency. Generated export IDs remain stable across rebuilds. Pinterest exports cannot outlive the configured export window or seven days from the source import, whichever comes first. For scheduled ingestion, publish current data daily. A standalone CSV has no trusted import timestamp. Check freshness against the source snapshot and export state. [Data source ingestion](https://help.pinterest.com/en/business/article/data-source-ingestion) · [Merchant Guidelines](https://policy.pinterest.com/en/merchant-guidelines)

Confirm catalog feature availability in the intended account and market. Manually confirm that Pinterest can crawl each selected storefront and its images, that main imagery meets the documented dimensions, and that the actual destination shows the same title, variant, price, currency and availability as the feed. Use the account’s ingestion diagnostics and check for duplicate IDs across its data sources. Record Pinterest’s decision in `READINESS_PINTEREST_REVIEW_REFERENCE`. Keep automated imports and public merchant feeds disabled pending launch authorization.

## Upgrade rehearsal

The disposable rehearsal used the recorded v0.1 GHCR image and the effective environment from the staged v0.1 production release. It used a populated CatTees SQLite qualification catalog. The v0.2 Alpine image opened the same volume with matching catalog counts and the same product URL and price. The unconfigured Pinterest feed returned HTTP 404. The recorded v0.1 image reopened both the upgraded volume and a separate restore from the checksummed offline backup. SQLite integrity checks passed. Run the same checks on an isolated restore of the operator’s production backup before upgrading. [Upgrade and rollback procedure](production-launch.md#upgrade-from-v01-to-merchant-readiness-v02)
