package web

import (
	"fmt"
	"html"
	"html/template"
	"math"
	"sort"
	"strings"
	"time"

	"grocery-tracker/internal/store"
)

// Stores get one of 8 categorical color slots (CSS classes s0..s7, colors
// defined per theme in app.css); the 9th store onward shares the gray slot s8.
// A store keeps its slot everywhere because the slot comes from its ID order,
// not from how many stores happen to appear in one chart.
const numSlots = 8

// storeSlot maps a store's rank (0-based, by ID) to its CSS color class.
func storeSlot(rank int) string {
	if rank >= 0 && rank < numSlots {
		return fmt.Sprintf("s%d", rank)
	}
	return fmt.Sprintf("s%d", numSlots)
}

type series struct {
	name   string
	slot   string
	points []store.Purchase
}

// priceChart renders the unit-price history of one product as an SVG line
// chart with one series per store. history may be in any order.
// storeRank maps store ID -> color slot.
func priceChart(history []store.Purchase, unit string, storeRank map[int64]int) template.HTML {
	if len(history) == 0 {
		return ""
	}
	const (
		W, H                 = 760.0, 280.0
		padL, padR, padT, padB = 64.0, 20.0, 16.0, 36.0
	)
	pts := append([]store.Purchase(nil), history...)
	sort.SliceStable(pts, func(i, j int) bool {
		if pts[i].Date != pts[j].Date {
			return pts[i].Date < pts[j].Date
		}
		return pts[i].ID < pts[j].ID
	})

	parse := func(d string) float64 {
		t, err := time.Parse("2006-01-02", d)
		if err != nil {
			return 0
		}
		return float64(t.Unix())
	}
	minX, maxX := parse(pts[0].Date), parse(pts[len(pts)-1].Date)
	minY, maxY := math.Inf(1), math.Inf(-1)
	for _, p := range pts {
		u := p.UnitPriceCents()
		minY, maxY = math.Min(minY, u), math.Max(maxY, u)
	}
	// Y axis from a rounded floor below the data to a nice ceiling above it.
	lo, hi, step := niceScale(minY, maxY)

	plotW, plotH := W-padL-padR, H-padT-padB
	x := func(d string) float64 {
		if maxX == minX {
			return padL + plotW/2
		}
		return padL + (parse(d)-minX)/(maxX-minX)*plotW
	}
	y := func(v float64) float64 { return padT + (hi-v)/(hi-lo)*plotH }

	// Group into series by store, ordered by color slot.
	byStore := map[int64]*series{}
	var order []int64
	for _, p := range pts {
		s, ok := byStore[p.StoreID]
		if !ok {
			s = &series{name: p.StoreName, slot: storeSlot(storeRank[p.StoreID])}
			byStore[p.StoreID] = s
			order = append(order, p.StoreID)
		}
		s.points = append(s.points, p)
	}
	sort.SliceStable(order, func(i, j int) bool { return storeRank[order[i]] < storeRank[order[j]] })

	var b strings.Builder
	// Legend (HTML, above the chart) whenever there is more than one store.
	if len(order) > 1 {
		b.WriteString(`<div class="legend">`)
		for _, id := range order {
			s := byStore[id]
			fmt.Fprintf(&b, `<span><i class="%s"></i>%s</span>`, s.slot, html.EscapeString(s.name))
		}
		b.WriteString(`</div>`)
	}

	fmt.Fprintf(&b, `<svg class="chart" viewBox="0 0 %.0f %.0f" role="img" aria-label="Unit price over time">`, W, H)
	// Grid + y labels.
	for v := lo; v <= hi+step/2; v += step {
		yy := y(v)
		fmt.Fprintf(&b, `<line class="grid" x1="%.1f" x2="%.1f" y1="%.1f" y2="%.1f"/>`, padL, W-padR, yy, yy)
		fmt.Fprintf(&b, `<text class="tick" x="%.1f" y="%.1f" text-anchor="end">%s</text>`, padL-8, yy+4, fmtUnitPrice(v))
	}
	fmt.Fprintf(&b, `<text class="tick" x="%.1f" y="%.1f" text-anchor="start">per %s</text>`, 4.0, padT-4+8, html.EscapeString(unit))
	// X labels: first, middle, last distinct dates.
	dates := []string{pts[0].Date}
	if mid := pts[len(pts)/2].Date; mid != dates[0] && mid != pts[len(pts)-1].Date {
		dates = append(dates, mid)
	}
	if last := pts[len(pts)-1].Date; last != dates[0] {
		dates = append(dates, last)
	}
	for i, d := range dates {
		anchor := "middle"
		if len(dates) > 1 && i == 0 {
			anchor = "start"
		} else if len(dates) > 1 && i == len(dates)-1 {
			anchor = "end"
		}
		fmt.Fprintf(&b, `<text class="tick" x="%.1f" y="%.1f" text-anchor="%s">%s</text>`, x(d), H-10, anchor, fmtShortDate(d))
	}
	// Lines, then markers on top.
	for _, id := range order {
		s := byStore[id]
		if len(s.points) < 2 {
			continue
		}
		var path strings.Builder
		for i, p := range s.points {
			cmd := "L"
			if i == 0 {
				cmd = "M"
			}
			fmt.Fprintf(&path, "%s%.1f %.1f ", cmd, x(p.Date), y(p.UnitPriceCents()))
		}
		fmt.Fprintf(&b, `<path class="line %s" d="%s"/>`, s.slot, strings.TrimSpace(path.String()))
	}
	for _, id := range order {
		s := byStore[id]
		for _, p := range s.points {
			cx, cy := x(p.Date), y(p.UnitPriceCents())
			tip := fmt.Sprintf("%s · %s\n%s per %s (%s for %s)", p.Date, p.StoreName,
				fmtUnitPrice(p.UnitPriceCents()), unit, fmtMoney(p.PriceCents), fmtQty(p.Quantity))
			fmt.Fprintf(&b, `<g class="pt"><circle class="hit" cx="%.1f" cy="%.1f" r="11"/><circle class="dot %s" cx="%.1f" cy="%.1f" r="4.5"/><title>%s</title></g>`,
				cx, cy, s.slot, cx, cy, html.EscapeString(tip))
		}
	}
	b.WriteString(`</svg>`)
	return template.HTML(b.String())
}

// niceScale returns axis bounds and a tick step covering [min, max] in ~4 steps.
func niceScale(min, max float64) (lo, hi, step float64) {
	if max == min {
		pad := math.Max(math.Abs(max)*0.1, 1)
		min, max = min-pad, max+pad
	}
	raw := (max - min) / 4
	mag := math.Pow(10, math.Floor(math.Log10(raw)))
	switch n := raw / mag; {
	case n <= 1:
		step = mag
	case n <= 2:
		step = 2 * mag
	case n <= 5:
		step = 5 * mag
	default:
		step = 10 * mag
	}
	lo = math.Floor(min/step) * step
	hi = math.Ceil(max/step) * step
	if lo < 0 {
		lo = 0
	}
	if hi <= lo {
		hi = lo + step
	}
	return lo, hi, step
}

func fmtShortDate(d string) string {
	t, err := time.Parse("2006-01-02", d)
	if err != nil {
		return d
	}
	return t.Format("Jan 2, 2006")
}
