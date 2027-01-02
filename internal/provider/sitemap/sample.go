package sitemap

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
)

// Sample reads pages from all over the store's list until want of them have an
// offer, and no more than tries. It is for a person who checks a store. It ends
// at the first refusal. read counts the pages that were asked for.
func (s *Store) Sample(ctx context.Context, want, tries int) (offers []commerce.Offer, read int, err error) {
	f, err := os.Open(s.index())
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %w", provider.ErrUnavailable, err)
	}
	defer func() { _ = f.Close() }()
	var products []string
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		if looksLikeAProduct(lines.Text()) {
			products = append(products, lines.Text())
		}
	}
	if err := lines.Err(); err != nil {
		return nil, 0, fmt.Errorf("sitemap: %w", err)
	}
	tries = min(tries, len(products))
	for i := range tries {
		if len(offers) == want {
			break
		}
		read++
		o, err := s.page(ctx, products[i*len(products)/tries], "")
		switch {
		case err == nil:
			offers = append(offers, o)
		// A page that is gone may lead to one that robots may not read.
		case ctx.Err() != nil, errors.Is(err, jsonld.ErrDisallowed) && !errors.Is(err, provider.ErrUnavailable), errors.Is(err, provider.ErrRateLimited):
			return offers, read, err
		}
	}
	return offers, read, nil
}

// looksLikeAProduct is true for an address with a long name in it, which that
// of a category does not have.
func looksLikeAProduct(address string) bool {
	if isSearch(address) {
		return false
	}
	path := strings.TrimSuffix(strings.TrimSuffix(address, "/"), "/p")
	last := path[strings.LastIndexByte(path, '/')+1:]
	return strings.Count(last, "-")+strings.Count(last, "_") >= 2 || saysProduct.MatchString(address)
}

// Listed counts the pages in the store's list, and 0 is none or no list.
func (s *Store) Listed() int { return s.pages() }

// Asks is the time between two requests that the store asks for, or 0.
func (s *Store) Asks() time.Duration { return s.cfg.Pages.Pace(s.origin()) }
