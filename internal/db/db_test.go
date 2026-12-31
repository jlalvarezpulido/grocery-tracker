package db

import (
	"path/filepath"
	"testing"
)

func TestBackupRoundTrip(t *testing.T) {
	dir := t.TempDir()
	d, err := Open(filepath.Join(dir, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, q := range []string{
		`INSERT INTO stores(name) VALUES ('Aldi')`,
		`INSERT INTO products(name, unit) VALUES ('Milk', 'gal')`,
		`INSERT INTO purchases(product_id, store_id, purchase_date, price_cents, quantity) VALUES (1, 1, '2026-01-01', 329, 1)`,
		`INSERT INTO purchases(product_id, store_id, purchase_date, price_cents, quantity) VALUES (1, 1, '2026-02-01', 349, 1)`,
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	want, err := Count(d)
	if err != nil {
		t.Fatal(err)
	}

	name, err := Backup(d, filepath.Join(dir, "backups"), 1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	got, err := Count(b)
	if err != nil {
		t.Fatal(err)
	}
	if got != want || got.Purchases != 2 {
		t.Fatalf("backup counts = %+v, want %+v", got, want)
	}
}
