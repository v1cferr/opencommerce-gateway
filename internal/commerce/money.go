// Package commerce holds the canonical commerce domain: money, products,
// variants, merchants, offers, stock, shipping by CEP and the field-level
// provenance that says how much each value can be trusted.
//
// Services (repairs, installation, subscriptions) are a future, separate
// domain with their own types and schema; they are not modeled as products.
package commerce

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Currency is an ISO 4217 alphabetic code.
type Currency string

// BRL is the only currency the gateway handles today.
const BRL Currency = "BRL"

// exponents maps each supported currency to its number of minor-unit digits.
// Adding a currency is a deliberate change: rounding rules differ.
var exponents = map[Currency]int{BRL: 2}

var (
	ErrCurrencyMismatch    = errors.New("money: currency mismatch")
	ErrUnsupportedCurrency = errors.New("money: unsupported currency")
	ErrOverflow            = errors.New("money: amount overflows int64 minor units")
	ErrInvalidAmount       = errors.New("money: invalid decimal amount")
)

// Money is an exact amount in minor units (centavos for BRL). It never uses
// floating point; JSON carries the integer as amount_minor.
type Money struct {
	AmountMinor int64    `json:"amount_minor"`
	Currency    Currency `json:"currency"`
}

// New returns minor units of a supported currency.
func New(amountMinor int64, c Currency) (Money, error) {
	if _, ok := exponents[c]; !ok {
		return Money{}, fmt.Errorf("%w: %q", ErrUnsupportedCurrency, c)
	}
	return Money{AmountMinor: amountMinor, Currency: c}, nil
}

// Parse reads a plain decimal such as "1234.5" or "-0.99" (dot separator,
// no grouping) without going through float64. More fractional digits than
// the currency allows are rejected rather than rounded: rounding is a
// business decision, not a parsing side effect.
func Parse(s string, c Currency) (Money, error) {
	exp, ok := exponents[c]
	if !ok {
		return Money{}, fmt.Errorf("%w: %q", ErrUnsupportedCurrency, c)
	}
	neg := strings.HasPrefix(s, "-")
	digits := strings.TrimPrefix(s, "-")
	whole, frac, hasDot := strings.Cut(digits, ".")
	if whole == "" || (hasDot && frac == "") || len(frac) > exp || !isDigits(whole) || !isDigits(frac) {
		return Money{}, fmt.Errorf("%w: %q", ErrInvalidAmount, s)
	}
	frac += strings.Repeat("0", exp-len(frac))
	v, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil {
		return Money{}, fmt.Errorf("%w: %q", ErrOverflow, s)
	}
	if neg {
		v = -v
	}
	return Money{AmountMinor: v, Currency: c}, nil
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Add returns m + o. Both must share a currency.
func (m Money) Add(o Money) (Money, error) {
	if m.Currency != o.Currency {
		return Money{}, fmt.Errorf("%w: %s + %s", ErrCurrencyMismatch, m.Currency, o.Currency)
	}
	if (o.AmountMinor > 0 && m.AmountMinor > math.MaxInt64-o.AmountMinor) ||
		(o.AmountMinor < 0 && m.AmountMinor < math.MinInt64-o.AmountMinor) {
		return Money{}, ErrOverflow
	}
	return Money{AmountMinor: m.AmountMinor + o.AmountMinor, Currency: m.Currency}, nil
}

// Sub returns m - o. Both must share a currency.
func (m Money) Sub(o Money) (Money, error) {
	if o.AmountMinor == math.MinInt64 {
		return Money{}, ErrOverflow
	}
	return m.Add(Money{AmountMinor: -o.AmountMinor, Currency: o.Currency})
}

// Mul returns m times an integer quantity, such as units in a cart.
func (m Money) Mul(n int64) (Money, error) {
	if n == 0 || m.AmountMinor == 0 {
		return Money{Currency: m.Currency}, nil
	}
	r := m.AmountMinor * n
	if r/n != m.AmountMinor || (m.AmountMinor == -1 && n == math.MinInt64) || (n == -1 && m.AmountMinor == math.MinInt64) {
		return Money{}, ErrOverflow
	}
	return Money{AmountMinor: r, Currency: m.Currency}, nil
}

// Split divides m into n parts that differ by at most one minor unit and
// always sum back to m; the first parts carry the remainder. This is how
// "10x de R$ 9,99" style installments are reconciled with the total.
func (m Money) Split(n int) ([]Money, error) {
	if n <= 0 {
		return nil, fmt.Errorf("money: cannot split into %d parts", n)
	}
	q := m.AmountMinor / int64(n)
	r := m.AmountMinor % int64(n)
	parts := make([]Money, n)
	for i := range parts {
		parts[i] = Money{AmountMinor: q, Currency: m.Currency}
		switch {
		case r > 0 && int64(i) < r:
			parts[i].AmountMinor++
		case r < 0 && int64(i) < -r:
			parts[i].AmountMinor--
		}
	}
	return parts, nil
}

// Cmp returns -1, 0 or +1 comparing m with o. Both must share a currency.
func (m Money) Cmp(o Money) (int, error) {
	if m.Currency != o.Currency {
		return 0, fmt.Errorf("%w: %s vs %s", ErrCurrencyMismatch, m.Currency, o.Currency)
	}
	switch {
	case m.AmountMinor < o.AmountMinor:
		return -1, nil
	case m.AmountMinor > o.AmountMinor:
		return 1, nil
	}
	return 0, nil
}

// String formats as "BRL 1234.56" for logs and debugging. Presentation in
// pt-BR ("R$ 1.234,56") belongs to the edge, not the domain.
func (m Money) String() string {
	exp, ok := exponents[m.Currency]
	if !ok {
		return fmt.Sprintf("%s %d (minor units)", m.Currency, m.AmountMinor)
	}
	sign := ""
	u := uint64(m.AmountMinor) //nolint:gosec // G115: two's complement gives the magnitude for MinInt64.
	if m.AmountMinor < 0 {
		sign = "-"
		u = -u
	}
	scale := uint64(1)
	for range exp {
		scale *= 10
	}
	return fmt.Sprintf("%s %s%d.%0*d", m.Currency, sign, u/scale, exp, u%scale)
}

// Validate checks the currency is supported.
func (m Money) Validate() error {
	if _, ok := exponents[m.Currency]; !ok {
		return fmt.Errorf("%w: %q", ErrUnsupportedCurrency, m.Currency)
	}
	return nil
}
