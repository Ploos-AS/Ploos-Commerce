package merchant

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
	"golang.org/x/text/currency"
	"golang.org/x/text/language"
)

type Market struct {
	Country  string `json:"country"`
	Language string `json:"language"`
	Currency string `json:"currency"`
}

type Category struct {
	Google      string `json:"google,omitempty"`
	ProductType string `json:"product_type,omitempty"`
	Apparel     bool   `json:"apparel,omitempty"`
}

type Brand struct {
	Market
	Enabled       bool                `json:"enabled"`
	Name          string              `json:"brand,omitempty"`
	NoIdentifiers bool                `json:"no_identifiers,omitempty"`
	Categories    map[string]Category `json:"categories,omitempty"`
}

type Profile struct {
	Market
	Name          string   `json:"name"`
	Platform      string   `json:"platform"`
	Brands        []string `json:"brands"`
	Enabled       bool     `json:"enabled"`
	Public        bool     `json:"public"`
	Approved      bool     `json:"approved,omitempty"`
	VerifiedHost  string   `json:"verified_host,omitempty"`
	Seller        string   `json:"seller,omitempty"`
	ShippingPrice string   `json:"shipping_price,omitempty"`
	Extension     string   `json:"extension,omitempty"`
}

type configFile struct {
	Directory string           `json:"directory"`
	BasePath  string           `json:"base_path"`
	MaxAge    string           `json:"max_age"`
	Brands    map[string]Brand `json:"brands"`
	Feeds     []Profile        `json:"feeds"`
}

type storeConfig struct {
	Brand
	store portal.Store
}

type Definition struct {
	Profile
	Path        string
	stores      map[string]storeConfig
	slugs       []string
	fingerprint string
}

type Config struct {
	directory, basePath, origin string
	maxAge                      time.Duration
	feeds                       []Definition
}

var tokenPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
var basePattern = regexp.MustCompile(`^/[a-z0-9][a-z0-9-]{0,39}(?:/[a-z0-9][a-z0-9-]{0,39})*$`)
var countryPattern = regexp.MustCompile(`^[A-Z]{2}$`)
var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

type format struct {
	extension, mime string
}

var formats = map[string]format{
	"google":    {"xml", "application/rss+xml; charset=utf-8"},
	"pinterest": {"csv", "text/csv; charset=utf-8"},
	"microsoft": {"tsv", "text/tab-separated-values; charset=utf-8"},
	"meta":      {"csv", "text/csv; charset=utf-8"},
	"json":      {"json", "application/json; charset=utf-8"},
}

// Load returns nil when the optional merchant export subsystem is unconfigured.
func Load(env func(string) string) (*Config, error) {
	filename := env("MERCHANT_FEED_CONFIG")
	if filename == "" {
		return nil, nil
	}
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	const maxConfig = 1 << 20
	data, err := io.ReadAll(io.LimitReader(file, maxConfig+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxConfig {
		return nil, errors.New("merchant configuration exceeds 1 MiB")
	}
	stores, err := portal.LoadStores(env)
	if err != nil {
		return nil, err
	}
	// Keep disabled directory entries recognizable in existing merchant definitions.
	for _, entry := range portal.InspectStores(env) {
		if !entry.Enabled {
			stores = append(stores, portal.Store{Slug: entry.Slug})
		}
	}
	return parseConfig(data, env("PORTAL_ORIGIN"), filepath.Dir(filename), stores)
}

func validMarket(m Market) bool {
	region, rerr := language.ParseRegion(m.Country)
	tag, lerr := language.Parse(m.Language)
	_, cerr := currency.ParseISO(m.Currency)
	return countryPattern.MatchString(m.Country) && rerr == nil && region.IsCountry() &&
		lerr == nil && tag.String() != "und" && currencyPattern.MatchString(m.Currency) && cerr == nil && m.Currency != "XXX"
}

func parseConfig(data []byte, origin, baseDir string, stores []portal.Store) (*Config, error) {
	var raw configFile
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&raw); err != nil {
		return nil, fmt.Errorf("merchant configuration: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("merchant configuration must contain a single JSON object")
	}
	if raw.Directory == "" {
		return nil, errors.New("merchant configuration requires directory")
	}
	if raw.BasePath == "" {
		raw.BasePath = "/feeds"
	}
	if !basePattern.MatchString(raw.BasePath) || raw.BasePath == "/sitemaps/products" {
		return nil, errors.New("invalid or reserved merchant base_path")
	}
	if origin == "" {
		origin = "https://commerce.ploos.no"
	}
	origin = strings.TrimRight(origin, "/")
	u := httpsURL(origin)
	if u == nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery {
		return nil, errors.New("PORTAL_ORIGIN must be an HTTPS origin")
	}
	age := 24 * time.Hour
	if raw.MaxAge != "" {
		var err error
		age, err = time.ParseDuration(raw.MaxAge)
		if err != nil || age <= 0 {
			return nil, errors.New("merchant max_age must be a positive duration")
		}
	}
	dir := raw.Directory
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(baseDir, dir)
	}
	cfg := &Config{directory: dir, basePath: raw.BasePath, origin: origin, maxAge: age}
	active := map[string]portal.Store{}
	for _, store := range stores {
		active[store.Slug] = store
	}
	for slug, brand := range raw.Brands {
		if _, ok := active[slug]; !ok {
			return nil, fmt.Errorf("unknown merchant brand %q", slug)
		}
		if brand.Enabled && !validMarket(brand.Market) {
			return nil, fmt.Errorf("brand %s needs a valid source market", slug)
		}
	}
	seen := map[string]bool{}
	for _, p := range raw.Feeds {
		f, ok := formats[p.Platform]
		if !ok || !tokenPattern.MatchString(p.Name) {
			return nil, fmt.Errorf("invalid merchant platform or feed name %q/%q", p.Platform, p.Name)
		}
		if p.Extension == "" {
			p.Extension = f.extension
		}
		if p.Extension != f.extension && !(p.Platform == "microsoft" && p.Extension == "txt") {
			return nil, fmt.Errorf("invalid extension for merchant feed %s/%s", p.Platform, p.Name)
		}
		d := Definition{Profile: p, Path: cfg.basePath + "/" + p.Platform + "/" + p.Name + "." + p.Extension, stores: map[string]storeConfig{}}
		if seen[d.key()] {
			return nil, fmt.Errorf("duplicate merchant feed %s", d.key())
		}
		seen[d.key()] = true
		if p.Enabled {
			if err := d.configure(raw.Brands, active, age); err != nil {
				return nil, fmt.Errorf("merchant feed %s: %w", d.key(), err)
			}
		}
		cfg.feeds = append(cfg.feeds, d)
	}
	return cfg, nil
}

// PinterestMaxSourceAge bounds the age of price and availability data.
const PinterestMaxSourceAge = 7 * 24 * time.Hour

func (d *Definition) configure(brands map[string]Brand, active map[string]portal.Store, maxAge time.Duration) error {
	if !validMarket(d.Market) || len(d.Brands) == 0 {
		return errors.New("country, language, currency and at least one brand are required")
	}
	if d.Platform != "json" && (d.Seller == "" || d.VerifiedHost == "" || (d.Public && !d.Approved)) {
		return errors.New("merchant profiles require a verified host and seller, and public profiles require approval")
	}
	if d.Platform == "microsoft" && (d.Country == "AT" || d.Country == "DE") && d.ShippingPrice == "" {
		return errors.New("Microsoft feeds for AT and DE require verified shipping_price")
	}
	if d.ShippingPrice != "" {
		if _, ok := fixedPrice(d.ShippingPrice, true); !ok || d.Platform != "microsoft" {
			return errors.New("invalid shipping_price for this platform")
		}
	}
	var keys []string
	var brandSettings []Brand
	type storefrontFingerprint struct {
		Slug, Name, Group, Description     string
		ShopURL, FeedURL, Seller, TermsURL string
	}
	var shopSettings []storefrontFingerprint
	slugs := slices.Clone(d.Brands)
	slices.Sort(slugs)
	for _, slug := range slugs {
		brand, exists := brands[slug]
		if !exists {
			return fmt.Errorf("brand %q has no export configuration", slug)
		}
		if len(keys) > 0 && keys[len(keys)-1] == slug {
			return fmt.Errorf("duplicate brand %q", slug)
		}
		keys = append(keys, slug)
		store := active[slug]
		brandSettings = append(brandSettings, brand)
		shopSettings = append(shopSettings, storefrontFingerprint{store.Slug, store.Name, store.Group, store.Description, store.ShopURL, store.FeedURL, store.Seller, store.TermsURL})
		if !brand.Enabled || store.Name == "" {
			continue
		}
		if brand.Market != d.Market || (store.Market != "" && store.Market != d.Country) ||
			(store.Language != "" && !strings.EqualFold(store.Language, d.Language)) ||
			(store.Currency != "" && store.Currency != d.Currency) {
			return fmt.Errorf("brand %q source market differs from feed market", slug)
		}
		shop := httpsURL(store.ShopURL)
		if shop == nil || store.Seller == "" || store.TermsURL == "" {
			return fmt.Errorf("brand %q requires verified storefront, seller and terms", slug)
		}
		if d.Platform != "json" && (strings.TrimSpace(brand.Name) == "" || !textField(brand.Name, 70) || len(strings.Fields(brand.Name)) > 10) {
			return fmt.Errorf("brand %q requires a verified product brand name", slug)
		}
		if d.Platform != "json" && (!strings.EqualFold(d.VerifiedHost, shop.Hostname()) || d.Seller != store.Seller) {
			return fmt.Errorf("brand %q is outside the verified host or seller scope", slug)
		}
		d.slugs = append(d.slugs, slug)
		d.stores[slug] = storeConfig{Brand: brand, store: store}
	}
	if d.Platform == "pinterest" {
		maxAge = min(maxAge, PinterestMaxSourceAge)
	}
	fingerprint, err := json.Marshal([]any{1, d.Profile, d.Path, maxAge, keys, brandSettings, shopSettings})
	if err != nil {
		return err
	}
	d.fingerprint = fmt.Sprintf("%x", sha256.Sum256(fingerprint))
	return nil
}

func httpsURL(value string) *url.URL {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || !strings.Contains(u.Hostname(), ".") ||
		net.ParseIP(u.Hostname()) != nil || (u.Port() != "" && u.Port() != "443") {
		return nil
	}
	return u
}

func (d Definition) key() string { return d.Platform + "/" + d.Name }

// PrivatePinterest creates a single local-only Pinterest profile for a confirmed storefront.
func PrivatePinterest(directory, origin string, store portal.Store, productBrand string) (*Config, error) {
	if store.VerificationReference == "" || !store.Enabled || productBrand == "" {
		return nil, errors.New("confirm the storefront and enter its product brand before generating a private export")
	}
	u := httpsURL(store.ShopURL)
	if u == nil {
		return nil, errors.New("configure the confirmed storefront HTTPS URL")
	}
	market := Market{Country: store.Market, Language: store.Language, Currency: store.Currency}
	input := configFile{Directory: directory, Brands: map[string]Brand{
		store.Slug: {Market: market, Enabled: true, Name: productBrand},
	}, Feeds: []Profile{{
		Market: market, Name: store.Slug, Platform: "pinterest", Brands: []string{store.Slug},
		Enabled: true, VerifiedHost: u.Hostname(), Seller: store.Seller,
	}}}
	data, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	return parseConfig(data, origin, directory, []portal.Store{store})
}
