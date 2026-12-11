package feeds

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

var _ portal.ProductCatalog = (*Database)(nil)

func validPage(limit, offset, maximum int) bool {
	return limit >= 1 && limit <= maximum && offset >= 0 && offset <= 3_000_000
}

// searchExpression treats input as literal words, with prefix matching.
func searchExpression(value string) string {
	words := strings.FieldsFunc(value, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) })
	if len(words) > 10 {
		words = words[:10]
	}
	for i, word := range words {
		words[i] = `"` + word + `"*`
	}
	return strings.Join(words, " AND ")
}

func catalogOrder(sort string) (field, direction string, err error) {
	switch sort {
	case "", "title":
		return "title", " COLLATE NOCASE ASC", nil
	case "recent":
		return "imported_at", " DESC", nil
	case "price-asc":
		return "price", " ASC", nil
	case "price-desc":
		return "price", " DESC", nil
	default:
		return "", "", errors.New("unsupported catalog sort")
	}
}

func (d *Database) Browse(ctx context.Context, q portal.BrowseQuery) ([]portal.CatalogItem, error) {
	if !validPage(q.Limit, q.Offset, 100) {
		return nil, errors.New("invalid catalog page bounds")
	}
	field, direction, err := catalogOrder(q.Sort)
	if err != nil {
		return nil, err
	}
	if q.Currency == "" && (field == "price" || q.MinPrice != nil || q.MaxPrice != nil) {
		return nil, errors.New("price queries require a currency")
	}
	order := "i." + field + direction
	var where []string
	var args []any
	if d.overrides && !q.Admin {
		where = append(where, "NOT EXISTS (SELECT 1 FROM catalog_overrides o WHERE o.store=i.store AND o.grouped=i.grouped AND o.group_key=i.group_key AND o.hidden)")
	}
	if q.Stores != nil {
		if len(q.Stores) == 0 {
			return nil, nil
		}
		where = append(where, "i.store IN ("+strings.Repeat("?,", len(q.Stores)-1)+"?)")
		for _, store := range q.Stores {
			args = append(args, store)
		}
	}
	add := func(predicate string, value any) {
		where = append(where, predicate)
		args = append(args, value)
	}
	if q.Store != "" {
		add("i.store = ?", q.Store)
	}
	if q.Category != "" {
		add("i.category = ?", q.Category)
	}
	if q.Currency != "" {
		add("i.currency = ?", q.Currency)
	}
	if q.MinPrice != nil {
		add("i.price >= ?", *q.MinPrice)
	}
	if q.MaxPrice != nil {
		add("i.price <= ?", *q.MaxPrice)
	}
	if q.Group != "" {
		add("i.group_key = ?", q.Group)
	}
	if q.Availability != "" {
		add("(SELECT replace(p.payload ->> 'availability','_',' ') FROM products p WHERE p.store=i.store AND p.id=i.id) = ?", q.Availability)
	}
	if q.Admin && d.overrides {
		if q.Visibility != "" {
			add("COALESCE((SELECT o.hidden FROM catalog_overrides o WHERE o.store=i.store AND o.grouped=i.grouped AND o.group_key=i.group_key),0) = ?", q.Visibility == "hidden")
		}
		if q.Featured != "" {
			add("(COALESCE((SELECT o.featured FROM catalog_overrides o WHERE o.store=i.store AND o.grouped=i.grouped AND o.group_key=i.group_key),0)>0) = ?", q.Featured == "featured")
		}
	}
	if q.Search != "" {
		expression := searchExpression(q.Search)
		if expression == "" {
			return nil, nil
		}
		add("i.row_key IN (SELECT rowid FROM product_search WHERE product_search MATCH ?)", expression)
	}
	conditions := ""
	if len(where) > 0 {
		conditions = " WHERE " + strings.Join(where, " AND ")
	}
	// Unfiltered browse joins the precomputed representative per group. Filtered
	// browse ranks matched variants only so a card always represents a match.
	var selection string
	if q.Search == "" && q.Category == "" && q.Currency == "" && q.MinPrice == nil && q.MaxPrice == nil && q.Availability == "" {
		selection = `SELECT i.store, i.representative AS id, i.grouped, i.group_key, i.` + field + ` AS ordering FROM catalog_groups i` +
			conditions + " ORDER BY " + order + ", i.store, i.grouped, i.group_key LIMIT ? OFFSET ?"
	} else {
		rankOrder := "i.has_image DESC, i.id"
		if strings.HasPrefix(q.Sort, "price-") {
			rankOrder = order + ", " + rankOrder
		}
		selection = `SELECT i.store, i.id, i.grouped, i.group_key, i.` + field + ` AS ordering FROM (
			SELECT i.store, i.id, i.grouped, i.group_key, i.` + field + `, ROW_NUMBER() OVER (PARTITION BY i.store, i.grouped, i.group_key ORDER BY ` +
			rankOrder + ") AS variant_rank FROM product_index i" + conditions +
			") i WHERE i.variant_rank = 1 ORDER BY " + order + ", i.store, i.grouped, i.group_key LIMIT ? OFFSET ?"
	}
	// The bounded subquery selects IDs before loading any full product payloads.
	extra, join := ",0,0,0", ""
	if q.Admin && d.overrides {
		extra = `,COALESCE(o.hidden,0),COALESCE(o.featured,0),
			(SELECT COUNT(*) FROM product_index i WHERE i.store=b.store AND i.grouped=b.grouped AND i.group_key=b.group_key)`
		join = " LEFT JOIN catalog_overrides o ON o.store=b.store AND o.grouped=b.grouped AND o.group_key=b.group_key"
	}
	rows, err := d.db.QueryContext(ctx, `SELECT b.store, b.grouped, b.group_key, p.payload`+extra+
		` FROM (`+selection+`) b CROSS JOIN products p ON p.store = b.store AND p.id = b.id`+join+
		` ORDER BY b.ordering`+direction+`, b.store, b.grouped, b.group_key`,
		append(args, q.Limit, q.Offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []portal.CatalogItem
	for rows.Next() {
		var item portal.CatalogItem
		var payload []byte
		if err := rows.Scan(&item.Key.Store, &item.Key.Grouped, &item.Key.ID, &payload, &item.Hidden, &item.Featured, &item.VariantCount); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(payload, &item.Product); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (d *Database) Facets(ctx context.Context, store string) (portal.CatalogFacets, error) {
	var result portal.CatalogFacets
	var err error
	result.Categories, err = d.facet(ctx, store, "category", 100)
	if err != nil {
		return result, err
	}
	result.Currencies, err = d.facet(ctx, store, "currency", 100)
	return result, err
}

func (d *Database) facet(ctx context.Context, store, column string, limit int) ([]string, error) {
	where := column + " <> ''"
	if d.overrides {
		where += " AND NOT EXISTS (SELECT 1 FROM catalog_overrides o WHERE o.store=product_index.store AND o.grouped=product_index.grouped AND o.group_key=product_index.group_key AND o.hidden)"
	}
	args := []any{}
	if store != "" {
		where += " AND store = ?"
		args = append(args, store)
	}
	rows, err := d.db.QueryContext(ctx, "SELECT DISTINCT "+column+" FROM product_index WHERE "+where+" ORDER BY "+column+" LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var values []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (d *Database) Detail(ctx context.Context, key portal.ProductKey, variant string, limit, offset int) (portal.ProductPage, error) {
	return d.detail(ctx, key, variant, limit, offset, d.overrides)
}

func (d *Database) AdminDetail(ctx context.Context, key portal.ProductKey, variant string, limit, offset int) (portal.ProductPage, error) {
	return d.detail(ctx, key, variant, limit, offset, false)
}

func (d *Database) detail(ctx context.Context, key portal.ProductKey, variant string, limit, offset int, visibleOnly bool) (portal.ProductPage, error) {
	var view portal.ProductPage
	if !validPage(limit, offset, 100) {
		return view, errors.New("invalid variant page bounds")
	}
	visibility := ""
	if visibleOnly {
		visibility = " AND NOT EXISTS (SELECT 1 FROM catalog_overrides WHERE store=?1 AND grouped=?2 AND group_key=?3 AND hidden)"
	}
	// One statement supplies the selected variant, one bounded page, and the
	// color options from the same SQLite read snapshot.
	rows, err := d.db.QueryContext(ctx, `WITH
		group_info AS (
			SELECT representative FROM catalog_groups WHERE store = ?1 AND grouped = ?2 AND group_key = ?3`+visibility+`
		),
		selected AS (
			SELECT i.id FROM product_index i JOIN group_info g
			WHERE i.store = ?1 AND i.grouped = ?2 AND i.group_key = ?3
			AND i.id = CASE WHEN ?4 = '' THEN g.representative ELSE ?4 END
		),
		variants AS (
			SELECT id FROM product_index WHERE store = ?1 AND grouped = ?2 AND group_key = ?3
			ORDER BY id LIMIT ?5 OFFSET ?6
		),
		colors AS (
			SELECT DISTINCT color FROM product_index WHERE store = ?1 AND grouped = ?2 AND group_key = ?3
			AND color <> '' ORDER BY color LIMIT 100
		)
		SELECT 0 AS kind, p.id AS ordering, p.payload AS data FROM selected s JOIN products p ON p.store = ?1 AND p.id = s.id
		UNION ALL
		SELECT 1, p.id, p.payload FROM variants v JOIN products p ON p.store = ?1 AND p.id = v.id
		UNION ALL
		SELECT 2, color, color FROM colors ORDER BY kind, ordering`,
		key.Store, key.Grouped, key.ID, variant, limit+1, offset)
	if err != nil {
		return view, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind int
		var ordering string
		var payload []byte
		if err := rows.Scan(&kind, &ordering, &payload); err != nil {
			return view, err
		}
		if kind == 2 {
			view.Colors = append(view.Colors, string(payload))
			continue
		}
		var product portal.Product
		if err := json.Unmarshal(payload, &product); err != nil {
			return view, err
		}
		if kind == 0 {
			view.Selected = portal.CatalogItem{Key: key, Product: product}
		} else {
			view.Variants = append(view.Variants, product)
		}
	}
	if err := rows.Err(); err != nil {
		return view, err
	}
	if view.Selected.Product.ID == "" {
		return portal.ProductPage{}, sql.ErrNoRows
	}
	if len(view.Variants) > limit {
		view.Variants = view.Variants[:limit]
		view.More = true
	}
	return view, nil
}

func (d *Database) ProductKeys(ctx context.Context, limit, offset int) ([]portal.ProductKey, error) {
	if !validPage(limit, offset, 1000) {
		return nil, fmt.Errorf("invalid sitemap page bounds")
	}
	rows, err := d.db.QueryContext(ctx, `SELECT store, grouped, group_key FROM catalog_groups g`+d.visibleGroups()+
		` ORDER BY store, grouped, group_key LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []portal.ProductKey
	for rows.Next() {
		var key portal.ProductKey
		if err := rows.Scan(&key.Store, &key.Grouped, &key.ID); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

func (d *Database) ProductGroupCount(ctx context.Context) (int, error) {
	var count int
	err := d.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM catalog_groups g"+d.visibleGroups()).Scan(&count)
	return count, err
}
