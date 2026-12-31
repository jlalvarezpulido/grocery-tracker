package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"grocery-tracker/internal/db"
	"grocery-tracker/internal/store"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	s, err := NewServer(store.New(d))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func do(t *testing.T, s *Server, method, target string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if form != nil {
		req = httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		req = httptest.NewRequest(method, target, nil)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func TestEndToEnd(t *testing.T) {
	s := newTestServer(t)

	// Every page renders on an empty database.
	for _, p := range []string{"/", "/purchases", "/purchases/new", "/products", "/stores", "/healthz", "/static/app.css"} {
		if rec := do(t, s, "GET", p, nil); rec.Code != 200 {
			t.Fatalf("GET %s = %d: %s", p, rec.Code, rec.Body)
		}
	}

	form := url.Values{
		"date":    {"2026-01-10"},
		"store":   {"Costco"},
		"product": {"Milk", "Apples", ""},
		"qty":     {"2", "3", ""},
		"unit":    {"gal", "lb", ""},
		"price":   {"$7.00", "4,50", ""},
		"notes":   {"", "Honeycrisp", ""},
	}
	rec := do(t, s, "POST", "/purchases", form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST receipt = %d: %s", rec.Code, rec.Body)
	}
	form.Set("date", "2026-02-10")
	form["price"] = []string{"8.00", "4.20", ""}
	if rec := do(t, s, "POST", "/purchases", form); rec.Code != http.StatusSeeOther {
		t.Fatalf("POST receipt 2 = %d", rec.Code)
	}

	// Validation errors re-render with 422.
	bad := url.Values{"date": {"nope"}, "store": {""}, "product": {"Milk"}, "qty": {"-1"}, "price": {"abc"}, "unit": {""}, "notes": {""}}
	rec = do(t, s, "POST", "/purchases", bad)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "store is required") {
		t.Fatalf("bad receipt = %d: %s", rec.Code, rec.Body)
	}

	rec = do(t, s, "GET", "/", nil)
	body := rec.Body.String()
	if !strings.Contains(body, "Milk") || !strings.Contains(body, "▲ +14.3%") {
		t.Fatalf("dashboard missing price change:\n%s", body)
	}

	rec = do(t, s, "GET", "/products/1", nil)
	body = rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "<svg class=\"chart\"") || !strings.Contains(body, "$4.00") {
		t.Fatalf("product page = %d:\n%s", rec.Code, body)
	}
	if strings.Contains(body, "ZgotmplZ") {
		t.Fatal("template produced ZgotmplZ (unsafe value filtered)")
	}
	if rec := do(t, s, "GET", "/stores", nil); strings.Contains(rec.Body.String(), "ZgotmplZ") {
		t.Fatal("stores page produced ZgotmplZ")
	}

	rec = do(t, s, "GET", "/export.csv", nil)
	csv := rec.Body.String()
	if !strings.Contains(csv, "2026-01-10,Costco,Apples,,lb,3,4.50,1.5000,Honeycrisp") {
		t.Fatalf("csv:\n%s", csv)
	}

	// Edit a purchase, then delete it.
	rec = do(t, s, "POST", "/purchases/1", url.Values{"date": {"2026-01-11"}, "product_id": {"1"}, "store_id": {"1"}, "qty": {"1"}, "price": {"3.99"}, "notes": {"x"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("update = %d: %s", rec.Code, rec.Body)
	}
	if rec := do(t, s, "POST", "/stores/1/delete", url.Values{}); !strings.Contains(rec.Header().Get("Location"), "delete") {
		t.Fatalf("deleting a used store should be refused, got Location %q", rec.Header().Get("Location"))
	}
	if rec := do(t, s, "POST", "/purchases/1/delete", url.Values{"back": {"//evil.example"}}); rec.Header().Get("Location")[:10] != "/purchases" {
		t.Fatalf("open redirect: %q", rec.Header().Get("Location"))
	}
	if rec := do(t, s, "GET", "/purchases/999/edit", nil); rec.Code != 404 {
		t.Fatalf("missing purchase = %d", rec.Code)
	}
}

func TestParseMoney(t *testing.T) {
	cases := map[string]int64{"3.49": 349, "$3.49": 349, "3,49": 349, "1,299.00": 129900, "1,299": 129900, "10": 1000}
	for in, want := range cases {
		got, err := parseMoney(in)
		if err != nil || got != want {
			t.Errorf("parseMoney(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0", "-1", "abc", "0.001"} {
		if _, err := parseMoney(in); err == nil {
			t.Errorf("parseMoney(%q) should fail", in)
		}
	}
}
