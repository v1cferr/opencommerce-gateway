package service

import (
	"errors"
	"slices"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

// ErrMayNotKeep means the terms of a source do not let the gateway keep its
// data, which a watch does.
var ErrMayNotKeep = errors.New("the terms of this source do not allow its prices to be followed")

// ruleOf is the strictest rule of the sources behind an offer. A merged offer
// has data of all of them.
func (s *Service) ruleOf(o commerce.Offer) provider.DataRule {
	var out provider.DataRule
	for _, e := range o.Evidence {
		r := s.Rules[e.ProviderID]
		out.NoStore = out.NoStore || r.NoStore
		if r.MaxAge > 0 && (out.MaxAge == 0 || r.MaxAge < out.MaxAge) {
			out.MaxAge = r.MaxAge
		}
	}
	return out
}

// ttlOf is the gateway's own limits, made shorter by those of the sources.
func (s *Service) ttlOf(o commerce.Offer) resolve.TTL {
	ttl := s.ttl()
	if most := s.ruleOf(o).MaxAge; most > 0 {
		shorten := func(d time.Duration) time.Duration { return min(d, most) }
		ttl.Price, ttl.Stock, ttl.Shipping = shorten(ttl.Price), shorten(ttl.Stock), shorten(ttl.Shipping)
	}
	return ttl
}

// keepable leaves out the offers that may not be kept.
func (s *Service) keepable(offers []commerce.Offer) []commerce.Offer {
	return slices.DeleteFunc(slices.Clone(offers), func(o commerce.Offer) bool { return s.ruleOf(o).NoStore })
}
