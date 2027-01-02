package service

import (
	"strings"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

// CaveatNotAsked goes with an answer that not every store was asked for.
const CaveatNotAsked = "Not every shop was asked: not_asked says which were left out, and why. That a shop is not in this answer does not say that it does not sell the product."

// aim says which offers are good for q: its title or its GTIN is of the product,
// and its price and its stock are confirmed and within c. A router that gets few
// of these asks more sources.
func aim(q provider.SearchQuery, c resolve.Constraints) *provider.Aim {
	ts, _, _ := terms(q.Text)
	return &provider.Aim{
		Words: ts,
		Has: func(o commerce.Offer) bool {
			if o.Title == nil || o.Title.Value == nil {
				return true // it may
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
			if _, ok := trustedPrice(o); !ok || !inStock(o) || resolve.Check(o, c).Verdict != resolve.Match || c.NewOnly && titleSaysUsed(o.Title) {
				return false
			}
			return c.GTIN != "" && strings.HasPrefix(o.VariantID, "gtin:") || titleRelevance(q.Text, o.Title) == relevanceMatch
		},
	}
}

// Serves says if an offer could be recommended for in, by its words and what is
// confirmed of it. It is what the gateway chooses stores by, for who measures it.
func (in SearchInput) Serves() (func(commerce.Offer) bool, error) {
	q, c, err := in.parse()
	return aim(q, c).Serves, err
}
