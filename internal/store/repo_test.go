package store_test

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"testing"

	"grocery-tracker/internal/db"
	"grocery-tracker/internal/store"
)

func newRepo(t *testing.T) *store.Repo {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return store.New(d)
}

func TestReceiptAndStats(t *testing.T) {
	ctx := context.Background()
	r := newRepo(t)

	if err := r.CreateReceipt(ctx, "2026-01-05", "Costco", []store.Item{
		{Product: "Milk", Unit: "gal", Quantity: 2, PriceCents: 700}, // 3.50/gal
		{Product: "Eggs", Unit: "dozen", Quantity: 1, PriceCents: 399},
	}); err != nil {
		t.Fatal(err)
	}
	// Same store and product names in different case reuse existing rows.
	if err := r.CreateReceipt(ctx, "2026-02-05", "costco", []store.Item{
		{Product: "milk", Quantity: 1, PriceCents: 380}, // 3.80/gal
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateReceipt(ctx, "2026-03-01", "Aldi", []store.Item{
		{Product: "Milk", Quantity: 1, PriceCents: 320},
	}); err != nil {
		t.Fatal(err)
	}

	stores, _ := r.ListStores(ctx)
	if len(stores) != 2 {
		t.Fatalf("stores = %d, want 2", len(stores))
	}
	products, _ := r.ListProducts(ctx)
	if len(products) != 2 {
		t.Fatalf("products = %d, want 2", len(products))
	}

	stats, err := r.ProductStats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var milk store.ProductStats
	for _, s := range stats {
		if s.Name == "Milk" {
			milk = s
		}
	}
	if milk.Unit != "gal" || milk.Count != 3 {
		t.Fatalf("milk = %+v", milk)
	}
	if milk.LatestUnit != 320 || milk.PrevUnit != 380 || milk.MinUnit != 320 || milk.MaxUnit != 380 {
		t.Fatalf("milk stats = %+v", milk)
	}
	if math.Abs(milk.AvgUnit-350) > 1e-9 {
		t.Fatalf("avg = %v, want 350", milk.AvgUnit)
	}
	if got := milk.ChangePct(); math.Abs(got-(-15.789)) > 0.01 {
		t.Fatalf("change = %v", got)
	}

	hist, _ := r.ListPurchases(ctx, store.Filter{ProductID: milk.ID})
	if len(hist) != 3 || hist[0].Date != "2026-03-01" {
		t.Fatalf("history order wrong: %+v", hist)
	}
	by := store.SummarizeByStore(hist)
	if by[0].StoreName != "Aldi" || by[1].Count != 2 || by[1].LatestUnit != 380 {
		t.Fatalf("by store = %+v", by)
	}

	ranged, _ := r.ListPurchases(ctx, store.Filter{From: "2026-02-01", To: "2026-02-28"})
	if len(ranged) != 1 {
		t.Fatalf("date filter = %d, want 1", len(ranged))
	}
}

func TestDeleteRules(t *testing.T) {
	ctx := context.Background()
	r := newRepo(t)
	if err := r.CreateReceipt(ctx, "2026-01-05", "Aldi", []store.Item{{Product: "Bread", Quantity: 1, PriceCents: 250}}); err != nil {
		t.Fatal(err)
	}
	stores, _ := r.ListStores(ctx)
	if err := r.DeleteStore(ctx, stores[0].ID); !errors.Is(err, store.ErrInUse) {
		t.Fatalf("delete used store: err = %v, want ErrInUse", err)
	}
	ps, _ := r.ListPurchases(ctx, store.Filter{})
	if err := r.DeletePurchase(ctx, ps[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := r.DeleteStore(ctx, stores[0].ID); err != nil {
		t.Fatalf("delete unused store: %v", err)
	}
	if err := r.DeletePurchase(ctx, 999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if _, err := r.CreateStore(ctx, "X", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CreateStore(ctx, "x", ""); !errors.Is(err, store.ErrDuplicate) {
		t.Fatalf("err = %v, want ErrDuplicate", err)
	}
}
