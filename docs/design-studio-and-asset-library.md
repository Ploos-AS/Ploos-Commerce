# Design Studio and Asset Library

Proposed internal Ploos Commerce production system. Documentation only.

## Scope
Provider-independent library for original artwork, editable source files, prompts, brand kits, production derivatives, licensing evidence and publication records. Support all active brands; reserved slot remains inactive. External tools such as Canva, Kittl, Recraft, Ideogram and ChatGPT are optional inputs, not mandatory integrations.

## Architecture proposal
Start with private filesystem storage and portable JSON manifests; later evaluate PostgreSQL metadata and S3-compatible object storage with a Go service and web UI. Keep binaries, commercial artwork, credentials and private license evidence out of public Git. Stable asset IDs, SHA-256 checksums, immutable source versions, derivative lineage, backups and restore tests. No mandatory AI API or paid subscription.

## Metadata
Asset ID, brand, collection, title, tags, source tool/model/version when known, prompt reference, creator, creation date, source checksum, dimensions, color profile, license status, evidence reference, review status, parent version, export profile and publication records. Unknown rights block commercial release. Record provider product IDs and URLs separately from design IDs.

## Workflow
Idea -> draft -> rights review -> quality review -> approved master -> provider-specific export -> manual publication -> publication verification -> archived or retired. Approval is per design/version and destination. Preserve originals; never overwrite approved masters. No automatic publishing in MVP.

## Export and quality
Use configurable, verified provider/product-specific profiles for dimensions, file format, transparency, color space, print area and file limits. Do not assume universal DPI or size requirements. Check raster resolution, alpha edges, legibility, clipping and visual artifacts. SVG sanitization and safe rasterization; no execution of embedded scripts. Produce deterministic filenames, checksums and export manifests. Human review and sample orders where appropriate.

## Rights
Check commercial use terms at creation and publication; record evidence and third-party fonts, stock, trademarks and source licenses. Do not use nonprofit-only entitlements for commercial work. Review AI output for protected characters, logos and misleading provenance. Do not assume AI output is exclusive or copyrightable. No scraping or redistribution of third-party assets without permission.

## MVP milestones
1. Define manifest schema and synthetic fixtures.
2. Implement local import, hashing, validation and search.
3. Add configurable export profiles and quality checks using verified requirements.
4. Add review and publication tracking.
5. Evaluate private UI and object storage only after workflow validation.

## Acceptance
Synthetic fixtures demonstrate version lineage, duplicate detection, brand isolation, rights gating, reproducible exports and backup/restore. No real artwork in public repo, no live provider changes, no spending. Actual provider requirements and tool licensing remain verification gates.
