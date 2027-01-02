package service

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

// RecommendMethod names the ranking rules, so results can be compared
// across versions and evaluated (V1C-142).
const (
	RecommendMethod = "confirmed_price_v1"
	DeliveredMethod = "delivered_price_v1"
	// MeaningMethod is added when a model said which offers are the product.
	MeaningMethod = "+meaning_v1"
)

// Limits on recommend_products.
const (
	DefaultAlternatives = 5
	MaxAlternatives     = 20
)

// Caveats every recommendation carries: what the ranking does not do.
const (
	CaveatPriceOnly    = "Ranked by confirmed price only. Specifications, warranty and seller reputation are not weighed, and neither is condition (new, used, refurbished) unless new_only is set: compare them before buying."
	CaveatNoShipping   = "Shipping is not included in the prices: it depends on the merchant and the destination."
	CaveatDelivered    = "Ranked by the item's confirmed price plus the delivery cost the shop states for this CEP."
	CaveatNoDelivery   = "Some shops do not state the delivery cost to this CEP: see to_check, and check it on the shop's page."
	CaveatPartial      = "Some providers did not answer; cheaper offers may exist."
	CaveatUnread       = "Some shops have more pages that fit these words than were read (unread, in sources): a cheaper or better one may be among them. A brand, a model or a part number narrows the search."
	CaveatNoSources    = "No provider is configured or none answered: there is nothing to recommend."
	CaveatNoConfirmed  = "No offer has both a confirmed price and confirmed stock; see to_check."
	CaveatOverBudget   = "Nothing confirmed fits max_price. over_budget is the cheapest that was found: say what it costs, and do not present it as within the budget."
	CaveatNoneFits     = "Offers were found, and none can be recommended: see unavailable, other_products and rejected_by_constraints."
	CaveatSoldOut      = "The product exists, and every listing of it that was found is sold out: see sold_out, which has the links. Say so, and do not present any of them as something to buy now."
	CaveatNothing      = "The shops that answered have nothing for sale or seen before whose address or title has these words. This does not say that no store has the product: see availability. Ask again with fewer: the brand and model, or the kind of product and one or two features."
	CaveatRelevance    = "The product is matched by the words in the offer's title. Check that the pick is the product itself and not an accessory, a part or another model."
	CaveatMeaning      = "A model matched the offers to the product by their titles, and it can be wrong. Prices, stock and identifiers do not come from it."
	CaveatNoMeaning    = "The model that matches offers to the product did not answer, so the words in the titles were used."
	CaveatOther        = "Offers whose title does not clearly name this product were left out (other_products); search_products lists them, and a GTIN identifies the item exactly."
	CaveatQueryPrice   = "The price written in the query was not applied: give it as max_price."
	CaveatVersion      = "Some titles have a name or a number after the model that was not asked for, so they may be of another version: none of them is recommended, and to_check has those that may cost less than the pick. The full name or a part number (mpn) settles it."
	uncertainCondition = "the source does not say whether the item is new"
	uncertainMeaning   = "the title does not have the words asked for: a model said that it is the same product"
	uncertainWarranty  = "the source does not state a warranty"
	uncertainOverruled = "another source states another price or stock for this offer, seen earlier: see overruled"
	reasonCheapest     = "lowest confirmed price for this item among the offers found"
	reasonCorroborated = "price confirmed by more than one source"
	reasonVersion      = "the title has a name or a number after the model that was not asked for, which may be of another version; the full name or a part number would settle it"
	reasonPix          = "price is the Pix price"
)

// RecommendInput asks for the best options for a product.
type RecommendInput struct {
	Query        string `json:"query" jsonschema:"the product, as a person would type it, 1 to 200 characters"`
	CEP          string `json:"cep,omitempty" jsonschema:"optional Brazilian postal code (8 digits) for delivery context"`
	MaxPrice     string `json:"max_price,omitempty" jsonschema:"optional budget in BRL as a decimal string, e.g. 2500.00; compared with the lower of the list and Pix prices"`
	MPN          string `json:"mpn,omitempty" jsonschema:"optional manufacturer part number, e.g. AB01-04640100: only offers that state it can be the pick; regional suffixes are accepted"`
	NewOnly      bool   `json:"new_only,omitempty" jsonschema:"leave out offers stated as used or refurbished"`
	GTIN         string `json:"gtin,omitempty" jsonschema:"optional exact item (GTIN-8, 12, 13 or 14)"`
	PriceBasis   string `json:"price_basis,omitempty" jsonschema:"item (default) ranks and limits by the item's price; delivered adds the delivery cost to cep, and only offers whose shop states it can be the pick"`
	Alternatives int    `json:"alternatives,omitempty" jsonschema:"how many alternatives besides the pick, 1 to 20 (default 5)"`
	Strategy     string `json:"strategy,omitempty" jsonschema:"how far to search. balanced (default) asks until five shops have something to recommend, or all were asked; fast stops at two, and takes at most 6 seconds; comprehensive asks every shop that the limits allow, in up to 27 seconds"`

	kept bool // see SearchInput
}

// Choice is one recommended item: its best offer and why.
type Choice struct {
	// Product groups offers of the same item: "gtin:<GTIN-14>" when the
	// item is identified, otherwise the offer id (one merchant).
	Product string         `json:"product"`
	Offer   commerce.Offer `json:"offer"`
	// Price is the lowest confirmed price of the offer; PriceKind says
	// whether it is the Pix or the list price.
	Price     commerce.Money `json:"price"`
	PriceKind string         `json:"price_kind" jsonschema:"pix or list"`
	// Total and Shipping are set when ranking by the delivered price.
	Total    *commerce.Money         `json:"total,omitempty"`
	Shipping *commerce.ShippingQuote `json:"shipping,omitempty"`
	// OtherMerchants counts other offers of the same item with a
	// confirmed price and stock; NextPrice is the cheapest of them, delivered
	// when that is the basis.
	OtherMerchants int             `json:"other_merchants"`
	NextPrice      *commerce.Money `json:"next_price,omitempty"`
	Reasons        []string        `json:"reasons"`
	// Uncertain lists what a buyer may care about and the source leaves out.
	Uncertain []string `json:"uncertain,omitempty"`
}

// ToCheck is an offer that may be cheaper than the pick but whose price,
// stock or product is not confirmed. It is never recommended.
type ToCheck struct {
	Offer commerce.Offer `json:"offer"`
	// Code is what is missing, one of the Check constants.
	Code   string `json:"code" jsonschema:"what is missing: constraint, price, stock, product or delivery"`
	Reason string `json:"reason"`
	// EstimatedTotal is the confirmed price plus an estimated delivery. It is
	// not what the shop charges.
	EstimatedTotal *commerce.Money `json:"estimated_total,omitempty"`
	// disputed: only a model says that it is another product. These are always
	// shown, so that a title cannot make the others disappear.
	disputed bool
}

// OverBudget is the cheapest offer of the product that has everything but a
// price within max_price.
type OverBudget struct {
	Offer commerce.Offer `json:"offer"`
	Price commerce.Money `json:"price"`
	// Total has the delivery, when that is the basis and the shop states it.
	Total *commerce.Money `json:"total,omitempty"`
}

// What an offer in ToCheck is missing.
const (
	CheckConstraint = "constraint"
	CheckPrice      = "price"
	CheckStock      = "stock"
	CheckProduct    = "product"
	CheckDelivery   = "delivery"
)

// RecommendOutput is the pick, ranked alternatives and what to check.
type RecommendOutput struct {
	Notice       string                    `json:"notice"`
	Method       string                    `json:"method"`
	PriceBasis   string                    `json:"price_basis"`
	Pick         *Choice                   `json:"pick,omitempty"`
	Alternatives []Choice                  `json:"alternatives"`
	ToCheck      []ToCheck                 `json:"to_check"`
	Caveats      []string                  `json:"caveats"`
	Sources      []federation.SourceReport `json:"sources"`
	Partial      bool                      `json:"partial"`
	Rejected     int                       `json:"rejected_by_constraints"`
	// Unavailable counts offers confirmed as not purchasable now, and
	// OtherProducts those whose title names something else. Neither is
	// worth checking, so they are not listed.
	Unavailable   int `json:"unavailable"`
	OtherProducts int `json:"other_products"`
	// SoldOut are the listings of the product that are sold out. None is
	// recommended: they are what to say when there is nothing to buy.
	SoldOut []SoldOut `json:"sold_out,omitempty"`
	// Availability is that of the search behind the recommendation.
	Availability Availability `json:"availability"`
	// OverBudget is set when there is no pick.
	OverBudget *OverBudget           `json:"over_budget,omitempty"`
	NotAsked   []federation.NotAsked `json:"not_asked,omitempty" jsonschema:"shops that were not asked, and why"`

	// seen has every offer that was looked at, listed or not.
	seen map[string]bool
	// priced has the item price and the total of the offers that state their
	// delivery.
	priced map[string][2]commerce.Money
	// lead is the lowest price of an offer that only lacks its delivery cost,
	// listed or not.
	lead *commerce.Money
}

// RecommendProducts searches every configured provider and recommends the
// item with the lowest confirmed price, then the next distinct items.
//
// Only offers whose price and stock are both verified or corroborated, and
// whose title or requested GTIN says they are the product, can be
// recommended. Offers of the same item (same GTIN) form one choice,
// represented by its cheapest merchant. Cheaper offers that lack
// confirmation are listed under to_check, never recommended. Without
// Meaning no inference is used: the same offers always give the same answer.
func (s *Service) RecommendProducts(ctx context.Context, in RecommendInput) (RecommendOutput, error) {
	n := in.Alternatives
	switch {
	case n == 0:
		n = DefaultAlternatives
	case n < 0 || n > MaxAlternatives:
		return RecommendOutput{}, invalid("alternatives must be 1 to %d", MaxAlternatives)
	}
	basis, cep, err := parseBasis(in.PriceBasis, in.CEP)
	if err != nil {
		return RecommendOutput{}, err
	}
	res, err := s.SearchProducts(ctx, SearchInput{Query: in.Query, CEP: in.CEP, MaxPrice: in.MaxPrice, GTIN: in.GTIN, MPN: in.MPN, NewOnly: in.NewOnly, Limit: MaxResults, Strategy: in.Strategy, kept: in.kept})
	if err != nil {
		return RecommendOutput{}, err
	}
	out := RecommendOutput{
		Notice: Notice, Method: RecommendMethod, PriceBasis: basis, Alternatives: []Choice{}, ToCheck: []ToCheck{},
		Sources: res.Sources, Partial: res.Partial, Rejected: res.Rejected, Availability: res.Availability, NotAsked: res.NotAsked,
		Caveats: []string{CaveatPriceOnly, CaveatNoShipping}, seen: map[string]bool{}, priced: map[string][2]commerce.Money{},
	}
	var budget *commerce.Money
	if basis == BasisDelivered {
		out.Method, out.Caveats[1] = DeliveredMethod, CaveatDelivered
		if in.MaxPrice != "" { // SearchProducts checked it
			if m, err := commerce.Parse(in.MaxPrice, commerce.BRL); err == nil {
				budget = &m
			}
		}
	}
	// A requested GTIN identifies the item; otherwise the title has to.
	byTitle := strings.TrimSpace(in.GTIN) == ""
	if _, _, priced := terms(in.Query); priced && in.MaxPrice == "" {
		out.Caveats = append(out.Caveats, CaveatQueryPrice)
	}

	query := in.Query
	if in.NewOnly {
		query += " novo"
	}
	var said map[string]resolve.Sameness
	if byTitle {
		var err error
		said, err = s.meanings(ctx, query, res.Offers)
		switch {
		case err != nil:
			out.Caveats = append(out.Caveats, CaveatRelevance, CaveatNoMeaning)
		case said != nil:
			out.Method += MeaningMethod
			out.Caveats = append(out.Caveats, CaveatMeaning)
		default:
			out.Caveats = append(out.Caveats, CaveatRelevance)
		}
	}
	type cand struct {
		offer    commerce.Offer
		price    commerce.Money
		kind     string
		shipping *commerce.ShippingQuote
		cost     commerce.Money // what the ranking compares
		opinion  bool           // only a model says that it is the product
	}
	named := relevances(query, slices.Concat(res.Offers, res.dear))
	titled := func(o commerce.Offer) relevance {
		switch {
		case in.MPN != "" && statesPartOfOther(in.Query, in.MPN, o.Title):
			return relevanceOther
		case byTitle || !strings.HasPrefix(o.VariantID, "gtin:"):
			return named[o.ID]
		}
		return relevanceMatch // an offer that states a GTIN passed the constraint on it
	}
	versions := false
	groups := map[string][]cand{}
	var order []string
	for _, o := range res.Offers {
		out.seen[o.ID] = true
		match := titled(o)
		opinion, words := "", match
		if o.Title != nil && o.Title.Value != nil {
			opinion = string(said[*o.Title.Value])
		}
		switch resolve.Sameness(opinion) {
		case resolve.Same:
			match = relevanceMatch
		case resolve.Different:
			// Titles are written by strangers, and one could turn the model
			// against the others: alone it does not make an offer disappear.
			if match != relevanceOther {
				match = relevanceSilent
			}
		case resolve.Unclear:
			match = relevanceSilent
		}
		disputed := opinion == string(resolve.Different) && words != relevanceOther
		check := func(c ToCheck) {
			c.disputed = disputed
			out.ToCheck = append(out.ToCheck, c)
		}
		// Offers that do not state the part number asked for stop below, at
		// the constraints. For the others it says what the title leaves out.
		if in.MPN != "" && match != relevanceOther && opinion != string(resolve.Different) && res.Assessments[o.ID].Verdict == resolve.Match {
			match = relevanceMatch
		}
		switch {
		case match == relevanceOther:
			out.OtherProducts++
			continue
		case confirmed(o.Stock.Status) && o.Stock.Value != nil && !inStock(o):
			out.Unavailable++
			if isSoldOut(o) {
				x := soldOutOf(o)
				a, ok := res.Assessments[o.ID]
				x.Unconfirmed = match != relevanceMatch || ok && a.Verdict != resolve.Match
				out.SoldOut = append(out.SoldOut, x)
			}
			continue
		}
		versions = versions || match == relevanceVersion
		// With constraints, only offers that satisfy them for certain.
		if a, ok := res.Assessments[o.ID]; ok && a.Verdict != resolve.Match {
			check(ToCheck{Offer: o, Code: CheckConstraint, Reason: "does not confirm every constraint: " + strings.Join(a.Reasons, "; ")})
			continue
		}
		p, kind, okPrice := bestConfirmedPrice(o)
		switch {
		case !okPrice:
			check(ToCheck{Offer: o, Code: CheckPrice, Reason: "price not confirmed (" + string(o.ListPrice.Status) + ")"})
			continue
		case !inStock(o):
			check(ToCheck{Offer: o, Code: CheckStock, Reason: "stock not confirmed as available (" + string(o.Stock.Status) + ")"})
			continue
		case match == relevanceUnknown:
			check(ToCheck{Offer: o, Code: CheckProduct, Reason: "the source gives no title, so the product is not confirmed"})
			continue
		case match == relevanceVersion:
			check(ToCheck{Offer: o, Code: CheckProduct, Reason: reasonVersion})
			continue
		case match == relevanceSilent:
			reason := "the title does not say whether it is wired or wireless; a part number (mpn) would settle it"
			switch resolve.Sameness(opinion) {
			case resolve.Different:
				reason = "a model says that the title is of another product, but its words are not"
			case resolve.Unclear, resolve.Same:
				reason = "a model says that the title leaves out something that was asked for"
			}
			check(ToCheck{Offer: o, Code: CheckProduct, Reason: reason})
			continue
		}
		cost, stated := p, (*commerce.ShippingQuote)(nil)
		if basis == BasisDelivered {
			var estimated *commerce.ShippingQuote
			stated, estimated = shippingTo(o, cep)
			total := plus(p, stated)
			if total == nil {
				c := ToCheck{Offer: o, Code: CheckDelivery, Reason: "the shop does not state the delivery cost to this CEP", EstimatedTotal: plus(p, estimated)}
				if c.EstimatedTotal != nil {
					c.Reason = "the delivery cost to this CEP is an estimate, not the shop's"
				}
				if out.lead == nil || p.AmountMinor < out.lead.AmountMinor {
					out.lead = &p
				}
				check(c)
				continue
			}
			out.priced[o.ID] = [2]commerce.Money{p, *total}
			if cost = *total; budget != nil {
				if n, err := cost.Cmp(*budget); err != nil || n > 0 {
					out.Rejected++
					out.over(OverBudget{o, p, total})
					continue
				}
			}
		}
		key := o.ID
		if g, ok := strings.CutPrefix(o.VariantID, "gtin:"); ok {
			if g14, ok := resolve.GTIN14(g); ok {
				key = "gtin:" + g14
			}
		}
		if _, seen := groups[key]; !seen {
			order = append(order, key)
		}
		groups[key] = append(groups[key], cand{o, p, kind, stated, cost, opinion == string(resolve.Same) && words != relevanceMatch})
	}

	for _, o := range res.dear {
		match := titled(o)
		if in.MPN != "" && match != relevanceOther { // a part number that matched names the item
			match = relevanceMatch
		}
		p, _, ok := bestConfirmedPrice(o)
		if !ok || !inStock(o) || match != relevanceMatch {
			continue
		}
		c := OverBudget{Offer: o, Price: p}
		if basis == BasisDelivered {
			stated, _ := shippingTo(o, cep)
			c.Total = plus(p, stated)
		}
		out.over(c)
	}

	better := func(a, b cand) int {
		if c, _ := a.cost.Cmp(b.cost); c != 0 {
			return c
		}
		// Same price: more sources, then fresher, then stable by id.
		if ca, cb := a.offer.ListPrice.Status == commerce.StatusCorroborated, b.offer.ListPrice.Status == commerce.StatusCorroborated; ca != cb {
			if ca {
				return -1
			}
			return 1
		}
		if c := b.offer.ObservedAt.Compare(a.offer.ObservedAt); c != 0 {
			return c
		}
		return strings.Compare(a.offer.ID, b.offer.ID)
	}
	choices := make([]Choice, 0, len(order))
	bests := make([]cand, 0, len(order))
	for _, key := range order {
		g := groups[key]
		slices.SortStableFunc(g, better)
		c := Choice{Product: key, Offer: g[0].offer, Price: g[0].price, PriceKind: g[0].kind, OtherMerchants: len(g) - 1, Reasons: []string{reasonCheapest}}
		if basis == BasisDelivered {
			total := g[0].cost
			c.Total, c.Shipping = &total, g[0].shipping
		}
		if len(g) > 1 {
			next := g[1].cost
			c.NextPrice = &next
		}
		if g[0].offer.ListPrice.Status == commerce.StatusCorroborated {
			c.Reasons = append(c.Reasons, reasonCorroborated)
		}
		if g[0].kind == "pix" {
			c.Reasons = append(c.Reasons, reasonPix)
		}
		if g[0].opinion {
			c.Uncertain = append(c.Uncertain, uncertainMeaning)
		}
		if x := g[0].offer.Overruled; x != nil {
			c.Uncertain = append(c.Uncertain, uncertainOverruled)
		}
		if f := g[0].offer.Condition; f == nil || f.Value == nil {
			c.Uncertain = append(c.Uncertain, uncertainCondition)
		}
		if f := g[0].offer.WarrantyMonths; f == nil || f.Value == nil {
			c.Uncertain = append(c.Uncertain, uncertainWarranty)
		}
		choices = append(choices, c)
		bests = append(bests, g[0])
	}
	idx := make([]int, len(choices))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int { return better(bests[a], bests[b]) })
	for rank, i := range idx {
		switch {
		case rank == 0:
			c := choices[i]
			out.Pick = &c
		case len(out.Alternatives) < n:
			out.Alternatives = append(out.Alternatives, choices[i])
		}
	}

	if out.Pick != nil {
		out.OverBudget = nil
	}

	// Only offers that could beat the pick are worth checking, cheapest
	// first. One without a price could.
	if out.Pick != nil {
		bestCost := out.Pick.Price
		if out.Pick.Total != nil {
			bestCost = *out.Pick.Total
		}
		out.ToCheck = slices.DeleteFunc(out.ToCheck, func(c ToCheck) bool {
			p, ok := lowestStated(c.Offer)
			if !ok || c.disputed {
				return false
			}
			cmp, err := p.Cmp(bestCost)
			return err == nil && cmp >= 0
		})
	}
	slices.SortStableFunc(out.ToCheck, func(a, b ToCheck) int {
		pa, oka := lowestStated(a.Offer)
		pb, okb := lowestStated(b.Offer)
		switch {
		case oka && okb:
			c, _ := pa.Cmp(pb)
			return c
		case oka:
			return -1
		case okb:
			return 1
		}
		return 0
	})
	others := 0
	out.ToCheck = slices.DeleteFunc(out.ToCheck, func(c ToCheck) bool {
		if !c.disputed {
			others++
		}
		return !c.disputed && others > n
	})

	if a := &out.Availability; out.Pick != nil && a.Conclusion != FoundAvailable {
		a.Conclusion, a.Meaning = FoundAvailable, meanings[FoundAvailable] // only a model saw that it is the product
	}
	bySoldOut(out.SoldOut)
	out.SoldOut = out.SoldOut[:min(len(out.SoldOut), n)]
	unread := slices.ContainsFunc(out.Sources, func(r federation.SourceReport) bool { return r.Unread > 0 })
	switch {
	case out.OverBudget != nil:
		out.Caveats = append(out.Caveats, CaveatOverBudget)
	case len(out.Sources) == 0 || allFailed(out.Sources):
		out.Caveats = append(out.Caveats, CaveatNoSources)
	case out.Pick != nil:
	case len(out.ToCheck) > 0:
		out.Caveats = append(out.Caveats, CaveatNoConfirmed)
	case out.Rejected+out.Unavailable+out.OtherProducts > 0:
		out.Caveats = append(out.Caveats, CaveatNoneFits)
	case !unread:
		out.Caveats = append(out.Caveats, CaveatNothing)
	}
	if out.Pick == nil && out.Availability.Conclusion == FoundSoldOut && len(out.SoldOut) > 0 {
		out.Caveats = append(out.Caveats, CaveatSoldOut)
	}
	if out.lead != nil {
		out.Caveats = append(out.Caveats, CaveatNoDelivery)
	}
	if out.OtherProducts > 0 {
		out.Caveats = append(out.Caveats, CaveatOther)
	}
	if versions {
		out.Caveats = append(out.Caveats, CaveatVersion)
	}
	if out.Partial {
		out.Caveats = append(out.Caveats, CaveatPartial)
	}
	if len(out.NotAsked) > 0 {
		out.Caveats = append(out.Caveats, CaveatNotAsked)
	}
	if unread {
		out.Caveats = append(out.Caveats, CaveatUnread)
	}
	return out, nil
}

// over keeps c when it is the cheapest that is over the budget. A total comes
// before a price whose delivery is not known: they do not compare.
func (out *RecommendOutput) over(c OverBudget) {
	cost := func(c OverBudget) int64 {
		if c.Total != nil {
			return c.Total.AmountMinor
		}
		return c.Price.AmountMinor
	}
	was := out.OverBudget
	if was == nil || (c.Total != nil) != (was.Total != nil) && c.Total != nil || (c.Total != nil) == (was.Total != nil) && cost(c) < cost(*was) {
		out.OverBudget = &c
	}
}

// meanings asks which titles name the product, each once. Nil without a model.
func (s *Service) meanings(ctx context.Context, query string, offers []commerce.Offer) (map[string]resolve.Sameness, error) {
	if s.Meaning == nil {
		return nil, nil
	}
	var titles []string
	for _, o := range offers {
		gone := confirmed(o.Stock.Status) && o.Stock.Value != nil && !inStock(o)
		if !gone && o.Title != nil && o.Title.Value != nil && !slices.Contains(titles, *o.Title.Value) {
			titles = append(titles, *o.Title.Value)
		}
	}
	said := map[string]resolve.Sameness{}
	if len(titles) == 0 {
		return said, nil
	}
	slices.Sort(titles) // the same offers are the same question
	as, err := s.Meaning.Compare(ctx, SearchTerms(query), titles)
	if err != nil {
		return nil, err
	}
	if len(as) != len(titles) {
		return nil, errors.New("not every title was answered")
	}
	for i, t := range titles {
		said[t] = as[i]
	}
	return said, nil
}

// bestConfirmedPrice is the lower of the confirmed Pix and list prices.
func bestConfirmedPrice(o commerce.Offer) (commerce.Money, string, bool) {
	var best commerce.Money
	kind := ""
	for _, c := range []struct {
		f    commerce.Field[commerce.Money]
		kind string
	}{{o.ListPrice, "list"}, {o.PixPrice, "pix"}} {
		if !confirmed(c.f.Status) || c.f.Value == nil {
			continue
		}
		if cmp, err := c.f.Value.Cmp(best); kind == "" || (err == nil && cmp < 0) {
			best, kind = *c.f.Value, c.kind
		}
	}
	return best, kind, kind != ""
}

// lowestStated is the lowest price an offer states, confirmed or not and
// conflicting ones included. It only orders and filters offers to check.
func lowestStated(o commerce.Offer) (commerce.Money, bool) {
	var best commerce.Money
	found := false
	consider := func(m commerce.Money) {
		if cmp, err := m.Cmp(best); !found || err == nil && cmp < 0 {
			best, found = m, true
		}
	}
	for _, f := range []commerce.Field[commerce.Money]{o.ListPrice, o.PixPrice} {
		if f.Value != nil {
			consider(*f.Value)
		}
		for _, c := range f.Candidates {
			consider(c.Value)
		}
	}
	return best, found
}

func allFailed(rs []federation.SourceReport) bool {
	for _, r := range rs {
		if r.Outcome == federation.OutcomeOK || r.Outcome == federation.OutcomePartial {
			return false
		}
	}
	return true
}
