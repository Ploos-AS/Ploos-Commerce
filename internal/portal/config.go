package portal

import (
	"fmt"
	"net/mail"
	"net/url"
	"strings"
)

type config struct {
	origin, email, google, pinterest string
	stores                           []Store
}

func httpsURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

func loadConfig(getenv func(string) string) (config, error) {
	c := config{
		origin:    strings.TrimRight(getenv("PORTAL_ORIGIN"), "/"),
		email:     getenv("PORTAL_CONTACT_EMAIL"),
		google:    getenv("GOOGLE_SITE_VERIFICATION"),
		pinterest: getenv("PINTEREST_SITE_VERIFICATION"),
	}
	if c.origin == "" {
		c.origin = "https://commerce.ploos.no"
	}
	u, _ := url.Parse(c.origin)
	if !httpsURL(c.origin) || u.Path != "" || u.ForceQuery || u.RawQuery != "" || strings.Contains(c.origin, "#") {
		return c, fmt.Errorf("PORTAL_ORIGIN must be an HTTPS origin")
	}
	if c.email != "" {
		address, err := mail.ParseAddress(c.email)
		if err != nil || address.Address != c.email {
			return c, fmt.Errorf("PORTAL_CONTACT_EMAIL must be a plain email address")
		}
	}
	stores, err := LoadStores(getenv)
	c.stores = stores
	return c, err
}

// LoadStores applies runtime configuration to the active store registry.
func LoadStores(getenv func(string) string) ([]Store, error) {
	stores := append([]Store(nil), registry...)
	for i := range stores {
		s := &stores[i]
		prefix := "STORE_" + strings.ToUpper(s.Slug) + "_"
		s.ShopURL, s.FeedURL, s.Seller, s.TermsURL = getenv(prefix+"URL"), getenv(prefix+"FEED_URL"), strings.TrimSpace(getenv(prefix+"SELLER")), getenv(prefix+"TERMS_URL")
		if s.ShopURL != "" || s.Seller != "" || s.TermsURL != "" {
			if !httpsURL(s.ShopURL) || s.Seller == "" || !httpsURL(s.TermsURL) {
				return nil, fmt.Errorf("%sURL, SELLER and TERMS_URL must be configured together with HTTPS links", prefix)
			}
		}
		if s.FeedURL != "" && !httpsURL(s.FeedURL) {
			return nil, fmt.Errorf("%sFEED_URL must be an HTTPS URL", prefix)
		}
	}
	return stores, nil
}
