package resolve

import (
	"errors"
	"fmt"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// Verdict is how an offer stands against a user's hard constraints.
type Verdict string

const (
	// Match: every constraint is satisfied by verified or corroborated data.
	Match Verdict = "match"
	// Unverified: nothing rules the offer out, but at least one constraint
	// rests on unknown, inferred, stale or partly conflicting data.
	Unverified Verdict = "unverified"
	// Reject: verified data violates a constraint.
	Reject Verdict = "reject"
)

// Constraints are requirements the user stated explicitly. Zero values
// mean "no requirement".
type Constraints struct {
	MaxPrice *commerce.Money // list price at most this
	InStock  bool            // must be purchasable now
	GTIN     string          // must be exactly this item
}

// Validate rejects constraints that could never be checked.
func (c Constraints) Validate() error {
	var errs []error
	if c.MaxPrice != nil {
		if err := c.MaxPrice.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("max price: %w", err))
		}
	}
	if c.GTIN != "" {
		if _, ok := GTIN14(c.GTIN); !ok {
			errs = append(errs, errors.New("gtin: invalid check digit or length"))
		}
	}
	return errors.Join(errs...)
}

// Assessment is a verdict with the reason for each constraint not matched.
type Assessment struct {
	Verdict Verdict  `json:"verdict"`
	Reasons []string `json:"reasons,omitempty"`
}

// Check assesses o against c. It never upgrades a claim: an inferred,
// stale or unknown value can make an offer Unverified, never Match.
func Check(o commerce.Offer, c Constraints) Assessment {
	var a Assessment
	note := func(v Verdict, reason string) {
		if v == Match {
			return
		}
		a.Reasons = append(a.Reasons, reason)
		if v == Reject || a.Verdict != Reject {
			a.Verdict = v
		}
	}
	if c.MaxPrice != nil {
		limit := *c.MaxPrice
		v := assess(o.ListPrice, func(m commerce.Money) bool {
			n, err := m.Cmp(limit)
			return err == nil && n <= 0
		})
		note(v, "price "+describe(o.ListPrice.Status, v)+" against max "+limit.String())
	}
	if c.InStock {
		v := assess(o.Stock, func(s commerce.StockState) bool {
			return s == commerce.StockInStock || s == commerce.StockLimited
		})
		note(v, "stock "+describe(o.Stock.Status, v))
	}
	if c.GTIN != "" {
		want, _ := GTIN14(c.GTIN)
		got, ok := variantGTIN(o)
		switch {
		case !ok:
			note(Unverified, "gtin not stated by any source")
		case got != want:
			note(Reject, "gtin is a different item")
		}
	}
	if a.Verdict == "" {
		a.Verdict = Match
	}
	return a
}

// assess applies ok to a field. Conflicting fields match only when every
// candidate satisfies ok, and are rejected only when none does.
func assess[T any](f commerce.Field[T], ok func(T) bool) Verdict {
	switch f.Status {
	case commerce.StatusVerified, commerce.StatusCorroborated:
		if ok(*f.Value) {
			return Match
		}
		return Reject
	case commerce.StatusConflicting:
		n := 0
		for _, c := range f.Candidates {
			if ok(c.Value) {
				n++
			}
		}
		switch n {
		case len(f.Candidates):
			return Match
		case 0:
			return Reject
		}
	}
	return Unverified
}

func describe(s commerce.Status, v Verdict) string {
	if v == Reject {
		return "violates the constraint (" + string(s) + ")"
	}
	return "cannot be confirmed (" + string(s) + ")"
}
