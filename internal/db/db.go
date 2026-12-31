// Package db opens the SQLite database and applies embedded migrations.
package db

import (
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver (no CGO)
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Open opens (creating if needed) the database at dbPath and migrates it.
func Open(dbPath string) (*sql.DB, error) {
	dsn := dbPath + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)"
	d, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// One connection: SQLite has a single writer anyway, and this keeps
	// pragmas consistent. Callers must close rows before issuing new queries.
	d.SetMaxOpenConns(1)
	if err := d.Ping(); err != nil {
		d.Close()
		return nil, fmt.Errorf("open %s: %w", dbPath, err)
	}
	if err := migrate(d); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

func migrate(d *sql.DB) error {
	if _, err := d.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version    TEXT PRIMARY KEY,
		applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP)`); err != nil {
		return err
	}
	names, err := fs.Glob(migrationFS, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		version := strings.TrimSuffix(path.Base(name), ".sql")
		var n int
		if err := d.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, version).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		body, err := migrationFS.ReadFile(name)
		if err != nil {
			return err
		}
		tx, err := d.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", version, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version) VALUES (?)`, version); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Counts holds the number of rows in each table.
type Counts struct{ Purchases, Products, Stores int }

// Count returns the number of purchases, products and stores.
func Count(d *sql.DB) (Counts, error) {
	var c Counts
	err := d.QueryRow(`SELECT (SELECT COUNT(*) FROM purchases), (SELECT COUNT(*) FROM products), (SELECT COUNT(*) FROM stores)`).
		Scan(&c.Purchases, &c.Products, &c.Stores)
	return c, err
}

// Backup writes a consistent copy of the database into dir and keeps only
// the newest `keep` backups. It returns the path of the new backup.
func Backup(d *sql.DB, dir string, keep int) (string, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	name := filepath.Join(dir, "grocery-"+time.Now().Format("20060102-150405")+".db")
	if _, err := d.Exec(`VACUUM INTO ?`, name); err != nil {
		return "", fmt.Errorf("backup: %w", err)
	}
	matches, err := filepath.Glob(filepath.Join(dir, "grocery-*.db"))
	if err != nil {
		return name, err
	}
	sort.Strings(matches) // timestamped names sort chronologically
	for keep > 0 && len(matches) > keep {
		os.Remove(matches[0])
		matches = matches[1:]
	}
	return name, nil
}
