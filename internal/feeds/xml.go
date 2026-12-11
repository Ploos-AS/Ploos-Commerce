package feeds

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/text/currency"

	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

const googleNS = "http://base.google.com/ns/1.0"

var pricePattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

// Decoder reads Google Merchant RSS one item at a time.
type Decoder struct {
	MaxProducts int
}

var _ portal.FeedDecoder = Decoder{}

func (d Decoder) DecodeXML(source io.Reader, store portal.Store) ([]portal.Product, error) {
	decoder := xml.NewDecoder(source)
	var products []portal.Product
	seen := make(map[string]bool)
	var stack []xml.Name
	var root, channel bool
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch node := token.(type) {
		case xml.StartElement:
			switch len(stack) {
			case 0:
				if root || node.Name != (xml.Name{Local: "rss"}) {
					return nil, errors.New("expected a single RSS root element")
				}
				root = true
			case 1:
				if node.Name == (xml.Name{Local: "channel"}) {
					if channel {
						return nil, errors.New("multiple RSS channels")
					}
					channel = true
				}
			case 2:
				if stack[1] == (xml.Name{Local: "channel"}) && node.Name == (xml.Name{Local: "item"}) {
					if d.MaxProducts > 0 && len(products) >= d.MaxProducts {
						return nil, errors.New("product count exceeds configured limit")
					}
					product, err := decodeItem(decoder, node, store.Slug)
					if err != nil {
						return nil, fmt.Errorf("item %d: %w", len(products)+1, err)
					}
					if seen[product.ID] {
						return nil, fmt.Errorf("item %d: duplicate product ID", len(products)+1)
					}
					seen[product.ID] = true
					products = append(products, product)
					continue
				}
			}
			if len(stack) >= 32 {
				return nil, errors.New("RSS nesting exceeds limit")
			}
			stack = append(stack, node.Name)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) == 0 && strings.TrimSpace(string(node)) != "" {
				return nil, errors.New("unexpected text outside RSS document")
			}
		case xml.Directive:
			return nil, errors.New("XML directives are not supported")
		}
	}
	if !channel || len(products) == 0 {
		return nil, errors.New("feed contains no products")
	}
	return products, nil
}

func decodeItem(decoder *xml.Decoder, item xml.StartElement, store string) (portal.Product, error) {
	product := portal.Product{StoreSlug: store}
	var price string
	fields := map[string]*string{
		"id": &product.ID, "item_group_id": &product.ItemGroupID, "title": &product.Title,
		"description": &product.Description, "link": &product.URL, "image_link": &product.ImageURL,
		"availability": &product.Availability, "price": &price, "google_product_category": &product.GoogleProductCategory,
		"color": &product.Color, "size": &product.Size, "gender": &product.Gender,
		"age_group": &product.AgeGroup, "condition": &product.Condition,
		"gtin": &product.GTIN, "mpn": &product.MPN, "identifier_exists": &product.IdentifierExists,
		"availability_date": &product.AvailabilityDate,
	}
	values := make(map[string]bool)
	for {
		token, err := decoder.Token()
		if err != nil {
			return product, err
		}
		switch node := token.(type) {
		case xml.EndElement:
			if node.Name == item.Name {
				return product, validateProduct(product, price)
			}
		case xml.StartElement:
			field := fields[node.Name.Local]
			rss := node.Name.Space == "" && (node.Name.Local == "title" || node.Name.Local == "description" || node.Name.Local == "link")
			if field == nil || (!rss && node.Name.Space != googleNS) {
				if err := decoder.Skip(); err != nil {
					return product, err
				}
				continue
			}
			if values[node.Name.Local] {
				return product, fmt.Errorf("duplicate %s field", node.Name.Local)
			}
			values[node.Name.Local] = true
			if err := decoder.DecodeElement(field, &node); err != nil {
				return product, err
			}
			*field = strings.TrimSpace(*field)
			if node.Name.Local == "price" {
				parts := strings.Fields(price)
				if len(parts) == 2 {
					product.Price, product.Currency = parts[0], parts[1]
				}
			}
		case xml.Directive:
			return product, errors.New("XML directives are not supported")
		}
	}
}

func validateProduct(p portal.Product, price string) error {
	for _, field := range []struct{ name, value string }{
		{"id", p.ID}, {"title", p.Title}, {"description", p.Description}, {"link", p.URL},
		{"availability", p.Availability}, {"price", price},
	} {
		if field.value == "" {
			return fmt.Errorf("missing %s", field.name)
		}
	}
	if _, err := currency.ParseISO(p.Currency); err != nil || p.Currency == "XXX" || !pricePattern.MatchString(p.Price) || !currencyPattern.MatchString(p.Currency) {
		return errors.New("invalid price or currency")
	}
	urls := []string{p.URL}
	if p.ImageURL != "" {
		urls = append(urls, p.ImageURL)
	}
	for _, value := range urls {
		u, err := url.Parse(value)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
			return errors.New("invalid product or image URL")
		}
	}
	switch p.Availability {
	case "in stock", "out of stock", "preorder", "backorder", "in_stock", "out_of_stock":
		return nil
	default:
		return errors.New("unsupported availability")
	}
}
