package web

import (
	"errors"
	"fmt"
	"html/template"
	"math"
	"strconv"
	"strings"
	"time"

	"grocery-tracker/internal/store"
)

// Currency symbol shown in the UI.
const currency = "$"

func fmtMoney(cents int64) string {
	return fmt.Sprintf("%s%.2f", currency, float64(cents)/100)
}

// fmtUnitPrice formats a unit price given in (fractional) cents. Small unit
// prices (e.g. per ounce) get a third decimal so differences stay visible.
func fmtUnitPrice(cents float64) string {
	if cents < 10 {
		return fmt.Sprintf("%s%.3f", currency, cents/100)
	}
	return fmt.Sprintf("%s%.2f", currency, cents/100)
}

func fmtQty(q float64) string { return strconv.FormatFloat(q, 'f', -1, 64) }

// moneyInput formats cents for an <input> value, without the currency symbol.
func moneyInput(cents int64) string { return fmt.Sprintf("%.2f", float64(cents)/100) }

// normalizeNumber accepts "3.49", "$3.49", "1,299.00" and the comma-decimal "3,49".
func normalizeNumber(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, currency, ""))
	s = strings.ReplaceAll(s, " ", "")
	if strings.Contains(s, ",") && !strings.Contains(s, ".") {
		parts := strings.Split(s, ",")
		if len(parts) == 2 && len(parts[1]) != 3 {
			return parts[0] + "." + parts[1] // decimal comma
		}
	}
	return strings.ReplaceAll(s, ",", "")
}

func parseMoney(s string) (int64, error) {
	s = normalizeNumber(s)
	if s == "" {
		return 0, errors.New("price is required")
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
		return 0, errors.New("price must be a positive number")
	}
	c := int64(math.Round(f * 100))
	if c <= 0 {
		return 0, errors.New("price must be at least 0.01")
	}
	return c, nil
}

func parseQty(s string) (float64, error) {
	s = normalizeNumber(s)
	if s == "" {
		return 1, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
		return 0, errors.New("quantity must be a positive number")
	}
	return f, nil
}

func parseDate(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("date is required")
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return "", errors.New("date must look like 2026-01-31")
	}
	return t.Format("2006-01-02"), nil
}

// changeHTML renders the latest-vs-previous unit price change.
// Price going up is shown as bad (red), down as good (green); arrow + sign
// carry the meaning too, so it is not color alone.
func changeHTML(s store.ProductStats) template.HTML {
	if !s.HasPrev {
		return template.HTML(`<span class="muted">—</span>`)
	}
	pct := s.ChangePct()
	switch {
	case math.Abs(pct) < 0.05:
		return template.HTML(`<span class="flat">= 0%</span>`)
	case pct > 0:
		return template.HTML(fmt.Sprintf(`<span class="up" title="more expensive than last time">▲ +%.1f%%</span>`, pct))
	default:
		return template.HTML(fmt.Sprintf(`<span class="down" title="cheaper than last time">▼ %.1f%%</span>`, pct))
	}
}

var funcs = template.FuncMap{
	"money":     fmtMoney,
	"unitPrice": fmtUnitPrice,
	"qty":       fmtQty,
	"moneyIn":   moneyInput,
	"change":    changeHTML,
	"hasPrefix": strings.HasPrefix,
	"shortDate": fmtShortDate,
}
