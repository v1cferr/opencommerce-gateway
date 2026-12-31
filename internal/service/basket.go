package service

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/v1cferr/opencommerce-gateway/internal/basket"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

// Approval travels with every plan.
const Approval = "This is a plan. Nothing was bought, reserved or put in a cart. A person has to check it, substitutes above all, and buy in the markets themselves."

// Caveats of a plan.
const (
	CaveatTerms      = "The delivery or service fee of some markets is not known, so they have no total and are not compared by price."
	CaveatSubstitute = "Some plans have something that was not asked for: see substitute in the lines. Use them only if the person agrees."
	CaveatPix        = "Some prices are only for who pays with Pix: see price_kind."
	CaveatLimited    = "There were too many packs to try every combination. Others may cost less, or reach a minimum order."
	CaveatQuantity   = "Shops say that an item is available, not how many of it there are."
	maxBasketChecks  = 5 // for each need
	reasonDisputed   = "a model says that the title is of another product, but its words are not"
)

// MarketTerms says what a market adds to the price of the items: delivery,
// minimum order, coupons. An integration with a market implements it.
type MarketTerms interface {
	Terms(ctx context.Context, market string, cep commerce.CEP) (basket.Terms, error)
}

// BasketInput is a list to buy.
type BasketInput struct {
	Needs []BasketNeed `json:"needs"`
	CEP   string       `json:"cep,omitempty"`
	// MaxMarkets is over how many markets the list may be split; 0 is 1.
	MaxMarkets int `json:"max_markets,omitempty"`
}

// BasketNeed is one thing on the list.
type BasketNeed struct {
	Name string `json:"name"`
	BasketWant
	// Substitutes are what the person may accept in its place.
	Substitutes []Substitute `json:"substitutes,omitempty"`
}

// BasketWant describes a product and how much of it is needed.
type BasketWant struct {
	Query string `json:"query"`
	// Packaging is the one that is wanted, when it matters, such as "lata".
	Packaging string `json:"packaging,omitempty"`
	// Not are words of other products that the query would also find. Several
	// words in one entry have to follow each other in the title.
	Not    []string `json:"not,omitempty"`
	Amount string   `json:"amount"` // such as "395 g", "1.5 l" or "3 un"
}

// Substitute is another product and what is different about it.
type Substitute struct {
	Why string `json:"why"`
	BasketWant
}

// BasketCheck is an offer that may fill a need, and what is not certain.
type BasketCheck struct {
	Need   string         `json:"need"`
	Offer  commerce.Offer `json:"offer"`
	Reason string         `json:"reason"`
}

// BasketOutput is the best plan, what each market alone would cost, and what
// a person could check to do better.
type BasketOutput struct {
	Notice   string        `json:"notice"`
	Approval string        `json:"approval"`
	Needs    []string      `json:"needs"` // names, by the numbers in the plans
	Best     *basket.Plan  `json:"best,omitempty"`
	Markets  []basket.Plan `json:"markets"`
	// Offers are those in the plans, by id.
	Offers  map[string]commerce.Offer `json:"offers"`
	ToCheck []BasketCheck             `json:"to_check"`
	Caveats []string                  `json:"caveats"`
	Sources []federation.SourceReport `json:"sources"`
	Partial bool                      `json:"partial"`
}

// packagings contradict each other. Those on one line are the same.
var packagings = func() map[string]string {
	m := map[string]string{}
	for _, l := range []string{"lata", "caixinha caixa tetrapak tetra cartonada", "garrafa pet", "pote", "sache", "saco pacote", "vidro", "bisnaga", "balde", "galao", "bag"} {
		ws := strings.Fields(l)
		for _, w := range ws {
			m[w] = ws[0]
		}
	}
	return m
}()

func packaging(s string) string {
	for _, w := range words(s) {
		if p := packagings[w]; p != "" {
			return p
		}
	}
	return ""
}

func (w BasketWant) check() (basket.Amount, error) {
	a, err := basket.ParseAmount(w.Amount)
	if err != nil {
		return a, invalid("%v", err)
	}
	if a.N > basket.MaxWant {
		return a, invalid("%s is more than a list can have of one thing", w.Amount)
	}
	if w.Packaging != "" && packaging(w.Packaging) == "" {
		return a, invalid("packaging %q is not known", w.Packaging)
	}
	return a, nil
}

// text is the product in words, for a model.
func (w BasketWant) text() string {
	s := strings.TrimSpace(w.Query)
	if w.Packaging != "" {
		s += ", " + w.Packaging
	}
	if len(w.Not) > 0 {
		s += "; not " + strings.Join(w.Not, ", ")
	}
	return s
}

// named says whether the words of a title are what is wanted, and what is
// unclear. In Brazilian titles the name of the product comes first, before
// its brand: what only mentions the product starts with another word.
func (w BasketWant) named(title string) (resolve.Sameness, string) {
	in := words(title)
	if titleRelevance(w.Query, &commerce.Field[string]{Status: commerce.StatusVerified, Value: &title}) != relevanceMatch ||
		slices.ContainsFunc(w.Not, func(n string) bool {
			return follows(in, words(n))
		}) {
		return resolve.Different, ""
	}
	if w.Packaging != "" {
		want, found, other := packaging(w.Packaging), false, false
		for _, x := range in {
			p := packagings[x]
			found, other = found || p == want, other || p != "" && p != want
		}
		switch {
		case found && other:
			return resolve.Unclear, "the title states more than one packaging"
		case other:
			return resolve.Different, ""
		case !found:
			return resolve.Unclear, "the title does not say whether it comes in: " + w.Packaging
		}
	}
	if ts, _, _ := terms(w.Query); !slices.Contains(ts, in[0]) {
		return resolve.Unclear, "the title starts with something else, so it may only contain the product"
	}
	return resolve.Same, ""
}

// follows says whether part is somewhere in all, in the same order.
func follows(all, part []string) bool {
	for i := range len(all) - len(part) + 1 {
		if len(part) > 0 && slices.Equal(all[i:i+len(part)], part) {
			return true
		}
	}
	return false
}

// fit says whether a title is what is wanted, how much is in it, and what is
// unclear. The opinion of a model, if there is one, goes before the words, but
// it never says how much there is, and alone it does not hide an offer.
func (w BasketWant) fit(title string, opinion resolve.Sameness) (resolve.Sameness, basket.Amount, string) {
	size, sized := basket.SizeOf(title)
	fit, reason := w.named(title)
	switch opinion {
	case resolve.Same:
		fit = resolve.Same
	case resolve.Unclear:
		fit, reason = resolve.Unclear, "a model says that the title leaves out something that was asked for"
	case resolve.Different:
		if fit != resolve.Different {
			fit, reason = resolve.Unclear, reasonDisputed
		}
	}
	if fit != resolve.Same {
		return fit, size, reason
	}
	want, err := basket.ParseAmount(w.Amount)
	switch {
	case err != nil:
		return resolve.Unclear, size, err.Error()
	case !sized:
		return resolve.Unclear, size, "the title does not say clearly how much is in it"
	case size.Unit != want.Unit:
		return resolve.Unclear, size, "it is sold in " + string(size.Unit) + ", and the list has " + string(want.Unit)
	}
	return resolve.Same, size, ""
}

// PlanBasket searches for everything on a list and plans where to buy it for
// the least money. Only offers with a confirmed price and stock, whose title
// says what they are and how much is in them, are in a plan. It never fills a
// cart: see Approval.
func (s *Service) PlanBasket(ctx context.Context, in BasketInput) (BasketOutput, error) {
	out := BasketOutput{Notice: Notice, Approval: Approval, Needs: []string{}, Markets: []basket.Plan{}, Offers: map[string]commerce.Offer{},
		ToCheck: []BasketCheck{}, Caveats: []string{CaveatQuantity}, Sources: []federation.SourceReport{}}
	if len(in.Needs) == 0 || len(in.Needs) > basket.MaxNeeds || in.MaxMarkets < 0 || in.MaxMarkets > basket.MaxMarkets {
		return out, invalid("a list has 1 to %d needs, and up to %d markets", basket.MaxNeeds, basket.MaxMarkets)
	}
	for _, n := range in.Needs {
		if n.Name == "" || slices.Contains(out.Needs, n.Name) {
			return out, invalid("each need has a name of its own")
		}
		out.Needs = append(out.Needs, n.Name)
		if _, err := n.check(); err != nil {
			return out, err
		}
		for _, sub := range n.Substitutes {
			if _, err := sub.check(); err != nil {
				return out, err
			}
			if sub.Why == "" {
				return out, invalid("a substitute says what is different about it")
			}
		}
	}
	found := map[string]commerce.Offer{}
	var options []basket.Option
	for i, n := range in.Needs {
		var checks []BasketCheck
		for j, w := range append([]Substitute{{BasketWant: n.BasketWant}}, n.Substitutes...) {
			offers, err := s.basketOffers(ctx, w.BasketWant, in.CEP, &out)
			if err != nil {
				return out, err
			}
			said, err := s.meanings(ctx, w.text(), offers)
			switch {
			case err != nil:
				out.caveat(CaveatNoMeaning)
			case said != nil:
				out.caveat(CaveatMeaning)
			}
			want, _ := w.check()
			for _, o := range offers {
				if o.Title == nil || o.Title.Value == nil || confirmed(o.Stock.Status) && !inStock(o) {
					continue
				}
				fit, size, reason := w.fit(*o.Title.Value, said[*o.Title.Value])
				price, kind, priced := bestConfirmedPrice(o)
				x := basket.Option{Need: i, Market: o.Merchant.Domain, ID: o.ID, Want: want, Size: size, Price: price, PriceKind: kind, Substitute: w.Why}
				switch {
				case fit == resolve.Different:
					continue
				case fit == resolve.Unclear:
				case !priced:
					reason = "the price is not confirmed"
				case !inStock(o):
					reason = "the stock is not confirmed"
				case !x.Valid():
					reason = "its price or its market cannot be right"
				default:
					found[o.ID] = o
					options = append(options, x)
					continue
				}
				if j == 0 {
					checks = append(checks, BasketCheck{n.Name, o, reason})
				}
			}
		}
		slices.SortStableFunc(checks, func(a, b BasketCheck) int {
			pa, oka := lowestStated(a.Offer)
			pb, okb := lowestStated(b.Offer)
			if oka && okb {
				c, _ := pa.Cmp(pb)
				return c
			}
			return 0
		})
		others := 0
		for _, c := range checks {
			if c.Reason != reasonDisputed {
				others++
			}
			if c.Reason == reasonDisputed || others <= maxBasketChecks {
				out.ToCheck = append(out.ToCheck, c)
			}
		}
	}
	cep, _ := commerce.ParseCEP(in.CEP) // the searches checked it
	fees := map[string]basket.Terms{}
	for _, o := range options {
		if _, ok := fees[o.Market]; ok {
			continue
		}
		t, err := basket.Terms{}, errors.New("no source of terms")
		if s.Terms != nil {
			t, err = s.Terms.Terms(ctx, o.Market, cep)
		}
		if err != nil {
			t = basket.Terms{}
		}
		if t.DeliveryFee == nil || t.ServiceFee == nil {
			out.caveat(CaveatTerms)
		}
		fees[o.Market] = t
	}
	res, err := basket.Optimize(ctx, basket.Request{Needs: len(in.Needs), Options: options, Terms: fees, MaxMarkets: in.MaxMarkets, Now: s.now()})
	if err != nil {
		return out, err
	}
	out.Best, out.Markets = res.Best, res.Markets
	if res.Limited {
		out.caveat(CaveatLimited)
	}
	plans := slices.Clone(res.Markets)
	if res.Best != nil {
		plans = append(plans, *res.Best)
	}
	for _, p := range plans {
		if p.Substitutes {
			out.caveat(CaveatSubstitute)
		}
		for _, o := range p.Orders {
			for _, l := range o.Lines {
				for _, x := range l.Picks {
					out.Offers[x.ID] = found[x.ID]
					if x.PriceKind == "pix" {
						out.caveat(CaveatPix)
					}
				}
			}
		}
	}
	if out.Partial {
		out.caveat(CaveatPartial)
	}
	return out, nil
}

// caveat adds c once.
func (o *BasketOutput) caveat(c string) {
	if !slices.Contains(o.Caveats, c) {
		o.Caveats = append(o.Caveats, c)
	}
}

// basketOffers searches for w. A search reads few pages of each store, so
// the packaging is searched for too, and not only looked for in what is found.
func (s *Service) basketOffers(ctx context.Context, w BasketWant, cep string, out *BasketOutput) ([]commerce.Offer, error) {
	queries := []string{w.Query}
	if w.Packaging != "" && strings.TrimSpace(w.Query) != "" {
		queries = append(queries, w.Query+" "+w.Packaging)
	}
	var offers []commerce.Offer
	for _, q := range queries {
		res, err := s.SearchProducts(ctx, SearchInput{Query: q, CEP: cep, Limit: MaxResults, NewOnly: true})
		if err != nil {
			return nil, err
		}
		out.Partial = out.Partial || res.Partial
		for _, r := range res.Sources {
			if !slices.ContainsFunc(out.Sources, func(x federation.SourceReport) bool { return x.ProviderID == r.ProviderID && x.Outcome == r.Outcome }) {
				out.Sources = append(out.Sources, r)
			}
		}
		for _, o := range res.Offers {
			if !slices.ContainsFunc(offers, func(x commerce.Offer) bool { return x.ID == o.ID }) {
				offers = append(offers, o)
			}
		}
	}
	return offers, nil
}
