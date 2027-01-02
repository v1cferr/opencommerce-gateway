package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/v1cferr/opencommerce-gateway/internal/basket"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

// Approval travels with every plan.
const Approval = "This is a plan. Nothing was bought, reserved or put in a cart. A person has to check it, substitutes above all, and buy in the markets themselves."

// Caveats of a plan.
const (
	CaveatTerms      = "The delivery or service fee of some markets is not known, so they have no total. They are listed by what they have of the list, and then by the price of the items alone, which is not what is paid."
	CaveatSubstitute = "Some plans have something that was not asked for: see substitute in the lines, and to_approve. Use them only if the person agrees."
	CaveatPix        = "Some prices are only for who pays with Pix: see price_kind."
	CaveatLimited    = "There were too many packs to try every combination. Others may cost less, or reach a minimum order."
	CaveatQuantity   = "Shops say that an item is available, not how many of it there are."
	CaveatIncomplete = "Some sources were not, or not fully, searched for a part of the list: see incomplete. That something is missing there does not mean that nobody sells it. See sources for the reasons."
	CaveatTime       = "Time ran out before the whole list was searched for. Pages that were read are kept for some minutes, so the same list asked again soon gets further."
	CaveatMarkets    = "More markets sell a part of the list. Only the first plans are shown: those that fill the most of it, and of these the cheapest."
	reasonDisputed   = "a model says that the title is of another product, but its words are not"
)

// Limits of a list, besides those of the plan in package basket.
const (
	maxBasketChecks  = 5 // offers to check, for each need
	maxBasketMarkets = 10
	maxSubstitutes   = 5 // for each need
	maxNot           = 30
)

// ErrListTooLong is a plan that was not ready in time.
var ErrListTooLong = errors.New("the list takes too long to plan: ask for fewer things at once, or for fewer markets")

// MarketTerms says what a market adds to the price of the items: delivery,
// minimum order, coupons. An integration with a market implements it.
type MarketTerms interface {
	Terms(ctx context.Context, market string, cep commerce.CEP) (basket.Terms, error)
}

// BasketInput is a list to buy.
type BasketInput struct {
	Needs []BasketNeed `json:"needs" jsonschema:"what to buy, 1 to 14 things"`
	CEP   string       `json:"cep,omitempty" jsonschema:"optional Brazilian postal code (8 digits) to deliver to"`
	// MaxMarkets is over how many markets the list may be split; 0 is 1.
	MaxMarkets int `json:"max_markets,omitempty" jsonschema:"over how many markets the list may be split, 1 to 3 (default 1)"`
}

// BasketNeed is one thing on the list.
type BasketNeed struct {
	Name string `json:"name" jsonschema:"what the person calls it; each thing on the list has its own"`
	BasketWant
	// Recipe is what is used of it, when that is known. It may be less than
	// Amount, which is then what to buy. Without Amount, it is bought for the
	// most that the recipe uses.
	Recipe *Recipe `json:"recipe,omitempty" jsonschema:"what a recipe uses of it: an amount, or a count of a household measure with each and source"`
	// Substitutes are what the person may accept in its place.
	Substitutes []Substitute `json:"substitutes,omitempty" jsonschema:"other products that may do, up to 5; they are in no plan until the person agrees"`
}

// Recipe is how much of something is used: an Amount, or a Count of a
// household Measure, such as 14 to 16 of "colher de sopa". What one of them
// holds depends on the food, so Each comes with the Source that says it.
type Recipe struct {
	Amount  string `json:"amount,omitempty" jsonschema:"such as 720 ml; then nothing else is given"`
	Count   int64  `json:"count,omitempty" jsonschema:"how many of the measure"`
	UpTo    int64  `json:"up_to,omitempty" jsonschema:"the most of them, for a range such as 14 to 16"`
	Measure string `json:"measure,omitempty" jsonschema:"household measure, such as colher de sopa"`
	Each    string `json:"each,omitempty" jsonschema:"what one measure of this food holds, such as 16 g"`
	Source  string `json:"source,omitempty" jsonschema:"the reference that says what it holds; never a guess"`
}

// uses is the least and the most that the recipe takes.
func (r Recipe) uses() (from, to basket.Amount, err error) {
	if r.Amount != "" {
		if r != (Recipe{Amount: r.Amount}) {
			return from, to, invalid("a recipe has an amount, or a number of measures")
		}
		from, err = basket.ParseAmount(r.Amount)
		if err != nil {
			return from, to, invalid("%v", err)
		}
		return from, from, nil
	}
	most := cmp.Or(r.UpTo, r.Count)
	if r.Count < 1 || most < r.Count || r.Measure == "" {
		return from, to, invalid("a recipe says how many of which measure")
	}
	if r.Each == "" || r.Source == "" {
		return from, to, invalid("how much is in one %q depends on the food: say it, and who says so", r.Measure)
	}
	from, err = basket.ParseEach(r.Each, r.Count)
	if err != nil {
		return from, to, invalid("%v", err)
	}
	to, err = basket.ParseEach(r.Each, most)
	if err != nil {
		return from, to, invalid("%v", err)
	}
	return from, to, nil
}

func (r Recipe) String() string {
	switch {
	case r.Amount != "":
		return r.Amount
	case r.UpTo > r.Count:
		return fmt.Sprintf("%d to %d x %s", r.Count, r.UpTo, r.Measure)
	}
	return fmt.Sprintf("%d x %s", r.Count, r.Measure)
}

// resolved is n with an amount to buy, and what the recipe makes of it.
func (n BasketNeed) resolved() (BasketNeed, *BasketAmount, error) {
	if n.Recipe == nil {
		_, err := n.check()
		return n, nil, err
	}
	from, to, err := n.Recipe.uses()
	if err != nil {
		return n, nil, err
	}
	if n.Amount == "" {
		n.Amount = to.String()
	}
	buy, err := n.check()
	if err != nil {
		return n, nil, err
	}
	if buy.Unit != to.Unit || buy.N < to.N {
		return n, nil, invalid("%s: %s to buy is not enough for a recipe that uses %s", n.Name, buy, to)
	}
	a := &BasketAmount{Need: n.Name, Recipe: n.Recipe.String(), UsesFrom: from, UsesTo: to, ToBuy: buy}
	if n.Recipe.Each != "" {
		a.Reference = n.Recipe.Each + " each: " + n.Recipe.Source
	}
	return n, a, nil
}

// BasketWant describes a product and how much of it is needed.
type BasketWant struct {
	Query string `json:"query" jsonschema:"the product in Portuguese, as titles of shops name it, without the amount"`
	// Packaging is the one that is wanted, when it matters, such as "lata".
	Packaging string `json:"packaging,omitempty" jsonschema:"only when it matters, such as lata, caixinha, garrafa, pote, sache, pacote or vidro"`
	// Not are words of other products that the query would also find. Several
	// words in one entry have to follow each other in the title.
	Not    []string `json:"not,omitempty" jsonschema:"words of other products that the query would also find, up to 30, such as condensado for leite integral"`
	Amount string   `json:"amount,omitempty" jsonschema:"how much to buy, such as 395 g, 1.5 l or 3 un; optional with a recipe"`
}

// Substitute is another product and what is different about it.
type Substitute struct {
	Why string `json:"why" jsonschema:"what is different about it, in words for the person"`
	// Approved: the person agreed to it. Until then it is in no plan, only in
	// IfApproved.
	Approved bool `json:"approved,omitempty" jsonschema:"true only after the person agreed to this substitute"`
	BasketWant
}

// BasketCheck is an offer that may fill a need, and what is not certain.
type BasketCheck struct {
	Need   string         `json:"need"`
	Offer  commerce.Offer `json:"offer"`
	Reason string         `json:"reason"`
}

// BasketAmount tells apart what a recipe uses, what is to be bought for it and
// what the packs of the best plan have.
type BasketAmount struct {
	Need     string        `json:"need"`
	Recipe   string        `json:"recipe"` // as it was given
	UsesFrom basket.Amount `json:"uses_from"`
	UsesTo   basket.Amount `json:"uses_to"`
	ToBuy    basket.Amount `json:"to_buy"`
	// Reference says what a household measure was taken to hold.
	Reference string `json:"reference,omitempty"`
	// Bought and Left are of the best plan. Left is at least that much.
	Bought *basket.Amount `json:"bought,omitempty"`
	Left   *basket.Amount `json:"left,omitempty"`
}

// BasketApproval is something that was not asked for, and that a person has to
// agree to.
type BasketApproval struct {
	Need string `json:"need"`
	Why  string `json:"why"`
}

// BasketOutput is the best plan, what each market alone would cost, and what
// a person could check to do better.
type BasketOutput struct {
	Notice   string        `json:"notice"`
	Approval string        `json:"approval"`
	Needs    []string      `json:"needs"` // names, by the numbers in the plans
	Best     *basket.Plan  `json:"best,omitempty"`
	Markets  []basket.Plan `json:"markets"`
	// IfApproved fills more of the list, if a person agrees to all ToApprove.
	// It is left out when its total would not be known.
	IfApproved *basket.Plan     `json:"if_approved,omitempty"`
	ToApprove  []BasketApproval `json:"to_approve,omitempty"`
	// Amounts are of the needs that come from a recipe.
	Amounts []BasketAmount `json:"amounts,omitempty"`
	// Offers are those in the plans, by id.
	Offers  map[string]commerce.Offer `json:"offers"`
	ToCheck []BasketCheck             `json:"to_check"`
	Caveats []string                  `json:"caveats"`
	Sources []federation.SourceReport `json:"sources"`
	Partial bool                      `json:"partial"`
	// NotAsked are the sources that were left out for some of the list.
	NotAsked []federation.NotAsked `json:"not_asked,omitempty" jsonschema:"shops that were not asked for some of the items, and why"`
	// Incomplete are the needs that some source was not fully searched for.
	Incomplete []string `json:"incomplete"`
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

// varieties are kinds of one food. Those on one line are never in one pack, so
// a title with two of them may be of the one that was not asked for.
var varieties = func() map[string]int {
	m := map[string]int{}
	for i, l := range []string{"carioca preto fradinho jalo rajado", "integral desnatado semidesnatado", "refinado cristal demerara mascavo"} {
		for _, w := range strings.Fields(l) {
			m[w] = i + 1
		}
	}
	return m
}()

// otherVariety is the first word of a title that names another variety than
// the one in the query, or "".
func otherVariety(query, title []string) string {
	for _, w := range title {
		if of := varieties[w]; of > 0 && !slices.Contains(query, w) &&
			slices.ContainsFunc(query, func(q string) bool { return varieties[q] == of }) {
			return w
		}
	}
	return ""
}

func packaging(s string) string {
	for _, w := range words(s) {
		if p := packagings[w]; p != "" {
			return p
		}
	}
	return ""
}

func (w BasketWant) check() (basket.Amount, error) {
	if len(w.Not) > maxNot {
		return basket.Amount{}, invalid("at most %d words can be left out of one thing", maxNot)
	}
	for _, n := range w.Not {
		if err := short("not", n, 100); err != nil {
			return basket.Amount{}, err
		}
	}
	if err := cmp.Or(short("packaging", w.Packaging, 100), short("amount", w.Amount, 30)); err != nil {
		return basket.Amount{}, err
	}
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

// queries are what to search for. A search reads few pages of each store, so
// the packaging is searched for too, and not only looked for in what is found.
func (w BasketWant) queries() []string {
	qs := []string{w.Query}
	if q := w.Query + " " + w.Packaging; w.Packaging != "" && utf8.RuneCountInString(strings.TrimSpace(q)) <= MaxQueryRunes {
		qs = append(qs, q)
	}
	return qs
}

// code is a number that stores put at either end of an address.
var code = regexp.MustCompile(`^\d{3,} | \d{3,}$`)

// prefers tells a source which pages to read first, from the words of their
// addresses: packs of the size that is wanted, then those near it, and last
// what the list does not want. What an address says decides nothing else.
func (w BasketWant) prefers() func(title string) int {
	want, err := basket.ParseAmount(w.Amount)
	return func(title string) int {
		title = code.ReplaceAllString(title, "")
		in := words(title)
		size, ok := basket.SizeOf(title)
		switch {
		case slices.ContainsFunc(w.Not, func(n string) bool { return follows(in, words(n)) }):
			return -1
		case err != nil || !ok || size.Unit != want.Unit:
			return 0
		case size == want:
			return 2
		case size.N >= want.N/2 && size.N <= 2*want.N:
			return 1
		}
		return 0
	}
}

// short refuses a text of the caller that is longer than it can need to be.
func short(field, s string, most int) error {
	if utf8.RuneCountInString(s) > most {
		return invalid("%s must have at most %d characters", field, most)
	}
	return nil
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
// its brand: what only mentions the product starts with another word. The brand
// is the one that the source states, or "".
func (w BasketWant) named(title, brand string) (resolve.Sameness, string) {
	in := words(title)
	fits := titleRelevance(w.Query, &commerce.Field[string]{Status: commerce.StatusVerified, Value: &title})
	if fits != relevanceMatch && fits != relevanceVersion ||
		slices.ContainsFunc(w.Not, func(n string) bool {
			return follows(in, words(n))
		}) {
		return resolve.Different, ""
	}
	if fits == relevanceVersion {
		return resolve.Unclear, reasonVersion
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
	ts, _, _ := terms(w.Query)
	if v := otherVariety(ts, in); v != "" {
		return resolve.Unclear, "the title also says " + v + ", which is another variety"
	}
	// Some shops write the brand first, and say so on the page.
	if by := words(brand); len(by) > 0 && len(by) < len(in) && slices.Equal(in[:len(by)], by) {
		in = in[len(by):]
	}
	if !slices.Contains(ts, in[0]) {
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
func (w BasketWant) fit(title, brand string, opinion resolve.Sameness) (resolve.Sameness, basket.Amount, string) {
	size, sized := basket.SizeOf(title)
	fit, reason := w.named(title, brand)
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

// parse checks the whole list before anything is searched for, and says how
// much to buy for what comes from a recipe.
func (in BasketInput) parse() (BasketInput, []BasketAmount, error) {
	if len(in.Needs) == 0 || len(in.Needs) > basket.MaxNeeds || in.MaxMarkets < 0 || in.MaxMarkets > basket.MaxMarkets {
		return in, nil, invalid("a list has 1 to %d needs, and up to %d markets", basket.MaxNeeds, basket.MaxMarkets)
	}
	searchable := func(w BasketWant) error {
		for _, q := range w.queries() {
			if _, _, err := (SearchInput{Query: q, CEP: in.CEP}).parse(); err != nil {
				return err
			}
		}
		return nil
	}
	var amounts []BasketAmount
	names := map[string]bool{}
	in.Needs = slices.Clone(in.Needs)
	for i, n := range in.Needs {
		if n.Name == "" || names[n.Name] {
			return in, nil, invalid("each need has a name of its own")
		}
		names[n.Name] = true
		if err := short("name", n.Name, 100); err != nil {
			return in, nil, err
		}
		if r := n.Recipe; r != nil {
			if err := cmp.Or(short("amount", r.Amount, 30), short("each", r.Each, 30), short("measure", r.Measure, 100), short("source", r.Source, 500)); err != nil {
				return in, nil, err
			}
		}
		if len(n.Substitutes) > maxSubstitutes {
			return in, nil, invalid("a need has at most %d substitutes", maxSubstitutes)
		}
		n, a, err := n.resolved()
		if err == nil {
			err = searchable(n.BasketWant)
		}
		if err != nil {
			return in, nil, err
		}
		in.Needs[i] = n
		if a != nil {
			amounts = append(amounts, *a)
		}
		for _, sub := range n.Substitutes {
			if sub.Why == "" {
				return in, nil, invalid("a substitute says what is different about it")
			}
			_, err := sub.check()
			if err := cmp.Or(short("why", sub.Why, 300), err, searchable(sub.BasketWant)); err != nil {
				return in, nil, err
			}
		}
	}
	return in, amounts, nil
}

// PlanBasket searches for everything on a list and plans where to buy it for
// the least money. Only offers with a confirmed price and stock, whose title
// says what they are and how much is in them, are in a plan. It never fills a
// cart: see Approval.
//
// With a BasketTime, what was not searched for by three quarters of it is
// left out, and said to be. The rest is for the plan.
func (s *Service) PlanBasket(parent context.Context, in BasketInput) (BasketOutput, error) {
	out := BasketOutput{Notice: Notice, Approval: Approval, Needs: []string{}, Markets: []basket.Plan{}, Offers: map[string]commerce.Offer{},
		ToCheck: []BasketCheck{}, Caveats: []string{CaveatQuantity}, Sources: []federation.SourceReport{}, Incomplete: []string{}}
	in, amounts, err := in.parse()
	if err != nil {
		return out, err
	}
	out.Amounts = amounts
	for _, n := range in.Needs {
		out.Needs = append(out.Needs, n.Name)
	}
	ctx, searching := parent, parent
	if s.BasketTime > 0 {
		var stop, stopSearch context.CancelFunc
		ctx, stop = context.WithTimeout(parent, s.BasketTime)
		defer stop()
		searching, stopSearch = context.WithTimeout(ctx, s.BasketTime*3/4)
		defer stopSearch()
	}
	late := func(err error) error {
		if parent.Err() == nil && ctx.Err() != nil {
			return ErrListTooLong
		}
		return err
	}
	found := map[string]commerce.Offer{}
	var options, waiting []basket.Option // waiting for the person to agree
	for i, n := range in.Needs {
		var checks []BasketCheck
		for j, w := range append([]Substitute{{BasketWant: n.BasketWant}}, n.Substitutes...) {
			offers, err := s.basketOffers(searching, n.Name, w.BasketWant, in.CEP, &out)
			if err = cmp.Or(err, parent.Err()); err != nil {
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
				fit, size, reason := w.fit(*o.Title.Value, stated(o.Brand), said[*o.Title.Value])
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
					if j > 0 && !w.Approved {
						waiting = append(waiting, x)
					} else {
						options = append(options, x)
					}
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
	outOfTime := searching.Err() != nil
	cep, _ := commerce.ParseCEP(in.CEP) // the searches checked it
	fees := map[string]basket.Terms{}
	for _, o := range slices.Concat(options, waiting) {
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
	req := basket.Request{Needs: len(in.Needs), Options: options, Terms: fees, MaxMarkets: in.MaxMarkets, Now: s.now()}
	res, err := basket.Optimize(ctx, req)
	if err != nil {
		return out, late(err)
	}
	if len(res.Markets) > maxBasketMarkets {
		res.Markets = res.Markets[:maxBasketMarkets]
		out.caveat(CaveatMarkets)
	}
	out.Best, out.Markets = res.Best, res.Markets
	limited := res.Limited
	plans := slices.Clone(res.Markets)
	if res.Best != nil {
		plans = append(plans, *res.Best)
		out.amounts()
	}
	if len(waiting) > 0 && (res.Best == nil || len(res.Best.Missing) > 0) {
		req.Options = slices.Concat(options, waiting)
		more, err := basket.Optimize(ctx, req)
		if err != nil {
			return out, late(err)
		}
		if p := more.Best; p != nil && p.Substitutes && (res.Best == nil || len(p.Missing) < len(res.Best.Missing)) {
			out.IfApproved, limited = p, limited || more.Limited
			plans = append(plans, *p)
			out.approvals(in.Needs)
		}
	}
	if out.IfApproved == nil {
		// Without a plan, as when no fee is known, the question is still there.
		for _, x := range waiting {
			a := BasketApproval{out.Needs[x.Need], x.Substitute}
			if !slices.ContainsFunc(options, func(o basket.Option) bool { return o.Need == x.Need }) && !slices.Contains(out.ToApprove, a) {
				out.ToApprove = append(out.ToApprove, a)
				out.caveat(CaveatSubstitute)
			}
		}
	}
	if limited {
		out.caveat(CaveatLimited)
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
		out.caveat(CaveatIncomplete)
		if outOfTime {
			out.caveat(CaveatTime)
		}
	}
	return out, nil
}

// amounts says what the packs of the best plan have, for needs of a recipe.
// A substitute is another product, which the recipe says nothing about.
func (o *BasketOutput) amounts() {
	for _, order := range o.Best.Orders {
		for _, l := range order.Lines {
			i := slices.IndexFunc(o.Amounts, func(a BasketAmount) bool { return a.Need == o.Needs[l.Need] })
			if i < 0 || l.Substitute != "" {
				continue
			}
			a := &o.Amounts[i]
			bought := basket.Amount{Unit: a.ToBuy.Unit}
			for _, p := range l.Picks {
				bought.N += p.Count * p.Size.N
			}
			left := basket.Amount{N: bought.N - a.UsesTo.N, Unit: bought.Unit}
			a.Bought, a.Left = &bought, &left
		}
	}
}

// approvals lists what a person has to agree to for IfApproved.
func (o *BasketOutput) approvals(needs []BasketNeed) {
	for _, order := range o.IfApproved.Orders {
		for _, l := range order.Lines {
			if slices.ContainsFunc(needs[l.Need].Substitutes, func(s Substitute) bool { return s.Why == l.Substitute && !s.Approved }) {
				o.ToApprove = append(o.ToApprove, BasketApproval{o.Needs[l.Need], l.Substitute})
			}
		}
	}
}

// caveat adds c once.
func (o *BasketOutput) caveat(c string) {
	if !slices.Contains(o.Caveats, c) {
		o.Caveats = append(o.Caveats, c)
	}
}

// basketOffers searches for w, which may fill need, until ctx ends.
func (s *Service) basketOffers(ctx context.Context, need string, w BasketWant, cep string, out *BasketOutput) ([]commerce.Offer, error) {
	var offers []commerce.Offer
	for _, q := range w.queries() {
		res := SearchOutput{Partial: true}
		if ctx.Err() == nil {
			var err error
			if res, err = s.SearchProducts(ctx, SearchInput{Query: q, CEP: cep, Limit: MaxResults, NewOnly: true, brief: true, prefer: w.prefers()}); err != nil {
				return nil, err
			}
		}
		if res.Partial {
			out.Partial = true
			if !slices.Contains(out.Incomplete, need) {
				out.Incomplete = append(out.Incomplete, need)
			}
		}
		for _, n := range res.NotAsked {
			if !slices.ContainsFunc(out.NotAsked, func(x federation.NotAsked) bool { return x.ProviderID == n.ProviderID && x.Reason == n.Reason }) {
				out.NotAsked = append(out.NotAsked, n)
			}
			out.caveat(CaveatNotAsked)
		}
		for _, r := range res.Sources {
			i := slices.IndexFunc(out.Sources, func(x federation.SourceReport) bool { return x.ProviderID == r.ProviderID && x.Outcome == r.Outcome })
			if i < 0 {
				out.Sources = append(out.Sources, r)
			} else {
				out.Sources[i].Unread += r.Unread
			}
			if r.Unread > 0 {
				out.caveat(CaveatUnread)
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

// stated is the value of a field, or "" when the source gives none.
func stated(f *commerce.Field[string]) string {
	if f == nil || f.Value == nil {
		return ""
	}
	return *f.Value
}
