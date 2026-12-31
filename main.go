// Command grocery-tracker is a small self-hosted web app for recording
// grocery prices and seeing how they change over time.
//
//	grocery-tracker [-addr :5001] [-db grocery.db]          run the web server
//	grocery-tracker backup [-db grocery.db] [-dir backups] [-keep 14]
//	grocery-tracker count [-db grocery.db]                   print row counts
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"grocery-tracker/internal/db"
	"grocery-tracker/internal/store"
	"grocery-tracker/internal/web"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "backup" {
		if err := runBackup(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "count" {
		if err := runCount(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	addr := flag.String("addr", env("ADDR", ":5001"), "listen address (env ADDR)")
	dbPath := flag.String("db", env("DB_PATH", "grocery.db"), "SQLite database file (env DB_PATH)")
	flag.Parse()
	if err := runServer(*addr, *dbPath); err != nil {
		log.Fatal(err)
	}
}

func runServer(addr, dbPath string) error {
	d, err := db.Open(dbPath)
	if err != nil {
		return err
	}
	defer d.Close()

	srv, err := web.NewServer(store.New(d))
	if err != nil {
		return err
	}
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           logRequests(srv),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() {
		log.Printf("grocery-tracker listening on %s (db: %s)", addr, dbPath)
		errCh <- httpSrv.ListenAndServe()
	}()
	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Print("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutdownCtx)
	}
	return nil
}

func runBackup(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	dbPath := fs.String("db", env("DB_PATH", "grocery.db"), "SQLite database file (env DB_PATH)")
	dir := fs.String("dir", env("BACKUP_DIR", "backups"), "backup directory (env BACKUP_DIR)")
	keep := fs.Int("keep", 14, "number of backups to keep (0 = all)")
	fs.Parse(args)
	if _, err := os.Stat(*dbPath); err != nil {
		return fmt.Errorf("database %s: %w", *dbPath, err)
	}
	d, err := db.Open(*dbPath)
	if err != nil {
		return err
	}
	defer d.Close()
	name, err := db.Backup(d, *dir, *keep)
	if err != nil {
		return err
	}
	fmt.Println("backup written:", name)
	return nil
}

func runCount(args []string) error {
	fs := flag.NewFlagSet("count", flag.ExitOnError)
	dbPath := fs.String("db", env("DB_PATH", "grocery.db"), "SQLite database file (env DB_PATH)")
	fs.Parse(args)
	if _, err := os.Stat(*dbPath); err != nil {
		return fmt.Errorf("database %s: %w", *dbPath, err)
	}
	d, err := db.Open(*dbPath)
	if err != nil {
		return err
	}
	defer d.Close()
	c, err := db.Count(d)
	if err != nil {
		return err
	}
	fmt.Printf("%d purchases, %d products, %d stores\n", c.Purchases, c.Products, c.Stores)
	return nil
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) { w.status = code; w.ResponseWriter.WriteHeader(code) }

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		if r.URL.Path != "/healthz" && !isStatic(r.URL.Path) {
			log.Printf("%s %s %d %s %s", r.Method, r.URL.Path, sw.status, time.Since(start).Round(time.Millisecond), r.RemoteAddr)
		}
	})
}

func isStatic(p string) bool { return len(p) >= 8 && p[:8] == "/static/" }
