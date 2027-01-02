package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

// What a search found of the product that was asked for.
const (
	FoundAvailable = "available"
	FoundSoldOut   = "sold_out"
	FoundUnknown   = "unknown_stock"
	FoundNothing   = "not_found"
)

var meanings = map[string]string{
	FoundAvailable: "At least one listing of it is confirmed as for sale now.",
	FoundSoldOut:   "The product exists and has listings, and all that were found are sold out. Say so, and give their links.",
	FoundUnknown:   "The product has listings, and none is confirmed as for sale now. Check the stock on their pages.",
	FoundNothing:   "No listing of it was confirmed in the sources that were asked. This does not say that no store has it, or that it does not exist: see limits.",
}

// Availability keeps apart if a product has listings, if they can be bought
// now, and how far the search could see.
type Availability struct {
	Conclusion string `json:"conclusion" jsonschema:"about the product that was asked for: available, sold_out, unknown_stock or not_found"`
	Meaning    string `json:"meaning"`
	// The ids of the offers, by what is confirmed of their stock. What can only
	// be ordered in advance is not confirmed as for sale now.
	Available []string `json:"available,omitempty"`
	SoldOut   []string `json:"sold_out,omitempty"`
	Unknown   []string `json:"unknown_stock,omitempty"`
	// SoldOutLeftOut counts what in_stock left out.
	SoldOutLeftOut int `json:"sold_out_left_out,omitempty"`
	// Limits is what the sources could not show.
	Limits []string `json:"limits,omitempty"`
}

// SoldOut is a listing that cannot be bought now.
type SoldOut struct {
	OfferID  string `json:"offer_id"`
	Title    string `json:"title,omitempty"`
	URL      string `json:"url"`
	Merchant string `json:"merchant"`
	// Price is the last one on the page. It is not an offer.
	Price      *commerce.Money `json:"price,omitempty"`
	ObservedAt time.Time       `json:"observed_at"`
}

// isSoldOut reports whether the offer is confirmed as sold out.
func isSoldOut(o commerce.Offer) bool {
	return confirmed(o.Stock.Status) && o.Stock.Value != nil && *o.Stock.Value == commerce.StockOutOfStock
}

// availabilityOf sums up a search. left are the sold-out offers that the caller
// did not want to see. With a part number or a GTIN in c, only the offers that
// state it count for the conclusion.
func availabilityOf(query string, c resolve.Constraints, offers, left []commerce.Offer, sources []federation.SourceReport) Availability {
	out := Availability{SoldOutLeftOut: len(left)}
	named := relevances(query, slices.Concat(offers, left))
	item := resolve.Constraints{GTIN: c.GTIN, MPN: c.MPN}
	best, unsure := 0, 0
	found := func(o commerce.Offer, rank int) {
		switch {
		case named[o.ID] == relevanceOther:
		case resolve.Check(o, item).Verdict != resolve.Match:
			unsure++
		default:
			best = max(best, rank)
		}
	}
	for _, o := range offers {
		switch {
		case inStock(o):
			out.Available = append(out.Available, o.ID)
			found(o, 3)
		case isSoldOut(o):
			out.SoldOut = append(out.SoldOut, o.ID)
			found(o, 1)
		default:
			out.Unknown = append(out.Unknown, o.ID)
			found(o, 2)
		}
	}
	for _, o := range left {
		found(o, 1)
	}
	out.Conclusion = []string{FoundNothing, FoundSoldOut, FoundUnknown, FoundAvailable}[best]
	out.Meaning = meanings[out.Conclusion]
	if len(sources) == 0 {
		out.Limits = []string{"no source was asked"}
	}
	if unsure > 0 {
		out.Limits = append(out.Limits, fmt.Sprintf("offers that do not state the part number or GTIN, and may be of another model: %d", unsure))
	}
	for _, s := range sources {
		switch {
		case s.Outcome != federation.OutcomeOK && s.Outcome != federation.OutcomePartial:
			out.Limits = append(out.Limits, s.ProviderID+" did not answer")
		case s.Unread > 0:
			out.Limits = append(out.Limits, s.ProviderID+" has more pages that fit, which were not read")
		case s.Coverage != nil && s.Coverage.ForSaleOnly:
			out.Limits = append(out.Limits, s.ProviderID+" lists only what is for sale: what is sold out there is found only if it was seen before")
		}
	}
	return out
}

func soldOutOf(o commerce.Offer) SoldOut {
	out := SoldOut{OfferID: o.ID, URL: o.URL, Merchant: o.Merchant.Domain, ObservedAt: o.ObservedAt, Title: stated(o.Title)}
	if p, _, ok := bestConfirmedPrice(o); ok {
		out.Price = &p
	}
	return out
}

// ListingStore is implemented by stores that find the pages of offers that were
// kept, by the words of their titles.
type ListingStore interface {
	// KnownListings returns up to limit pages, the latest seen first, whose
	// title has all the terms: in lower case and without accents, if only with
	// other characters between their letters.
	KnownListings(ctx context.Context, terms []string, limit int) ([]provider.Listing, error)
}

const (
	maxKnown      = 50
	listingsLimit = time.Second
)

// known is what the gateway read before that fits the query. Its pages are read
// again, so an old price is never the answer. Without it a search still works.
func (s *Service) known(ctx context.Context, query string) []provider.Listing {
	from, ok := s.Store.(ListingStore)
	terms := AddressTerms(query)
	if !ok || len(terms) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, listingsLimit)
	defer cancel()
	out, err := from.KnownListings(ctx, terms, maxKnown)
	if err != nil {
		if s.OnStoreError != nil {
			s.OnStoreError(err)
		}
		return nil
	}
	return out
}

// leftOutAsSoldOut reports whether o is missing only because it is sold out.
func leftOutAsSoldOut(o commerce.Offer, c resolve.Constraints) bool {
	c.InStock = false
	return isSoldOut(o) && resolve.Check(o, c).Verdict != resolve.Reject && (!c.NewOnly || !titleSaysUsed(o.Title))
}

// bySoldOut puts what answers the constraints for certain first.
func bySoldOut(all []SoldOut, as map[string]resolve.Assessment) {
	slices.SortStableFunc(all, func(a, b SoldOut) int {
		sure := func(x SoldOut) int {
			if as[x.OfferID].Verdict == resolve.Match {
				return 0
			}
			return 1
		}
		return cmp.Compare(sure(a), sure(b))
	})
}
