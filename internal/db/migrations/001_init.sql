CREATE TABLE stores (
    id       INTEGER PRIMARY KEY,
    name     TEXT NOT NULL UNIQUE COLLATE NOCASE,
    location TEXT NOT NULL DEFAULT ''
);

CREATE TABLE products (
    id       INTEGER PRIMARY KEY,
    name     TEXT NOT NULL UNIQUE COLLATE NOCASE,
    category TEXT NOT NULL DEFAULT '',
    unit     TEXT NOT NULL DEFAULT 'each'
);

CREATE TABLE purchases (
    id            INTEGER PRIMARY KEY,
    product_id    INTEGER NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
    store_id      INTEGER NOT NULL REFERENCES stores(id) ON DELETE RESTRICT,
    purchase_date TEXT    NOT NULL,                -- YYYY-MM-DD
    price_cents   INTEGER NOT NULL CHECK (price_cents > 0),  -- total paid for the line
    quantity      REAL    NOT NULL CHECK (quantity > 0),     -- in the product's unit
    notes         TEXT    NOT NULL DEFAULT '',
    created_at    TEXT    NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_purchases_product_date ON purchases(product_id, purchase_date);
CREATE INDEX idx_purchases_store ON purchases(store_id);
CREATE INDEX idx_purchases_date ON purchases(purchase_date);
