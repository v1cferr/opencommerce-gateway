package service

import (
	"fmt"
	"slices"
	"strings"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

// CaveatNotAsked goes with an answer that not every store was asked for.
const CaveatNotAsked = "Not every shop was asked: not_asked says which were left out, and why. That a shop is not in this answer does not say that it does not sell the product."

// aim says which offers are good for q. One may be of the product when its title
// or its codes say so, or when they do not say. It serves when also its price and
// its stock are confirmed, not too old, and within c. A router that gets few of
// these asks more sources.
func (s *Service) aim(q provider.SearchQuery, c resolve.Constraints) *provider.Aim {
	ts, _, _ := terms(q.Text)
	is := func(o commerce.Offer) bool {
		v := resolve.Check(o, resolve.Constraints{GTIN: c.GTIN, MPN: c.MPN})
		return (c.GTIN != "" && strings.HasPrefix(o.VariantID, "gtin:") || c.MPN != "") && v.Verdict == resolve.Match
	}
	// Few titles have a code, and many stores do not state it.
	byCode := c.GTIN != "" || c.MPN != "" || slices.ContainsFunc(strings.Fields(q.Text), func(w string) bool {
		return isPart(w) || resolve.Constraints{GTIN: w}.Validate() == nil
	})
	a := &provider.Aim{
		Has: func(o commerce.Offer) bool {
			if byCode || o.Title == nil || o.Title.Value == nil || is(o) || titleRelevance(q.Text, o.Title) != relevanceOther {
				return true
			}
			in := words(*o.Title.Value)
			for i := range ts {
				if find(in, ts, i) < 0 {
					return false
				}
			}
			return true
		},
		Serves: func(o commerce.Offer) bool {
			o = resolve.Freshen(o, s.now(), s.ttlOf(o))
			if _, ok := trustedPrice(o); !ok || !inStock(o) || resolve.Check(o, c).Verdict != resolve.Match || c.NewOnly && titleSaysUsed(o.Title) {
				return false
			}
			return c.GTIN != "" && strings.HasPrefix(o.VariantID, "gtin:") || titleRelevance(q.Text, o.Title) == relevanceMatch
		},
	}
	if !s.Forgetful {
		// As the store gets it: one that has nothing for a word may have the
		// product under another that means the same here.
		a.Question = fmt.Sprintf("%q %q %q %t", strings.Fields(strings.ToLower(q.Text)), c.GTIN, c.MPN, q.Brief)
	}
	return a
}

// Serves says if an offer could be recommended for in, by its words and what is
// confirmed of it. It is what the gateway chooses stores by, for who measures it.
func (s *Service) Serves(in SearchInput) (func(commerce.Offer) bool, error) {
	q, c, err := in.parse()
	return s.aim(q, c).Serves, err
}

// someSkipped reports whether a source was not asked that may have something. One
// whose answers may not be kept is never part of an answer that is.
func someSkipped(ns []federation.NotAsked) bool {
	for _, n := range ns {
		if n.Reason != federation.ReasonNotKept {
			return true
		}
	}
	return false
}
