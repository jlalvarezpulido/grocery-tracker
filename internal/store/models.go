// Package store holds the data access layer for stores, products and purchases.
package store

import (
	"errors"
	"sort"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrInUse     = errors.New("it still has purchases; delete or move those first")
	ErrDuplicate = errors.New("that name already exists")
)

type Store struct {
	ID            int64
	Name          string
	Location      string
	PurchaseCount int
}

type Product struct {
	ID       int64
	Name     string
	Category string
	Unit     string
}

type Purchase struct {
	ID              int64
	ProductID       int64
	ProductName     string
	ProductUnit     string
	ProductCategory string
	StoreID         int64
	StoreName       string
	Date            string // YYYY-MM-DD
	PriceCents      int64  // total paid for this line
	Quantity        float64
	Notes           string
}

// UnitPriceCents is the price per product unit, in cents.
func (p Purchase) UnitPriceCents() float64 {
	if p.Quantity <= 0 {
		return 0
	}
	return float64(p.PriceCents) / p.Quantity
}

// Item is one line of a receipt being entered.
type Item struct {
	Product    string
	Unit       string // used only when the product is new
	Category   string // used only when the product is new
	Quantity   float64
	PriceCents int64
	Notes      string
}

// ProductStats summarises the price history of one product (unit prices in cents).
type ProductStats struct {
	Product
	Count      int
	LatestDate string
	LatestUnit float64
	PrevUnit   float64
	HasPrev    bool
	MinUnit    float64
	MaxUnit    float64
	AvgUnit    float64
}

// ChangePct is the change of the latest unit price vs the previous purchase.
func (s ProductStats) ChangePct() float64 {
	if !s.HasPrev || s.PrevUnit == 0 {
		return 0
	}
	return (s.LatestUnit - s.PrevUnit) / s.PrevUnit * 100
}

// StoreSummary is a product's price picture at one store.
type StoreSummary struct {
	StoreID    int64
	StoreName  string
	Count      int
	LatestDate string
	LatestUnit float64
	AvgUnit    float64
	MinUnit    float64
}

// SummarizeByStore groups a product's purchases by store, cheapest average first.
func SummarizeByStore(history []Purchase) []StoreSummary {
	idx := map[int64]int{}
	var out []StoreSummary
	sums := map[int64]float64{}
	for _, p := range history {
		u := p.UnitPriceCents()
		i, ok := idx[p.StoreID]
		if !ok {
			idx[p.StoreID] = len(out)
			out = append(out, StoreSummary{StoreID: p.StoreID, StoreName: p.StoreName, MinUnit: u})
			i = len(out) - 1
		}
		s := &out[i]
		s.Count++
		sums[p.StoreID] += u
		if p.Date > s.LatestDate || s.LatestDate == "" {
			s.LatestDate, s.LatestUnit = p.Date, u
		}
		if u < s.MinUnit {
			s.MinUnit = u
		}
	}
	for i := range out {
		out[i].AvgUnit = sums[out[i].StoreID] / float64(out[i].Count)
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].AvgUnit < out[b].AvgUnit })
	return out
}
