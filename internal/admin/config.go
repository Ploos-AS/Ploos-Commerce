package admin

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Ploos-AS/Ploos-Commerce/internal/feeds"
	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

type field struct {
	Key, Label string
	Long       bool
}

var storeFields = []field{
	{"NAME", "Brand name", false}, {"PUBLIC_SLUG", "Public store slug", false},
	{"DESCRIPTION", "Description", true}, {"CATEGORY", "Category", false},
	{"LOGO_URL", "Logo HTTPS URL", false}, {"BRAND_DOMAIN", "Brand domain", false},
	{"FEED_URL", "Official product feed HTTPS URL", false}, {"SOURCE_HOSTS", "Approved feed and redirect hostnames", false},
	{"IMPORT_TIMEOUT", "Feed request timeout (optional)", false}, {"IMPORT_MAX_PRODUCTS", "Maximum feed entries (optional)", false},
	{"URL", "Storefront HTTPS URL", false}, {"SELLER", "Legal seller", false},
	{"TERMS_URL", "Purchase terms HTTPS URL", false}, {"SHIPPING_URL", "Shipping policy HTTPS URL", false},
	{"RETURNS_URL", "Returns policy HTTPS URL", false}, {"SUPPORT_URL", "Customer support HTTPS URL", false},
	{"MARKET", "Market (ISO country code)", false}, {"LANGUAGE", "Language (BCP 47)", false},
	{"CURRENCY", "Currency (ISO code)", false}, {"ENABLED", "Enabled (true or false)", false},
	{"VERIFICATION_REFERENCE", "Operator confirmation reference", false},
}
var businessFields = []field{
	{"PORTAL_LEGAL_NAME", "Legal company name", false}, {"PORTAL_TRADING_NAME", "Trading name", false},
	{"PORTAL_ORGANIZATION_NUMBER", "Organization number", false}, {"PORTAL_REGISTERED_ADDRESS", "Registered address", false},
	{"PORTAL_COUNTRY", "Country (ISO code)", false}, {"PORTAL_CONTACT_EMAIL", "Contact email", false},
	{"PORTAL_PRIVACY_EMAIL", "Privacy email", false}, {"PORTAL_SUPPORT_INFORMATION", "Customer support information", true},
	{"PORTAL_COMPANY_WEBSITE", "Company website", false}, {"PORTAL_LOG_RETENTION", "Log retention duration", false},
	{"PORTAL_PRIVACY_INFORMATION", "Additional privacy information", true}, {"PORTAL_LEGAL_INFORMATION", "Additional legal information", true},
}
var merchantFields = []field{
	{"GOOGLE_SITE_VERIFICATION", "Google site verification", false},
	{"PINTEREST_SITE_VERIFICATION", "Pinterest domain verification", false},
	{"MICROSOFT_SITE_VERIFICATION", "Microsoft site verification", false},
	{"META_SITE_VERIFICATION", "Meta site verification", false},
}
var settingsFields = []field{
	{"PORTAL_CATALOG_MAX_AGE", "Stale catalog threshold", false},
}

type input struct {
	field
	Value string
}

func prefix(slug string) string { return "STORE_" + strings.ToUpper(slug) + "_" }

func envWith(base func(string) string, values map[string]string) func(string) string {
	return func(key string) string {
		if value, ok := values[key]; ok {
			return value
		}
		return base(key)
	}
}

func (a *Application) environment() func(string) string {
	return envWith(a.base, a.config.Load().values)
}

func (a *Application) loadSettings(ctx context.Context) (map[string]string, error) {
	rows, err := a.state.QueryContext(ctx, "SELECT name,value FROM setting")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		values[key] = value
	}
	return values, rows.Err()
}

func (a *Application) buildConfig(values map[string]string) (*appliedConfig, error) {
	raw := envWith(a.base, values)
	if _, err := portal.LoadStores(raw); err != nil {
		return nil, err
	}
	public := maps.Clone(values)
	for _, store := range portal.InspectStores(raw) {
		p := prefix(store.Slug)
		if _, managed := values[p+"URL"]; managed && store.VerificationReference == "" {
			for _, suffix := range []string{"URL", "SELLER", "TERMS_URL", "SHIPPING_URL", "RETURNS_URL", "SUPPORT_URL"} {
				public[p+suffix] = ""
			}
		}
	}
	handler, err := a.factory(envWith(a.base, public), publicCatalog{a.catalog, a.state})
	if err != nil {
		return nil, err
	}
	return &appliedConfig{values, handler}, nil
}

func (a *Application) saveSettings(ctx context.Context, updates map[string]string, event, subject string) error {
	a.change.Lock()
	defer a.change.Unlock()
	next := maps.Clone(a.config.Load().values)
	maps.Copy(next, updates)
	config, err := a.buildConfig(next)
	if err != nil {
		return err
	}
	err = withState(ctx, a.state, func(tx *sql.Tx) error {
		for key, value := range updates {
			if _, err := tx.ExecContext(ctx, `INSERT INTO setting VALUES (?,?) ON CONFLICT(name) DO UPDATE SET value=excluded.value`, key, value); err != nil {
				return err
			}
		}
		return auditEvent(ctx, tx, event, subject)
	})
	if err == nil {
		a.config.Store(config)
	}
	return err
}

func getFields(r *http.Request, fields []field, prefix string) (map[string]string, error) {
	values := make(map[string]string, len(fields))
	for _, f := range fields {
		value := strings.TrimSpace(r.PostForm.Get(f.Key))
		maxLength := 2048
		if f.Long {
			maxLength = 8000
		}
		if len(value) > maxLength || strings.ContainsFunc(value, func(r rune) bool {
			return unicode.IsControl(r) && (!f.Long || (r != '\n' && r != '\r' && r != '\t'))
		}) {
			return nil, fmt.Errorf("%s contains invalid or excessive text", f.Label)
		}
		values[prefix+f.Key] = value
	}
	return values, nil
}

func displayFields(fields []field, value func(string) string) []input {
	list := make([]input, 0, len(fields))
	for _, field := range fields {
		list = append(list, input{field, value(field.Key)})
	}
	return list
}

func findStore(env func(string) string, slug string) (portal.Store, bool) {
	for _, entry := range portal.InspectStores(env) {
		if entry.Slug == slug {
			return entry.Store, true
		}
	}
	return portal.Store{}, false
}

func storeInputValues(store portal.Store, env func(string) string) map[string]string {
	return map[string]string{
		"NAME": store.Name, "PUBLIC_SLUG": store.PublicSlug, "DESCRIPTION": store.Description,
		"CATEGORY": store.Category, "LOGO_URL": store.LogoURL, "BRAND_DOMAIN": store.BrandDomain,
		"FEED_URL": store.FeedURL, "SOURCE_HOSTS": env(prefix(store.Slug) + "SOURCE_HOSTS"),
		"IMPORT_TIMEOUT": env(prefix(store.Slug) + "IMPORT_TIMEOUT"), "IMPORT_MAX_PRODUCTS": env(prefix(store.Slug) + "IMPORT_MAX_PRODUCTS"),
		"URL": store.ShopURL, "SELLER": store.Seller, "TERMS_URL": store.TermsURL,
		"SHIPPING_URL": store.ShippingURL, "RETURNS_URL": store.ReturnsURL, "SUPPORT_URL": store.SupportURL,
		"MARKET": store.Market, "LANGUAGE": store.Language, "CURRENCY": store.Currency,
		"ENABLED": strconv.FormatBool(store.Enabled), "VERIFICATION_REFERENCE": store.VerificationReference,
	}
}

func exactHosts(raw string) ([]string, error) {
	var hosts []string
	for host := range strings.SplitSeq(raw, ",") {
		host = strings.TrimSpace(host)
		if host == "" {
			continue
		}
		if !feeds.ValidSourceHost(host) || len(hosts) == 8 {
			return nil, fmt.Errorf("enter up to eight exact lowercase DNS hostnames")
		}
		hosts = append(hosts, host)
	}
	return hosts, nil
}

func (a *Application) fetcher(env func(string) string, store portal.Store, requireURL bool) (*feeds.Fetcher, error) {
	raw := env(prefix(store.Slug) + "SOURCE_HOSTS")
	if raw == "" {
		raw = env("FEED_TRUSTED_HOSTS")
	}
	hosts, err := exactHosts(raw)
	if err != nil {
		return nil, err
	}
	timeout, maximum := a.options.Timeout, a.options.MaxProducts
	if value := env(prefix(store.Slug) + "IMPORT_TIMEOUT"); value != "" {
		timeout, err = time.ParseDuration(value)
		if err != nil || timeout <= 0 || timeout > a.options.Timeout {
			return nil, fmt.Errorf("feed timeout must be positive and at most %s", a.options.Timeout)
		}
	}
	if value := env(prefix(store.Slug) + "IMPORT_MAX_PRODUCTS"); value != "" {
		maximum, err = strconv.Atoi(value)
		if err != nil || maximum < 1 || maximum > a.options.MaxProducts {
			return nil, fmt.Errorf("maximum feed entries must be between 1 and %d", a.options.MaxProducts)
		}
	}
	fetcher, err := feeds.NewFetcher(hosts, timeout, a.options.MaxBytes, maximum)
	if err == nil && requireURL {
		err = fetcher.ValidateSource(store)
	}
	return fetcher, err
}

func validHTTPS(value string) bool {
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

func (a *Application) privateDirectory() string { return filepath.Join(a.root, "merchant") }

func (a *Application) readinessEnv(key string) string {
	env := a.environment()
	switch key {
	case "MERCHANT_FEED_CONFIG":
		// The admin portal never publishes feeds. Readiness must reflect that.
		return ""
	case "FEED_TRUSTED_HOSTS":
		hosts := []string{env(key)}
		for _, entry := range portal.InspectStores(env) {
			hosts = append(hosts, env(prefix(entry.Slug)+"SOURCE_HOSTS"))
		}
		return strings.Join(hosts, ",")
	default:
		return env(key)
	}
}
