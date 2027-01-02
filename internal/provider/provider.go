// Package provider defines the capability ports commerce providers
// implement. A provider implements only the capabilities it really
// supports; there are no stub methods that return "not implemented".
package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// Kind is how a provider obtains data, in order of preference.
type Kind string

const (
	KindOfficialAPI Kind = "official_api"
	KindFeed        Kind = "feed"
	KindMCP         Kind = "mcp"
	KindExtraction  Kind = "extraction"
)

// Info describes a provider. TermsURL records the terms that allow access;
// an integration without permission to access the source is not built.
type Info struct {
	ID       string
	Name     string
	Kind     Kind
	TermsURL string
	Rule     DataRule
}

// DataRule is what the terms of a source allow with its data, when that is less
// than what the gateway does with every source. The zero value changes nothing.
// ADR 0033 says where each one comes from.
type DataRule struct {
	// NoStore keeps the data out of the database. People see it once.
	NoStore bool
	// MaxAge is how long after it was read a price, stock or delivery may be
	// shown as current. It can only shorten the gateway's own limits. 0 is no
	// limit of the source.
	MaxAge time.Duration
}

// Rules returns the rule of each source that has one, by its ID.
func Rules(ps ...Provider) map[string]DataRule {
	out := map[string]DataRule{}
	for _, p := range ps {
		if i := p.Info(); i.Rule != (DataRule{}) {
			out[i.ID] = i.Rule
		}
	}
	return out
}

// Provider is the part every provider shares.
type Provider interface {
	Info() Info
}

// Capability names one port.
type Capability string

const (
	CapSearch        Capability = "search"
	CapOfferLookup   Capability = "offer_lookup"
	CapShippingQuote Capability = "shipping_quote"
)

// Region scopes a search: the market and the language queries are written
// in. Providers use it to pick a site (e.g. a ".com.br" storefront).
type Region struct {
	Country string // ISO 3166-1 alpha-2, e.g. "BR"
	Locale  string // BCP 47, e.g. "pt-BR"
}

// SearchQuery is a product search. CEP, when set, asks for delivery
// information to that destination.
type SearchQuery struct {
	Text   string
	MPN    string // manufacturer part number, when the person gave one
	Region Region
	CEP    commerce.CEP
	Limit  int
	// Brief is one of many searches for the same answer, such as a shopping
	// list: it leaves time for the others.
	Brief bool
	// Kept is a search whose answer is kept, as for a watch. Sources that do not
	// allow it are not asked.
	Kept bool
	// Prefer, when set, says how well a title serves beyond Text, such as the
	// size of the pack. A source that reads only some of what fits reads those
	// with the most first. It leaves nothing out.
	Prefer func(title string) int
	// Known are pages of products that the gateway read before, of any store. A
	// source that reads pages reads its own again, if they fit and there is room.
	Known []Listing
	// Strategy says how far the search goes, and is Balanced when empty.
	Strategy Strategy
	// Aim, when set, says what the search is for. Then not every source has to
	// be asked: those that seem to have nothing are left out while others bring
	// enough.
	Aim *Aim
}

// Strategy is what matters most to who searches.
type Strategy string

const (
	// Fast: an answer soon, for few requests.
	Fast Strategy = "fast"
	// Balanced: enough merchants to compare, in the usual time.
	Balanced Strategy = "balanced"
	// Comprehensive: all that the limits allow.
	Comprehensive Strategy = "comprehensive"
)

// Aim tells the offers that are good for a search from the others.
type Aim struct {
	// Question is the same for searches that ask a source for the same thing, and
	// empty when what it had is not to be remembered.
	Question string
	// Has says if an offer may be of what was asked for, whatever it costs and if
	// it is there or not.
	Has func(commerce.Offer) bool
	// Serves says if an offer is what was asked for, and can be bought for what
	// it may cost.
	Serves func(commerce.Offer) bool
}

// Listing is the page of a product at a store, and the title it had.
type Listing struct{ URL, Title string }

// Coverage says what a source can find, whatever was asked. Without it, an empty
// answer looks the same as a product that does not exist.
type Coverage struct {
	// Listed is how many pages the store lists, and ListedAt when that was read.
	Listed   int        `json:"listed,omitempty"`
	ListedAt *time.Time `json:"listed_at,omitempty"`
	// Past is how many pages the store took off its list, and may still have.
	Past int `json:"past_listed,omitempty"`
	// ForSaleOnly is a store that lists nothing that is sold out.
	ForSaleOnly bool `json:"for_sale_only,omitempty"`
}

// Coverer is a source that knows its coverage.
type Coverer interface{ Coverage() Coverage }

// Searcher finds offers for free text.
type Searcher interface {
	Provider
	Search(ctx context.Context, q SearchQuery) ([]commerce.Offer, error)
}

// Sight is what a list of the products of a source says of a search.
type Sight struct {
	Fits int // products that fit
	Near int // those, and others that have its words without the size
	At   time.Time
}

// Scout looks up a search in a list that was read before, and asks nobody. An
// error means that there is nothing to look it up in.
type Scout interface {
	Scout(ctx context.Context, q SearchQuery) (Sight, error)
}

// Sharer is a source that has one limit together with others. Shared names it,
// and says how many such searches it still has for all of them, at least 1.
type Sharer interface {
	Shared(q SearchQuery) (limit string, searches int)
}

// OfferRef identifies an offer at its provider. CEP, when set, asks for the
// delivery to it as well.
type OfferRef struct {
	ProviderID string
	ExternalID string
	URL        string
	CEP        commerce.CEP
}

// OfferLookup refreshes one known offer (live verification).
type OfferLookup interface {
	Provider
	LookupOffer(ctx context.Context, ref OfferRef) (commerce.Offer, error)
}

// ShippingQuoter quotes delivery of an offer to a CEP. The evidence backs
// the returned quotes.
type ShippingQuoter interface {
	Provider
	QuoteShipping(ctx context.Context, req ShippingRequest) ([]commerce.ShippingQuote, []commerce.Evidence, error)
}

// ShippingRequest is everything a carrier needs to price a delivery. The
// origin and parcel are rarely published by merchants, so the caller must
// supply them explicitly; a quoter never assumes a default parcel.
type ShippingRequest struct {
	Ref         OfferRef
	Origin      commerce.CEP
	Destination commerce.CEP
	Parcel      Parcel
}

// Parcel is a package's size, weight and declared value.
type Parcel struct {
	WidthCM, HeightCM, LengthCM int
	WeightGrams                 int
	DeclaredValue               commerce.Money
}

// Validate rejects missing or implausible parcels.
func (r ShippingRequest) Validate() error {
	var errs []error
	if err := r.Origin.Validate(); err != nil {
		errs = append(errs, fmt.Errorf("origin: %w", err))
	}
	if err := r.Destination.Validate(); err != nil {
		errs = append(errs, fmt.Errorf("destination: %w", err))
	}
	p := r.Parcel
	for name, v := range map[string]int{"width": p.WidthCM, "height": p.HeightCM, "length": p.LengthCM} {
		if v < 1 || v > 200 {
			errs = append(errs, fmt.Errorf("parcel %s %d cm out of 1..200", name, v))
		}
	}
	if p.WeightGrams < 1 || p.WeightGrams > 100_000 {
		errs = append(errs, fmt.Errorf("parcel weight %d g out of 1..100000", p.WeightGrams))
	}
	if err := p.DeclaredValue.Validate(); err != nil || p.DeclaredValue.AmountMinor < 0 {
		errs = append(errs, errors.New("parcel declared value must be a non-negative BRL amount"))
	}
	return errors.Join(errs...)
}

// Errors providers return so callers can tell outcomes apart.
var (
	ErrNotFound    = errors.New("provider: not found")
	ErrRateLimited = errors.New("provider: rate limited")
	ErrUnavailable = errors.New("provider: temporarily unavailable")
	// ErrPartial comes with offers: they are right, and some are missing.
	ErrPartial = errors.New("provider: part of the answer is missing")
)

// Unread comes with offers, as an error: how many pages fit the search as well
// as those that were read, and were left out to ask little of the store.
type Unread int

func (n Unread) Error() string { return fmt.Sprintf("provider: %d more pages fit the search", int(n)) }

// Capabilities lists what p implements.
func Capabilities(p Provider) []Capability {
	var caps []Capability
	if _, ok := p.(Searcher); ok {
		caps = append(caps, CapSearch)
	}
	if _, ok := p.(OfferLookup); ok {
		caps = append(caps, CapOfferLookup)
	}
	if _, ok := p.(ShippingQuoter); ok {
		caps = append(caps, CapShippingQuote)
	}
	return caps
}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)

// Registry holds the configured providers.
type Registry struct {
	mu        sync.RWMutex
	providers map[string]Provider
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{providers: map[string]Provider{}} }

// Register adds p after checking its metadata and that it offers at least
// one capability.
func (r *Registry) Register(p Provider) error {
	info := p.Info()
	if !idPattern.MatchString(info.ID) {
		return fmt.Errorf("provider id %q must be lowercase letters, digits and hyphens", info.ID)
	}
	switch info.Kind {
	case KindOfficialAPI, KindFeed, KindMCP, KindExtraction:
	default:
		return fmt.Errorf("provider %s: kind %q is not supported", info.ID, info.Kind)
	}
	if len(Capabilities(p)) == 0 {
		return fmt.Errorf("provider %s implements no capability", info.ID)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.providers[info.ID]; dup {
		return fmt.Errorf("provider %s is already registered", info.ID)
	}
	r.providers[info.ID] = p
	return nil
}

// With returns the providers that implement c, ordered by ID.
func (r *Registry) With(c Capability) []Provider {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []Provider
	for _, p := range r.providers {
		if slices.Contains(Capabilities(p), c) {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b Provider) int {
		switch {
		case a.Info().ID < b.Info().ID:
			return -1
		case a.Info().ID > b.Info().ID:
			return 1
		}
		return 0
	})
	return out
}

// Searchers returns the registered search providers.
func (r *Registry) Searchers() []Searcher {
	var out []Searcher
	for _, p := range r.With(CapSearch) {
		out = append(out, p.(Searcher))
	}
	return out
}
