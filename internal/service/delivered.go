package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

// Price bases: what a price limit or a ranking compares.
const (
	BasisItem      = "item"      // the price of the item alone
	BasisDelivered = "delivered" // with delivery to a CEP, as the shop states it
)

// parseBasis checks a price basis with its CEP.
func parseBasis(basis, cep string) (string, commerce.CEP, error) {
	var c commerce.CEP
	if strings.TrimSpace(cep) != "" {
		var err error
		if c, err = commerce.ParseCEP(cep); err != nil {
			return "", "", invalid("cep must have 8 digits")
		}
	}
	switch basis = strings.TrimSpace(basis); {
	case basis == "" || basis == BasisItem:
		return BasisItem, c, nil
	case basis != BasisDelivered:
		return "", "", invalid("price_basis must be item or delivered")
	case c == "":
		return "", "", invalid("price_basis delivered needs a cep")
	}
	return basis, c, nil
}

// shippingTo returns the cheapest delivery to cep that the shop states, and
// the cheapest that is only an estimate. Quotes for another CEP, outdated or
// conflicting ones are neither: they say nothing about this delivery now.
func shippingTo(o commerce.Offer, cep commerce.CEP) (stated, estimated *commerce.ShippingQuote) {
	for _, q := range o.Shipping {
		if q.DestinationCEP != cep || q.Cost.Value == nil || q.Cost.Value.AmountMinor < 0 {
			continue
		}
		into := &estimated
		if confirmed(q.Cost.Status) {
			into = &stated
		} else if q.Cost.Status != commerce.StatusInferred {
			continue
		}
		if *into == nil || q.Cost.Value.AmountMinor < (*into).Cost.Value.AmountMinor {
			*into = &q
		}
	}
	return stated, estimated
}

// plus is price with the delivery q, or nil when the sum is not possible.
func plus(price commerce.Money, q *commerce.ShippingQuote) *commerce.Money {
	if q == nil {
		return nil
	}
	total, err := price.Add(*q.Cost.Value)
	if err != nil {
		return nil
	}
	return &total
}

// withoutShipping drops delivery quotes, which name the CEP asked for.
func withoutShipping(offers []commerce.Offer) []commerce.Offer {
	out := slices.Clone(offers)
	for i := range out {
		out[i].Shipping = nil
	}
	return out
}

// checkPage is CheckWatch for one page.
func (s *Service) checkPage(ctx context.Context, w monitor.Watch) (monitor.Result, error) {
	o, err := s.verify(ctx, w.Target, w.CEP)
	// Nobody looked at the page, so there is nothing to hold against it. A limit
	// that the store itself sets does count: it asks to be read less often.
	if errors.Is(err, federation.ErrNotAsked) {
		return monitor.Result{}, monitor.ErrBusy
	}
	if err != nil {
		return monitor.Result{}, err
	}
	if s.ruleOf(o).NoStore {
		return monitor.Result{}, ErrMayNotKeep
	}
	item := ""
	if g, ok := strings.CutPrefix(o.VariantID, "gtin:"); ok {
		if g14, ok := resolve.GTIN14(g); ok {
			item = "gtin:" + g14
		}
	}
	// A shop that drops a product often redirects its page to another
	// one, whose price is not news about this product.
	moved := !samePage(w.Target, o.URL)
	known := w.Last.Item != "" && item != ""
	if known && item != w.Last.Item || moved && !known {
		return monitor.Result{}, ErrItemChanged
	}
	r := monitor.Result{OfferID: o.ID, Item: item, ObservedAt: o.ObservedAt, LeadFound: true}
	if confirmed(o.Stock.Status) && o.Stock.Value != nil {
		v := inStock(o)
		r.Available = &v
	}
	p, _, ok := bestConfirmedPrice(o)
	switch {
	case !ok:
	case w.PriceBasis != BasisDelivered:
		r.Price = &p
	default:
		stated, _ := shippingTo(o, w.CEP)
		if r.Price = plus(p, stated); r.Price == nil && inStock(o) {
			r.Undelivered = &monitor.Lead{OfferID: o.ID, Price: p, ObservedAt: o.ObservedAt}
		}
		r.LeadWithin = r.Price != nil && within(p, w.TargetPrice) && !within(*r.Price, w.TargetPrice)
	}
	return r, nil
}

// checkQuery is CheckWatch for a product query.
func (s *Service) checkQuery(ctx context.Context, w monitor.Watch) (monitor.Result, error) {
	in := RecommendInput{Query: w.Target, Alternatives: MaxAlternatives, MPN: w.MPN, NewOnly: w.NewOnly, PriceBasis: w.PriceBasis, CEP: string(w.CEP), kept: true}
	out, err := s.RecommendProducts(ctx, in)
	if err != nil {
		return monitor.Result{}, err
	}
	// Who was not asked may have it, as who did not answer.
	partial := out.Partial || someSkipped(out.NotAsked)
	unseen := func(id string) bool { return partial && id != "" && !out.seen[id] }
	r := monitor.Result{ObservedAt: s.now(), Unseen: unseen(w.Last.OfferID), LeadUnseen: unseen(w.Last.ItemOffer), LeadFound: out.seen[w.Last.ItemOffer]}
	// The cheapest offer that only lacks the delivery cost.
	for _, c := range out.ToCheck {
		if p, _, ok := bestConfirmedPrice(c.Offer); ok && c.Code == CheckDelivery {
			r.Undelivered = &monitor.Lead{OfferID: c.Offer.ID, Price: p, ObservedAt: c.Offer.ObservedAt}
			break
		}
	}
	if r.Undelivered == nil && out.lead != nil && w.TargetPrice != nil {
		r.LeadHidden = within(*out.lead, w.TargetPrice)
	}
	if p, ok := out.priced[w.Last.ItemOffer]; ok {
		r.LeadWithin = within(p[0], w.TargetPrice) && !within(p[1], w.TargetPrice)
	}
	if out.Pick == nil {
		if r.Undelivered == nil && (len(out.Sources) == 0 || allFailed(out.Sources)) {
			return monitor.Result{}, sourcesError(out.Sources)
		}
		if out.Unavailable > 0 && len(out.ToCheck) == 0 && !partial {
			sold := false // by every shop that has it
			r.Available = &sold
		}
		return r, nil // without a price, the last one is kept
	}
	p, available := out.Pick.Price, true
	if out.Pick.Total != nil {
		p = *out.Pick.Total
	}
	r.OfferID, r.Price, r.Available, r.ObservedAt = out.Pick.Offer.ID, &p, &available, out.Pick.Offer.ObservedAt
	return r, nil
}

// within reports whether a price meets a target.
func within(p commerce.Money, target *commerce.Money) bool {
	if target == nil {
		return false
	}
	c, err := p.Cmp(*target)
	return err == nil && c <= 0
}

// verify re-reads one page, with delivery to cep when it is set.
func (s *Service) verify(ctx context.Context, rawURL string, cep commerce.CEP) (commerce.Offer, error) {
	if s.Verifier == nil {
		return commerce.Offer{}, fmt.Errorf("%w: page reads need OCG_EGRESS_ALLOWED_DOMAINS", ErrDisabled)
	}
	o, err := s.Verifier.LookupOffer(ctx, provider.OfferRef{URL: rawURL, CEP: cep})
	if err != nil {
		return commerce.Offer{}, err
	}
	o = sanitize(resolve.Freshen(o, s.now(), s.ttlOf(o)))
	s.record(ctx, []commerce.Offer{o}, cep)
	return o, nil
}
