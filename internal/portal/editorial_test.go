package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type editorialFixture struct {
	ProductCatalog
	items []CatalogItem
	query BrowseQuery
}

func (f *editorialFixture) Browse(_ context.Context, q BrowseQuery) ([]CatalogItem, error) {
	f.query = q
	return f.items, nil
}

func TestEditorialProducts(t *testing.T) {
	now := time.Now().UTC()
	product := Product{StoreSlug: "dogtees", ID: "variant", ItemGroupID: "a/b", Title: "Fixture", ImportedAt: now.Add(-time.Hour)}
	hidden := CatalogItem{Key: product.GroupKey(), Product: product, Hidden: true}
	f := &editorialFixture{items: []CatalogItem{{Key: product.GroupKey(), Product: product}, hidden}}
	c := catalogWeb{source: f, maxAge: 48 * time.Hour, stores: map[string]Store{"dogtees": {Slug: "dogtees"}}}
	h := http.HandlerFunc(c.editorialProducts)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/editorial/products?store=dogtees&q=dog", nil))
	var out editorialPage
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 200 || out.SchemaVersion != 1 || len(out.Items) != 1 ||
		out.Items[0].Path != "/products/dogtees/g-YS9i" || out.Items[0].Stale ||
		f.query.Admin || f.query.Store != "dogtees" || f.query.Search != "dog" || len(f.query.Stores) != 1 {
		t.Fatalf("unexpected response or query: %s %+v", rec.Body.String(), f.query)
	}
	f.items[0].Product.ImportedAt = now.Add(-72 * time.Hour)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/editorial/products?limit=1", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Items) != 1 || !out.Items[0].Stale ||
		out.NextOffset == nil || *out.NextOffset != 1 {
		t.Fatalf("stale/pagination: %s %v", rec.Body.String(), err)
	}
	for _, query := range []string{"store=unknown", "limit=25", "offset=-1", "q=a&q=b", "admin=true"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/editorial/products?"+query, nil))
		if rec.Code != 400 {
			t.Fatalf("%s: %d", query, rec.Code)
		}
	}
	c.source = nil
	rec = httptest.NewRecorder()
	c.editorialProducts(rec, httptest.NewRequest("GET", "/api/v1/editorial/products", nil))
	if rec.Code != 503 {
		t.Fatalf("disabled catalog: %d", rec.Code)
	}
}
