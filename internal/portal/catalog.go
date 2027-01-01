package portal

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	productPageSize = 24
	maxBrowsePage   = 10000
	maxVariantPage  = 11000
)

type catalogWeb struct {
	source ProductCatalog
	stores map[string]Store
	origin string
	maxAge time.Duration
}

type catalogCard struct {
	Product
	Href, StoreName, Image, Stock, Purchase string
	Stale, ShowPrice                        bool
}

type catalogListing struct {
	Query                   BrowseQuery
	Min, Max, Action, Error string
	Facets                  CatalogFacets
	Cards                   []catalogCard
	Page                    int
	Previous, Next          string
}

type variantView struct {
	catalogCard
	Label    string
	Selected bool
}

type catalogDetail struct {
	Card           catalogCard
	Variants       []variantView
	Colors         []string
	Related        []catalogCard
	Previous, Next string
	Breadcrumbs    []link
}

func brandProducts(s Store) string { return storePath(s) + "/products" }

func productPath(key ProductKey) string {
	prefix := "p-"
	if key.Grouped {
		prefix = "g-"
	}
	return "/products/" + key.Store + "/" + prefix + encodeProductID(key.ID)
}

// ProductVariantPath resolves the imported entry on its stable group page.
func ProductVariantPath(p Product) string {
	key := p.GroupKey()
	base := productPath(key)
	if key.Grouped {
		return variantPath(base, p.ID, 1)
	}
	return base
}

func encodeProductID(id string) string { return base64.RawURLEncoding.EncodeToString([]byte(id)) }

func decodeProductID(value string) (string, bool) {
	id, err := base64.RawURLEncoding.Strict().DecodeString(value)
	return string(id), err == nil && len(id) > 0 && utf8.Valid(id) && base64.RawURLEncoding.EncodeToString(id) == value
}

func httpsLink(value string) *url.URL {
	u, err := url.Parse(value)
	if err != nil || !httpsURL(value) || u.Fragment != "" || (u.Port() != "" && u.Port() != "443") {
		return nil
	}
	return u
}

// VerifiedProductURL returns a purchase destination within the configured storefront.
func VerifiedProductURL(store Store, value string) string {
	target, shop := httpsLink(value), httpsLink(store.ShopURL)
	if target == nil || shop == nil || store.Seller == "" || !strings.EqualFold(target.Hostname(), shop.Hostname()) {
		return ""
	}
	root := path.Clean("/" + strings.TrimPrefix(shop.Path, "/"))
	targetPath := path.Clean("/" + strings.TrimPrefix(target.Path, "/"))
	if targetPath == root && target.RawQuery == shop.RawQuery {
		return ""
	}
	if root != "/" && targetPath != root && !strings.HasPrefix(targetPath, root+"/") {
		return ""
	}
	return target.String()
}

var amountPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
var moneyCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

func stockStatus(raw string) (label, schema string) {
	switch raw {
	case "in stock", "in_stock":
		return "In stock", "InStock"
	case "out of stock", "out_of_stock":
		return "Out of stock", "OutOfStock"
	case "preorder":
		return "Preorder", "PreOrder"
	case "backorder":
		return "Backorder", "BackOrder"
	default:
		return "Availability unconfirmed", ""
	}
}

func (c catalogWeb) card(p Product, key ProductKey, now time.Time) catalogCard {
	brand := c.stores[key.Store]
	card := catalogCard{Product: p, Href: productPath(key), StoreName: brand.Name,
		Purchase: VerifiedProductURL(brand, p.URL), Stale: p.ImportedAt.IsZero() || p.ImportedAt.After(now) || !now.Before(p.ImportedAt.Add(c.maxAge)),
		ShowPrice: amountPattern.MatchString(p.Price) && moneyCurrency.MatchString(p.Currency)}
	card.Stock, _ = stockStatus(p.Availability)
	if image := httpsLink(p.ImageURL); image != nil {
		card.Image = image.String()
	}
	return card
}

func (c catalogWeb) cards(items []CatalogItem, now time.Time, selectVariant bool) []catalogCard {
	out := make([]catalogCard, 0, len(items))
	for _, item := range items {
		if _, ok := c.stores[item.Key.Store]; !ok {
			continue
		}
		card := c.card(item.Product, item.Key, now)
		if selectVariant && item.Key.Grouped {
			card.Href = variantPath(card.Href, card.ID, 1)
		}
		out = append(out, card)
	}
	return out
}

func (c catalogWeb) activeSlugs() []string {
	slugs := make([]string, 0, len(c.stores))
	for slug := range c.stores {
		slugs = append(slugs, slug)
	}
	slices.Sort(slugs)
	return slugs
}

func (c catalogWeb) preview(ctx context.Context, query BrowseQuery) []catalogCard {
	if c.source == nil {
		return nil
	}
	query.Stores = c.activeSlugs()
	items, err := c.source.Browse(ctx, query)
	if err != nil {
		log.Print("portal catalog preview unavailable")
		return nil
	}
	return c.cards(items, time.Now(), false)
}

func variantPath(base, variant string, page int) string {
	query := url.Values{}
	if variant != "" {
		query.Set("variant", encodeProductID(variant))
	}
	if page > 1 {
		query.Set("page", strconv.Itoa(page))
	}
	if len(query) == 0 {
		return base
	}
	return base + "?" + query.Encode()
}

func queryPage(value string, maximum int) (int, error) {
	if value == "" {
		return 1, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > maximum {
		return 0, errors.New("page is outside the supported range")
	}
	return n, nil
}

func priceBound(value string) (*float64, error) {
	if value == "" {
		return nil, nil
	}
	cost, err := strconv.ParseFloat(value, 64)
	if len(value) > 24 || !amountPattern.MatchString(value) || err != nil || math.IsInf(cost, 0) {
		return nil, errors.New("enter a nonnegative decimal price")
	}
	return &cost, nil
}

func (c catalogWeb) list(r *http.Request, store Store, action string) (catalogListing, error) {
	values := r.URL.Query()
	q := BrowseQuery{Store: store.Slug, Search: strings.TrimSpace(values.Get("q")), Category: values.Get("category"),
		Currency: values.Get("currency"), Sort: values.Get("sort"), Limit: productPageSize + 1, Stores: c.activeSlugs()}
	if store.Slug == "" {
		q.Store = values.Get("brand")
	}
	list := catalogListing{Query: q, Action: action, Min: values.Get("min"), Max: values.Get("max"), Page: 1}
	if c.source != nil {
		facets, err := c.source.Facets(r.Context(), store.Slug)
		if err != nil {
			return list, err
		}
		list.Facets = facets
	}
	var err error
	switch {
	case len(q.Search) > 160 || len(q.Category) > 512:
		list.Error = "Search text or category is too long."
	case q.Store != "" && c.stores[q.Store].Slug == "":
		list.Error = "Choose a brand from the list."
	case q.Sort != "" && !slices.Contains([]string{"title", "recent", "price-asc", "price-desc"}, q.Sort):
		list.Error = "Choose a sort order from the list."
	case q.Currency != "" && !moneyCurrency.MatchString(q.Currency):
		list.Error = "Choose a currency from the list."
	case q.Currency == "" && (list.Min != "" || list.Max != "" || strings.HasPrefix(q.Sort, "price-")):
		list.Error = "Choose a currency to filter or sort by price."
	}
	if list.Error != "" {
		return list, nil
	}
	if q.Category != "" && !slices.Contains(list.Facets.Categories, q.Category) {
		list.Facets.Categories = append(list.Facets.Categories, q.Category)
	}
	if q.Currency != "" && !slices.Contains(list.Facets.Currencies, q.Currency) {
		list.Facets.Currencies = append(list.Facets.Currencies, q.Currency)
	}
	list.Page, err = queryPage(values.Get("page"), maxBrowsePage)
	if err != nil {
		list.Error = "That page number is unavailable."
		return list, nil
	}
	q.MinPrice, err = priceBound(list.Min)
	if err == nil {
		q.MaxPrice, err = priceBound(list.Max)
	}
	if err != nil || (q.MinPrice != nil && q.MaxPrice != nil && *q.MinPrice > *q.MaxPrice) {
		list.Error = "Enter a valid price range."
		return list, nil
	}
	if c.source == nil {
		return list, nil
	}
	q.Offset = (list.Page - 1) * productPageSize
	items, err := c.source.Browse(r.Context(), q)
	if err != nil {
		return list, err
	}
	pageURL := func(p int) string {
		query := url.Values{}
		for _, key := range []string{"q", "brand", "category", "currency", "sort", "min", "max"} {
			if value := values.Get(key); value != "" {
				query.Set(key, value)
			}
		}
		if p > 1 {
			query.Set("page", strconv.Itoa(p))
		}
		if len(query) == 0 {
			return action
		}
		return action + "?" + query.Encode()
	}
	if len(items) > productPageSize {
		items = items[:productPageSize]
		if list.Page < maxBrowsePage {
			list.Next = pageURL(list.Page + 1)
		}
	}
	if list.Page > 1 {
		list.Previous = pageURL(list.Page - 1)
	}
	list.Cards = c.cards(items, time.Now(), q.Search != "" || q.Category != "" || q.Currency != "")
	return list, nil
}

func (c catalogWeb) detail(r *http.Request, key ProductKey, variant string, pageNumber int) (catalogDetail, error) {
	var view catalogDetail
	if c.source == nil {
		return view, sql.ErrNoRows
	}
	snapshot, err := c.source.Detail(r.Context(), key, variant, productPageSize, (pageNumber-1)*productPageSize)
	if err != nil {
		return view, err
	}
	now := time.Now()
	view.Card = c.card(snapshot.Selected.Product, key, now)
	view.Colors = snapshot.Colors
	base := productPath(key)
	for _, product := range snapshot.Variants {
		card := c.card(product, key, now)
		card.Href = variantPath(base, product.ID, pageNumber)
		label := strings.TrimSpace(strings.Join(slices.DeleteFunc([]string{card.Color, card.Size}, func(s string) bool { return s == "" }), " · "))
		if label == "" {
			label = card.ID
		}
		view.Variants = append(view.Variants, variantView{card, label, card.ID == view.Card.ID})
	}
	if pageNumber > 1 {
		view.Previous = variantPath(base, variant, pageNumber-1)
	}
	if snapshot.More && pageNumber < maxVariantPage {
		view.Next = variantPath(base, variant, pageNumber+1)
	}
	brand := c.stores[key.Store]
	view.Breadcrumbs = []link{{"/", "Home"}, {"/products", "Products"}, {brandProducts(brand), brand.Name}, {base, view.Card.Title}}
	items, err := c.source.Browse(r.Context(), BrowseQuery{Store: key.Store, Category: view.Card.GoogleProductCategory, Limit: 5})
	if err != nil {
		log.Print("related portal products unavailable")
		return view, nil
	}
	items = slices.DeleteFunc(items, func(item CatalogItem) bool { return item.Key == key })
	view.Related = c.cards(items[:min(4, len(items))], now, false)
	return view, nil
}

func (c catalogWeb) productSchema(detail catalogDetail, store Store) map[string]any {
	card := detail.Card
	canonical := c.origin + card.Href
	product := map[string]any{
		"@type": "Product", "name": card.Title, "description": card.Description,
		"sku": card.ID, "url": canonical, "brand": map[string]string{"@type": "Brand", "name": store.Name},
	}
	if card.GoogleProductCategory != "" {
		product["category"] = card.GoogleProductCategory
	}
	if card.Image != "" {
		product["image"] = card.Image
	}
	if card.Color != "" {
		product["color"] = card.Color
	}
	if card.Size != "" {
		product["size"] = card.Size
	}
	_, availability := stockStatus(card.Availability)
	if card.Purchase != "" && !card.Stale && card.ShowPrice && availability != "" {
		product["offers"] = map[string]any{
			"@type": "Offer", "url": card.Purchase, "price": card.Price, "priceCurrency": card.Currency,
			"availability": "https://schema.org/" + availability,
			"seller":       map[string]string{"@type": "Organization", "name": store.Seller},
		}
	}
	crumbs := make([]map[string]any, 0, len(detail.Breadcrumbs))
	for i, crumb := range detail.Breadcrumbs {
		crumbs = append(crumbs, map[string]any{"@type": "ListItem", "position": i + 1, "name": crumb.Label, "item": c.origin + crumb.Path})
	}
	return map[string]any{"@context": "https://schema.org", "@graph": []any{product,
		map[string]any{"@type": "BreadcrumbList", "itemListElement": crumbs}}}
}

func metadataDescription(text string) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) > 160 {
		return string(runes[:159]) + "…"
	}
	return string(runes)
}

func (c catalogWeb) routes(mux *http.ServeMux, newView func(page, Store) pageView, render func(http.ResponseWriter, *http.Request, pageView)) {
	list := func(w http.ResponseWriter, r *http.Request, store Store) {
		p := page{"catalog", "/products", "All products", "Browse apparel and merchandise from Ploos Commerce specialty brands."}
		if store.Slug != "" {
			p.Path, p.Title, p.Description = brandProducts(store), store.Name+" products", store.Description
		}
		view := newView(p, store)
		listing, err := c.list(r, store, p.Path)
		if err != nil {
			log.Print("portal product listings unavailable")
			http.Error(w, "Product catalog temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		view.Listing = listing
		view.NoIndex = len(listing.Cards) == 0 || r.URL.Query().Has("q") || r.URL.Query().Has("brand") ||
			r.URL.Query().Has("category") || r.URL.Query().Has("currency") || r.URL.Query().Has("min") ||
			r.URL.Query().Has("max") || r.URL.Query().Has("sort")
		if !view.NoIndex && listing.Page > 1 {
			view.Canonical += "?page=" + strconv.Itoa(listing.Page)
		}
		render(w, r, view)
	}
	mux.HandleFunc("GET /api/v1/editorial/products", c.editorialProducts)
	mux.HandleFunc("GET /products", func(w http.ResponseWriter, r *http.Request) { list(w, r, Store{}) })
	mux.HandleFunc("GET /stores/{store}/products", func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("store")
		var store Store
		for _, candidate := range c.stores {
			if candidate.PublicSlug == slug {
				store = candidate
				break
			}
		}
		if store.Slug == "" && c.stores[slug].Slug != "" {
			path := brandProducts(c.stores[slug])
			if r.URL.RawQuery != "" {
				path += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, path, http.StatusMovedPermanently)
			return
		}
		if store.Slug == "" {
			http.NotFound(w, r)
			return
		}
		list(w, r, store)
	})
	mux.HandleFunc("GET /products/{store}/{key}", func(w http.ResponseWriter, r *http.Request) {
		store, ok := c.stores[r.PathValue("store")]
		token := r.PathValue("key")
		if !ok || !(strings.HasPrefix(token, "g-") || strings.HasPrefix(token, "p-")) {
			http.NotFound(w, r)
			return
		}
		id, ok := decodeProductID(token[2:])
		if !ok {
			http.NotFound(w, r)
			return
		}
		var variant string
		if raw := r.URL.Query().Get("variant"); raw != "" {
			variant, ok = decodeProductID(raw)
			if !ok {
				http.NotFound(w, r)
				return
			}
		}
		n, err := queryPage(r.URL.Query().Get("page"), maxVariantPage)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		key := ProductKey{Store: store.Slug, ID: id, Grouped: token[0] == 'g'}
		detail, err := c.detail(r, key, variant, n)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && n > 1 && len(detail.Variants) == 0) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			log.Printf("portal product detail unavailable: %v", err)
			http.Error(w, "Product catalog temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		p := page{"detail", productPath(key), detail.Card.Title, metadataDescription(detail.Card.Description)}
		view := newView(p, store)
		view.Detail = detail
		view.NoIndex = r.URL.Query().Has("variant") || r.URL.Query().Has("page")
		view.Schema = c.productSchema(detail, store)
		render(w, r, view)
	})
	c.sitemapRoutes(mux)
}

func (c catalogWeb) home(ctx context.Context, view *pageView) {
	view.Featured = c.featured(ctx, 4)
	view.Recent = c.preview(ctx, BrowseQuery{Sort: "recent", Limit: 4})
	if c.source == nil {
		view.FeaturedBrands = view.Stores[:min(3, len(view.Stores))]
		return
	}
	if snapshots, err := c.source.Summaries(ctx); err == nil {
		slices.SortStableFunc(snapshots, func(a, b CatalogSummary) int { return b.ImportedAt.Compare(a.ImportedAt) })
		for _, snapshot := range snapshots {
			if store, ok := c.stores[snapshot.StoreSlug]; ok && snapshot.Count > 0 {
				view.FeaturedBrands = append(view.FeaturedBrands, store)
			}
			if len(view.FeaturedBrands) == 3 {
				break
			}
		}
	}
	if len(view.FeaturedBrands) == 0 {
		view.FeaturedBrands = view.Stores[:min(3, len(view.Stores))]
	}
	facets, err := c.source.Facets(ctx, "")
	if err == nil {
		for _, category := range facets.Categories[:min(8, len(facets.Categories))] {
			view.CategoryLinks = append(view.CategoryLinks, link{"/products?category=" + url.QueryEscape(category), category})
		}
	}
}

// CatalogMaxAge returns the configured limit for displaying current catalog data.
func CatalogMaxAge(getenv func(string) string) (time.Duration, error) {
	raw := getenv("PORTAL_CATALOG_MAX_AGE")
	if raw == "" {
		return 48 * time.Hour, nil
	}
	age, err := time.ParseDuration(raw)
	if err != nil || age <= 0 {
		return 0, fmt.Errorf("PORTAL_CATALOG_MAX_AGE must be a positive duration")
	}
	return age, nil
}

func (c catalogWeb) featured(ctx context.Context, limit int) []catalogCard {
	if c.source == nil {
		return nil
	}
	if source, ok := c.source.(interface {
		FeaturedProducts(context.Context, int) ([]CatalogItem, error)
	}); ok {
		items, err := source.FeaturedProducts(ctx, 100)
		if err == nil {
			cards := c.cards(items, time.Now(), false)
			if len(cards) > 0 {
				return cards[:min(len(cards), limit)]
			}
		}
	}
	var candidates []catalogCard
	for _, store := range c.activeSlugs() {
		candidates = append(candidates, c.preview(ctx, BrowseQuery{Store: store, Limit: 8})...)
	}
	var selected []catalogCard
	stores, types := map[string]bool{}, map[string]bool{}
	for len(selected) < limit && len(candidates) != 0 {
		best, score := 0, -1
		for i, candidate := range candidates {
			weight := 0
			if !stores[candidate.StoreSlug] {
				weight += 2
			}
			if candidate.GoogleProductCategory != "" && !types[candidate.GoogleProductCategory] {
				weight++
			}
			if weight > score {
				best, score = i, weight
			}
		}
		chosen := candidates[best]
		stores[chosen.StoreSlug], types[chosen.GoogleProductCategory] = true, true
		selected = append(selected, chosen)
		candidates = slices.Delete(candidates, best, best+1)
	}
	return selected
}
