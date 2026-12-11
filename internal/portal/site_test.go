package portal

import (
	"context"
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func testPortal(t *testing.T, env map[string]string) http.Handler {
	t.Helper()
	assets := fstest.MapFS{"branding/ploos-commerce.png": {Data: []byte("logo")}}
	h, err := New(func(key string) string { return env[key] }, assets, nil)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func request(h http.Handler, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func TestPublicPages(t *testing.T) {
	h := testPortal(t, nil)
	paths := map[string]string{
		"/": "Merchandise for what you’re into.", "/stores": "Our Stores",
		"/collections": "Animals &amp; prehistory", "/about": "Ploos AS",
		"/shopping-and-delivery": "Payment", "/returns-and-refunds": "order number",
		"/contact": "Order support", "/privacy": "Ploos AS operates this portal",
		"/stores/backswing": "BackSwing", "/stores/freshteez": "FreshTeez",
		"/stores/divesite": "DiveSite", "/stores/hackshop": "HackShop",
		"/stores/cacotopia": "Cacotopia", "/stores/cattees": "CatTees",
		"/stores/dogtees": "DogTees", "/stores/dinotees": "DinoTees", "/stores/funshirt": "FunShirt",
	}
	for path, want := range paths {
		t.Run(path, func(t *testing.T) {
			r := request(h, http.MethodGet, path+"?tracking=ignored")
			for _, fragment := range []string{want, `rel="canonical" href="https://commerce.ploos.no` + path + `"`, `"@context":"https://schema.org"`, `<html lang="en">`} {
				if r.Code != 200 || !strings.Contains(r.Body.String(), fragment) {
					t.Errorf("status %d or missing %q", r.Code, fragment)
				}
			}
		})
	}
	for _, path := range []string{"/stores/aiexhibition", "/not-found"} {
		if r := request(h, http.MethodGet, path); r.Code != http.StatusNotFound {
			t.Errorf("%s: got %d", path, r.Code)
		}
	}
	if r := request(h, http.MethodPost, "/"); r.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: got %d", r.Code)
	}
	if r := request(h, http.MethodHead, "/"); r.Code != 200 || r.Body.Len() != 0 {
		t.Errorf("HEAD: status %d, body size %d", r.Code, r.Body.Len())
	}
}

func TestSitemapAndAssets(t *testing.T) {
	h := testPortal(t, map[string]string{"PORTAL_ORIGIN": "https://portal.example.test"})
	r := request(h, http.MethodGet, "/sitemap.xml")
	var sitemap urlSet
	if err := xml.Unmarshal(r.Body.Bytes(), &sitemap); err != nil {
		t.Fatal(err)
	}
	if r.Code != 200 || len(sitemap.URLs) != 20 {
		t.Fatalf("status %d, sitemap URLs %d", r.Code, len(sitemap.URLs))
	}
	seen := make(map[string]bool)
	for _, item := range sitemap.URLs {
		path, ok := strings.CutPrefix(item.URL, "https://portal.example.test")
		if !ok || seen[path] || request(h, http.MethodGet, path).Code != 200 {
			t.Errorf("invalid or duplicate sitemap location %s", item.URL)
		}
		seen[path] = true
	}
	for path, want := range map[string]string{
		"/robots.txt": "Sitemap: https://portal.example.test/sitemap.xml",
		"/healthz":    "ok\n", "/assets/site.css": "--navy", "/assets/branding/ploos-commerce.png": "logo",
	} {
		r := request(h, http.MethodGet, path)
		if r.Code != 200 || !strings.Contains(r.Body.String(), want) {
			t.Errorf("%s: status %d, missing %q", path, r.Code, want)
		}
	}
}

func TestVerifiedStoreConfiguration(t *testing.T) {
	h := testPortal(t, map[string]string{
		"STORE_BACKSWING_URL":         "https://shop.example.test/",
		"STORE_BACKSWING_TERMS_URL":   "https://shop.example.test/terms",
		"STORE_BACKSWING_SELLER":      "Example seller",
		"GOOGLE_SITE_VERIFICATION":    `token"><`,
		"PINTEREST_SITE_VERIFICATION": "p-token",
	})
	body := request(h, http.MethodGet, "/stores/backswing").Body.String()
	for _, want := range []string{`href="https://shop.example.test/"`, `href="https://shop.example.test/terms"`, "Example seller", `content="token&#34;&gt;&lt;"`, `name="p:domain_verify" content="p-token"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, env := range []map[string]string{
		{"STORE_BACKSWING_URL": "https://shop.example.test/"},
		{"STORE_BACKSWING_FEED_URL": "http://shop.example.test/feed"},
		{"PORTAL_ORIGIN": "https://example.test/path"},
		{"PORTAL_ORIGIN": "https://%invalid"},
	} {
		if _, err := loadConfig(func(key string) string { return env[key] }); err == nil {
			t.Errorf("accepted invalid configuration %v", env)
		}
	}
}

type summaryFixture []CatalogSummary

func (s summaryFixture) Summaries(context.Context) ([]CatalogSummary, error) { return s, nil }

func TestCatalogSummaries(t *testing.T) {
	assets := fstest.MapFS{"branding/ploos-commerce.png": {Data: []byte("logo")}}
	h, err := NewWithSummaries(func(string) string { return "" }, assets, summaryFixture{
		{StoreSlug: "cattees", Count: 3730, ImportedAt: time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)},
		{StoreSlug: "unknown", Count: 42, ImportedAt: time.Now()},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/stores", "/stores/cattees"} {
		body := request(h, http.MethodGet, path).Body.String()
		if !strings.Contains(body, "3730 product entries") || !strings.Contains(body, "2026-12-09T08:00:00Z") ||
			strings.Contains(body, "42 product entries") {
			t.Fatalf("incorrect catalog summary on %s", path)
		}
	}
	if body := request(h, http.MethodGet, "/stores/dogtees").Body.String(); strings.Contains(body, "3730 product entries") {
		t.Fatal("store displayed another store's count")
	}
}

func TestMerchantInformation(t *testing.T) {
	h := testPortal(t, map[string]string{
		"PORTAL_CONTACT_EMAIL":        "commerce@example.test",
		"PORTAL_PRIVACY_EMAIL":        "privacy@example.test",
		"PORTAL_LOG_RETENTION":        "72h",
		"MICROSOFT_SITE_VERIFICATION": "ms-token",
		"META_SITE_VERIFICATION":      "meta-token",
		"STORE_CATTEES_URL":           "https://shop.example.test/",
		"STORE_CATTEES_SELLER":        "sprd.net AG",
		"STORE_CATTEES_TERMS_URL":     "https://shop.example.test/terms",
	})
	for path, want := range map[string][]string{
		"/":                      {`name="msvalidate.01" content="ms-token"`, `name="facebook-domain-verification" content="meta-token"`},
		"/about":                 {"931 173 723", "Nedre Høgåsen 2", "contractual seller", "Brønnøysund", "https://www.ploos.no/"},
		"/contact":               {"commerce@example.test", "order confirmation", "931 173 723"},
		"/privacy":               {"privacy@example.test", "72h", "consult its privacy notice"},
		"/stores":                {"available seller information", "Confirm the seller and applicable terms at checkout"},
		"/stores/cattees":        {"Sold by sprd.net AG", "https://shop.example.test/terms", "Seller and policy verification is pending"},
		"/terms":                 {"sprd.net AG", "https://shop.example.test/terms", "contractual seller"},
		"/shopping-and-delivery": {"Payment", "does not take payments", "Shipping and delivery"},
		"/how-purchasing-works":  {"Placing an order", "storefront"},
		"/returns-and-refunds":   {"seller handles returns", "order number"},
	} {
		r := request(h, http.MethodGet, path)
		if r.Code != 200 {
			t.Fatalf("%s: %d", path, r.Code)
		}
		for _, fragment := range want {
			if !strings.Contains(r.Body.String(), fragment) {
				t.Errorf("%s missing %q", path, fragment)
			}
		}
	}
}

func TestLaunchConfigurationValidation(t *testing.T) {
	for _, env := range []map[string]string{
		{"PORTAL_ORIGIN": "http://commerce.ploos.no"},
		{"PORTAL_CONTACT_EMAIL": "Sales <commerce@example.test>"},
		{"PORTAL_PRIVACY_EMAIL": "bad"},
		{"PORTAL_LOG_RETENTION": "tomorrow"},
		{"META_SITE_VERIFICATION": "token\nwith-break"},
		{"MICROSOFT_SITE_VERIFICATION": strings.Repeat("x", 257)},
	} {
		if _, err := LoadSiteSettings(func(key string) string { return env[key] }); err == nil {
			t.Errorf("accepted invalid settings: %v", env)
		}
	}
	env := map[string]string{
		"STORE_CATTEES_URL":       "https://shop.example.test/",
		"STORE_CATTEES_SELLER":    "Ploos AS",
		"STORE_CATTEES_TERMS_URL": "https://shop.example.test/terms",
	}
	if _, err := LoadStores(func(key string) string { return env[key] }); err == nil {
		t.Fatal("accepted the portal operator as the configured Spreadshop seller")
	}
	entries := InspectStores(func(key string) string { return env[key] })
	if len(entries) != 9 {
		t.Fatalf("inspect returned %d stores", len(entries))
	}
}

type brokenSummaries struct{}

func (brokenSummaries) Summaries(context.Context) ([]CatalogSummary, error) {
	return nil, errors.New("fixture unavailable")
}

func TestReadinessEndpoint(t *testing.T) {
	assets := fstest.MapFS{"branding/ploos-commerce.png": {Data: []byte("logo")}}
	for _, tc := range []struct {
		source CatalogSummaries
		want   int
	}{
		{nil, 200}, {summaryFixture{}, 200}, {brokenSummaries{}, 503},
	} {
		h, err := NewWithSummaries(func(string) string { return "" }, assets, tc.source)
		if err != nil {
			t.Fatal(err)
		}
		ready := request(h, http.MethodGet, "/readyz")
		if ready.Code != tc.want || ready.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("readiness: status %d, want %d", ready.Code, tc.want)
		}
		if r := request(h, http.MethodGet, "/healthz"); r.Code != 200 {
			t.Fatal("dependency failure changed liveness")
		}
	}
}
