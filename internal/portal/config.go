package portal

import (
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/currency"
	"golang.org/x/text/language"
)

type SiteSettings struct {
	CompanyWebsite, Support                   string
	PrivacyEmailExplicit                      bool
	Origin, Email, PrivacyEmail, LogRetention string
	Google, Pinterest, Microsoft, Meta        string
}

type config struct {
	SiteSettings
	stores []Store
}

func httpsURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

// LoadSiteSettings checks public configuration independently of individual stores.
func LoadSiteSettings(getenv func(string) string) (SiteSettings, error) {
	s := SiteSettings{
		Origin: strings.TrimRight(getenv("PORTAL_ORIGIN"), "/"),
		Email:  getenv("PORTAL_CONTACT_EMAIL"), PrivacyEmail: getenv("PORTAL_PRIVACY_EMAIL"),
		LogRetention: getenv("PORTAL_LOG_RETENTION"), Google: getenv("GOOGLE_SITE_VERIFICATION"),
		Pinterest: getenv("PINTEREST_SITE_VERIFICATION"), Microsoft: getenv("MICROSOFT_SITE_VERIFICATION"),
		Meta: getenv("META_SITE_VERIFICATION"),
	}
	if s.Origin == "" {
		s.Origin = ProductionOrigin
	}
	u, _ := url.Parse(s.Origin)
	var problems []error
	s.CompanyWebsite = getenv("PORTAL_COMPANY_WEBSITE")
	if s.CompanyWebsite == "" {
		s.CompanyWebsite = CompanyWebsite
	}
	s.Support = strings.TrimSpace(getenv("PORTAL_SUPPORT_INFORMATION"))
	s.PrivacyEmailExplicit = s.PrivacyEmail != ""
	if s.CompanyWebsite != "" && !httpsURL(s.CompanyWebsite) {
		problems = append(problems, errors.New("PORTAL_COMPANY_WEBSITE must be an HTTPS URL"))
	}
	if !httpsURL(s.Origin) || u.Path != "" || u.ForceQuery || u.RawQuery != "" || strings.Contains(s.Origin, "#") {
		problems = append(problems, errors.New("PORTAL_ORIGIN must be an HTTPS origin"))
	}
	for _, v := range []struct{ key, value string }{
		{"PORTAL_CONTACT_EMAIL", s.Email}, {"PORTAL_PRIVACY_EMAIL", s.PrivacyEmail},
	} {
		if v.value != "" {
			address, err := mail.ParseAddress(v.value)
			if err != nil || address.Address != v.value {
				problems = append(problems, fmt.Errorf("%s must be a plain email address", v.key))
			}
		}
	}
	if s.LogRetention != "" {
		d, err := time.ParseDuration(s.LogRetention)
		if err != nil || d <= 0 {
			problems = append(problems, errors.New("PORTAL_LOG_RETENTION must be a positive duration"))
		}
	}
	for _, v := range []struct{ key, value string }{
		{"GOOGLE_SITE_VERIFICATION", s.Google}, {"PINTEREST_SITE_VERIFICATION", s.Pinterest},
		{"MICROSOFT_SITE_VERIFICATION", s.Microsoft}, {"META_SITE_VERIFICATION", s.Meta},
	} {
		if len(v.value) > 256 || strings.ContainsFunc(v.value, unicode.IsControl) || strings.TrimSpace(v.value) != v.value {
			problems = append(problems, fmt.Errorf("%s contains invalid verification content", v.key))
		}
	}
	if s.PrivacyEmail == "" {
		s.PrivacyEmail = s.Email
	}
	return s, errors.Join(problems...)
}

func loadConfig(getenv func(string) string) (config, error) {
	settings, err := LoadSiteSettings(getenv)
	if err != nil {
		return config{}, err
	}
	stores, err := LoadStores(getenv)
	return config{settings, stores}, err
}

type StoreConfiguration struct {
	Store
	StorefrontError, FeedError error
	DirectoryError             error
}

// InspectStores returns configuration issues per brand without stopping on the first error.
func InspectStores(getenv func(string) string) []StoreConfiguration {
	stores := make([]StoreConfiguration, 0, len(registry))
	for _, s := range registry {
		prefix := "STORE_" + strings.ToUpper(s.Slug) + "_"
		s.ShopURL, s.FeedURL, s.Seller, s.TermsURL = getenv(prefix+"URL"), getenv(prefix+"FEED_URL"), strings.TrimSpace(getenv(prefix+"SELLER")), getenv(prefix+"TERMS_URL")
		s.Provider = "Spreadshop"
		s.Enabled = true
		if raw := getenv(prefix + "ENABLED"); raw != "" {
			enabled, err := strconv.ParseBool(raw)
			if err != nil {
				stores = append(stores, StoreConfiguration{Store: s, DirectoryError: fmt.Errorf("%sENABLED must be a boolean", prefix)})
				continue
			}
			s.Enabled = enabled
		}
		s.LogoURL = getenv(prefix + "LOGO_URL")
		s.ShippingURL, s.ReturnsURL, s.SupportURL = getenv(prefix+"SHIPPING_URL"), getenv(prefix+"RETURNS_URL"), getenv(prefix+"SUPPORT_URL")
		s.Market, s.Language, s.Currency = getenv(prefix+"MARKET"), getenv(prefix+"LANGUAGE"), getenv(prefix+"CURRENCY")
		s.VerificationReference = strings.TrimSpace(getenv(prefix + "VERIFICATION_REFERENCE"))
		entry := StoreConfiguration{Store: s}
		if !s.Enabled {
			stores = append(stores, entry)
			continue
		}
		for _, field := range []struct{ key, value string }{
			{"LOGO_URL", s.LogoURL}, {"SHIPPING_URL", s.ShippingURL}, {"RETURNS_URL", s.ReturnsURL}, {"SUPPORT_URL", s.SupportURL},
		} {
			if field.value != "" && !httpsURL(field.value) {
				entry.DirectoryError = errors.Join(entry.DirectoryError, fmt.Errorf("%s%s must be an HTTPS URL", prefix, field.key))
			}
		}
		if s.Market != "" {
			if market, err := language.ParseRegion(s.Market); err != nil || !market.IsCountry() || market.String() != s.Market {
				entry.DirectoryError = errors.Join(entry.DirectoryError, fmt.Errorf("%sMARKET must be an uppercase ISO country code", prefix))
			}
		}
		if s.Language != "" {
			if _, err := language.Parse(s.Language); err != nil {
				entry.DirectoryError = errors.Join(entry.DirectoryError, fmt.Errorf("%sLANGUAGE must be a BCP 47 language tag", prefix))
			}
		}
		if s.Currency != "" {
			if code, err := currency.ParseISO(s.Currency); err != nil || code.String() != s.Currency || s.Currency == "XXX" {
				entry.DirectoryError = errors.Join(entry.DirectoryError, fmt.Errorf("%sCURRENCY must be an uppercase ISO currency code", prefix))
			}
		}
		if s.ShopURL != "" || s.Seller != "" || s.TermsURL != "" {
			switch {
			case !httpsURL(s.ShopURL) || s.Seller == "" || !httpsURL(s.TermsURL):
				entry.StorefrontError = fmt.Errorf("%sURL, SELLER and TERMS_URL must be configured together with HTTPS links", prefix)
			case strings.EqualFold(s.Seller, CompanyName) || strings.EqualFold(s.Seller, "Ploos Commerce"):
				entry.StorefrontError = fmt.Errorf("%sSELLER must identify the contractual Spreadshop seller", prefix)
			}
		}
		if s.FeedURL != "" && !httpsURL(s.FeedURL) {
			entry.FeedError = fmt.Errorf("%sFEED_URL must be an HTTPS URL", prefix)
		}
		stores = append(stores, entry)
	}
	return stores
}

// LoadStores applies runtime configuration to the active store registry.
func LoadStores(getenv func(string) string) ([]Store, error) {
	var stores []Store
	for _, entry := range InspectStores(getenv) {
		if err := errors.Join(entry.StorefrontError, entry.FeedError, entry.DirectoryError); err != nil {
			return nil, err
		}
		if entry.Enabled {
			stores = append(stores, entry.Store)
		}
	}
	return stores, nil
}
