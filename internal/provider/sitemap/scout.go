package sitemap

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

// errNoNames is a list whose addresses are mostly numbers and codes.
var errNoNames = errors.New("sitemap: the addresses do not name the products")

// Scout implements provider.Scout: it looks for q in the list on disk. An
// address that has the words of q and not its size counts as near, since sizes
// are what addresses leave out most.
func (s *Store) Scout(ctx context.Context, q provider.SearchQuery) (provider.Sight, error) {
	age, err := s.age()
	if err != nil || age > maxAge {
		return provider.Sight{}, fmt.Errorf("%w: the list of %s is not ready", provider.ErrUnavailable, s.cfg.Host)
	}
	f, err := os.Open(s.index())
	if err != nil {
		return provider.Sight{}, fmt.Errorf("%w: %w", provider.ErrUnavailable, err)
	}
	defer func() { _ = f.Close() }()
	see := provider.Sight{At: s.cfg.Now().Add(-age)}
	must := s.cfg.Terms(q.Text)
	all, named := 0, 0
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 1<<20)
	for ; lines.Scan(); all++ {
		if all%10_000 == 0 && ctx.Err() != nil {
			return provider.Sight{}, ctx.Err()
		}
		line := lines.Text()
		if _, path, _ := strings.Cut(strings.TrimPrefix(line, "https://"), "/"); strings.ContainsAny(path, "-_") {
			named++
		}
		if !hasAll(line, must) || isSearch(line) {
			continue
		}
		title := words(line)
		switch {
		case s.cfg.Fits(q.Text, title) != Other, q.MPN != "" && resolve.StatesPartNumber(title, q.MPN):
			see.Fits++
			see.Near++
		case len(must) > 0 && !strings.ContainsRune(line, '%'): // with a "%" it was not compared
			see.Near++
		}
	}
	if err := lines.Err(); err != nil {
		return provider.Sight{}, fmt.Errorf("sitemap: %w", err)
	}
	if all == 0 || named*2 < all {
		return provider.Sight{}, errNoNames
	}
	return see, nil
}
