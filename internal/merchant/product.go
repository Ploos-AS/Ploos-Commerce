package merchant

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

type item struct {
	ID               string    `json:"id"`
	GroupID          string    `json:"item_group_id,omitempty"`
	Store            string    `json:"store"`
	Title            string    `json:"title"`
	Description      string    `json:"description"`
	Link             string    `json:"link"`
	Image            string    `json:"image_link"`
	Price            string    `json:"price"`
	Currency         string    `json:"currency"`
	Availability     string    `json:"availability"`
	AvailabilityDate string    `json:"availability_date,omitempty"`
	Condition        string    `json:"condition,omitempty"`
	Brand            string    `json:"brand"`
	Seller           string    `json:"seller"`
	Terms            string    `json:"seller_terms_url"`
	Category         string    `json:"google_product_category,omitempty"`
	ProductType      string    `json:"product_type,omitempty"`
	Color            string    `json:"color,omitempty"`
	Size             string    `json:"size,omitempty"`
	Gender           string    `json:"gender,omitempty"`
	AgeGroup         string    `json:"age_group,omitempty"`
	GTIN             string    `json:"gtin,omitempty"`
	MPN              string    `json:"mpn,omitempty"`
	IdentifierExists string    `json:"identifier_exists,omitempty"`
	ImportedAt       time.Time `json:"imported_at"`
}

var decimalPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
var htmlPattern = regexp.MustCompile(`(?i)<(?:/?[a-z][^<>]*|![^<>]*)>`)

// Stable identifiers use a store and source-ID namespace, independent of feed,
// locale and platform. A separate group prefix prevents collisions with offers.
func merchantID(kind, store, source string) string {
	sum := sha256.Sum256([]byte("ploos-commerce\x00" + kind + "\x00" + store + "\x00" + source))
	return kind + "-" + hex.EncodeToString(sum[:24])
}

func positivePrice(value string) bool {
	return len(value) <= 30 && decimalPattern.MatchString(value) && strings.ContainsAny(value, "123456789")
}

func fixedPrice(value string, allowZero bool) (string, bool) {
	if len(value) > 20 || !decimalPattern.MatchString(value) || (!allowZero && !positivePrice(value)) {
		return "", false
	}
	whole, fraction, _ := strings.Cut(value, ".")
	n, err := strconv.ParseUint(whole, 10, 64)
	fraction = strings.TrimRight(fraction, "0")
	if err != nil || n > 10_000_000 || len(fraction) > 2 || (n == 10_000_000 && fraction != "") {
		return "", false
	}
	return fmt.Sprintf("%d.%s", n, (fraction + "00")[:2]), true
}

func validGTIN(gtin string) bool {
	if !slices.Contains([]int{8, 12, 13, 14}, len(gtin)) {
		return false
	}
	sum := 0
	for i, b := range []byte(gtin) {
		if b < '0' || b > '9' {
			return false
		}
		multiplier := 1
		if (len(gtin)-i)%2 == 0 {
			multiplier = 3
		}
		sum += int(b-'0') * multiplier
	}
	return sum%10 == 0 && strings.ContainsAny(gtin, "123456789")
}

func textField(value string, limit int) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > limit || htmlPattern.MatchString(value) {
		return false
	}
	for _, r := range value {
		if (r < 32 && r != '\t' && r != '\n' && r != '\r') || r == 0xfffe || r == 0xffff {
			return false
		}
	}
	return true
}

func stockValue(raw, platform string) (string, bool) {
	switch raw {
	case "in stock", "in_stock":
		if platform == "google" || platform == "json" {
			return "in_stock", true
		}
		return "in stock", true
	case "out of stock", "out_of_stock":
		if platform == "google" || platform == "json" {
			return "out_of_stock", true
		}
		return "out of stock", true
	case "preorder":
		return "preorder", platform != "meta"
	case "backorder":
		return "backorder", platform == "google" || platform == "json"
	}
	return "", false
}

func prepareItem(p portal.Product, d Definition, now time.Time, maxAge time.Duration) (item, string) {
	var out item
	brand, ok := d.stores[p.StoreSlug]
	if !ok {
		return out, "disabled_brand"
	}
	if p.ImportedAt.IsZero() || p.ImportedAt.After(now) || !now.Before(p.ImportedAt.Add(maxAge)) {
		return out, "stale"
	}
	if p.Currency != d.Currency {
		return out, "currency"
	}
	link := portal.VerifiedProductURL(brand.store, p.URL)
	target, shop := httpsURL(link), httpsURL(brand.store.ShopURL)
	linkLimit := 2000
	if d.Platform == "pinterest" {
		linkLimit = 511
	}
	if target == nil || len(link) > linkLimit ||
		(strings.TrimRight(target.Path, "/") == strings.TrimRight(shop.Path, "/") && target.RawQuery == shop.RawQuery) {
		return out, "purchase_url"
	}
	if httpsURL(p.ImageURL) == nil || len(p.ImageURL) > 2000 || (d.Platform == "pinterest" && strings.Contains(p.ImageURL, ",")) {
		return out, "image_url"
	}
	if !positivePrice(p.Price) {
		return out, "price"
	}
	price := p.Price
	if d.Platform == "microsoft" {
		price, ok = fixedPrice(price, false)
		if !ok {
			return out, "price"
		}
	}
	stock, ok := stockValue(p.Availability, d.Platform)
	if !ok {
		return out, "availability"
	}
	availabilityDate := ""
	if d.Platform == "google" && (stock == "preorder" || stock == "backorder") {
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04Z07:00", "2006-01-02T15:04-0700"} {
			if date, err := time.Parse(layout, p.AvailabilityDate); err == nil && !date.Before(now) && !date.After(now.AddDate(1, 0, 0)) {
				availabilityDate = date.UTC().Format("2006-01-02T15:04Z")
				break
			}
		}
		if availabilityDate == "" {
			return out, "availability_date"
		}
	}
	condition := p.Condition
	if (condition != "" || d.Platform == "meta" || d.Platform == "google" || d.Platform == "microsoft") &&
		!slices.Contains([]string{"new", "used", "refurbished"}, condition) {
		return out, "condition"
	}
	name := brand.Name
	if name == "" {
		name = brand.store.Name
	}
	mapping, mapped := brand.Categories[p.GoogleProductCategory]
	category := p.GoogleProductCategory
	if mapping.Google != "" {
		category = mapping.Google
	}
	titleLimit, descriptionLimit, variantLimit := 150, 5000, 100
	switch d.Platform {
	case "pinterest":
		titleLimit, descriptionLimit, variantLimit = 500, 10000, 30
	case "microsoft":
		descriptionLimit = 10000
	case "meta":
		titleLimit, descriptionLimit = 200, 9999
	}
	if p.ID == "" || strings.TrimSpace(p.Title) == "" || strings.TrimSpace(p.Description) == "" ||
		!textField(p.Title, titleLimit) || !textField(p.Description, descriptionLimit) ||
		!textField(name, 70) || !textField(category, 255) || !textField(mapping.ProductType, 750) ||
		!textField(p.Color, variantLimit) || !textField(p.Size, variantLimit) || !textField(p.MPN, 70) {
		return out, "invalid_fields"
	}
	if (p.Gender != "" && !slices.Contains([]string{"male", "female", "unisex"}, p.Gender)) ||
		(p.AgeGroup != "" && !slices.Contains([]string{"newborn", "infant", "toddler", "kids", "adult"}, p.AgeGroup)) {
		return out, "invalid_variant_attributes"
	}
	apparel := mapping.Apparel || category == "166" || strings.Contains(strings.ToLower(category), "apparel & accessories")
	if d.Platform == "google" || d.Platform == "microsoft" {
		// An unmapped numeric category can be a descendant of apparel.
		if category == "" || (numericCategory(category) && category != "166" && !mapped) {
			return out, "unreviewed_numeric_category"
		}
		if apparel && (p.Color == "" || p.Size == "" || p.Gender == "" || p.AgeGroup == "") {
			return out, "incomplete_apparel"
		}
	}
	identifierExists := ""
	if p.GTIN != "" && !validGTIN(p.GTIN) {
		return out, "invalid_gtin"
	}
	if d.Platform == "google" || d.Platform == "microsoft" {
		if p.GTIN == "" && p.MPN == "" {
			if !brand.NoIdentifiers && p.IdentifierExists != "no" && p.IdentifierExists != "false" {
				return out, "unverified_identifiers"
			}
			identifierExists = "no"
		}
	}
	group := p.GroupKey()
	groupID := ""
	if group.Grouped {
		if d.Platform != "json" && p.Color == "" && p.Size == "" && p.Gender == "" && p.AgeGroup == "" {
			return out, "incomplete_variant"
		}
		groupID = merchantID("g", group.Store, group.ID)
	}
	out = item{ID: merchantID("p", p.StoreSlug, p.ID), GroupID: groupID, Store: p.StoreSlug,
		Title: p.Title, Description: p.Description, Link: link, Image: p.ImageURL, Price: price, Currency: p.Currency,
		Availability: stock, AvailabilityDate: availabilityDate, Condition: condition, Brand: name, Seller: brand.store.Seller,
		Terms: brand.store.TermsURL, Category: category, ProductType: mapping.ProductType, Color: p.Color, Size: p.Size,
		Gender: p.Gender, AgeGroup: p.AgeGroup, GTIN: p.GTIN, MPN: p.MPN, IdentifierExists: identifierExists, ImportedAt: p.ImportedAt}
	return out, ""
}

func numericCategory(value string) bool {
	return strings.Trim(value, "0123456789") == ""
}
