package portal

import (
	"context"
	"io"
)

// Product represents one purchasable listing or variant from a verified store.
// Price is a decimal string to retain the exact value supplied by the feed.
type Product struct {
	ID, StoreSlug, Title, ImageURL, URL string
	Price, Currency, Availability       string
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
