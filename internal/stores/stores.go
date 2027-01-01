// Package stores is the catalog of stores that the gateway knows how to read:
// what each is, what was checked, and why some are left out. It gives no access
// by itself. The operator names the stores that the gateway may read.
package stores

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// Status is how far a store got.
type Status string

const (
	// Live stores were read with this gateway, and can be turned on by name.
	Live Status = "live"
	// Candidate stores were looked at, and not read enough to say.
	Candidate Status = "candidate"
	// Blocked stores do not allow it, or cannot be read.
	Blocked Status = "blocked"
)

// Terms is what the store's terms of use say of programs that read it.
type Terms string

const (
	Silent      Terms = "silent"       // read, and nothing about them
	PersonalUse Terms = "personal-use" // content is for personal use only
	Forbidden   Terms = "forbidden"
	NotFound    Terms = "not-found" // the store shows none
	Unread      Terms = "unread"    // there may be some, and nobody read them
)

// Search names a way to ask a store that is better than reading its sitemap.
type Search string

// Nuvemshop is the endpoint for agents of that platform.
const Nuvemshop Search = "nuvemshop"

// Store is one entry of the catalog.
type Store struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Host is that of its product pages.
	Host string `json:"host"`
	// Sells are kinds of goods, for people who choose stores.
	Sells  []string `json:"sells"`
	Status Status   `json:"status"`
	Terms  Terms    `json:"terms"`
	// Search is how the gateway finds its products: in its sitemap when empty.
	Search   Search `json:"search,omitempty"`
	TermsURL string `json:"terms_url,omitempty"`
	// Checked is the day of the last look at any of this.
	Checked string `json:"checked"`
	// Shows is what the pages that were read stated.
	Shows *Coverage `json:"shows,omitempty"`
	// Note says why, when it is not live, and what to know when it is.
	Note string `json:"note,omitempty"`
}

// Domain is what the store adds to the domains that may be read.
func (s Store) Domain() string { return strings.TrimPrefix(s.Host, "www.") }

//go:embed catalog.json
var file []byte

// Catalog lists the stores by ID.
func Catalog() ([]Store, error) { return parse(file) }

var idRe = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func parse(b []byte) ([]Store, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	var all []Store
	if err := d.Decode(&all); err != nil {
		return nil, fmt.Errorf("stores: %w", err)
	}
	var errs []error
	for i, s := range all {
		bad := func(format string, a ...any) {
			errs = append(errs, fmt.Errorf("stores: %q: %s", s.ID, fmt.Sprintf(format, a...)))
		}
		if !idRe.MatchString(s.ID) || i > 0 && all[i-1].ID >= s.ID {
			bad("ids are lower case words, unique and in order")
		}
		if s.Name == "" || s.Host == "" || strings.ToLower(s.Host) != s.Host || strings.ContainsAny(s.Host, "/: ") {
			bad("needs a name and a host")
		}
		if slices.ContainsFunc(all[:i], func(o Store) bool { return o.Domain() == s.Domain() }) {
			bad("another store has its host")
		}
		if _, err := time.Parse(time.DateOnly, s.Checked); err != nil {
			bad("checked is a day, such as 2027-01-01")
		}
		if u, err := url.Parse(s.TermsURL); s.TermsURL != "" && (err != nil || u.Scheme != "https") {
			bad("terms_url is an https address")
		}
		switch s.Terms {
		case Silent, PersonalUse, Forbidden:
			if s.TermsURL == "" {
				bad("says what its terms say, and not where they are")
			}
		case NotFound, Unread:
		default:
			bad("terms %q are not known", s.Terms)
		}
		if s.Search != "" && s.Search != Nuvemshop {
			bad("search %q is not known", s.Search)
		}
		switch s.Status {
		case Live:
			if s.Terms == Forbidden || s.Shows == nil || s.Shows.Offers == 0 || s.Shows.Price == 0 || len(s.Sells) == 0 {
				bad("live needs terms that do not forbid it, and offers with prices that were read")
			}
		case Candidate, Blocked:
			if s.Note == "" {
				bad("needs a note that says why it is not live")
			}
		default:
			bad("status %q is not known", s.Status)
		}
	}
	return all, errors.Join(errs...)
}

// Find returns the live stores with these ids.
func Find(ids []string) ([]Store, error) {
	all, err := Catalog()
	if err != nil {
		return nil, err
	}
	var out []Store
	var errs []error
	for _, id := range ids {
		i := slices.IndexFunc(all, func(s Store) bool { return s.ID == id })
		switch {
		case i < 0:
			errs = append(errs, fmt.Errorf("%q is not in the catalog: see `gateway stores`", id))
		case all[i].Status != Live:
			errs = append(errs, fmt.Errorf("%q is %s: %s", id, all[i].Status, all[i].Note))
		default:
			out = append(out, all[i])
		}
	}
	return out, errors.Join(errs...)
}

// Coverage counts the offers that stated each thing.
type Coverage struct {
	Offers       int `json:"offers"`
	Price        int `json:"price"`
	Pix          int `json:"pix"`
	Installments int `json:"installments"`
	Stock        int `json:"stock"`
	GTIN         int `json:"gtin"`
	MPN          int `json:"mpn"`
	Condition    int `json:"condition"`
	Shipping     int `json:"shipping"`
}

// Cover counts what offers state. Only verified fields count.
func Cover(offers []commerce.Offer) Coverage {
	c := Coverage{Offers: len(offers)}
	for _, o := range offers {
		for _, x := range []struct {
			n  *int
			is bool
		}{
			{&c.Price, o.ListPrice.Status == commerce.StatusVerified || o.PixPrice.Status == commerce.StatusVerified},
			{&c.Pix, o.PixPrice.Status == commerce.StatusVerified},
			{&c.Installments, o.Installments.Status == commerce.StatusVerified},
			{&c.Stock, o.Stock.Status == commerce.StatusVerified},
			{&c.GTIN, strings.HasPrefix(o.VariantID, "gtin:")},
			{&c.MPN, o.MPN != nil && o.MPN.Status == commerce.StatusVerified},
			{&c.Condition, o.Condition != nil && o.Condition.Status == commerce.StatusVerified},
			{&c.Shipping, len(o.Shipping) > 0},
		} {
			if x.is {
				*x.n++
			}
		}
	}
	return c
}
