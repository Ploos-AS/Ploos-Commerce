package feeds

const schemaV2 = `
CREATE TABLE product_index (
	row_key INTEGER PRIMARY KEY,
	store TEXT NOT NULL,
	id TEXT NOT NULL,
	grouped INTEGER NOT NULL,
	group_key TEXT NOT NULL,
	title TEXT NOT NULL,
	description TEXT NOT NULL,
	category TEXT NOT NULL,
	color TEXT NOT NULL,
	currency TEXT NOT NULL,
	price REAL NOT NULL,
	imported_at INTEGER NOT NULL,
	has_image INTEGER NOT NULL,
	UNIQUE(store, id)
);
CREATE INDEX product_index_group ON product_index(store, grouped, group_key, id);
CREATE INDEX product_index_category ON product_index(category, store);
CREATE INDEX product_index_price ON product_index(currency, price, store);
CREATE TABLE catalog_groups (
	store TEXT NOT NULL,
	grouped INTEGER NOT NULL,
	group_key TEXT NOT NULL,
	representative TEXT NOT NULL,
	title TEXT NOT NULL,
	imported_at INTEGER NOT NULL,
	PRIMARY KEY (store, grouped, group_key)
) WITHOUT ROWID;
CREATE INDEX catalog_groups_title ON catalog_groups(title COLLATE NOCASE, store, grouped, group_key);
CREATE INDEX catalog_groups_store_title ON catalog_groups(store, title COLLATE NOCASE, grouped, group_key);
CREATE INDEX catalog_groups_recent ON catalog_groups(imported_at DESC, store, grouped, group_key);
CREATE VIRTUAL TABLE product_search USING fts5(title, description, category, color,
	content='product_index', content_rowid='row_key', tokenize='unicode61 remove_diacritics 2');
CREATE TRIGGER product_index_fts_insert AFTER INSERT ON product_index BEGIN
	INSERT INTO product_search(rowid, title, description, category, color)
	VALUES (new.row_key, new.title, new.description, new.category, new.color);
END;
CREATE TRIGGER product_index_fts_delete AFTER DELETE ON product_index BEGIN
	INSERT INTO product_search(product_search, rowid, title, description, category, color)
	VALUES ('delete', old.row_key, old.title, old.description, old.category, old.color);
END;
CREATE VIEW product_projection AS
	SELECT store, id, item_group_id <> '',
		CASE WHEN item_group_id = '' THEN id ELSE item_group_id END,
		COALESCE(payload ->> 'title', ''), COALESCE(payload ->> 'description', ''),
		COALESCE(payload ->> 'google_product_category', ''), COALESCE(payload ->> 'color', ''),
		COALESCE(payload ->> 'currency', ''), CAST(COALESCE(payload ->> 'price', '0') AS REAL),
		COALESCE(CAST(unixepoch(payload ->> 'imported_at', 'subsec') * 1000 AS INTEGER), 0), COALESCE(payload ->> 'image_url', '') <> ''
	FROM products;
INSERT INTO product_index(store,id,grouped,group_key,title,description,category,color,currency,price,imported_at,has_image)
	SELECT * FROM product_projection;
INSERT INTO catalog_groups
	SELECT g.store, g.grouped, g.group_key, g.id, i.title, i.imported_at
	FROM (SELECT store, grouped, group_key, COALESCE(MIN(CASE WHEN has_image THEN id END), MIN(id)) AS id
		FROM product_index GROUP BY store, grouped, group_key) g
	JOIN product_index i ON i.store = g.store AND i.id = g.id;
PRAGMA user_version = 2;
`

const refreshCatalog = `
DELETE FROM catalog_groups WHERE store = ?1;
DELETE FROM product_index WHERE store = ?1;
INSERT INTO product_index(store,id,grouped,group_key,title,description,category,color,currency,price,imported_at,has_image)
	SELECT * FROM product_projection WHERE store = ?1;
INSERT INTO catalog_groups
	SELECT g.store, g.grouped, g.group_key, g.id, i.title, i.imported_at
	FROM (SELECT store, grouped, group_key, COALESCE(MIN(CASE WHEN has_image THEN id END), MIN(id)) AS id
		FROM product_index WHERE store = ?1 GROUP BY store, grouped, group_key) g
	JOIN product_index i ON i.store = g.store AND i.id = g.id;
`
