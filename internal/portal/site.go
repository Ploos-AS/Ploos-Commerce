package portal

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"time"
)

//go:embed page.html catalog.html site.css
var resources embed.FS

type link struct{ Path, Label string }
type collection struct {
	Name   string
	ID     string
	Stores []Store
}

type page struct {
	Kind, Path, Title, Description string
}

var pages = []page{
	{"home", "/", "Specialty merchandise", "Discover specialty merchandise and original designs from Ploos Commerce, a business of Ploos AS."},
	{"stores", "/stores", "Our Stores", "Explore specialty stores from Ploos Commerce."},
	{"collections", "/collections", "Collections", "Explore Ploos Commerce stores by theme."},
	{"about", "/about", "About Ploos Commerce", "Meet the Ploos AS business behind our specialty merchandise stores."},
	{"shopping", "/shopping-and-delivery", "Shopping and Delivery", "Find out where to order and how to check delivery information."},
	{"purchase", "/how-purchasing-works", "How Purchasing Works", "Learn who sells your order and where checkout takes place."},
	{"returns", "/returns-and-refunds", "Returns and Refunds", "Find the returns information and support for your Spreadshop order."},
	{"contact", "/contact", "Contact", "Find help with a Spreadshop order or contact Ploos Commerce."},
	{"privacy", "/privacy", "Privacy Policy", "Learn how this portal and the shops you visit handle information."},
	{"terms", "/terms", "Terms of Use", "Read the portal terms and find the applicable seller’s purchase terms."},
}

type productView struct {
	Product
	StoreName string
}

type pageView struct {
	page
	Lang, Canonical, Logo, Email, Google, Pinterest string
	Navigation, Footer                              []link
	Stores                                          []Store
	Store                                           Store
	Collections                                     []collection
	Managed                                         []ManagedCollection
	ManagedCollection                               *ManagedCollection
	Products                                        []productView
	Schema                                          map[string]any
	Summaries                                       []CatalogSummary
	StoreNames                                      map[string]string
	Company                                         companyInformation
	PrivacyEmail, LogRetention, Microsoft, Meta     string
	Listing                                         catalogListing
	Detail                                          catalogDetail
	Featured, Recent, StorePreview                  []catalogCard
	FeaturedBrands                                  []Store
	CategoryLinks                                   []link
	NoIndex                                         bool
}

func storePath(s Store) string { return "/stores/" + firstSetting(s.PublicSlug, s.Slug) }

// New builds the public HTTP handler. A nil catalog leaves product listings disabled.
func New(getenv func(string) string, assets fs.FS, catalog Catalog) (http.Handler, error) {
	return newHandler(getenv, assets, catalog, nil, nil)
}

// NewWithSummaries exposes catalog freshness without loading every product.
func NewWithSummaries(getenv func(string) string, assets fs.FS, summaries CatalogSummaries) (http.Handler, error) {
	return newHandler(getenv, assets, nil, summaries, nil)
}

// NewWithProductCatalog serves the public catalog with bounded snapshot queries.
func NewWithProductCatalog(getenv func(string) string, assets fs.FS, catalog ProductCatalog) (http.Handler, error) {
	return newHandler(getenv, assets, nil, catalog, catalog)
}

func newHandler(getenv func(string) string, assets fs.FS, catalog Catalog, summaries CatalogSummaries, products ProductCatalog) (http.Handler, error) {
	cfg, err := loadConfig(getenv)
	if err != nil {
		return nil, err
	}
	logo, err := fs.ReadFile(assets, "branding/ploos-commerce.png")
	if err != nil {
		return nil, fmt.Errorf("load portal logo: %w", err)
	}
	tpl, err := template.ParseFS(resources, "page.html", "catalog.html")
	if err != nil {
		return nil, err
	}
	css, err := resources.ReadFile("site.css")
	if err != nil {
		return nil, err
	}
	const logoPath = "/assets/branding/ploos-commerce.png"
	mux := http.NewServeMux()
	static := func(path, contentType string, data []byte) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", contentType)
			http.ServeContent(w, r, path, time.Time{}, bytes.NewReader(data))
		})
	}
	static(logoPath, "image/png", logo)
	static("/assets/site.css", "text/css; charset=utf-8", css)
	static("/healthz", "text/plain; charset=utf-8", []byte("ok\n"))
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if summaries != nil {
			ctx, cancel := context.WithTimeout(r.Context(), time.Second)
			defer cancel()
			if _, err := summaries.Summaries(ctx); err != nil {
				http.Error(w, "Catalog unavailable", http.StatusServiceUnavailable)
				return
			}
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if r.Method != http.MethodHead {
			w.Write([]byte("ready\n"))
		}
	})
	static("/robots.txt", "text/plain; charset=utf-8", []byte("User-agent: *\nAllow: /\nDisallow: /healthz\nDisallow: /readyz\nSitemap: "+cfg.Origin+"/sitemap.xml\nSitemap: "+cfg.Origin+"/sitemaps/products.xml\n"))

	age, err := CatalogMaxAge(getenv)
	if err != nil {
		return nil, err
	}
	web := catalogWeb{source: products, origin: cfg.Origin, maxAge: age, stores: make(map[string]Store, len(cfg.stores))}
	storeNames := make(map[string]string, len(cfg.stores))
	for _, s := range cfg.stores {
		storeNames[s.Slug] = s.Name
		web.stores[s.Slug] = s
	}

	var groups []collection
	for i, name := range collectionNames {
		group := collection{Name: name, ID: fmt.Sprintf("theme-%d", i+1)}
		for _, s := range cfg.stores {
			if s.Group == name {
				group.Stores = append(group.Stores, s)
			}
		}
		groups = append(groups, group)
	}

	newView := func(p page, s Store) pageView {
		view := pageView{
			page: p, Lang: "en", Canonical: cfg.Origin + p.Path, Logo: cfg.Origin + logoPath,
			Email: cfg.Email, Google: cfg.Google, Pinterest: cfg.Pinterest,
			Microsoft: cfg.Microsoft, Meta: cfg.Meta, Company: company(cfg.SiteSettings),
			LogRetention: cfg.LogRetention,
			Navigation:   []link{{"/products", "Products"}, {"/stores", "Our Stores"}, {"/collections", "Collections"}, {"/about", "About"}},
			Footer:       []link{{"/about", "About"}, {"/how-purchasing-works", "How Purchasing Works"}, {"/shopping-and-delivery", "Shipping and Delivery"}, {"/returns-and-refunds", "Returns and Refunds"}, {"/contact", "Contact"}, {"/terms", "Terms of Use"}, {"/privacy", "Privacy Policy"}},
			Store:        s, Stores: cfg.stores, Collections: groups, Schema: structuredData(cfg, p, s, logoPath),
		}
		if cfg.PrivacyEmailExplicit {
			view.PrivacyEmail = cfg.PrivacyEmail
		}
		return view
	}
	render := func(w http.ResponseWriter, r *http.Request, view pageView) {
		var output bytes.Buffer
		if err := tpl.ExecuteTemplate(&output, "page.html", view); err != nil {
			log.Printf("render portal page: %v", err)
			http.Error(w, "Page unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method != http.MethodHead {
			w.Write(output.Bytes())
		}
	}
	web.routes(mux, newView, render)
	locations := []location{{cfg.Origin + "/products"}}
	register := func(p page, s Store) {
		locations = append(locations, location{cfg.Origin + p.Path})
		path := p.Path
		if path == "/" {
			path = "/{$}"
		}
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			view := newView(p, s)
			switch p.Kind {
			case "home":
				web.home(r.Context(), &view)
			case "collections":
				if managed, ok := products.(CollectionCatalog); ok {
					view.Managed, _ = managed.ManagedCollections(r.Context())
				}
			case "store":
				view.StorePreview = web.preview(r.Context(), BrowseQuery{Store: s.Slug, Limit: 4})
			}
			if summaries != nil && (p.Kind == "store" || p.Kind == "stores") {
				snapshots, err := summaries.Summaries(r.Context())
				if err != nil {
					log.Print("portal catalog summaries unavailable")
				} else {
					view.StoreNames = storeNames
					for _, snapshot := range snapshots {
						if _, ok := storeNames[snapshot.StoreSlug]; ok && (s.Slug == "" || s.Slug == snapshot.StoreSlug) {
							view.Summaries = append(view.Summaries, snapshot)
						}
					}
				}
			}
			if catalog != nil && (p.Kind == "collections" || p.Kind == "store") {
				products, err := catalog.Products(r.Context(), s.Slug)
				if err != nil {
					log.Print("portal catalog unavailable")
				} else {
					for _, product := range products {
						name, ok := storeNames[product.StoreSlug]
						if ok && (s.Slug == "" || product.StoreSlug == s.Slug) {
							view.Products = append(view.Products, productView{Product: product, StoreName: name})
						}
					}
				}
			}
			render(w, r, view)
		})
	}
	for _, p := range pages {
		register(p, Store{})
	}
	for _, s := range cfg.stores {
		register(page{"store", storePath(s), s.Name, s.Description}, s)
		if s.PublicSlug != s.Slug {
			mux.HandleFunc("GET /stores/"+s.Slug, func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, storePath(s), http.StatusMovedPermanently)
			})
		}
	}
	if managed, ok := products.(CollectionCatalog); ok {
		mux.HandleFunc("GET /collections/{slug}", func(w http.ResponseWriter, r *http.Request) {
			collection, err := managed.ManagedCollection(r.Context(), r.PathValue("slug"))
			if errors.Is(err, sql.ErrNoRows) {
				http.NotFound(w, r)
				return
			}
			if err != nil {
				http.Error(w, "Collection unavailable", http.StatusServiceUnavailable)
				return
			}
			view := newView(page{"managed-collection", "/collections/" + collection.Slug, collection.Name, collection.Description}, Store{})
			view.ManagedCollection = &collection
			seen := map[string]bool{}
			for _, key := range collection.Products {
				if _, active := web.stores[key.Store]; !active {
					continue
				}
				if item, err := products.Detail(r.Context(), key, "", 1, 0); err == nil {
					card := web.card(item.Selected.Product, key, time.Now())
					view.StorePreview = append(view.StorePreview, card)
					seen[card.Href] = true
				}
			}
			for _, slug := range collection.Brands {
				for _, card := range web.preview(r.Context(), BrowseQuery{Store: slug, Limit: 4}) {
					if !seen[card.Href] {
						view.StorePreview = append(view.StorePreview, card)
						seen[card.Href] = true
					}
				}
			}
			render(w, r, view)
		})
	}
	sitemap, err := xml.Marshal(urlSet{XMLNS: sitemapNamespace, URLs: locations})
	if err != nil {
		return nil, err
	}
	static("/sitemap.xml", "application/xml; charset=utf-8", append([]byte(xml.Header), sitemap...))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		mux.ServeHTTP(w, r)
	}), nil
}

type location struct {
	URL string `xml:"loc"`
}

type urlSet struct {
	XMLName xml.Name   `xml:"urlset"`
	XMLNS   string     `xml:"xmlns,attr"`
	URLs    []location `xml:"url"`
}

func structuredData(cfg config, p page, store Store, logoPath string) map[string]any {
	orgID := cfg.Origin + "/#organization"
	identity := company(cfg.SiteSettings)
	org := map[string]any{"@type": "Organization", "@id": orgID, "name": identity.TradingName, "url": cfg.Origin + "/", "logo": cfg.Origin + logoPath, "parentOrganization": map[string]any{"@type": "Organization", "name": identity.Name, "identifier": identity.Number, "address": map[string]string{"@type": "PostalAddress", "streetAddress": identity.Address, "addressCountry": identity.Country}, "url": identity.Website, "sameAs": identity.Register}}
	site := map[string]any{"@type": "WebSite", "@id": cfg.Origin + "/#website", "name": "Ploos Commerce", "url": cfg.Origin + "/", "publisher": map[string]string{"@id": orgID}, "inLanguage": "en"}
	graph := []any{org, site}
	if p.Kind == "stores" {
		items := make([]map[string]any, 0, len(cfg.stores))
		for i, s := range cfg.stores {
			items = append(items, map[string]any{"@type": "ListItem", "position": i + 1, "name": s.Name, "url": cfg.Origin + storePath(s)})
		}
		graph = append(graph, map[string]any{"@type": "ItemList", "name": p.Title, "itemListElement": items})
	}
	if p.Kind == "store" {
		brand := map[string]string{"@type": "Brand", "name": store.Name, "description": store.Description, "url": cfg.Origin + p.Path}
		if store.LogoURL != "" {
			brand["logo"] = store.LogoURL
		}
		if store.ShopURL != "" {
			brand["sameAs"] = store.ShopURL
		}
		graph = append(graph, brand)
	}
	return map[string]any{"@context": "https://schema.org", "@graph": graph}
}
