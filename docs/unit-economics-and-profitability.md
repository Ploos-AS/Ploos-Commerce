# Unit economics and profitability

Proposed financial model, not a forecast or verified provider pricing. Use actual contracts, settlement reports and invoices. No spending authorized.

## Channel accounting
Spreadshop and Fourthwall: determine seller of record and whether Ploos recognizes commission, royalty or gross sales under actual agreements. For Printify-backed owned checkout, verify merchant obligations, VAT, production, shipping, payment fees and refunds. Do not count platform-retained production costs twice when modeling net payouts. Confirm Norwegian accounting and tax treatment with qualified advice.

## Metrics
Track brand, design, SKU, provider, market, currency, order date, quantity, customer price where available, recognized revenue excluding applicable VAT, discounts, production, shipping subsidy, payment/platform fees, refund/chargeback allowance, FX costs, advertising and other attributable variable costs.
Contribution = recognized net revenue minus attributable variable costs not already deducted. Contribution margin = contribution / recognized net revenue when positive. Report customer GMV separately from Ploos revenue.
Monthly operating result = total contribution minus fixed costs (domains, hosting, software, accounting and other overhead). Track design labor separately at an owner-approved internal hourly rate, distinguish cash profit from economic profit. Break-even units = fixed costs / weighted average positive contribution per unit; undefined for nonpositive contribution. Reconcile payouts and exchange rates to accounting records.

## Illustrative scenarios (NOK, synthetic)
Hosted royalty: payout revenue 60, attributable marketing 10, contribution 50. Owned checkout: net revenue 250, production 120, shipping subsidy 30, payment fees 8, return allowance 12, marketing 10, contribution 70. These are not provider quotes and are not directly comparable without actual seller and tax treatment.
At 500 monthly fixed costs and 50 contribution per unit, cash break-even is 10 units, excluding labor and income tax.

## Decision gates
Require positive expected contribution before publishing a paid campaign. Set minimum contribution and budget per brand after verified pricing; no arbitrary universal target. Maximum break-even acquisition cost equals pre-ad contribution; target lower to cover overhead and risk. Test samples only with approval. Compare actual margins, conversion, workload, return rates and cash settlement delays before scaling. Track FX and shipping sensitivity. Keep tenth shop slot vacant; no forced expansion.

## Reporting and implementation
Start with private CSV/JSON records and monthly reconciliation; later integrate provider reports and shared catalogue using stable IDs. Keep customer data, invoices and credentials out of public Git. Report per brand/channel/SKU, fixed cost allocation assumptions and missing data. Do not treat missing costs as zero. Separate Lyzey economics.

## Acceptance
Verify actual provider fee schedules and seller arrangements, approve cost assumptions and thresholds, test synthetic calculations and reconcile a pilot settlement before automation. No live changes or spending.
