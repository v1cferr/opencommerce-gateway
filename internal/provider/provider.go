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
	Region Region
	CEP    commerce.CEP
	Limit  int
}

// Searcher finds offers for free text.
type Searcher interface {
	Provider
	Search(ctx context.Context, q SearchQuery) ([]commerce.Offer, error)
}

// OfferRef identifies an offer at its provider.
type OfferRef struct {
	ProviderID string
	ExternalID string
	URL        string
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
	QuoteShipping(ctx context.Context, ref OfferRef, cep commerce.CEP) ([]commerce.ShippingQuote, []commerce.Evidence, error)
}

// Errors providers return so callers can tell outcomes apart.
var (
	ErrNotFound    = errors.New("provider: not found")
	ErrRateLimited = errors.New("provider: rate limited")
	ErrUnavailable = errors.New("provider: temporarily unavailable")
)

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
