package portal

import (
	"context"
	"encoding/xml"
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
		"/shopping-and-delivery": "sprd.net AG", "/returns-and-refunds": "order number",
		"/contact": "Order support", "/privacy": "Ploos AS operates this portal",
		"/stores/backswing": "Backswing", "/stores/freshteez": "FreshTeez",
		"/stores/divesite": "Divesite", "/stores/hackshop": "Hackshop",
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
	if r.Code != 200 || len(sitemap.URLs) != 17 {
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
