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
