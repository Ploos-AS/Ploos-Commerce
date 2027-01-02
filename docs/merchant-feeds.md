# Merchant Feed Exporter v0.1

The exporter streams individual imported entries from one SQLite read snapshot per feed. Product IDs are stable 50-character identifiers derived from the store slug and source ID. Group IDs use the same store scope and a distinct namespace. Products keep the same IDs across formats, markets, and individual or combined feeds. Use one primary source per product and market where a platform requires it.

Each profile sets the country, language and currency for a feed. Brand settings attest to the market represented by that store’s imported data. The worker selects matching currencies without conversions or translations. Each profile names one or more active brands. The brand allowlist is independent of portal visibility or feed import. Configuration for a brand that is absent from the active registry is rejected.

## Configure the worker and portal

Set `MERCHANT_FEED_CONFIG` to the same JSON configuration on the import worker, CLI and portal. Set `COMMERCE_CATALOG_DB` on the worker and CLI to the existing catalog. The portal serves prebuilt feed files from the configured directory, so feed requests do not query SQLite or request a Spreadshop URL.

Start with a private generic feed:

```json
{
  "directory": "/catalog/merchant",
  "base_path": "/feeds",
  "max_age": "24h",
  "brands": {
    "cattees": {
      "enabled": true,
      "country": "NO",
      "language": "nb",
      "currency": "NOK"
    }
  },
  "feeds": [
    {
      "platform": "json",
      "name": "cattees",
      "enabled": true,
      "public": false,
      "brands": ["cattees"],
      "country": "NO",
      "language": "nb",
      "currency": "NOK"
    }
  ]
}
```

Use the sample market only after checking that it matches your configured storefront and imported product data. Every enabled brand needs a verified storefront URL, seller and terms in the existing `STORE_<SLUG>_URL`, `STORE_<SLUG>_SELLER` and `STORE_<SLUG>_TERMS_URL` settings. Configure the already verified CatTees source using the [Spreadshop importer guide](spreadshop-feeds.md). Record verified source URLs for the other stores as they become available.

For a combined profile, set `name` to `combined` or another distinct name and list its brands. A disabled brand is excluded, even from a combined profile. All enabled brands in one profile must share its source market. Merchant platforms additionally require one verified storefront hostname and seller per profile. Generic JSON can combine different verified storefront hosts and sellers in the same market and identifies each seller on the item.

For `google`, `pinterest`, `microsoft` and `meta`, supply `verified_host` and `seller` on the profile and a verified product `brand` name on each participating brand. Use the actual item brand. A store display name is appropriate only when it also identifies the merchandise brand. Configure `approved: true` before setting `public: true` for one of those platforms. This records the operator’s authorization after checking the account and storefront eligibility. Actual platform acceptance must be verified in the destination account.

Set an optional `categories` object on a brand, keyed by the imported Google category. Each entry can set `google` to a reviewed taxonomy ID or path, `product_type` to a custom category hierarchy and `apparel` to true for clothing or accessories that require the apparel attributes. Review numeric source categories in this mapping for Google and Microsoft. For example, a verified source path can map to its official taxonomy ID and a store-specific product type. Unmapped text category paths pass through.

The importer preserves source GTIN, MPN, identifier availability and preorder date when present. After upgrading, refresh feeds to populate these fields in older snapshots. Google and Microsoft exports require an assigned identifier or a verified absence. Set brand-level `no_identifiers: true` only if the seller has confirmed that its entire exported assortment has no assigned identifiers. Use source item-level values when only some products qualify. The exporter never assigns a GTIN or manufacturer part number.

## Generate, validate and serve

```sh
ploos-commerce merchant list
ploos-commerce merchant validate json/cattees
ploos-commerce merchant generate json/cattees
ploos-commerce merchant diagnostics
```

For private Pinterest CSV generation, download and local validation commands, see the [v0.3 private Pinterest CSV procedure](live-product-catalog-v0.3.md#private-pinterest-csv).

Omit the selector or use `all` to process every enabled profile. Validation performs the same row checks and encoding as generation without writing feed artifacts. Reports show scanned and accepted counts, excluded rows by reason, disabled brands, the generation time and the freshness deadline. Diagnostics distinguish the most recent attempt from the last successful generation.

The default paths are `/feeds/google/{name}.xml`, `/feeds/pinterest/{name}.csv`, `/feeds/microsoft/{name}.tsv`, `/feeds/meta/{name}.csv` and `/feeds/json/{name}.json`. Set `base_path` to change the shared prefix or change the profile name to use a different filename. Microsoft profiles accept `extension: "txt"` for the same TSV bytes when using Microsoft’s documented file extension. URLs in `merchant list` use `PORTAL_ORIGIN`. Changes to route, scope, market, visibility or seller settings require regeneration and a restart with the updated configuration.

Mount the feed directory on persistent storage shared by the portal and worker. Run both under the same Linux runtime account, including when using the existing Alpine image with its non-root user. The directory and lock files need to support local filesystem locking and atomic rename. Keep the volume private to the application and allow only the application endpoints through Caddy.

Schedule generation using the existing `ploos-commerce feeds schedule` worker and `FEED_IMPORT_INTERVAL`. Enabled exports run after every import batch, including when some imports fail. An external timer can instead run `merchant generate all`. Monitor diagnostics and schedule more frequently than `max_age`.

Generation writes a temporary artifact and replaces the published snapshot atomically after it is complete. Failures and zero eligible rows retain the last successful artifact. A retained feed remains downloadable only until the earliest exported item exceeds the configured age or the configuration no longer matches. Missing, expired or changed snapshots return HTTP 503. Disabled or private feed paths return HTTP 404. Platforms may keep copies from prior downloads, so pause the destination data source directly when offers need immediate removal.

## Platform setup and constraints

Local checks cover the feed syntax and supported item attributes. Review account and policy requirements, crawlable variant landing pages, image rights and dimensions, price and currency matching at checkout, and shipping, tax and returns disclosures in the destination account. Automated tests and export generation use the imported data and URL scope without contacting merchant platforms or storefronts.

| Platform | Configure the generated source |
| --- | --- |
| Google Merchant Center | Add a scheduled file data source using the RSS URL. Set the profile language and country, configure delivery and returns at account level, and use the verified and claimed purchase domain for the storefront. The exporter checks required apparel fields and the availability date for preorder or backorder. [RSS format](https://support.google.com/merchants/answer/14987622), [product specification](https://support.google.com/merchants/answer/7052112), [domain requirements](https://support.google.com/merchants/answer/12160471) |
| Pinterest Catalogs | Claim the storefront domain and add the hosted UTF-8 CSV as a retail catalog data source in the corresponding market. Verify product images, destination matching and eligibility with Pinterest. [Retail catalogs](https://help.pinterest.com/en/business/article/before-you-get-started-with-catalogs), [domain claim](https://help.pinterest.com/en/business/article/claim-your-website) |
| Microsoft Merchant Center | Verify the storefront URL, create a primary online-products feed and select automatic download from URL. Set `extension: "txt"` for Microsoft’s documented plain-text filename convention. For Austria and Germany set `shipping_price` only if the seller has verified one applicable flat shipping amount for the whole profile. [Feed format and upload](https://github.com/MicrosoftDocs/Advertising/blob/main/advertising/msa-help/hlp_BA_CONC_BMCWhatIsCatalog.md), [product attributes](https://github.com/MicrosoftDocs/Advertising/blob/main/advertising/msa-help/hlp_BA_CONC_AboutBingMerchantCenterCatalogFile.md) |
| Meta Commerce Manager | Add the CSV as a scheduled retail catalog data source for website checkout. The exporter supports the in-stock and out-of-stock subset and supplies item condition and brand. Meta checkout, Marketplace inventory and account-specific commerce features are outside this exporter’s scope. [Meta product fields](https://developers.facebook.com/docs/marketing-api/reference/product-item), [catalog data guidance](https://business.secure.facebook.com/business/shopping/blog/Catalog-tips-troubleshooting-%26-FAQs) |
| Generic JSON | Consume the versioned JSON document from the configured endpoint. It includes market, generation time, source freshness, brand, seller, terms and grouped item entries. |

Product links point straight to the verified Spreadshop product pages. The Commerce Portal is a discovery site operated by Ploos AS, while the configured Spreadshirt entity is the contractual seller. Use that identity in the merchant account or coordinate with the seller when the platform requires a seller-managed account. The portal’s host can serve feed files. Its domain verification does not establish ownership of the Spreadshop storefront, permission to sell through a platform, or eligibility for merchant listings. Use the [launch checklist](commerce-portal.md#launch-checklist) before enabling a public export.

Use the [launch readiness report and production runbook](production-launch.md) to review seller, domain and catalog findings before publishing. For the initial v0.5 rollout, also run the [offline per-store publication review](merchant-publication-review-v0.5.md) against the exact candidate configuration.
