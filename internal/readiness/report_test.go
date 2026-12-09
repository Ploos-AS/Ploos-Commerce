package readiness

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/feeds"
	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

func level(t *testing.T, r Report, check, scope string, want Level) {
	t.Helper()
	for _, f := range r.Findings {
		if f.Check == check && f.Scope == scope && f.Level == want {
			return
		}
	}
	t.Errorf("no %s finding for %s/%s", want, scope, check)
}

func TestOfflineReadinessDoesNotCreateCatalog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.sqlite")
	env := map[string]string{"COMMERCE_CATALOG_DB": path, "PORTAL_ORIGIN": "https://staging.example.test"}
	r := (Inspector{Env: func(key string) string { return env[key] }, probe: func(context.Context, string) (string, error) {
		t.Fatal("offline readiness made a network probe")
		return "", nil
	}}).Run(t.Context())
	if !r.Blocked() || r.SchemaVersion != 1 {
		t.Fatal("expected production blockers")
	}
	level(t, r, "domain", "portal", Blocker)
	level(t, r, "https", "portal", Warning)
	level(t, r, "company", "portal", Pass)
	level(t, r, "catalog_database", "portal", Blocker)
	level(t, r, "platform_eligibility", "google", Blocker)
	level(t, r, "platform_eligibility", "meta", Blocker)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("catalog path unexpectedly exists: %v", err)
	}
}

func setupCatalog(t *testing.T, path string, now time.Time) {
	t.Helper()
	db, err := feeds.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	p := portal.Product{StoreSlug: "cattees", ID: "one", Title: "Cat shirt", Description: "A cat design", Price: "249.00", Currency: "NOK",
		URL: "https://store.example.test/one", ImageURL: "https://img.example.test/one.png", Availability: "in_stock", ImportedAt: now}
	payload, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	report, err := json.Marshal(feeds.Report{Store: "cattees", Outcome: "imported", Count: 1})
	if err != nil {
		t.Fatal(err)
	}
	statements := []struct {
		q    string
		args []any
	}{
		{"INSERT INTO products VALUES ('cattees','one','',?)", []any{string(payload)}},
		{`INSERT INTO product_index(store,id,grouped,group_key,title,description,category,color,currency,price,imported_at,has_image)
			SELECT * FROM product_projection`, nil},
		{`INSERT INTO catalog_groups SELECT store, grouped, group_key, id, title, imported_at FROM product_index`, nil},
		{"INSERT INTO import_status(store,imported_at,product_count,last_report) VALUES('cattees',?,1,?)", []any{now.UnixNano(), string(report)}},
	}
	for _, s := range statements {
		if _, err := raw.ExecContext(t.Context(), s.q, s.args...); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReadinessInspectsProductsAndPublicSample(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "catalog.sqlite")
	setupCatalog(t, path, now.Add(-time.Hour))
	env := map[string]string{
		"COMMERCE_CATALOG_DB":      path,
		"PORTAL_CONTACT_EMAIL":     "commerce@example.test",
		"STORE_CATTEES_URL":        "https://store.example.test/",
		"STORE_CATTEES_SELLER":     "sprd.net AG",
		"STORE_CATTEES_TERMS_URL":  "https://store.example.test/terms",
		"STORE_CATTEES_FEED_URL":   "https://store.example.test/source",
		"FEED_TRUSTED_HOSTS":       "store.example.test",
		"GOOGLE_SITE_VERIFICATION": "fixture-token",
	}
	calls := []string{}
	probe := func(_ context.Context, path string) (string, error) {
		calls = append(calls, path)
		if path == "/" {
			return `<link rel="canonical" href="https://commerce.ploos.no/"><meta name="google-site-verification" content="fixture-token">`, nil
		}
		return `<link rel="canonical" href="https://commerce.ploos.no/products/cattees/p-b25l"><p class="detail-price">249.00 NOK</p>`, nil
	}
	i := Inspector{Env: func(key string) string { return env[key] }, Live: true, Platform: "google", probe: probe, now: func() time.Time { return now }}
	r := i.Run(t.Context())
	for _, check := range []struct{ code, scope string }{
		{"landing_pages", "cattees"}, {"purchase_destinations", "cattees"}, {"product_images", "cattees"},
		{"price_currency", "cattees"}, {"storefront", "cattees"}, {"seller", "cattees"}, {"feed_freshness", "cattees"},
		{"feed_validation", "cattees"}, {"https", "portal"}, {"live_landing_page", "cattees"}, {"website_verification", "google"},
	} {
		level(t, r, check.code, check.scope, Pass)
	}
	if len(calls) != 2 || !strings.HasPrefix(calls[1], "/products/cattees/") {
		t.Fatalf("probed paths: %v", calls)
	}
	level(t, r, "platform_eligibility", "google", Blocker)
	i.Live = false
	now = now.Add(72 * time.Hour)
	level(t, i.Run(t.Context()), "feed_freshness", "cattees", Blocker)
}
