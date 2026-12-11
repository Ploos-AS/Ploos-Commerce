package admin

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/Ploos-AS/Ploos-Commerce/internal/feeds"
	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

type publicCatalog struct {
	*feeds.Database
	state *sql.DB
}

func scanCollection(row scanner) (portal.ManagedCollection, error) {
	var c portal.ManagedCollection
	var brands, products string
	err := row.Scan(&c.Slug, &c.Name, &c.Description, &c.Cover, &c.Published, &brands, &products)
	if err == nil {
		err = json.Unmarshal([]byte(brands), &c.Brands)
	}
	if err == nil {
		err = json.Unmarshal([]byte(products), &c.Products)
	}
	return c, err
}

const collectionColumns = "slug,name,description,cover,published,brands,products"

func (c publicCatalog) ManagedCollections(ctx context.Context) ([]portal.ManagedCollection, error) {
	return listCollections(ctx, c.state, true)
}

func listCollections(ctx context.Context, db *sql.DB, published bool) ([]portal.ManagedCollection, error) {
	where := ""
	if published {
		where = " WHERE published"
	}
	rows, err := db.QueryContext(ctx, "SELECT "+collectionColumns+" FROM collection"+where+" ORDER BY name,slug LIMIT 100")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var collections []portal.ManagedCollection
	for rows.Next() {
		c, err := scanCollection(rows)
		if err != nil {
			return nil, err
		}
		collections = append(collections, c)
	}
	return collections, rows.Err()
}

func (c publicCatalog) ManagedCollection(ctx context.Context, slug string) (portal.ManagedCollection, error) {
	return scanCollection(c.state.QueryRowContext(ctx, "SELECT "+collectionColumns+" FROM collection WHERE slug=? AND published", slug))
}

func keyString(key portal.ProductKey) string {
	kind := "p-"
	if key.Grouped {
		kind = "g-"
	}
	return "/products/" + key.Store + "/" + kind + base64.RawURLEncoding.EncodeToString([]byte(key.ID))
}

func parseKey(raw string) (portal.ProductKey, error) {
	u, err := url.Parse(raw)
	if err == nil {
		pieces := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(pieces) == 3 && pieces[0] == "products" && len(pieces[2]) > 2 &&
			(pieces[2][:2] == "p-" || pieces[2][:2] == "g-") {
			id, err := base64.RawURLEncoding.Strict().DecodeString(pieces[2][2:])
			if err == nil && len(id) > 0 && len(id) <= 4096 {
				return portal.ProductKey{Store: pieces[1], ID: string(id), Grouped: pieces[2][:2] == "g-"}, nil
			}
		}
	}
	return portal.ProductKey{}, errors.New("use a product detail URL from the Commerce catalog")
}

type collectionsPage struct {
	List                         []portal.ManagedCollection
	Edit                         portal.ManagedCollection
	BrandText, ProductsText, Key string
}

func (a *Application) collections(w http.ResponseWriter, r *http.Request) {
	list, err := listCollections(r.Context(), a.state, false)
	if err != nil {
		serverError(w)
		return
	}
	data := collectionsPage{List: list}
	for _, item := range list {
		if item.Slug == r.URL.Query().Get("edit") {
			data.Edit, data.Key = item, item.Slug
			data.BrandText = strings.Join(item.Brands, ", ")
			keys := make([]string, len(item.Products))
			for i, key := range item.Products {
				keys[i] = keyString(key)
			}
			data.ProductsText = strings.Join(keys, "\n")
			break
		}
	}
	if key, err := parseKey(r.URL.Query().Get("product")); err == nil {
		data.ProductsText = strings.TrimSpace(data.ProductsText + "\n" + keyString(key))
	}
	a.render(w, r, "collections", "Collections", data)
}

func (a *Application) saveCollection(w http.ResponseWriter, r *http.Request) {
	key := r.PostForm.Get("original")
	slug := strings.TrimSpace(r.PostForm.Get("slug"))
	name := strings.TrimSpace(r.PostForm.Get("name"))
	description := strings.TrimSpace(r.PostForm.Get("description"))
	cover := strings.TrimSpace(r.PostForm.Get("cover"))
	if !slugPattern.MatchString(slug) || len(name) == 0 || len(name) > 160 || len(description) > 4000 ||
		len(cover) > 2048 || cover != "" && !validHTTPS(cover) {
		http.Error(w, "Provide a name, valid slug, and an optional HTTPS cover image", http.StatusBadRequest)
		return
	}
	brands, products := []string{}, []portal.ProductKey{}
	env := a.environment()
	for value := range strings.SplitSeq(r.PostForm.Get("brands"), ",") {
		brand := strings.TrimSpace(value)
		if brand == "" {
			continue
		}
		if _, exists := findStore(env, brand); !exists || len(brands) == 9 {
			http.Error(w, "Choose existing brand slugs", http.StatusBadRequest)
			return
		}
		brands = append(brands, brand)
	}
	seen := map[portal.ProductKey]bool{}
	for line := range strings.SplitSeq(r.PostForm.Get("products"), "\n") {
		value := strings.TrimSpace(line)
		if value == "" {
			continue
		}
		product, err := parseKey(value)
		if err != nil || len(products) == 40 {
			http.Error(w, "Provide up to 40 existing product detail URLs in display order", http.StatusBadRequest)
			return
		}
		// Existing references can outlive a feed snapshot and must remain editable.
		var previous string
		if key != "" {
			_ = a.state.QueryRowContext(r.Context(), "SELECT products FROM collection WHERE slug=?", key).Scan(&previous)
		}
		var prior []portal.ProductKey
		_ = json.Unmarshal([]byte(previous), &prior)
		retained := false
		for _, old := range prior {
			retained = retained || old == product
		}
		if _, err := a.catalog.AdminDetail(r.Context(), product, "", 1, 0); err != nil && !retained {
			http.Error(w, "One of the product URLs does not match an imported product", http.StatusBadRequest)
			return
		}
		if !seen[product] {
			products = append(products, product)
			seen[product] = true
		}
	}
	brandJSON, _ := json.Marshal(brands)
	productJSON, _ := json.Marshal(products)
	err := withState(r.Context(), a.state, func(tx *sql.Tx) error {
		var err error
		args := []any{slug, name, description, cover, r.PostForm.Get("published") == "on", string(brandJSON), string(productJSON)}
		if key == "" {
			var count int
			if err := tx.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM collection").Scan(&count); err != nil {
				return err
			}
			if count >= 100 {
				return errors.New("collection limit has been reached")
			}
			_, err = tx.ExecContext(r.Context(), "INSERT INTO collection ("+collectionColumns+") VALUES(?,?,?,?,?,?,?)", args...)
		} else {
			err = affected(tx.ExecContext(r.Context(), "UPDATE collection SET slug=?,name=?,description=?,cover=?,published=?,brands=?,products=? WHERE slug=?", append(args, key)...))
		}
		if err != nil {
			return err
		}
		return auditEvent(r.Context(), tx, "collection_changed", slug)
	})
	if err != nil {
		http.Error(w, "Collection could not be saved. Check that the slug is unique.", http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/admin/collections?edit="+url.QueryEscape(slug), http.StatusSeeOther)
}
