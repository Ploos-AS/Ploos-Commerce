# Product Catalog v0.1

The public portal reads the same SQLite snapshots as the Spreadshop importer. Set `COMMERCE_CATALOG_DB` to the shared database path on both processes. No feed is requested during an HTTP page visit. The empty catalog, store profiles and support pages remain accessible when there are no imported entries.

## Browsing and URLs

| Route | Behavior |
| --- | --- |
| `/products` | Search and browse product groups across the active brands. |
| `/stores/{slug}/products` | Search and browse one brand. Store profiles link to this listing. |
| `/products/{slug}/g-{key}` | Group detail for a source item group ID. |
| `/products/{slug}/p-{key}` | Detail for an entry with no item group ID. |
| `?variant={id}` | Select the specific source product entry within the same group. |
| `?page={n}` | Page through a listing or a group’s variants. |

Product keys and variant IDs use unpadded URL-safe Base64 of the source identifier. The store slug and type prefix distinguish identifiers shared by other stores or by an ungrouped entry. URLs stay stable while those source identifiers stay the same. Removed IDs and selected variants that are no longer in the group return HTTP 404.

Each group has a representative chosen by image presence, then source ID. Search and filters match individual entries before grouping, so a card displays an entry that satisfies the filters. Price sorting within a group picks the matching low or high variant according to the requested direction. A group page shows individually selectable entries with their source images, prices, colors, sizes when supplied, availability and purchase links when verified. Colors and sizes reflect the imported feed. Check the storefront for all options.

The homepage selects featured groups and recently imported groups from successful snapshots. Recent order uses the snapshot import time, so entries in a store refresh can have the same timestamp. Brand and category names come from the registry and the feed, respectively.

## Architecture and scale

Migration 2 backfills a derived SQLite product index, a group table and an FTS5 index from the existing source payloads. The importer refreshes these projections for a single store in the same transaction as the products and successful import status. Failed imports preserve the previous searchable snapshot. Migration time and disk growth depend on the catalog size.

Unfiltered listings use indexed group representatives. Search uses Unicode token and prefix matching on title, description, category and color. User input is interpreted as words, with up to ten search terms. Filters use the imported Google product category, brand and currency. Price filtering and price sorting require a single currency and use a numeric projection for comparisons. Display values use the original decimal text and currency.

Pages show up to 24 groups or variants. Listing queries select ordered IDs before loading the corresponding payloads. Details fetch the selected entry, one variant page and up to 100 distinct color labels in one SQLite statement. Home and related-product queries request small previews. Sitemap pages enumerate up to 1,000 groups at a time. Images use native lazy loading and the catalog interactions work with ordinary links and GET forms.

## Freshness and storefronts

`PORTAL_CATALOG_MAX_AGE` defaults to `48h`. Once a snapshot passes that age, cards and details label its price and availability as last imported. Stale pages omit Offer markup and direct shoppers to the storefront for current information. A failed refresh leaves the catalog’s successful import timestamp intact. Use `ploos-commerce feeds status` to compare the last attempt with the active catalog.

Purchase buttons require the store’s verified storefront, seller and terms configuration. An imported product URL must be HTTPS and match the verified storefront hostname and path root. Links are withheld if configuration is missing or a destination fails validation. Image URLs are rendered directly over HTTPS and the interface shows a placeholder when the feed has no usable image URL.

## Search indexing and merchant review

Product detail pages use canonical group URLs, product titles and descriptions, product Open Graph images where available, and Product and BreadcrumbList JSON-LD. Offer data appears only for fresh entries that have a valid price, currency, availability and a verified purchase destination and seller. Seller attribution comes from store configuration. Ploos Commerce operates the brands and Spreadshop handles checkout and fulfillment through the storefront.

Filter, search, sort and selected-variant pages carry `noindex,follow`. Plain listing pages have self-referencing canonical URLs. The site sitemap lists the public pages, and `/sitemaps/products.xml` indexes bounded product sitemaps with canonical group URLs only. Both are discoverable through `robots.txt`.

Before submitting to a discovery platform, confirm domain ownership, destination-domain requirements, product data and image rights, seller identity, checkout prices and availability, and applicable delivery, return and privacy disclosures. The offsite purchase flow requires separate platform eligibility review. The [merchant feed exporter guide](merchant-feeds.md) documents the hosted exports and their eligibility checks. The [launch checklist](commerce-portal.md#launch-checklist) covers the operational checks.
