package merchant

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/text/currency"
)

var pinterestPrice = regexp.MustCompile(`^([A-Z]{3} ?)?([0-9]+(?:[.,][0-9]+)?)( ?[A-Z]{3})?$`)

func validPinterestPrice(value string) bool {
	parts := pinterestPrice.FindStringSubmatch(value)
	if parts == nil || (parts[1] != "" && parts[3] != "") || !positivePrice(strings.Replace(parts[2], ",", ".", 1)) {
		return false
	}
	code := strings.TrimSpace(parts[1] + parts[3])
	if code == "" {
		return true // Pinterest defaults to USD.
	}
	_, err := currency.ParseISO(code)
	return err == nil && code != "XXX"
}

// ValidatePinterestCSV checks the retail CSV and returns the number of valid rows.
// Source freshness, domain claims and purchase-page parity require separate evidence.
func ValidatePinterestCSV(source io.Reader) (int, error) {
	reader := csv.NewReader(source)
	headers, err := reader.Read()
	if err != nil {
		return 0, fmt.Errorf("Pinterest CSV header: %w", err)
	}
	headers[0] = strings.TrimPrefix(headers[0], "\ufeff")
	columns := map[string]int{}
	for index, name := range headers {
		if _, exists := columns[name]; exists || name == "" {
			return 0, fmt.Errorf("Pinterest CSV has an empty or duplicate column %q", name)
		}
		columns[name] = index
	}
	for _, name := range []string{"id", "title", "description", "link", "image_link", "price", "availability"} {
		if _, exists := columns[name]; !exists {
			return 0, fmt.Errorf("Pinterest CSV missing %q column", name)
		}
	}
	ids := map[string]bool{}
	groups := map[string]*variantGroup{}
	for count := 0; ; count++ {
		row, err := reader.Read()
		if err == io.EOF {
			if count == 0 {
				return 0, errors.New("Pinterest CSV contains no products")
			}
			return count, nil
		}
		if err != nil {
			return count, err
		}
		field := func(name string) string {
			if index, exists := columns[name]; exists {
				return row[index]
			}
			return ""
		}
		id, group := field("id"), field("item_group_id")
		link, image := field("link"), field("image_link")
		var invalid string
		switch {
		case strings.TrimSpace(id) == "" || !textField(id, 127):
			invalid = "id"
		case ids[id]:
			invalid = "duplicate id"
		case strings.TrimSpace(field("title")) == "" || !textField(field("title"), 500):
			invalid = "title"
		case strings.TrimSpace(field("description")) == "" || !textField(field("description"), 10000):
			invalid = "description"
		case len(link) > 511 || httpsURL(link) == nil:
			invalid = "link"
		case len(image) > 2000 || httpsURL(image) == nil || strings.Contains(image, ","):
			invalid = "image_link"
		case !validPinterestPrice(field("price")):
			invalid = "price or currency"
		case !slices.Contains([]string{"in stock", "out of stock", "preorder"}, field("availability")):
			invalid = "availability"
		case group != "" && (strings.TrimSpace(group) == "" || !textField(group, 127)):
			invalid = "item_group_id"
		}
		if invalid == "" && group != "" && (field("color") != "" || field("size") != "" || field("gender") != "" || field("age_group") != "") {
			g := groups[group]
			if g == nil {
				g = &variantGroup{}
				groups[group] = g
			}
			invalid = g.check(item{GroupID: group, Category: field("google_product_category"),
				Color: field("color"), Size: field("size"), Gender: field("gender"), AgeGroup: field("age_group")})
		}
		if invalid != "" {
			line, _ := reader.FieldPos(0)
			return count, fmt.Errorf("Pinterest CSV line %d: invalid %s", line, invalid)
		}
		ids[id] = true
	}
}
