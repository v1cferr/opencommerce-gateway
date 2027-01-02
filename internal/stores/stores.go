// Package stores is the catalog of stores that the gateway knows how to read.
// It keeps apart three things: if a store can be read (Status), if a review of
// its terms advises to (Advice), and if this gateway does. The last is not
// here: it is for the operator, who names the stores.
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

// Status is how far a store got, technically.
type Status string

const (
	// Live stores were read with this gateway, with success.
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

// Advice is what a review of a store's documents says of turning it on. It is
// not legal advice, and it turns nothing on.
type Advice string

const (
	Activate Advice = "activate"
	// Limits is Activate as long as what Why says is kept.
	Limits Advice = "limits"
	// Ask is to get the store's permission first.
	Ask Advice = "ask"
	No  Advice = "no"
)

// Search names a way to ask a store that is better than reading its sitemap.
type Search string

// The endpoints for agents of platforms of stores.
const (
	Nuvemshop Search = "nuvemshop"
	Tray      Search = "tray"
)

// Lists says which products the sitemap of a store has.
type Lists string

// ForSale is a sitemap without what is sold out.
const ForSale Lists = "for-sale"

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
	Search Search `json:"search,omitempty"`
	// ListToo: with a Search, a review found that its sitemap may be read as well,
	// once a day. It tells which questions are not worth asking it.
	ListToo  bool   `json:"list_too,omitempty"`
	TermsURL string `json:"terms_url,omitempty"`
	// Checked is the day of the last look at any of this.
	Checked string `json:"checked"`
	// Advice is empty until somebody reviews what the store says. Why has the
	// limits, or the reason not to. docs/research/STORE-TERMS.md has the evidence.
	Advice Advice `json:"advice,omitempty"`
	Why    string `json:"why,omitempty"`
	// Lists is what its sitemap leaves out, when somebody looked.
	Lists Lists `json:"lists,omitempty"`
	// SearchPage is the address of its own search, with {words} where they go,
	// if its robots.txt and terms allow it. It is asked when the sitemap has
	// little of what is searched for.
	SearchPage string `json:"search_page,omitempty"`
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
		if s.Lists != "" && s.Lists != ForSale {
			bad("lists %q is not known", s.Lists)
		}
		if p := s.SearchPage; p != "" && (!strings.HasPrefix(p, "https://"+s.Host+"/") || strings.Count(p, "{words}") != 1 || s.Search != "") {
			bad("search_page is an address of its host with {words}, for a store whose sitemap is read")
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
		switch s.Advice {
		case "": // nobody reviewed it yet
		case Activate, Limits:
			if s.Terms == Forbidden {
				bad("its terms forbid what is advised")
			}
		case Ask, No:
		default:
			bad("advice %q is not known", s.Advice)
		}
		if s.Advice != "" && s.Advice != Activate && s.Why == "" {
			bad("advice %q needs a why", s.Advice)
		}
		if s.Search != "" && s.Search != Nuvemshop && s.Search != Tray {
			bad("search %q is not known", s.Search)
		}
		if s.ListToo && (s.Search == "" || s.Why == "") {
			bad("list_too is for a store with a search, and why says who allowed it")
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

// Find returns the stores with these ids, all of which can be read and are
// advised.
func Find(ids []string) ([]Store, error) {
	all, err := Catalog()
	if err != nil {
		return nil, err
	}
	return find(all, ids)
}

func find(all []Store, ids []string) ([]Store, error) {
	var out []Store
	var errs []error
	for _, id := range ids {
		i := slices.IndexFunc(all, func(s Store) bool { return s.ID == id })
		if i < 0 {
			errs = append(errs, fmt.Errorf("%q is not in the catalog: see `gateway stores`", id))
			continue
		}
		switch s := all[i]; {
		case s.Status != Live:
			errs = append(errs, fmt.Errorf("%q is %s: %s", id, s.Status, s.Note))
		case s.Advice == "":
			errs = append(errs, fmt.Errorf("%q can be read, and what it says of that was not reviewed yet", id))
		case s.Advice == Ask:
			errs = append(errs, fmt.Errorf("%q has to be asked first: %s. With its permission, put %s in OCG_EGRESS_ALLOWED_DOMAINS and %s in OCG_DISCOVERY_STORES", id, strings.TrimSuffix(s.Why, "."), s.Domain(), s.Host))
		case s.Advice != Activate && s.Advice != Limits:
			errs = append(errs, fmt.Errorf("%q is not advised: %s", id, s.Why))
		default:
			out = append(out, s)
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
