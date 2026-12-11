package feeds

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/Ploos-AS/Ploos-Commerce/internal/portal"
	_ "modernc.org/sqlite"
)

type Database struct {
	db        *sql.DB
	path      string
	overrides bool
}

const schemaV1 = `
CREATE TABLE products (
	store TEXT NOT NULL,
	id TEXT NOT NULL,
	item_group_id TEXT NOT NULL,
	payload TEXT NOT NULL,
	PRIMARY KEY (store, id)
) WITHOUT ROWID;
CREATE INDEX products_store_group ON products (store, item_group_id);
CREATE TABLE import_status (
	store TEXT PRIMARY KEY,
	last_start INTEGER NOT NULL DEFAULT 0,
	last_success_start INTEGER NOT NULL DEFAULT 0,
	product_count INTEGER NOT NULL DEFAULT 0,
	group_count INTEGER NOT NULL DEFAULT 0,
	imported_at INTEGER NOT NULL DEFAULT 0,
	last_report TEXT NOT NULL DEFAULT '{}'
);
PRAGMA user_version = 1;
`

func Open(ctx context.Context, path string) (*Database, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dsn := url.URL{Scheme: "file", Path: absolute, RawQuery: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := migrate(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize catalog database: %w", err)
	}
	return &Database{db: db, path: absolute, overrides: true}, nil
}

// OpenReadOnly opens an existing catalog for inspection without applying migrations.
func OpenReadOnly(ctx context.Context, path string) (*Database, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dsn := url.URL{Scheme: "file", Path: absolute, RawQuery: "mode=ro&_pragma=busy_timeout(1000)"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	var version int
	if err = db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != 2 {
		db.Close()
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("catalog schema version %d requires migration", version)
	}
	var overrides bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='catalog_overrides')").Scan(&overrides); err != nil {
		db.Close()
		return nil, err
	}
	return &Database{db: db, path: absolute, overrides: overrides}, nil
}

func migrate(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		if _, err := tx.ExecContext(ctx, schemaV1); err != nil {
			return err
		}
		fallthrough
	case 1:
		if _, err := tx.ExecContext(ctx, schemaV2); err != nil {
			return err
		}
	case 2:
	default:
		return fmt.Errorf("unsupported catalog schema version %d", version)
	}
	if _, err := tx.ExecContext(ctx, overrideSchema); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *Database) Close() error { return d.db.Close() }

// CheckIntegrity runs SQLite's full integrity check against the open catalog.
func (d *Database) CheckIntegrity(ctx context.Context) error {
	rows, err := d.db.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var finding string
		if err := rows.Scan(&finding); err != nil {
			return err
		}
		if finding != "ok" {
			return fmt.Errorf("SQLite integrity check: %s", finding)
		}
	}
	return rows.Err()
}

func (d *Database) replace(ctx context.Context, report Report, products []portal.Product) error {
	if len(products) == 0 {
		return errors.New("refusing to replace catalog with an empty snapshot")
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	start := report.StartedAt.UnixNano()
	var previousStart int64
	err = tx.QueryRowContext(ctx, "SELECT last_success_start FROM import_status WHERE store = ?", report.Store).Scan(&previousStart)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if previousStart >= start {
		return errSuperseded
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM products WHERE store = ?", report.Store); err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, "INSERT INTO products (store, id, item_group_id, payload) VALUES (?, ?, ?, ?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, product := range products {
		if product.StoreSlug != report.Store {
			return errors.New("snapshot contains a product from another store")
		}
		product.ImportedAt = report.FinishedAt
		payload, err := json.Marshal(product)
		if err != nil {
			return err
		}
		if _, err := stmt.ExecContext(ctx, product.StoreSlug, product.ID, product.ItemGroupID, string(payload)); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, refreshCatalog, report.Store); err != nil {
		return err
	}
	if err := writeReport(ctx, tx, report); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE import_status SET last_success_start = ?, imported_at = ?,
		product_count = ?, group_count = ? WHERE store = ?`, start, report.FinishedAt.UnixNano(),
		report.Count, report.GroupCount, report.Store); err != nil {
		return err
	}
	return tx.Commit()
}

type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func writeReport(ctx context.Context, db executor, report Report) error {
	payload, err := json.Marshal(report)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO import_status(store, last_start, last_report)
		VALUES (?, ?, ?) ON CONFLICT(store) DO UPDATE SET last_start = excluded.last_start,
		last_report = excluded.last_report WHERE excluded.last_start >= import_status.last_start`,
		report.Store, report.StartedAt.UnixNano(), string(payload))
	return err
}

func (d *Database) Reports(ctx context.Context) ([]Report, error) {
	rows, err := d.db.QueryContext(ctx, "SELECT last_report FROM import_status ORDER BY store")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reports := []Report{}
	for rows.Next() {
		var payload []byte
		var report Report
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(payload, &report); err != nil {
			return nil, err
		}
		reports = append(reports, report)
	}
	return reports, rows.Err()
}

func (d *Database) Summaries(ctx context.Context) ([]portal.CatalogSummary, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT store, product_count, group_count, imported_at
		FROM import_status WHERE imported_at > 0 ORDER BY store`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	summaries := []portal.CatalogSummary{}
	for rows.Next() {
		var summary portal.CatalogSummary
		var imported int64
		if err := rows.Scan(&summary.StoreSlug, &summary.Count, &summary.GroupCount, &imported); err != nil {
			return nil, err
		}
		summary.ImportedAt = time.Unix(0, imported).UTC()
		summaries = append(summaries, summary)
	}
	return summaries, rows.Err()
}

// List returns a bounded page ordered by store and source product ID.
func (d *Database) List(ctx context.Context, store string, limit, offset int) ([]portal.Product, error) {
	if limit < 1 || limit > 1000 || offset < 0 {
		return nil, errors.New("limit must be 1 to 1000 and offset must be nonnegative")
	}
	query := "SELECT payload FROM products"
	args := []any{}
	if store != "" {
		query += " WHERE store = ?"
		args = append(args, store)
	}
	rows, err := d.db.QueryContext(ctx, query+" ORDER BY store, id LIMIT ? OFFSET ?", append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	products := []portal.Product{}
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		products = append(products, p)
	}
	return products, rows.Err()
}

// Product looks up a single listing by its store and source ID.
func (d *Database) Product(ctx context.Context, store, id string) (portal.Product, error) {
	return scanProduct(d.db.QueryRowContext(ctx, "SELECT payload FROM products WHERE store = ? AND id = ?", store, id))
}

func scanProduct(row interface{ Scan(...any) error }) (portal.Product, error) {
	var payload []byte
	var product portal.Product
	if err := row.Scan(&payload); err != nil {
		return product, err
	}
	err := json.Unmarshal(payload, &product)
	return product, err
}

// WalkProducts streams individual entries, ordered by store and source group, from one SQLite read snapshot.
func (d *Database) WalkProducts(ctx context.Context, stores []string, visit func(portal.Product) error) error {
	if len(stores) == 0 {
		return nil
	}
	args := make([]any, len(stores))
	for i, store := range stores {
		args[i] = store
	}
	params := strings.Repeat("?,", len(args)-1) + "?"
	query := "SELECT payload FROM products p WHERE store IN (" + params + ")"
	if d.overrides {
		query += ` AND NOT EXISTS (SELECT 1 FROM catalog_overrides o WHERE o.store=p.store
			AND o.grouped=(p.item_group_id<>'') AND o.group_key=COALESCE(NULLIF(p.item_group_id,''),p.id) AND o.hidden)`
	}
	rows, err := d.db.QueryContext(ctx, query+" ORDER BY store, item_group_id, id", args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		product, err := scanProduct(rows)
		if err != nil {
			return err
		}
		if err := visit(product); err != nil {
			return err
		}
	}
	return rows.Err()
}
