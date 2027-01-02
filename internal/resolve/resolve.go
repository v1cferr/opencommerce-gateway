// Package resolve turns offers from several providers into one evidence-
// backed view: it recognizes the same merchant selling the same variant,
// merges what the sources say field by field (corroborated when providers
// agree, conflicting when they disagree), downgrades old observations to
// stale, and checks hard constraints without ever treating an unverified
// value as verified.
package resolve

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// --- identity ---

// GTIN14 normalizes a valid GTIN-8/12/13/14 to 14 digits, so the same item
// encoded as EAN-13 and GTIN-14 compares equal. ok is false when the check
// digit is wrong.
func GTIN14(s string) (string, bool) {
	if !commerce.ValidGTIN(s) {
		return "", false
	}
	return strings.Repeat("0", 14-len(s)) + s, true
}

// variantGTIN returns the normalized GTIN of an offer's variant, if any.
func variantGTIN(o commerce.Offer) (string, bool) {
	g, ok := strings.CutPrefix(o.VariantID, "gtin:")
	if !ok {
		return "", false
	}
	return GTIN14(g)
}

// CanonicalURL lowercases the host, drops "www.", the query and the
// fragment. Used only to compare pages, never to fetch them.
func CanonicalURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	return host + strings.TrimSuffix(u.EscapedPath(), "/")
}

// identity is who sells what, as one source states it. Offers merge only when
// it is certain: the same merchant domain and either the same valid GTIN, or
// the same page (see identities); Merge then keeps sellers apart. A
// missed merge costs one duplicate row; a wrong merge would fabricate
// corroboration.
func identity(o commerce.Offer) string {
	if g, ok := variantGTIN(o); ok {
		return o.Merchant.Domain + "|gtin:" + g
	}
	return o.Merchant.Domain + "|url:" + CanonicalURL(o.URL) + "|" + o.VariantID
}

// seller returns the normalized name of who sells on the merchant's site, or
// "" when no source names one: providers repeat the domain in that case.
func seller(o commerce.Offer) string {
	name := strings.ToLower(strings.Join(strings.Fields(o.Merchant.Name), " "))
	if name == strings.ToLower(o.Merchant.Domain) {
		return ""
	}
	return name
}

// --- freshness ---

// TTL is how long an observation stays current, per kind of field.
type TTL struct {
	Price    time.Duration // list price, Pix price, installments
	Stock    time.Duration
	Shipping time.Duration
}

// DefaultTTL reflects how fast each kind of value changes in Brazilian
// retail: stock moves faster than prices.
var DefaultTTL = TTL{Price: 24 * time.Hour, Stock: 6 * time.Hour, Shipping: 24 * time.Hour}

// Freshen downgrades verified, corroborated and inferred values observed
// longer ago than ttl to stale. Values are kept, so a client can still show
// "R$ 349,90 as of 3 days ago"; only the claim of currency is withdrawn. An
// old conflict has no single value to keep, so it becomes unknown.
func Freshen(o commerce.Offer, now time.Time, ttl TTL) commerce.Offer {
	age := now.Sub(o.ObservedAt)
	if age > ttl.Price {
		o.ListPrice = staled(o.ListPrice)
		o.PixPrice = staled(o.PixPrice)
		o.Installments = staled(o.Installments)
	}
	if age > ttl.Stock {
		o.Stock = staled(o.Stock)
	}
	if age > ttl.Shipping && len(o.Shipping) > 0 {
		quotes := slices.Clone(o.Shipping)
		for i := range quotes {
			quotes[i].Cost = staled(quotes[i].Cost)
			quotes[i].DeliveryDays = staled(quotes[i].DeliveryDays)
		}
		o.Shipping = quotes
	}
	return o
}

func staled[T any](f commerce.Field[T]) commerce.Field[T] {
	switch f.Status {
	case commerce.StatusVerified, commerce.StatusCorroborated, commerce.StatusInferred:
		f.Status = commerce.StatusStale
	case commerce.StatusConflicting:
		return commerce.Unknown[T]()
	}
	return f
}

// --- merging ---

// Merge groups offers by identity and merges each group into one offer.
// Order follows each group's first appearance. Single offers pass through
// unchanged.
//
// On a marketplace one domain carries several sellers, each with its own
// price. Offers of different named sellers never merge. An offer that names
// no seller joins the only named one; with several to choose from, it stays
// on its own. New and used units of one item stay apart in the same way.
func Merge(offers []commerce.Offer) []commerce.Offer {
	ids := identities(offers)
	named := map[string]map[string]bool{}
	for i, o := range offers {
		if s := seller(o); s != "" {
			k := ids[i]
			if named[k] == nil {
				named[k] = map[string]bool{}
			}
			named[k][s] = true
		}
	}
	key := func(i int) string {
		k, s := ids[i], seller(offers[i])
		if s == "" && len(named[k]) == 1 {
			for only := range named[k] {
				s = only
			}
		}
		if s == "" {
			return k
		}
		return k + "|seller:" + s
	}
	key = apartByCondition(offers, key)

	var order []string
	groups := map[string][]commerce.Offer{}
	for i, o := range offers {
		k := key(i)
		if _, seen := groups[k]; !seen {
			order = append(order, k)
		}
		groups[k] = append(groups[k], o)
	}
	out := make([]commerce.Offer, 0, len(order))
	for _, k := range order {
		g := groups[k]
		if len(g) == 1 {
			out = append(out, g[0])
			continue
		}
		out = append(out, mergeGroup(k, g))
	}
	return out
}

// apartByCondition is key with a part for the condition when a merchant sells
// both new and used units of one item, each on a page of its own. A page that
// states no condition, or more than one, then stays on its own.
func apartByCondition(offers []commerce.Offer, key func(int) string) func(int) string {
	page := func(i int) string { return key(i) + "|page:" + CanonicalURL(offers[i].URL) }
	ofPage := map[string]commerce.Condition{} // "" when it states several
	for i, o := range offers {
		if o.Condition == nil {
			continue
		}
		p, c := page(i), commerce.Condition("")
		if o.Condition.Value != nil {
			c = *o.Condition.Value
		}
		if was, ok := ofPage[p]; ok && was != c {
			c = ""
		}
		ofPage[p] = c
	}
	one, several := map[string]commerce.Condition{}, map[string]bool{}
	for i := range offers {
		if c := ofPage[page(i)]; c != "" {
			k := key(i)
			several[k] = several[k] || one[k] != "" && one[k] != c
			one[k] = c
		}
	}
	return func(i int) string {
		k := key(i)
		if !several[k] {
			return k
		}
		if c := ofPage[page(i)]; c != "" {
			return k + "|condition:" + string(c)
		}
		return page(i)
	}
}

func mergeGroup(key string, members []commerce.Offer) commerce.Offer {
	sum := sha256.Sum256([]byte(key))
	out := commerce.Offer{
		SchemaVersion: commerce.SchemaVersion,
		ID:            "merged:" + hex.EncodeToString(sum[:12]),
		VariantID:     members[0].VariantID,
		Merchant:      members[0].Merchant,
		URL:           members[0].URL,
	}
	if i := slices.IndexFunc(members, func(o commerce.Offer) bool { return seller(o) != "" }); i >= 0 {
		out.Merchant = members[i].Merchant
	}
	// Evidence IDs are only unique per offer, so they are re-keyed.
	remap := make([]map[string]string, len(members))
	providerOf := map[string]string{}
	for i, m := range members {
		remap[i] = map[string]string{}
		for _, e := range m.Evidence {
			id := "m" + strconv.Itoa(i) + "-" + e.ID
			remap[i][e.ID] = id
			providerOf[id] = e.ProviderID
			e.ID = id
			out.Evidence = append(out.Evidence, e)
		}
		if m.ObservedAt.After(out.ObservedAt) {
			out.ObservedAt = m.ObservedAt
		}
		if g, ok := variantGTIN(m); ok {
			out.VariantID = "gtin:" + g
		}
	}
	// used marks the members behind a current value.
	used := make([]bool, len(members))
	seen := make([]time.Time, len(members))
	for i, m := range members {
		seen[i] = m.ObservedAt
	}
	// A source states its prices together, so when one of them is outdated the
	// others are not current either, unless a newer source confirms them.
	list := claimsOf(collect(members, func(o commerce.Offer) commerce.Field[commerce.Money] { return o.ListPrice }), remap)
	pix := claimsOf(collect(members, func(o commerce.Offer) commerce.Field[commerce.Money] { return o.PixPrice }), remap)
	plans := claimsOf(collect(members, func(o commerce.Offer) commerce.Field[commerce.InstallmentPlan] { return o.Installments }), remap)
	stock := claimsOf(collect(members, func(o commerce.Offer) commerce.Field[commerce.StockState] { return o.Stock }), remap)
	outdated := make([]bool, len(members))
	markOutdated(list, seen, outdated)
	markOutdated(pix, seen, outdated)
	markOutdated(plans, seen, outdated)
	var older commerce.Overruled
	list, older.ListPrice = apartOutdated(list, seen, outdated)
	pix, older.PixPrice = apartOutdated(pix, seen, outdated)
	plans, older.Installments = apartOutdated(plans, seen, outdated)
	out.ListPrice, out.PixPrice, out.Installments = mergeClaims(list, providerOf, used), mergeClaims(pix, providerOf, used), mergeClaims(plans, providerOf, used)
	outdated = make([]bool, len(members))
	markOutdated(stock, seen, outdated)
	stock, older.Stock = apartOutdated(stock, seen, outdated)
	out.Stock = mergeClaims(stock, providerOf, used)
	if older.ListPrice != nil || older.PixPrice != nil || older.Installments != nil || older.Stock != nil {
		out.Overruled = &older
	}
	out.MPN = firstField(members, remap, func(o commerce.Offer) *commerce.Field[string] { return o.MPN })
	out.Brand = firstField(members, remap, func(o commerce.Offer) *commerce.Field[string] { return o.Brand })
	out.SKU = firstField(members, remap, func(o commerce.Offer) *commerce.Field[string] { return o.SKU })
	out.Condition = mergeOptional(members, remap, providerOf, func(o commerce.Offer) *commerce.Field[commerce.Condition] { return o.Condition })
	out.WarrantyMonths = mergeOptional(members, remap, providerOf, func(o commerce.Offer) *commerce.Field[int] { return o.WarrantyMonths })
	// Titles differ in wording between sources without being a conflict:
	// the first one from the most trusted tier is shown.
	out.Title = firstField(members, remap, func(o commerce.Offer) *commerce.Field[string] { return o.Title })
	for i, m := range members {
		for _, q := range m.Shipping {
			used[i] = used[i] || current(q.Cost.Status) || current(q.DeliveryDays.Status)
			q.Cost = remapField(q.Cost, remap[i])
			q.DeliveryDays = remapField(q.DeliveryDays, remap[i])
			out.Shipping = append(out.Shipping, q)
		}
	}
	// The offer is as old as the oldest observation behind a current value,
	// so a later Freshen cannot take an old stock for a new one. Values that
	// are already stale do not make the current ones look older.
	for i, m := range members {
		if used[i] && m.ObservedAt.Before(out.ObservedAt) {
			out.ObservedAt = m.ObservedAt
		}
	}
	return out
}

// firstField is the first value from the most trusted tier.
func firstField[T any](members []commerce.Offer, remap []map[string]string, get func(commerce.Offer) *commerce.Field[T]) *commerce.Field[T] {
	for _, level := range []int{2, 1, 0} {
		for i, m := range members {
			if f := get(m); f != nil && f.Value != nil && tier(f.Status) == level {
				t := remapField(*f, remap[i])
				t.Candidates = nil
				return &t
			}
		}
	}
	return nil
}

// mergeOptional is mergeField for a field that sources may leave out. These
// do not go stale, so they do not count for the age of the offer.
func mergeOptional[T comparable](members []commerce.Offer, remap []map[string]string, providerOf map[string]string, get func(commerce.Offer) *commerce.Field[T]) *commerce.Field[T] {
	f := mergeField(collect(members, func(o commerce.Offer) commerce.Field[T] {
		if f := get(o); f != nil {
			return *f
		}
		return commerce.Unknown[T]()
	}), remap, providerOf, make([]bool, len(members)))
	if f.Status == commerce.StatusUnknown {
		return nil
	}
	return &f
}

// current reports whether a value with this status can still go stale.
func current(s commerce.Status) bool {
	return s != commerce.StatusStale && s != commerce.StatusUnknown
}

func collect[T any](members []commerce.Offer, get func(commerce.Offer) commerce.Field[T]) []commerce.Field[T] {
	out := make([]commerce.Field[T], len(members))
	for i, m := range members {
		out[i] = get(m)
	}
	return out
}

// tier ranks how current a claim is; only the best tier available counts.
func tier(s commerce.Status) int {
	switch s {
	case commerce.StatusVerified, commerce.StatusCorroborated, commerce.StatusConflicting:
		return 2
	case commerce.StatusInferred:
		return 1
	}
	return 0 // stale
}

type claim[T comparable] struct {
	member   int
	tier     int
	value    T
	evidence []string
}

// clearlyNewer is how much later one source must have seen a value for it to
// win over another's. Below it, which of the two is right is not known: clocks
// differ, and a search takes its time.
const clearlyNewer = time.Hour

// markOutdated marks the members that state a current value which another one
// saw differently, clearly later.
func markOutdated[T comparable](claims []claim[T], seen []time.Time, outdated []bool) {
	last := map[T]time.Time{}
	var newest time.Time
	for _, c := range claims {
		if at := seen[c.member]; c.tier == 2 {
			if at.After(last[c.value]) {
				last[c.value] = at
			}
			if at.After(newest) {
				newest = at
			}
		}
	}
	for _, c := range claims {
		if c.tier == 2 && newest.Sub(last[c.value]) >= clearlyNewer {
			outdated[c.member] = true
		}
	}
}

// apartOutdated takes what only outdated members state out of the claims.
func apartOutdated[T comparable](claims []claim[T], seen []time.Time, outdated []bool) (kept []claim[T], older []commerce.Older[T]) {
	confirmed := map[T]bool{}
	for _, c := range claims {
		confirmed[c.value] = confirmed[c.value] || c.tier == 2 && !outdated[c.member]
	}
	for _, c := range claims {
		if c.tier < 2 || !outdated[c.member] || confirmed[c.value] {
			kept = append(kept, c)
			continue
		}
		i := slices.IndexFunc(older, func(o commerce.Older[T]) bool { return o.Value == c.value })
		if i < 0 {
			i = len(older)
			older = append(older, commerce.Older[T]{Value: c.value})
		}
		if seen[c.member].After(older[i].ObservedAt) {
			older[i].ObservedAt = seen[c.member]
		}
		older[i].Evidence = appendUnique(older[i].Evidence, c.evidence...)
	}
	return kept, older
}

// mergeField combines one field across members. Only claims from the best
// tier count: a fresh price is not "in conflict" with last week's price.
// Agreement between two or more providers is corroborated; disagreement is
// conflicting with every candidate kept; nothing is averaged or picked.
// Inferred or outdated values that disagree say nothing current, and
// conflicting is read as current, so they leave the field unknown.
// Members whose claim is behind a current result are marked in used.
func mergeField[T comparable](fs []commerce.Field[T], remap []map[string]string, providerOf map[string]string, used []bool) commerce.Field[T] {
	return mergeClaims(claimsOf(fs, remap), providerOf, used)
}

func claimsOf[T comparable](fs []commerce.Field[T], remap []map[string]string) []claim[T] {
	var claims []claim[T]
	for i, f := range fs {
		switch {
		case f.Status == commerce.StatusUnknown:
		case f.Status == commerce.StatusConflicting:
			for _, c := range f.Candidates {
				claims = append(claims, claim[T]{i, 2, c.Value, mapIDs(c.Evidence, remap[i])})
			}
		case f.Value != nil:
			claims = append(claims, claim[T]{i, tier(f.Status), *f.Value, mapIDs(f.Evidence, remap[i])})
		}
	}
	return claims
}

func mergeClaims[T comparable](claims []claim[T], providerOf map[string]string, used []bool) commerce.Field[T] {
	if len(claims) == 0 {
		return commerce.Unknown[T]()
	}
	best := 0
	for _, c := range claims {
		best = max(best, c.tier)
	}
	var values []T
	byValue := map[T][]string{}
	var behind []int
	for _, c := range claims {
		if c.tier != best {
			continue
		}
		behind = append(behind, c.member)
		if _, seen := byValue[c.value]; !seen {
			values = append(values, c.value)
		}
		byValue[c.value] = appendUnique(byValue[c.value], c.evidence...)
	}
	if len(values) > 1 && best < 2 {
		return commerce.Unknown[T]()
	}
	for _, i := range behind {
		used[i] = used[i] || best > 0
	}
	if len(values) > 1 {
		f := commerce.Field[T]{Status: commerce.StatusConflicting}
		for _, v := range values {
			f.Candidates = append(f.Candidates, commerce.Candidate[T]{Value: v, Evidence: byValue[v]})
		}
		return f
	}
	v, ev := values[0], byValue[values[0]]
	status := commerce.StatusStale
	switch best {
	case 2:
		status = commerce.StatusVerified
		providers := map[string]bool{}
		for _, id := range ev {
			providers[providerOf[id]] = true
		}
		if len(providers) >= 2 {
			status = commerce.StatusCorroborated
		}
	case 1:
		status = commerce.StatusInferred
	}
	return commerce.Known(status, v, ev...)
}

func remapField[T any](f commerce.Field[T], m map[string]string) commerce.Field[T] {
	f.Evidence = mapIDs(f.Evidence, m)
	cs := slices.Clone(f.Candidates)
	for i := range cs {
		cs[i].Evidence = mapIDs(cs[i].Evidence, m)
	}
	f.Candidates = cs
	return f
}

func mapIDs(ids []string, m map[string]string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if n, ok := m[id]; ok {
			out = append(out, n)
		}
	}
	return out
}

func appendUnique(s []string, xs ...string) []string {
	for _, x := range xs {
		if !slices.Contains(s, x) {
			s = append(s, x)
		}
	}
	return s
}
