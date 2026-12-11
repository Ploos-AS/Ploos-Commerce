// Package readiness inspects launch prerequisites without changing catalog data.
package readiness

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/feeds"
	"github.com/Ploos-AS/Ploos-Commerce/internal/merchant"
	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
	"golang.org/x/text/currency"
)

type Level string

const (
	Pass    Level = "PASS"
	Warning Level = "WARNING"
	Blocker Level = "BLOCKER"
)

type Finding struct {
	Level   Level  `json:"level"`
	Check   string `json:"check"`
	Scope   string `json:"scope"`
	Message string `json:"message"`
}

type Report struct {
	SchemaVersion int       `json:"schema_version"`
	Origin        string    `json:"origin"`
	CheckedAt     time.Time `json:"checked_at"`
	Findings      []Finding `json:"findings"`
}

type Inspector struct {
	Env      func(string) string
	Live     bool
	Platform string
	probe    func(context.Context, string) (string, error)
	now      func() time.Time
}

func (r *Report) add(level Level, check, scope, message string) {
	r.Findings = append(r.Findings, Finding{level, check, scope, message})
}

func (r *Report) check(ok bool, failure Level, code, scope, yes, no string) {
	if ok {
		r.add(Pass, code, scope, yes)
	} else {
		r.add(failure, code, scope, no)
	}
}

func (r Report) Blocked() bool {
	return slices.ContainsFunc(r.Findings, func(f Finding) bool { return f.Level == Blocker })
}

type platformPolicy struct {
	name, tag, detail string
}

var policy = []platformPolicy{
	{"google", "google-site-verification", "Confirm the actual seller and verified checkout domain. Google expects direct purchase on the claimed store, so commerce.ploos.no cannot stand in for a Spreadshop checkout."},
	{"pinterest", "p:domain_verify", "The portal redirects shoppers to a Spreadshop seller. Pinterest excludes affiliate marketers and requires direct matching product landing pages. Confirm the seller and account eligibility with Pinterest for the claimed storefront."},
	{"microsoft", "msvalidate.01", "Confirm the verified storefront scope and account ownership. If Microsoft classifies this model as an aggregator, review its direct-seller and seller_name requirements before submission."},
	{"meta", "facebook-domain-verification", "Confirm that the seller, domain and purchase flow qualify for the intended Commerce Manager feature and market. Compatibility with a catalog upload does not establish Shops eligibility."},
}

func ValidPlatform(value string) bool {
	return value == "" || slices.ContainsFunc(policy, func(p platformPolicy) bool { return p.name == value })
}

func (i Inspector) Run(ctx context.Context) Report {
	now := time.Now().UTC()
	if i.now != nil {
		now = i.now().UTC()
	}
	settings, siteErr := portal.LoadSiteSettings(i.Env)
	r := Report{SchemaVersion: 1, Origin: settings.Origin, CheckedAt: now}
	r.check(settings.Origin == portal.ProductionOrigin, Blocker, "domain", "portal",
		"Canonical origin matches commerce.ploos.no.", "Set PORTAL_ORIGIN to "+portal.ProductionOrigin+".")
	if siteErr != nil {
		r.add(Blocker, "site_configuration", "portal", siteErr.Error())
	}
	r.add(Pass, "company", "portal", "The portal has an operator-configured legal entity and organization number. Check the public register for independent confirmation.")
	r.check(settings.Email != "" && siteErr == nil, Blocker, "contact", "portal",
		"A public contact inbox is configured; confirm it is monitored.", "Configure a verified, monitored commerce contact inbox.")
	r.check(settings.PrivacyEmailExplicit && siteErr == nil, Blocker, "privacy_contact", "portal",
		"A privacy inbox is configured.", "Explicitly configure a verified privacy contact inbox.")
	r.check(settings.CompanyWebsite != "" && siteErr == nil, Blocker, "company_website", "portal",
		"A company website is configured.", "Configure the verified company website.")
	r.check(settings.Support != "", Blocker, "customer_support", "portal",
		"Portal support information is configured.", "Configure verified portal support information.")
	r.check(settings.LogRetention != "" && siteErr == nil, Warning, "privacy", "portal",
		"Portal log retention is configured; match it to the deployed infrastructure.", "Confirm infrastructure logging and configure the verified retention period.")
	storeEntries := portal.InspectStores(i.Env)
	sources := i.storeConfiguration(&r, storeEntries)
	age, ageErr := portal.CatalogMaxAge(i.Env)
	if ageErr != nil {
		r.add(Blocker, "catalog_configuration", "portal", ageErr.Error())
	}
	var db *feeds.Database
	if path := i.Env("COMMERCE_CATALOG_DB"); path != "" {
		opened, err := feeds.OpenReadOnly(ctx, path)
		if err != nil {
			r.add(Blocker, "catalog_database", "portal", "Cannot read the existing catalog: "+err.Error())
		} else {
			db = opened
			defer db.Close()
			r.add(Pass, "catalog_database", "portal", "The existing SQLite catalog is readable.")
		}
	} else {
		r.add(Blocker, "catalog_database", "portal", "Set COMMERCE_CATALOG_DB to the persistent imported catalog.")
	}
	var sample *portal.Product
	if db != nil && ageErr == nil {
		sample = i.catalogChecks(ctx, &r, db, storeEntries, sources, age)
	} else {
		for _, check := range []string{"landing_pages", "purchase_destinations", "product_images", "price_currency", "feed_freshness"} {
			r.add(Blocker, check, "catalog", "An existing readable catalog and valid freshness settings are required to perform this check.")
		}
	}
	var body string
	if i.Live && settings.Origin == portal.ProductionOrigin {
		probe := i.probe
		if probe == nil {
			probe = productionPage
		}
		value, err := probe(ctx, "/")
		if err != nil {
			r.add(Blocker, "https", "portal", "Public HTTPS probe failed: "+err.Error())
		} else {
			body = value
			r.check(strings.Contains(body, `rel="canonical" href="`+portal.ProductionOrigin+`/"`), Blocker, "https", "portal",
				"Public HTTPS responded with the production canonical homepage.", "HTTPS responded but the production canonical homepage was not found.")
			if sample != nil {
				content, err := probe(ctx, portal.ProductVariantPath(*sample))
				r.check(err == nil && matchesDisplayedPrice(content, *sample), Blocker, "live_landing_page", sample.StoreSlug,
					"One public product page returned the sampled price and currency.", "The sampled product page or its imported price could not be confirmed publicly.")
			}
		}
	} else {
		r.add(Warning, "https", "portal", "Public DNS, certificate and routing were not probed. Run with --live against the production origin.")
	}
	i.merchantChecks(ctx, &r, db, settings, body)
	return r
}

func (i Inspector) storeConfiguration(r *Report, entries []portal.StoreConfiguration) map[string]bool {
	valid := map[string]bool{}
	options, err := feeds.LoadOptions(i.Env)
	var fetcher *feeds.Fetcher
	if err == nil {
		fetcher, err = feeds.NewFetcher(options.Hosts, options.Timeout, options.MaxBytes, options.MaxProducts)
	}
	if err != nil {
		r.add(Blocker, "import_configuration", "catalog", err.Error())
	}
	for _, s := range entries {
		if s.DirectoryError != nil {
			r.add(Blocker, "store_configuration", s.Slug, s.DirectoryError.Error())
		}
		if !s.Enabled {
			continue
		}
		r.check(s.VerificationReference != "", Blocker, "store_verification", s.Slug,
			"An operator verification reference is recorded for "+s.BrandDomain+".", "Verify DNS ownership, public HTTPS availability and the storefront destination for "+s.BrandDomain+".")
		for _, field := range []struct{ name, value string }{
			{"logo", s.LogoURL}, {"shipping_policy", s.ShippingURL}, {"returns_policy", s.ReturnsURL},
			{"order_support", s.SupportURL}, {"market", s.Market}, {"language", s.Language}, {"currency", s.Currency},
		} {
			r.check(field.value != "" && s.DirectoryError == nil, Blocker, field.name, s.Slug,
				"A value is configured for "+field.name+".", "Configure the verified store value for "+field.name+".")
		}
		r.check(s.ShopURL != "" && s.StorefrontError == nil, Blocker, "storefront", s.Slug,
			"An HTTPS storefront is configured.", "A complete verified storefront, seller and customer terms configuration is required.")
		r.check(s.Seller != "" && s.StorefrontError == nil, Blocker, "seller", s.Slug,
			"Contractual seller and customer terms are configured; confirm them against the checkout.", "The contractual Spreadshop seller and matching customer terms must be confirmed.")
		switch {
		case s.FeedError != nil:
			r.add(Blocker, "feed_source", s.Slug, s.FeedError.Error())
		case s.FeedURL == "":
			r.add(Blocker, "feed_source", s.Slug, "No verified import feed URL is configured.")
		case fetcher != nil:
			ok := fetcher.ValidateSource(s.Store) == nil
			r.check(ok, Blocker, "feed_source", s.Slug, "Configured source matches the HTTPS allowlist.", "Feed source is outside the configured HTTPS allowlist.")
			valid[s.Slug] = ok
		}
	}
	return valid
}

type productCounts struct{ total, landing, purchase, image, price int }

var amount = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

func goodPrice(p portal.Product) bool {
	_, err := currency.ParseISO(p.Currency)
	return len(p.Price) <= 30 && amount.MatchString(p.Price) && strings.ContainsAny(p.Price, "123456789") &&
		err == nil && p.Currency == strings.ToUpper(p.Currency) && p.Currency != "XXX"
}

func goodImage(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == "" && len(raw) <= 2000
}

func (i Inspector) catalogChecks(ctx context.Context, r *Report, db *feeds.Database, entries []portal.StoreConfiguration, sources map[string]bool, age time.Duration) *portal.Product {
	snapshots, err := db.Summaries(ctx)
	if err != nil {
		r.add(Blocker, "feed_freshness", "catalog", "Unable to read successful imports.")
	}
	statuses, err := db.Reports(ctx)
	if err != nil {
		r.add(Blocker, "feed_validation", "catalog", "Unable to read import attempt status.")
	}
	byStore := map[string]portal.CatalogSummary{}
	byAttempt := map[string]feeds.Report{}
	for _, s := range snapshots {
		byStore[s.StoreSlug] = s
	}
	for _, s := range statuses {
		byAttempt[s.Store] = s
	}
	var slugs []string
	stores := map[string]portal.StoreConfiguration{}
	for _, s := range entries {
		if !s.Enabled {
			continue
		}
		stores[s.Slug] = s
		slugs = append(slugs, s.Slug)
		snapshot := byStore[s.Slug]
		storeAge := age
		if i.Platform == "pinterest" {
			storeAge = min(age, merchant.PinterestMaxSourceAge)
		}
		fresh := !snapshot.ImportedAt.IsZero() && !snapshot.ImportedAt.After(r.CheckedAt) && r.CheckedAt.Before(snapshot.ImportedAt.Add(storeAge))
		if fresh {
			r.add(Pass, "feed_freshness", s.Slug, "Last successful import: "+snapshot.ImportedAt.Format(time.RFC3339))
		} else if snapshot.ImportedAt.IsZero() {
			r.add(Blocker, "feed_freshness", s.Slug, "No successful import is available.")
		} else {
			r.add(Blocker, "feed_freshness", s.Slug, "Last successful import is stale or has an invalid timestamp: "+snapshot.ImportedAt.Format(time.RFC3339))
		}
		last := byAttempt[s.Slug]
		if last.Error != nil {
			r.add(Warning, "feed_validation", s.Slug, "Latest import failed ("+last.Error.Code+"). A previous validated catalog may still be retained.")
		} else if sources[s.Slug] && fresh && last.Outcome == "imported" {
			r.add(Pass, "feed_validation", s.Slug, "The latest recorded import passed source validation.")
		} else {
			r.add(Warning, "feed_validation", s.Slug, "No successful validation is recorded for the configured source on a fresh catalog.")
		}
	}
	counts := map[string]*productCounts{}
	samples := map[string]portal.Product{}
	err = db.WalkProducts(ctx, slugs, func(p portal.Product) error {
		n := counts[p.StoreSlug]
		if n == nil {
			n = &productCounts{}
			counts[p.StoreSlug] = n
		}
		n.total++
		if p.ID != "" && p.Title != "" && strings.TrimSpace(p.Description) != "" {
			n.landing++
			if _, ok := samples[p.StoreSlug]; !ok {
				samples[p.StoreSlug] = p
			}
		}
		s := stores[p.StoreSlug]
		if s.StorefrontError == nil && portal.VerifiedProductURL(s.Store, p.URL) != "" {
			n.purchase++
		}
		if goodImage(p.ImageURL) {
			n.image++
		}
		if goodPrice(p) {
			n.price++
		}
		return nil
	})
	if err != nil {
		r.add(Blocker, "catalog_integrity", "catalog", "Unable to scan the product snapshot.")
		return nil
	}
	var liveSample *portal.Product
	for _, s := range entries {
		n := counts[s.Slug]
		if n == nil {
			n = &productCounts{}
		}
		if p, ok := samples[s.Slug]; ok {
			page, err := db.Detail(ctx, p.GroupKey(), p.ID, 1, 0)
			if err != nil || page.Selected.Product.ID != p.ID {
				n.landing = 0
			} else if liveSample == nil && goodPrice(p) && n.purchase > 0 {
				liveSample = &p
			}
		}
		for _, check := range []struct {
			key, label string
			valid      int
		}{
			{"landing_pages", "have landing-page data and a resolvable sample", n.landing},
			{"purchase_destinations", "match the configured product storefront", n.purchase},
			{"product_images", "have a valid HTTPS image URL", n.image},
			{"price_currency", "have a positive decimal price with an ISO currency", n.price},
		} {
			level := Pass
			if check.valid == 0 {
				level = Blocker
			} else if check.valid != n.total {
				level = Warning
			}
			r.add(level, check.key, s.Slug, fmt.Sprintf("%d of %d entries %s.", check.valid, n.total, check.label))
		}
	}
	r.add(Warning, "storefront_parity", "catalog", "Confirm representative product images, variants, prices and currencies against the live seller checkout for each intended market. Local checks do not establish crawlability or checkout parity.")
	return liveSample
}

func (i Inspector) merchantChecks(ctx context.Context, r *Report, db *feeds.Database, s portal.SiteSettings, body string) {
	cfg, err := merchant.Load(i.Env)
	if err != nil {
		r.add(Blocker, "merchant_configuration", "export", err.Error())
	}
	service := merchant.Service{Config: cfg}
	if db != nil {
		service.Source = db
	}
	info, err := service.FeedInfo(true)
	if err != nil {
		r.add(Blocker, "export_diagnostics", "export", "Unable to inspect generated feed state: "+err.Error())
	}
	public := map[string]bool{}
	enabled := map[string]bool{}
	for _, feed := range info {
		if !feed.Enabled {
			continue
		}
		platform, _, _ := strings.Cut(feed.Key, "/")
		if i.Platform != "" && platform != i.Platform {
			continue
		}
		enabled[platform] = true
		public[platform] = public[platform] || feed.Serving
		if feed.Public {
			r.check(feed.Serving, Blocker, "export_freshness", feed.Key,
				"A current export matches the configured public profile.", "The public export is missing, expired or no longer matches configuration.")
		}
	}
	for _, definition := range service.Definitions("all") {
		if i.Platform != "" && definition.Platform != i.Platform {
			continue
		}
		if db == nil {
			r.add(Blocker, "export_validation", definition.Platform+"/"+definition.Name, "A readable catalog is required for dry-run validation.")
			continue
		}
		report, err := service.Generate(ctx, definition, true)
		if err != nil {
			r.add(Blocker, "export_validation", report.Feed, "Dry-run export failed: "+err.Error())
		} else {
			level := Pass
			if report.Products != report.Scanned {
				level = Warning
			}
			message := fmt.Sprintf("%d of %d scanned entries passed local export rules.", report.Products, report.Scanned)
			for _, reason := range slices.Sorted(maps.Keys(report.Excluded)) {
				message += fmt.Sprintf(" %s=%d.", reason, report.Excluded[reason])
			}
			r.add(level, "export_validation", report.Feed, message)
		}
	}
	tokens := map[string]string{"google": s.Google, "pinterest": s.Pinterest, "microsoft": s.Microsoft, "meta": s.Meta}
	for _, p := range policy {
		if i.Platform != "" && p.name != i.Platform {
			continue
		}
		token := tokens[p.name]
		switch {
		case token == "":
			r.add(Warning, "website_verification", p.name, "No portal verification tag is configured. Confirm the storefront claim in the account, including any DNS or platform verification used there.")
		case body == "":
			r.add(Pass, "website_verification", p.name, "A portal verification tag is configured locally; storefront domain ownership and account verification require independent confirmation.")
		default:
			r.check(hasVerificationTag(body, p.tag, token), Warning, "website_verification", p.name,
				"The configured verification tag appears on the public portal; account and storefront verification still require confirmation.",
				"The configured verification tag was not found on the public homepage.")
		}
		review := strings.TrimSpace(i.Env("READINESS_" + strings.ToUpper(p.name) + "_REVIEW_REFERENCE"))
		if p.name == "pinterest" {
			r.add(Warning, "conversion_tracking", p.name, "The portal serves website claim metadata only. Confirm consent-aware checkout tracking with the storefront operator.")
			r.add(Warning, "landing_page_parity", p.name, "Compare price, currency, stock and variants against the actual checkout and verify image dimensions and crawler access.")
		}
		if !enabled[p.name] || !public[p.name] || review == "" {
			r.add(Blocker, "platform_eligibility", p.name, p.detail+" An enabled current public feed and an operator review reference are required.")
		} else {
			r.add(Warning, "platform_eligibility", p.name, "An operator review reference is configured. "+p.detail)
		}
	}
}
