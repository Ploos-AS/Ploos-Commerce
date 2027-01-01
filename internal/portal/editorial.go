package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type editorialProduct struct {
	Store      string    `json:"store"`
	ProductID  string    `json:"product_id"`
	Grouped    bool      `json:"grouped"`
	Title      string    `json:"title"`
	Path       string    `json:"path"`
	ImportedAt time.Time `json:"imported_at"`
	Stale      bool      `json:"stale"`
}

type editorialPage struct {
	SchemaVersion int                `json:"schema_version"`
	Items         []editorialProduct `json:"items"`
	NextOffset    *int               `json:"next_offset,omitempty"`
}

func editorialText(s string, max int) bool {
	return len(s) <= max && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// editorialProducts exposes only the public catalog projection, never admin data.
func (c catalogWeb) editorialProducts(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	fail := func(status int, code string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
	}
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(r.URL.RawQuery) > 2048 {
		fail(400, "invalid_query")
		return
	}
	for key, v := range values {
		if len(v) != 1 || (key != "q" && key != "store" && key != "limit" && key != "offset") {
			fail(400, "invalid_query")
			return
		}
	}
	search, store := strings.TrimSpace(values.Get("q")), values.Get("store")
	if !editorialText(search, 160) || (store != "" && c.stores[store].Slug == "") {
		fail(400, "invalid_query")
		return
	}
	limit, offset := 24, 0
	if values.Has("limit") {
		limit, err = strconv.Atoi(values.Get("limit"))
		if err != nil || limit < 1 || limit > 24 {
			fail(400, "invalid_limit")
			return
		}
	}
	if values.Has("offset") {
		offset, err = strconv.Atoi(values.Get("offset"))
		if err != nil || offset < 0 || offset > 2400 {
			fail(400, "invalid_offset")
			return
		}
	}
	if c.source == nil {
		fail(503, "catalog_unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	items, err := c.source.Browse(ctx, BrowseQuery{Store: store, Stores: c.activeSlugs(),
		Search: search, Sort: "title", Limit: limit + 1, Offset: offset})
	if err != nil {
		fail(503, "catalog_unavailable")
		return
	}
	out := editorialPage{SchemaVersion: 1, Items: []editorialProduct{}}
	if len(items) > limit {
		items = items[:limit]
		if next := offset + limit; next <= 2400 {
			out.NextOffset = &next
		}
	}
	now := time.Now()
	for _, item := range items {
		key, p := item.Key, item.Product
		if item.Hidden || c.stores[key.Store].Slug == "" || (store != "" && key.Store != store) ||
			p.StoreSlug != key.Store || p.GroupKey() != key || key.ID == "" || !editorialText(key.ID, 512) ||
			strings.TrimSpace(p.Title) == "" || !editorialText(p.Title, 240) {
			continue
		}
		out.Items = append(out.Items, editorialProduct{Store: key.Store, ProductID: key.ID, Grouped: key.Grouped,
			Title: p.Title, Path: productPath(key), ImportedAt: p.ImportedAt, Stale: c.card(p, key, now).Stale})
	}
	if r.Method != http.MethodHead {
		_ = json.NewEncoder(w).Encode(out)
	}
}
