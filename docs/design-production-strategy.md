# PR3 — Design and production strategy

Status: proposed. No designs published, purchases or new software subscriptions authorized.

## Shared workflow
Brief -> original artwork -> rights review -> editable master -> provider-specific export -> preflight -> mockup -> sample approval -> publication -> performance review. Reuse approved artwork across channels only when license, exclusivity and product fit allow it.

## Tooling
Prefer Inkscape for vector masters, Krita/GIMP for raster work, Canva for marketing layouts and mockups where licensed, ImageMagick/libvips for repeatable conversion. AI generation is optional, not a requirement. Kaqen may provide asset utilities later; do not make it a dependency. Use commercial accounts and check each tool/asset license, including restrictions on standalone resale and nonprofit-only access.

## Asset library
Use private storage for unpublished commercial assets and provenance records. Public repository holds documentation and non-sensitive examples only.
Suggested structure: designs/<design-id>/{brief,master,provenance,exports,mockups,qa}. Stable design ID and revision; record collection, locale, author, creation date, source files, licenses, model/tool and applicable terms, edits, approval status, export profile and checksum. Keep backups. Never store customer photos in the merchandise library.

## Production profiles
Keep editable SVG or layered raster master; retain original dimensions and color profile. Export transparent PNG for applicable apparel, SVG only where accepted, and print-ready PDF for applicable paper products. Exact pixel dimensions, DPI at final physical size, bleed, safe areas, file limits, color profile, transparency and accepted formats must be verified per provider and SKU. 300 ppi is a candidate raster target, not a universal supplier requirement. Never upscale low-resolution art and claim added detail. Do not assume CMYK is required by every provider.
Record profile version, provider documentation URL and verification date. Separate Spreadshirt, Fourthwall and Lyzey profiles. Lyzey customer-generated print files follow its own private project workflow.

## Rights and AI
Check trademarks, copyrighted characters, logos, fonts, stock licenses, publicity rights and provider AI policies. Do not assume generated art is exclusive or copyright-protected. Record provenance and commercial-use terms; review outputs for unintended logos, signatures, artifacts and resemblance. Avoid unauthorized franchise designs. Human review is mandatory. Reject uncertain rights until cleared.

## Quality gates
Check spelling/localization, contrast on light/dark garments, transparent edges, legibility at actual size, print area, clipping, bleed, resolution, color and mockup accuracy. Approve physical samples for representative product/print combinations before scale. Mockups are previews, not guarantees of print appearance. Track revisions and defects.

## Initial briefs (proposed)
Hackshop: original terminal humor, debugging jokes, abstract retro-inspired pixels, developer life and open-source culture without third-party marks.
Funshirt-no: original Norwegian everyday humor, dialect-inspired phrases reviewed for accuracy, seasonal gifts and cabin life.
Fourthwall: Ploos-owned project artwork and cohesive developer collections; verify rights to all included project marks.
Start with 5–10 designs per approved Spreadshop pilot and 3–5 for the Fourthwall pilot, subject to PR1/PR2 approval.

## Publication checklist
Approved design revision; rights cleared; verified provider export profile; SKU and destination validated; accurate mockup/title/description/tags; price and contribution reviewed; delivery claims verified; sample decision recorded; publication explicitly approved.

## Automation roadmap
Begin with manual exports and checklists. Later add deterministic export scripts, checksums, profile validation, metadata manifest and duplicate detection. No automatic uploads or mass publication before API/terms review. Keep AI-generated source assets and customer data out of public Git.

## Exit criteria
- [ ] Approve private asset storage and backup process.
- [ ] Verify actual provider print specifications.
- [ ] Clear rights and review first pilot designs.
- [ ] Approve representative samples and publication.
- [ ] Record repeatable production workflow and defect feedback.
