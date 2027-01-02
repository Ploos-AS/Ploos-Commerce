# Onboard a Spreadshop store

For v0.5, use the [multi-store evidence tracker](multi-store-onboarding-v0.5.md) and complete the [CatTees pilot](cattees-pilot-activation.md) before signing off the remaining stores.

1. Sign in to the authorized Spreadshop account, choose the shop and market, and copy its official Google product feed URL. Preserve the shop ID, path, and query supplied by Spreadshop. Keep credentials out of URLs and store metadata.
2. In **Stores**, choose DogTees, DinoTees, FunShirt, FreshTeez, BackSwing, DiveSite, HackShop or Cacotopia. Enter the URL and the exact lowercase source hostname in **Approved feed and redirect hostnames**. Add a redirect hostname only after confirming it is an authorized source. Save the store. CatTees already inherits its v0.3 feed configuration and catalog. AIExhibition is excluded.
3. Enter descriptive details and the source market, language and currency when confirmed. A public slug change redirects the original store path. Existing product paths and source identifiers keep their catalog keys.
4. In **Imports**, validate the configured feed, review checksum, counts, currencies and freshness evidence, then approve the exact snapshot. Open **Products** to inspect its variants. See [import management](import-management.md).
5. Confirm the storefront, actual contractual seller and terms for this market. Save them together with a dated operator confirmation reference to enable purchase links. Enter the applicable shipping, returns and support URLs where confirmed. A saved reference records your review. Independent merchant eligibility remains subject to the platform.
6. In **Products**, enter featured positions starting from 1 and use 0 to deselect. Use **Hide group** to take a group off public routes without deleting its imported records.
7. Review **Merchant Center** for the intended platform. Add only the account-issued verification metadata and check it on the actual HTTPS storefront. Claim metadata and local CSV validation do not establish platform approval.

Store-specific request timeout and maximum feed entries can be set below the deployment limits. Leave them empty to inherit the defaults.
