package feeds

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
)

const overrideSchema = `CREATE TABLE IF NOT EXISTS catalog_overrides (
	store TEXT NOT NULL,
	grouped INTEGER NOT NULL,
	group_key TEXT NOT NULL,
	hidden INTEGER NOT NULL,
	featured INTEGER NOT NULL,
	PRIMARY KEY(store, grouped, group_key)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS catalog_overrides_featured ON catalog_overrides(featured) WHERE featured > 0;`

func (d *Database) visibleGroups() string {
	if !d.overrides {
		return ""
	}
	return " WHERE NOT EXISTS (SELECT 1 FROM catalog_overrides o WHERE o.store=g.store AND o.grouped=g.grouped AND o.group_key=g.group_key AND o.hidden)"
}

func (d *Database) SetOverride(ctx context.Context, key portal.ProductKey, hidden bool, featured int) error {
	result, err := d.db.ExecContext(ctx, `INSERT INTO catalog_overrides(store,grouped,group_key,hidden,featured)
		SELECT store,grouped,group_key,?4,?5 FROM catalog_groups
		WHERE store=?1 AND grouped=?2 AND group_key=?3
		ON CONFLICT(store,grouped,group_key) DO UPDATE SET hidden=excluded.hidden, featured=excluded.featured`,
		key.Store, key.Grouped, key.ID, hidden, featured)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (d *Database) FeaturedProducts(ctx context.Context, limit int) ([]portal.CatalogItem, error) {
	if !d.overrides {
		return nil, nil
	}
	if limit < 1 || limit > 100 {
		return nil, errors.New("invalid featured product limit")
	}
	rows, err := d.db.QueryContext(ctx, `SELECT p.payload FROM catalog_overrides o
		JOIN catalog_groups g ON g.store=o.store AND g.grouped=o.grouped AND g.group_key=o.group_key
		JOIN products p ON p.store=g.store AND p.id=g.representative
		WHERE NOT o.hidden AND o.featured>0
		ORDER BY o.featured,o.store,o.grouped,o.group_key LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []portal.CatalogItem
	for rows.Next() {
		product, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, portal.CatalogItem{Key: product.GroupKey(), Product: product})
	}
	return items, rows.Err()
}

func (d *Database) SchemaVersion(ctx context.Context) (int, error) {
	var version int
	err := d.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version)
	return version, err
}
