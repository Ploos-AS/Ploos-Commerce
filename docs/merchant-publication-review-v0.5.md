# Merchant publication review — v0.5

The initial rollout qualifies each of the nine active stores independently for
Pinterest, Google, Microsoft and Meta. There are 36 review records, not 36
approved feeds. Use one enabled profile per store/platform for one reviewed
market at a time. Combined, multi-market and public generic JSON profiles are
outside this initial review policy, even though the exporter supports broader
configurations. Keep them private or disabled pending separate qualification.

## Evidence

Copy `deploy/merchant-review-evidence.example.json` into the private operations
directory alongside the completed [onboarding evidence](multi-store-onboarding-v0.5.md).
Do not commit populated files. Each reference identifies actual retained, dated
operator evidence. The empty template records no approvals or rejections.

| Field | Evidence |
| --- | --- |
| account_review | Account, market, intended feature and current platform eligibility reviewed |
| seller_domain_review | Actual seller, authorized storefront domain, checkout and policies verified |
| private_export | Private artifact validation, counts, exclusions, freshness and representative offer checks |
| publication_authorization | Explicit operator authorization to expose the exact candidate for the permitted purpose |
| platform_acceptance | Actual platform-side acceptance after submission; distinct from authorization |
| blocked | Reference to an unresolved rejection or eligibility blocker; clear only after re-review |
| scope_sha256 | Candidate scope hash from the offline report, recorded with authorization |

Consult [platform-specific review requirements](production-launch.md#merchant-platforms)
and [export configuration](merchant-feeds.md). Review current account policies
directly. A portal domain claim is not a storefront claim. A private export
does not establish eligibility. In particular, do not assume that the
Spreadshop checkout arrangement qualifies for Google or Pinterest. Record
actual account evidence, including rejection where applicable. Do not
manufacture identifiers, change the seller identity or bypass restrictions.

## Offline candidate review

1. Confirm store onboarding, then prepare and validate a private export in an
   isolated environment. Use the existing merchant validate/generate commands
   and review the actual artifacts. Never publish merely to test syntax.
2. Prepare the intended final candidate config in a private directory; do not
   install it. For a proposed public profile the candidate must explicitly set
   enabled, approved and public to true. The existing application config
   validation remains mandatory.
3. Run the checker, inspect the candidate hash and all blockers, and record
   evidence only after reviewing the exact scope. The hash includes the
   profile, its brand settings, shared config and current deployment/store
   onboarding references. Changing them requires re-review.
4. Re-run against the exact candidate. A nonzero exit blocks the proposed
   publication. A zero exit is not permission to deploy or proof of approval.
   Follow the approved production change procedure separately. Keep all
   other feeds private, and leave the scheduler disabled until authorized.
5. Record actual platform acceptance only when observed. If rejected, pause
   the destination data source, withdraw the public feed using the approved
   configuration procedure, clear authorization/acceptance and record the
   blocker. A platform may retain previously fetched copies.

```sh
umask 077
python3 scripts/qualification/merchant_publication_review.py \
  --onboarding "$onboarding_record" --evidence "$merchant_record" \
  --config "$candidate_config" > "$review_dir/merchant-publication-review.json"
```

Exit 0 means no public candidate was blocked by the recorded evidence checks
(including when there are no public candidates). Exit 1 means a public
candidate is blocked; exit 2 means invalid input or unsupported rollout scope.
The report contains store/platform status, public intent and candidate hashes,
not evidence references or raw config. It is a read-only operator review aid,
not a runtime enforcement mechanism, signature, live eligibility test or
replacement for the application's merchant configuration validation.
Revalidate storefront settings, actual evidence contents, catalog freshness
and account status before every publication; changes outside the supplied
files are not detected automatically.
