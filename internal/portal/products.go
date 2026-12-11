package portal

import (
	"context"
	"io"
	"time"
)

// Product represents one purchasable listing or variant from a verified store.
// Price is a decimal string to retain the exact value supplied by the feed.
type Product struct {
	StoreSlug             string    `json:"store"`
	ID                    string    `json:"id"`
	ItemGroupID           string    `json:"item_group_id,omitempty"`
	Title                 string    `json:"title"`
	Description           string    `json:"description"`
	URL                   string    `json:"url"`
	ImageURL              string    `json:"image_url"`
	Availability          string    `json:"availability"`
	Price                 string    `json:"price"`
	Currency              string    `json:"currency"`
	GoogleProductCategory string    `json:"google_product_category,omitempty"`
	Color                 string    `json:"color,omitempty"`
	Size                  string    `json:"size,omitempty"`
	Gender                string    `json:"gender,omitempty"`
	AgeGroup              string    `json:"age_group,omitempty"`
	GTIN                  string    `json:"gtin,omitempty"`
	MPN                   string    `json:"mpn,omitempty"`
	IdentifierExists      string    `json:"identifier_exists,omitempty"`
	AvailabilityDate      string    `json:"availability_date,omitempty"`
	Condition             string    `json:"condition,omitempty"`
	ImportedAt            time.Time `json:"imported_at"`
}

// FeedDecoder adapts a verified Spreadshop XML format to the portal catalog.
// The caller owns retrieval, response size limits and freshness checks.
type FeedDecoder interface {
	DecodeXML(source io.Reader, store Store) ([]Product, error)
}

// Catalog returns validated listings from a successfully imported snapshot.
// An empty store slug requests listings across all stores.
type Catalog interface {
	Products(ctx context.Context, storeSlug string) ([]Product, error)
}

// CatalogSummary describes a successfully imported store snapshot.
type CatalogSummary struct {
	StoreSlug  string    `json:"store"`
	Count      int       `json:"product_count"`
	GroupCount int       `json:"item_group_count"`
	ImportedAt time.Time `json:"imported_at"`
}

type CatalogSummaries interface {
	Summaries(ctx context.Context) ([]CatalogSummary, error)
}

// ProductKey identifies an item group or an ungrouped product within a store.
type ProductKey struct {
	Store, ID string
	Grouped   bool
}

type CatalogItem struct {
	Key                    ProductKey
	Product                Product
	Hidden                 bool
	Featured, VariantCount int
}

type BrowseQuery struct {
	Store, Search, Category, Currency, Sort   string
	Group, Availability, Visibility, Featured string
	Stores                                    []string
	Admin                                     bool
	MinPrice, MaxPrice                        *float64
	Limit, Offset                             int
}

type ProductPage struct {
	Selected CatalogItem
	Variants []Product
	Colors   []string
	More     bool
}

type CatalogFacets struct {
	Categories, Currencies []string
}

// ProductCatalog provides bounded, grouped views of imported snapshots.
type ProductCatalog interface {
	CatalogSummaries
	Browse(context.Context, BrowseQuery) ([]CatalogItem, error)
	Facets(context.Context, string) (CatalogFacets, error)
	Detail(context.Context, ProductKey, string, int, int) (ProductPage, error)
	ProductKeys(context.Context, int, int) ([]ProductKey, error)
	ProductGroupCount(context.Context) (int, error)
}

// GroupKey preserves the distinction between source item groups and standalone entries.
func (p Product) GroupKey() ProductKey {
	if p.ItemGroupID != "" {
		return ProductKey{Store: p.StoreSlug, ID: p.ItemGroupID, Grouped: true}
	}
	return ProductKey{Store: p.StoreSlug, ID: p.ID}
}

// ManagedCollection contains references to store-scoped catalog groups.
type ManagedCollection struct {
	Slug, Name, Description, Cover string
	Published                      bool
	Brands                         []string
	Products                       []ProductKey
}

type CollectionCatalog interface {
	ManagedCollections(context.Context) ([]ManagedCollection, error)
	ManagedCollection(context.Context, string) (ManagedCollection, error)
}
