// Package web serves the HTML user interface.
package web

import (
	"bytes"
	"embed"
	"encoding/csv"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"grocery-tracker/internal/store"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

type Server struct {
	repo  *store.Repo
	pages map[string]*template.Template
	mux   *http.ServeMux
}

func NewServer(repo *store.Repo) (*Server, error) {
	s := &Server{repo: repo, pages: map[string]*template.Template{}, mux: http.NewServeMux()}
	names, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		base := strings.TrimPrefix(n, "templates/")
		if base == "layout.html" {
			continue
		}
		t, err := template.New("").Funcs(funcs).ParseFS(templateFS, "templates/layout.html", n)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", n, err)
		}
		s.pages[strings.TrimSuffix(base, ".html")] = t
	}
	s.routes()
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

func (s *Server) routes() {
	static, _ := fs.Sub(staticFS, "static")
	s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "ok") })

	s.mux.HandleFunc("GET /{$}", s.dashboard)

	s.mux.HandleFunc("GET /purchases", s.purchaseList)
	s.mux.HandleFunc("GET /purchases/new", s.receiptForm)
	s.mux.HandleFunc("POST /purchases", s.receiptCreate)
	s.mux.HandleFunc("GET /purchases/{id}/edit", s.purchaseEdit)
	s.mux.HandleFunc("POST /purchases/{id}", s.purchaseUpdate)
	s.mux.HandleFunc("POST /purchases/{id}/delete", s.purchaseDelete)

	s.mux.HandleFunc("GET /products", s.productList)
	s.mux.HandleFunc("GET /products/{id}", s.productDetail)
	s.mux.HandleFunc("GET /products/{id}/edit", s.productEdit)
	s.mux.HandleFunc("POST /products/{id}", s.productUpdate)
	s.mux.HandleFunc("POST /products/{id}/delete", s.productDelete)

	s.mux.HandleFunc("GET /stores", s.storeList)
	s.mux.HandleFunc("POST /stores", s.storeCreate)
	s.mux.HandleFunc("GET /stores/{id}/edit", s.storeEdit)
	s.mux.HandleFunc("POST /stores/{id}", s.storeUpdate)
	s.mux.HandleFunc("POST /stores/{id}/delete", s.storeDelete)

	s.mux.HandleFunc("GET /export.csv", s.exportCSV)
}

// ---------- helpers ----------

type data map[string]any

func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, page string, d data) {
	t, ok := s.pages[page]
	if !ok {
		s.serverError(w, fmt.Errorf("no template %q", page))
		return
	}
	if d == nil {
		d = data{}
	}
	d["Msg"] = r.URL.Query().Get("msg")
	d["Path"] = r.URL.Path
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", d); err != nil {
		s.serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

func (s *Server) serverError(w http.ResponseWriter, err error) {
	log.Printf("error: %v", err)
	http.Error(w, "Something went wrong. Check the server log.", http.StatusInternalServerError)
}

// fail handles repo errors: 404 for not found, 500 otherwise.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	s.serverError(w, err)
}

func redirect(w http.ResponseWriter, r *http.Request, to, msg string) {
	if msg != "" {
		sep := "?"
		if strings.Contains(to, "?") {
			sep = "&"
		}
		to += sep + "msg=" + url.QueryEscape(msg)
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

func formID(r *http.Request, key string) int64 {
	id, _ := strconv.ParseInt(r.FormValue(key), 10, 64)
	return id
}

func today() string { return time.Now().Format("2006-01-02") }

// storeRanks gives each store a stable color slot by ID order.
func (s *Server) storeRanks(r *http.Request) (map[int64]int, error) {
	stores, err := s.repo.ListStores(r.Context())
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(stores))
	for i, st := range stores {
		ids[i] = st.ID
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	m := make(map[int64]int, len(ids))
	for i, id := range ids {
		m[id] = i
	}
	return m, nil
}

// ---------- dashboard ----------

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	recent, err := s.repo.ListPurchases(ctx, store.Filter{Limit: 15})
	if err != nil {
		s.serverError(w, err)
		return
	}
	stats, err := s.repo.ProductStats(ctx)
	if err != nil {
		s.serverError(w, err)
		return
	}
	var watched []store.ProductStats
	var ups, downs int
	for _, st := range stats {
		if st.Count == 0 {
			continue
		}
		watched = append(watched, st)
		if st.HasPrev {
			if p := st.ChangePct(); p >= 0.05 {
				ups++
			} else if p <= -0.05 {
				downs++
			}
		}
	}
	// Most recently bought first.
	sort.SliceStable(watched, func(i, j int) bool { return watched[i].LatestDate > watched[j].LatestDate })
	if len(watched) > 20 {
		watched = watched[:20]
	}
	s.render(w, r, http.StatusOK, "dashboard", data{
		"Title":    "Dashboard",
		"Recent":   recent,
		"Watched":  watched,
		"Products": len(stats),
		"Ups":      ups,
		"Downs":    downs,
	})
}

// ---------- purchases ----------

func (s *Server) purchaseList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	f := store.Filter{
		ProductID: formID(r, "product"),
		StoreID:   formID(r, "store"),
		From:      q.Get("from"),
		To:        q.Get("to"),
	}
	if f.From != "" {
		if _, err := parseDate(f.From); err != nil {
			f.From = ""
		}
	}
	if f.To != "" {
		if _, err := parseDate(f.To); err != nil {
			f.To = ""
		}
	}
	purchases, err := s.repo.ListPurchases(ctx, f)
	if err != nil {
		s.serverError(w, err)
		return
	}
	products, err := s.repo.ListProducts(ctx)
	if err != nil {
		s.serverError(w, err)
		return
	}
	stores, err := s.repo.ListStores(ctx)
	if err != nil {
		s.serverError(w, err)
		return
	}
	var total int64
	for _, p := range purchases {
		total += p.PriceCents
	}
	s.render(w, r, http.StatusOK, "purchases", data{
		"Title": "Purchases", "Purchases": purchases, "Products": products, "Stores": stores,
		"F": f, "Total": total,
	})
}

type rowInput struct{ Product, Unit, Qty, Price, Notes string }

func (s *Server) renderReceipt(w http.ResponseWriter, r *http.Request, status int, date, storeName string, rows []rowInput, errs []string) {
	ctx := r.Context()
	products, err := s.repo.ListProducts(ctx)
	if err != nil {
		s.serverError(w, err)
		return
	}
	stores, err := s.repo.ListStores(ctx)
	if err != nil {
		s.serverError(w, err)
		return
	}
	for len(rows) < 3 {
		rows = append(rows, rowInput{})
	}
	s.render(w, r, status, "receipt", data{
		"Title": "Add purchases", "Date": date, "Store": storeName, "Rows": rows,
		"Errors": errs, "Products": products, "Stores": stores,
		"Units": []string{"each", "lb", "oz", "kg", "g", "gal", "qt", "l", "ml", "fl oz", "dozen", "pack"},
	})
}

func (s *Server) receiptForm(w http.ResponseWriter, r *http.Request) {
	s.renderReceipt(w, r, http.StatusOK, today(), r.URL.Query().Get("store"), nil, nil)
}

func (s *Server) receiptCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	var errs []string
	rawDate := r.FormValue("date")
	storeName := strings.TrimSpace(r.FormValue("store"))
	date, err := parseDate(rawDate)
	if err != nil {
		errs = append(errs, err.Error())
	}
	if storeName == "" {
		errs = append(errs, "store is required")
	}
	get := func(key string, i int) string {
		v := r.Form[key]
		if i < len(v) {
			return strings.TrimSpace(v[i])
		}
		return ""
	}
	var rows []rowInput
	var items []store.Item
	for i := range r.Form["product"] {
		row := rowInput{get("product", i), get("unit", i), get("qty", i), get("price", i), get("notes", i)}
		if row.Product == "" && row.Qty == "" && row.Price == "" && row.Notes == "" {
			continue // blank line
		}
		rows = append(rows, row)
		n := len(rows)
		if row.Product == "" {
			errs = append(errs, fmt.Sprintf("item %d: product is required", n))
		}
		qty, err := parseQty(row.Qty)
		if err != nil {
			errs = append(errs, fmt.Sprintf("item %d: %v", n, err))
		}
		price, err := parseMoney(row.Price)
		if err != nil {
			errs = append(errs, fmt.Sprintf("item %d: %v", n, err))
		}
		items = append(items, store.Item{Product: row.Product, Unit: row.Unit, Quantity: qty, PriceCents: price, Notes: row.Notes})
	}
	if len(rows) == 0 {
		errs = append(errs, "add at least one item")
	}
	if len(errs) > 0 {
		s.renderReceipt(w, r, http.StatusUnprocessableEntity, rawDate, storeName, rows, errs)
		return
	}
	if err := s.repo.CreateReceipt(r.Context(), date, storeName, items); err != nil {
		s.serverError(w, err)
		return
	}
	noun := "items"
	if len(items) == 1 {
		noun = "item"
	}
	redirect(w, r, "/purchases", fmt.Sprintf("Saved %d %s from %s on %s.", len(items), noun, storeName, date))
}

func (s *Server) purchaseEditPage(w http.ResponseWriter, r *http.Request, status int, p store.Purchase, price, qty string, errs []string) {
	ctx := r.Context()
	products, err := s.repo.ListProducts(ctx)
	if err != nil {
		s.serverError(w, err)
		return
	}
	stores, err := s.repo.ListStores(ctx)
	if err != nil {
		s.serverError(w, err)
		return
	}
	s.render(w, r, status, "purchase_edit", data{
		"Title": "Edit purchase", "P": p, "Price": price, "Qty": qty, "Errors": errs,
		"Products": products, "Stores": stores,
	})
}

func (s *Server) purchaseEdit(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	p, err := s.repo.GetPurchase(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.purchaseEditPage(w, r, http.StatusOK, p, moneyInput(p.PriceCents), fmtQty(p.Quantity), nil)
}

func (s *Server) purchaseUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	if _, err := s.repo.GetPurchase(ctx, id); err != nil {
		s.fail(w, r, err)
		return
	}
	p := store.Purchase{ID: id, ProductID: formID(r, "product_id"), StoreID: formID(r, "store_id"),
		Notes: strings.TrimSpace(r.FormValue("notes"))}
	var errs []string
	var err error
	if p.Date, err = parseDate(r.FormValue("date")); err != nil {
		errs = append(errs, err.Error())
		p.Date = r.FormValue("date")
	}
	if p.Quantity, err = parseQty(r.FormValue("qty")); err != nil {
		errs = append(errs, err.Error())
	}
	if p.PriceCents, err = parseMoney(r.FormValue("price")); err != nil {
		errs = append(errs, err.Error())
	}
	if _, err := s.repo.GetProduct(ctx, p.ProductID); err != nil {
		errs = append(errs, "choose a product")
	}
	if _, err := s.repo.GetStore(ctx, p.StoreID); err != nil {
		errs = append(errs, "choose a store")
	}
	if len(errs) > 0 {
		s.purchaseEditPage(w, r, http.StatusUnprocessableEntity, p, r.FormValue("price"), r.FormValue("qty"), errs)
		return
	}
	if err := s.repo.UpdatePurchase(ctx, p); err != nil {
		s.fail(w, r, err)
		return
	}
	redirect(w, r, fmt.Sprintf("/products/%d", p.ProductID), "Purchase updated.")
}

func (s *Server) purchaseDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if err := s.repo.DeletePurchase(r.Context(), id); err != nil {
		s.fail(w, r, err)
		return
	}
	back := "/purchases"
	if ref := r.FormValue("back"); strings.HasPrefix(ref, "/") && !strings.HasPrefix(ref, "//") {
		back = ref
	}
	redirect(w, r, back, "Purchase deleted.")
}

// ---------- products ----------

func (s *Server) productList(w http.ResponseWriter, r *http.Request) {
	stats, err := s.repo.ProductStats(r.Context())
	if err != nil {
		s.serverError(w, err)
		return
	}
	cat := r.URL.Query().Get("category")
	cats := map[string]bool{}
	var shown []store.ProductStats
	for _, st := range stats {
		if st.Category != "" {
			cats[st.Category] = true
		}
		if cat == "" || st.Category == cat {
			shown = append(shown, st)
		}
	}
	var categories []string
	for c := range cats {
		categories = append(categories, c)
	}
	sort.Strings(categories)
	s.render(w, r, http.StatusOK, "products", data{
		"Title": "Products", "Stats": shown, "Categories": categories, "Category": cat,
	})
}

func (s *Server) productDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	p, err := s.repo.GetProduct(ctx, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	history, err := s.repo.ListPurchases(ctx, store.Filter{ProductID: id})
	if err != nil {
		s.serverError(w, err)
		return
	}
	ranks, err := s.storeRanks(r)
	if err != nil {
		s.serverError(w, err)
		return
	}
	var st store.ProductStats
	all, err := s.repo.ProductStats(ctx)
	if err != nil {
		s.serverError(w, err)
		return
	}
	for _, x := range all {
		if x.ID == id {
			st = x
		}
	}
	s.render(w, r, http.StatusOK, "product", data{
		"Title": p.Name, "P": p, "Stats": st, "History": history,
		"ByStore": store.SummarizeByStore(history),
		"Chart":   priceChart(history, p.Unit, ranks),
	})
}

func (s *Server) productEdit(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	p, err := s.repo.GetProduct(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "product_edit", data{"Title": "Edit " + p.Name, "P": p})
}

func (s *Server) productUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	p := store.Product{ID: id, Name: strings.TrimSpace(r.FormValue("name")),
		Category: strings.TrimSpace(r.FormValue("category")), Unit: strings.TrimSpace(r.FormValue("unit"))}
	var errs []string
	if p.Name == "" {
		errs = append(errs, "name is required")
	}
	if p.Unit == "" {
		p.Unit = "each"
	}
	if len(errs) == 0 {
		err := s.repo.UpdateProduct(r.Context(), p)
		switch {
		case errors.Is(err, store.ErrDuplicate):
			errs = append(errs, "another product already has that name")
		case err != nil:
			s.fail(w, r, err)
			return
		default:
			redirect(w, r, fmt.Sprintf("/products/%d", id), "Product saved.")
			return
		}
	}
	s.render(w, r, http.StatusUnprocessableEntity, "product_edit", data{"Title": "Edit product", "P": p, "Errors": errs})
}

func (s *Server) productDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	err := s.repo.DeleteProduct(r.Context(), id)
	if errors.Is(err, store.ErrInUse) {
		redirect(w, r, fmt.Sprintf("/products/%d", id), "Can't delete this product: "+err.Error())
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	redirect(w, r, "/products", "Product deleted.")
}

// ---------- stores ----------

func (s *Server) storeList(w http.ResponseWriter, r *http.Request) {
	s.renderStores(w, r, http.StatusOK, "", "", nil)
}

func (s *Server) renderStores(w http.ResponseWriter, r *http.Request, status int, name, location string, errs []string) {
	stores, err := s.repo.ListStores(r.Context())
	if err != nil {
		s.serverError(w, err)
		return
	}
	ranks, err := s.storeRanks(r)
	if err != nil {
		s.serverError(w, err)
		return
	}
	slots := map[int64]string{}
	for id, rank := range ranks {
		slots[id] = storeSlot(rank)
	}
	s.render(w, r, status, "stores", data{
		"Title": "Stores", "Stores": stores, "Slots": slots, "Name": name, "Location": location, "Errors": errs,
	})
}

func (s *Server) storeCreate(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.FormValue("name"))
	location := strings.TrimSpace(r.FormValue("location"))
	if name == "" {
		s.renderStores(w, r, http.StatusUnprocessableEntity, name, location, []string{"name is required"})
		return
	}
	_, err := s.repo.CreateStore(r.Context(), name, location)
	if errors.Is(err, store.ErrDuplicate) {
		s.renderStores(w, r, http.StatusUnprocessableEntity, name, location, []string{"a store with that name already exists"})
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	redirect(w, r, "/stores", "Store added.")
}

func (s *Server) storeEdit(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	st, err := s.repo.GetStore(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "store_edit", data{"Title": "Edit " + st.Name, "S": st})
}

func (s *Server) storeUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	st := store.Store{ID: id, Name: strings.TrimSpace(r.FormValue("name")), Location: strings.TrimSpace(r.FormValue("location"))}
	var errs []string
	if st.Name == "" {
		errs = append(errs, "name is required")
	} else {
		err := s.repo.UpdateStore(r.Context(), id, st.Name, st.Location)
		switch {
		case errors.Is(err, store.ErrDuplicate):
			errs = append(errs, "another store already has that name")
		case err != nil:
			s.fail(w, r, err)
			return
		default:
			redirect(w, r, "/stores", "Store saved.")
			return
		}
	}
	s.render(w, r, http.StatusUnprocessableEntity, "store_edit", data{"Title": "Edit store", "S": st, "Errors": errs})
}

func (s *Server) storeDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	err := s.repo.DeleteStore(r.Context(), id)
	if errors.Is(err, store.ErrInUse) {
		redirect(w, r, "/stores", "Can't delete that store: "+err.Error())
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	redirect(w, r, "/stores", "Store deleted.")
}

// ---------- export ----------

func (s *Server) exportCSV(w http.ResponseWriter, r *http.Request) {
	purchases, err := s.repo.ListPurchases(r.Context(), store.Filter{})
	if err != nil {
		s.serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="grocery-purchases-`+today()+`.csv"`)
	cw := csv.NewWriter(w)
	cw.Write([]string{"date", "store", "product", "category", "unit", "quantity", "price", "unit_price", "notes"})
	for _, p := range purchases {
		cw.Write([]string{p.Date, p.StoreName, p.ProductName, p.ProductCategory, p.ProductUnit,
			fmtQty(p.Quantity), moneyInput(p.PriceCents),
			strconv.FormatFloat(p.UnitPriceCents()/100, 'f', 4, 64), p.Notes})
	}
	cw.Flush()
}
