package feeds

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

func catalogDatabase(t *testing.T) *Database {
	t.Helper()
	db, err := Open(t.Context(), filepath.Join(t.TempDir(), "catalog.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func catalogFixture(t *testing.T, store string) []portal.Product {
	t.Helper()
	products, err := (Decoder{}).DecodeXML(strings.NewReader(fixture(t, "spreadshop.xml")), portal.Store{Slug: store})
	if err != nil {
		t.Fatal(err)
	}
	return products
}

func replaceProducts(t *testing.T, db *Database, products []portal.Product, when time.Time) {
	t.Helper()
	report := Report{Store: products[0].StoreSlug, StartedAt: time.Now().UTC(), FinishedAt: when.UTC(), Count: len(products)}
	if err := db.replace(t.Context(), report, products); err != nil {
		t.Fatal(err)
	}
}

func TestGroupedQueriesAndReplacement(t *testing.T) {
	db := catalogDatabase(t)
	products := catalogFixture(t, "cattees")
	single := products[0]
	single.ID, single.ItemGroupID, single.Title, single.Price = "shirt", "", "Another item", "5.00"
	replaceProducts(t, db, append(products, single), time.Now())
	replaceProducts(t, db, catalogFixture(t, "dogtees"), time.Now())
	items, err := db.Browse(t.Context(), portal.BrowseQuery{Limit: 10})
	if err != nil || len(items) != 3 {
		t.Fatalf("grouped results: %v %v", items, err)
	}
	if items[0].Key.Grouped || !items[1].Key.Grouped || items[1].Key.Store == items[2].Key.Store {
		t.Fatalf("unexpected grouping or ordering: %+v", items)
	}
	bound := 30.0
	filtered, err := db.Browse(t.Context(), portal.BrowseQuery{
		Store: "cattees", Search: "moO Whi", Currency: "EUR", MaxPrice: &bound, Sort: "price-desc", Limit: 4,
	})
	if err != nil || len(filtered) != 1 || filtered[0].Product.ID != "shirt-white" {
		t.Fatalf("filtered by color, currency and range: %+v %v", filtered, err)
	}
	ordered, err := db.Browse(t.Context(), portal.BrowseQuery{Store: "cattees", Currency: "NOK", Sort: "price-desc", Limit: 10})
	if err != nil || len(ordered) != 2 || ordered[0].Product.Price != "249.00" {
		t.Fatalf("price order: %+v %v", ordered, err)
	}
	key := portal.ProductKey{Store: "cattees", ID: "shirt", Grouped: true}
	detail, err := db.Detail(t.Context(), key, "shirt-white", 1, 0)
	if err != nil || detail.Selected.Product.Currency != "EUR" || !detail.More || len(detail.Colors) != 2 || detail.Colors[0] != "Black" {
		t.Fatalf("details: %+v %v", detail, err)
	}
	if _, err := db.Detail(t.Context(), key, "shirt", 24, 0); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("selected a variant outside the product group: %v", err)
	}
	replaceProducts(t, db, []portal.Product{single}, time.Now())
	if _, err := db.Detail(t.Context(), key, "", 24, 0); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("removed group remains: %v", err)
	}
	items, err = db.Browse(t.Context(), portal.BrowseQuery{Search: "moon", Limit: 10})
	if err != nil || len(items) != 1 || items[0].Key.Store != "dogtees" {
		t.Fatalf("search index was not replaced atomically: %+v %v", items, err)
	}
}

func TestCatalogMigrationBackfillsV1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.sqlite3")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.ExecContext(t.Context(), schemaV1); err != nil {
		t.Fatal(err)
	}
	for _, product := range catalogFixture(t, "cattees") {
		product.ImportedAt = time.Now().UTC()
		payload, err := json.Marshal(product)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := raw.ExecContext(t.Context(), "INSERT INTO products VALUES (?, ?, ?, ?)", product.StoreSlug, product.ID, product.ItemGroupID, string(payload)); err != nil {
			t.Fatal(err)
		}
	}
	db, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	items, err := db.Browse(t.Context(), portal.BrowseQuery{Search: "moon", Limit: 10})
	if err != nil || len(items) != 1 || items[0].Key.ID != "shirt" {
		t.Fatalf("v1 items not backfilled: %+v %v", items, err)
	}
}

func portalCatalog(t *testing.T, db *Database) http.Handler {
	t.Helper()
	env := map[string]string{
		"STORE_CATTEES_URL":       "https://store.example.test/",
		"STORE_CATTEES_SELLER":    "Fixture seller",
		"STORE_CATTEES_TERMS_URL": "https://store.example.test/terms",
	}
	h, err := portal.NewWithProductCatalog(func(key string) string { return env[key] }, fstest.MapFS{
		"branding/ploos-commerce.png": {Data: []byte("fixture")},
	}, db)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func getCatalog(t *testing.T, h http.Handler, path string, status int) string {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	if w.Code != status {
		t.Fatalf("%s returned %d, want %d: %s", path, w.Code, status, w.Body.String())
	}
	return w.Body.String()
}

func assertCatalogText(t *testing.T, body string, fragments ...string) {
	t.Helper()
	for _, fragment := range fragments {
		if !strings.Contains(body, fragment) {
			t.Errorf("missing %q", fragment)
		}
	}
}

func TestPublicCatalog(t *testing.T) {
	db := catalogDatabase(t)
	h := portalCatalog(t, db)
	assertCatalogText(t, getCatalog(t, h, "/products", 200), "No products found", "noindex,follow")
	products := catalogFixture(t, "cattees")
	products[0].Description = `<script>alert("bad")</script> Cat motif`
	keyPath := "/products/cattees/g-" + base64.RawURLEncoding.EncodeToString([]byte("shirt"))
	variant := "?variant=" + base64.RawURLEncoding.EncodeToString([]byte("shirt-white"))
	replaceProducts(t, db, products, time.Now())
	replaceProducts(t, db, catalogFixture(t, "dogtees"), time.Now().Add(-80*time.Hour))

	home := getCatalog(t, h, "/", 200)
	assertCatalogText(t, home, "Featured products", "Featured brands", "Recently imported", "Shop by category", "Themed collections", "Purchases take place on Spreadshop")
	assertCatalogText(t, getCatalog(t, h, "/stores/cattees", 200), "Browse CatTees products", "Cat &amp; Moon")
	assertCatalogText(t, getCatalog(t, h, "/stores/cattees/products", 200), "CatTees products", keyPath, "249.00 NOK")
	query := url.Values{"q": {"moOn"}, "category": {products[0].GoogleProductCategory}, "brand": {"cattees"}, "currency": {"NOK"}, "min": {"200"}, "max": {"250"}, "sort": {"price-asc"}}
	list := getCatalog(t, h, "/products?"+query.Encode(), 200)
	assertCatalogText(t, list, keyPath, "249.00 NOK", "noindex,follow")
	if strings.Contains(list, "23.50 EUR") {
		t.Fatal("matching card displayed a different currency")
	}
	assertCatalogText(t, getCatalog(t, h, "/products?min=5", 200), "Choose a currency")
	assertCatalogText(t, getCatalog(t, h, "/products?q=noresults", 200), "No products found")

	detail := getCatalog(t, h, keyPath, 200)
	assertCatalogText(t, detail, "Cat &amp; Moon | Ploos Commerce", "og:image", "BreadcrumbList", `"@type":"Product"`,
		`"@type":"Offer"`, `"priceCurrency":"NOK"`, `"name":"Fixture seller"`, "Shop at CatTees",
		"https://store.example.test/shirt-black", "Colors in the feed", "Black", "White", "&lt;script&gt;")
	_, markup, found := strings.Cut(detail, `<script type="application/ld+json">`)
	markup, _, closed := strings.Cut(markup, "</script>")
	if !found || !closed || !json.Valid([]byte(markup)) {
		t.Fatal("invalid product JSON-LD")
	}
	if strings.Contains(detail, `<script>alert`) {
		t.Fatal("description rendered as markup")
	}
	selected := getCatalog(t, h, keyPath+variant, 200)
	assertCatalogText(t, selected, `rel="canonical" href="https://commerce.ploos.no`+keyPath+`"`, "noindex,follow",
		`"priceCurrency":"EUR"`, "https://img.example.test/white.png", "https://store.example.test/shirt-white")
	getCatalog(t, h, keyPath+"?variant=bWlzc2luZw", 404)
	stale := getCatalog(t, h, strings.Replace(keyPath, "cattees", "dogtees", 1), 200)
	assertCatalogText(t, stale, "Last imported price", "snapshot is stale", "purchase link for this listing is unavailable")
	if strings.Contains(stale, `"@type":"Offer"`) {
		t.Fatal("stale or unverified offer was published")
	}

	replaceProducts(t, db, products, time.Now().Add(-80*time.Hour))
	stale = getCatalog(t, h, keyPath, 200)
	assertCatalogText(t, stale, "Last imported price", "Shop at CatTees")
	if strings.Contains(stale, `"@type":"Offer"`) {
		t.Fatal("stale offer published even though the storefront link is verified")
	}
	products[0].URL, products[0].ImageURL = "javascript:alert(1)", ""
	products[1].URL = "https://foreign.example.test/product"
	replaceProducts(t, db, products, time.Now().Add(-80*time.Hour))
	detail = getCatalog(t, h, keyPath, 200)
	assertCatalogText(t, detail, "Last imported price", "Image unavailable", "purchase link for this listing is unavailable")
	if strings.Contains(detail, `"@type":"Offer"`) || strings.Contains(detail, `href="https://foreign`) || strings.Contains(detail, `href="javascript:`) {
		t.Fatal("untrusted or stale offer was linked")
	}
	index := getCatalog(t, h, "/sitemaps/products.xml", 200)
	assertCatalogText(t, index, "sitemapindex", "https://commerce.ploos.no/sitemaps/products/1")
	sitemap := getCatalog(t, h, "/sitemaps/products/1", 200)
	assertCatalogText(t, sitemap, keyPath, strings.Replace(keyPath, "cattees", "dogtees", 1))
	if strings.Count(sitemap, "<loc>") != 2 || strings.Contains(sitemap, "variant=") {
		t.Fatalf("unexpected sitemap: %s", sitemap)
	}
	replaceProducts(t, db, []portal.Product{{StoreSlug: "cattees", ID: "alternate", Title: "Replacement"}}, time.Now())
	getCatalog(t, h, keyPath, 404)
}

func TestListingPagination(t *testing.T) {
	db := catalogDatabase(t)
	var products []portal.Product
	for i := 0; i < 27; i++ {
		products = append(products, portal.Product{StoreSlug: "cattees", ID: fmt.Sprint(i), Title: fmt.Sprintf("Listing %02d", i)})
	}
	replaceProducts(t, db, products, time.Now())
	h := portalCatalog(t, db)
	page1 := getCatalog(t, h, "/products", 200)
	assertCatalogText(t, page1, "Listing 00", "Listing 23", "Page 1", `href="/products?page=2"`)
	if strings.Contains(page1, "Listing 24") {
		t.Fatal("first page exceeded its limit")
	}
	page2 := getCatalog(t, h, "/products?page=2", 200)
	assertCatalogText(t, page2, "Listing 24", "Listing 26", "Page 2", `rel="canonical" href="https://commerce.ploos.no/products?page=2"`)
	if strings.Contains(page2, "Listing 23") {
		t.Fatal("page 2 repeated entries")
	}
}
