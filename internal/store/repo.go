package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type Repo struct{ db *sql.DB }

func New(db *sql.DB) *Repo { return &Repo{db: db} }

// querier is satisfied by both *sql.DB and *sql.Tx.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	case strings.Contains(err.Error(), "UNIQUE constraint failed"):
		return ErrDuplicate
	case strings.Contains(err.Error(), "FOREIGN KEY constraint failed"):
		return ErrInUse
	}
	return err
}

func mustAffect(res sql.Result, err error) error {
	if err != nil {
		return mapErr(err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------- stores ----------

func (r *Repo) ListStores(ctx context.Context) ([]Store, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT s.id, s.name, s.location, COUNT(p.id)
		FROM stores s LEFT JOIN purchases p ON p.store_id = s.id
		GROUP BY s.id ORDER BY s.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Store
	for rows.Next() {
		var s Store
		if err := rows.Scan(&s.ID, &s.Name, &s.Location, &s.PurchaseCount); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *Repo) GetStore(ctx context.Context, id int64) (Store, error) {
	var s Store
	err := r.db.QueryRowContext(ctx, `
		SELECT s.id, s.name, s.location, (SELECT COUNT(*) FROM purchases WHERE store_id = s.id)
		FROM stores s WHERE s.id = ?`, id).Scan(&s.ID, &s.Name, &s.Location, &s.PurchaseCount)
	return s, mapErr(err)
}

func (r *Repo) CreateStore(ctx context.Context, name, location string) (int64, error) {
	res, err := r.db.ExecContext(ctx, `INSERT INTO stores(name, location) VALUES (?, ?)`, name, location)
	if err != nil {
		return 0, mapErr(err)
	}
	return res.LastInsertId()
}

func (r *Repo) UpdateStore(ctx context.Context, id int64, name, location string) error {
	return mustAffect(r.db.ExecContext(ctx, `UPDATE stores SET name = ?, location = ? WHERE id = ?`, name, location, id))
}

func (r *Repo) DeleteStore(ctx context.Context, id int64) error {
	return mustAffect(r.db.ExecContext(ctx, `DELETE FROM stores WHERE id = ?`, id))
}

func getOrCreateStore(ctx context.Context, q querier, name string) (int64, error) {
	if _, err := q.ExecContext(ctx, `INSERT INTO stores(name) VALUES (?) ON CONFLICT(name) DO NOTHING`, name); err != nil {
		return 0, err
	}
	var id int64
	err := q.QueryRowContext(ctx, `SELECT id FROM stores WHERE name = ?`, name).Scan(&id)
	return id, err
}

// ---------- products ----------

func (r *Repo) ListProducts(ctx context.Context) ([]Product, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, name, category, unit FROM products ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Product
	for rows.Next() {
		var p Product
		if err := rows.Scan(&p.ID, &p.Name, &p.Category, &p.Unit); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repo) GetProduct(ctx context.Context, id int64) (Product, error) {
	var p Product
	err := r.db.QueryRowContext(ctx, `SELECT id, name, category, unit FROM products WHERE id = ?`, id).
		Scan(&p.ID, &p.Name, &p.Category, &p.Unit)
	return p, mapErr(err)
}

func (r *Repo) UpdateProduct(ctx context.Context, p Product) error {
	return mustAffect(r.db.ExecContext(ctx, `UPDATE products SET name = ?, category = ?, unit = ? WHERE id = ?`,
		p.Name, p.Category, p.Unit, p.ID))
}

func (r *Repo) DeleteProduct(ctx context.Context, id int64) error {
	return mustAffect(r.db.ExecContext(ctx, `DELETE FROM products WHERE id = ?`, id))
}

func getOrCreateProduct(ctx context.Context, q querier, name, unit, category string) (int64, error) {
	if unit == "" {
		unit = "each"
	}
	if _, err := q.ExecContext(ctx, `INSERT INTO products(name, unit, category) VALUES (?, ?, ?) ON CONFLICT(name) DO NOTHING`,
		name, unit, category); err != nil {
		return 0, err
	}
	var id int64
	err := q.QueryRowContext(ctx, `SELECT id FROM products WHERE name = ?`, name).Scan(&id)
	return id, err
}

// ProductStats returns price statistics for every product, ordered by name.
func (r *Repo) ProductStats(ctx context.Context) ([]ProductStats, error) {
	products, err := r.ListProducts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ProductStats, len(products))
	byID := make(map[int64]*ProductStats, len(products))
	for i, p := range products {
		out[i] = ProductStats{Product: p}
		byID[p.ID] = &out[i]
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT product_id, purchase_date, price_cents, quantity
		FROM purchases ORDER BY product_id, purchase_date, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sums := map[int64]float64{}
	for rows.Next() {
		var (
			pid   int64
			date  string
			cents int64
			qty   float64
		)
		if err := rows.Scan(&pid, &date, &cents, &qty); err != nil {
			return nil, err
		}
		s := byID[pid]
		if s == nil || qty <= 0 {
			continue
		}
		u := float64(cents) / qty
		if s.Count == 0 || u < s.MinUnit {
			s.MinUnit = u
		}
		if s.Count == 0 || u > s.MaxUnit {
			s.MaxUnit = u
		}
		if s.Count > 0 {
			s.PrevUnit, s.HasPrev = s.LatestUnit, true
		}
		s.LatestUnit, s.LatestDate = u, date
		s.Count++
		sums[pid] += u
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Count > 0 {
			out[i].AvgUnit = sums[out[i].ID] / float64(out[i].Count)
		}
	}
	return out, nil
}

// ---------- purchases ----------

type Filter struct {
	ProductID int64
	StoreID   int64
	From, To  string // inclusive YYYY-MM-DD bounds, optional
	Limit     int
}

const purchaseSelect = `
	SELECT pu.id, pu.product_id, pr.name, pr.unit, pr.category, pu.store_id, s.name,
	       pu.purchase_date, pu.price_cents, pu.quantity, pu.notes
	FROM purchases pu
	JOIN products pr ON pr.id = pu.product_id
	JOIN stores s ON s.id = pu.store_id`

func scanPurchase(sc interface{ Scan(...any) error }) (Purchase, error) {
	var p Purchase
	err := sc.Scan(&p.ID, &p.ProductID, &p.ProductName, &p.ProductUnit, &p.ProductCategory,
		&p.StoreID, &p.StoreName, &p.Date, &p.PriceCents, &p.Quantity, &p.Notes)
	return p, err
}

// ListPurchases returns matching purchases, newest first.
func (r *Repo) ListPurchases(ctx context.Context, f Filter) ([]Purchase, error) {
	var where []string
	var args []any
	if f.ProductID > 0 {
		where, args = append(where, "pu.product_id = ?"), append(args, f.ProductID)
	}
	if f.StoreID > 0 {
		where, args = append(where, "pu.store_id = ?"), append(args, f.StoreID)
	}
	if f.From != "" {
		where, args = append(where, "pu.purchase_date >= ?"), append(args, f.From)
	}
	if f.To != "" {
		where, args = append(where, "pu.purchase_date <= ?"), append(args, f.To)
	}
	q := purchaseSelect
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY pu.purchase_date DESC, pu.id DESC"
	if f.Limit > 0 {
		q += fmt.Sprintf(" LIMIT %d", f.Limit)
	}
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Purchase
	for rows.Next() {
		p, err := scanPurchase(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repo) GetPurchase(ctx context.Context, id int64) (Purchase, error) {
	p, err := scanPurchase(r.db.QueryRowContext(ctx, purchaseSelect+" WHERE pu.id = ?", id))
	return p, mapErr(err)
}

// CreateReceipt records several items bought at one store on one date,
// creating the store and any new products as needed. All or nothing.
func (r *Repo) CreateReceipt(ctx context.Context, date, storeName string, items []Item) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	storeID, err := getOrCreateStore(ctx, tx, storeName)
	if err != nil {
		return err
	}
	for _, it := range items {
		pid, err := getOrCreateProduct(ctx, tx, it.Product, it.Unit, it.Category)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO purchases(product_id, store_id, purchase_date, price_cents, quantity, notes)
			VALUES (?, ?, ?, ?, ?, ?)`, pid, storeID, date, it.PriceCents, it.Quantity, it.Notes); err != nil {
			return mapErr(err)
		}
	}
	return tx.Commit()
}

func (r *Repo) UpdatePurchase(ctx context.Context, p Purchase) error {
	return mustAffect(r.db.ExecContext(ctx, `
		UPDATE purchases SET product_id = ?, store_id = ?, purchase_date = ?, price_cents = ?, quantity = ?, notes = ?
		WHERE id = ?`, p.ProductID, p.StoreID, p.Date, p.PriceCents, p.Quantity, p.Notes, p.ID))
}

func (r *Repo) DeletePurchase(ctx context.Context, id int64) error {
	return mustAffect(r.db.ExecContext(ctx, `DELETE FROM purchases WHERE id = ?`, id))
}
