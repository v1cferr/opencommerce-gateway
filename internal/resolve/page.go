package resolve

import (
	"net/url"
	"slices"
	"strings"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// OnlyTracks reports whether a parameter of an address only tracks visits, and
// so says nothing of what the page shows.
func OnlyTracks(param string) bool {
	return strings.HasPrefix(param, "utm_") || slices.Contains([]string{"gclid", "fbclid", "srsltid", "msclkid", "gad_source"}, param)
}

// samePage is the address of a page at its store, equal for two addresses that
// only differ in how the visit is tracked. Any other parameter may choose a
// product or a variant, so it counts.
func samePage(o commerce.Offer) string {
	page := o.Merchant.Domain + "|page:" + CanonicalURL(o.URL)
	u, err := url.Parse(o.URL)
	if err != nil {
		return page
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil { // it leaves out what it cannot parse
		return page + "?" + u.RawQuery
	}
	for k := range q {
		if OnlyTracks(k) {
			delete(q, k)
		}
	}
	return page + "?" + q.Encode()
}

// maxOnPage bounds the work for a page that a source lists again and again.
const maxOnPage = 50

// identities is identity for each offer, where offers of different sources
// for one page share one: an affiliate network points to the page that the
// gateway reads too. It takes more than the address when a source has several
// items on the page: then only the store's code says which is which.
func identities(offers []commerce.Offer) []string {
	ids, source := make([]string, len(offers)), make([]string, len(offers))
	pages, items := map[string][]int{}, map[string]map[string]bool{}
	for i, o := range offers {
		ids[i] = identity(o)
		if len(o.Evidence) == 0 {
			continue
		}
		page := samePage(o)
		pages[page] = append(pages[page], i)
		source[i] = page + "|" + o.Evidence[0].ProviderID
		if items[source[i]] == nil {
			items[source[i]] = map[string]bool{}
		}
		items[source[i]][ids[i]] = true
	}
	one := func(i, j int) bool {
		if ids[i] == ids[j] {
			return true
		}
		ga, oka := variantGTIN(offers[i])
		gb, okb := variantGTIN(offers[j])
		a, b := code(offers[i]), code(offers[j])
		switch {
		case source[i] == source[j], oka && okb && ga != gb:
			return false
		case a != "" && b != "":
			return a == b
		}
		return len(items[source[i]]) == 1 && len(items[source[j]]) == 1
	}
	out := slices.Clone(ids)
	for page, on := range pages {
		if len(on) > maxOnPage {
			continue
		}
		for _, i := range on {
			with := func(j int) []int {
				return slices.DeleteFunc(slices.Clone(on), func(k int) bool { return !one(j, k) })
			}
			// Three sources may agree two by two, and not all together.
			group := with(i)
			if !slices.ContainsFunc(group, func(j int) bool { return !slices.Equal(with(j), group) }) {
				out[i] = shared(page, group, ids, offers)
			}
		}
	}
	return out
}

// shared is the identity of a group of offers of one page: its GTIN, when one
// of them states it.
func shared(page string, group []int, ids []string, offers []commerce.Offer) string {
	first := ids[group[0]]
	if !slices.ContainsFunc(group, func(i int) bool { return ids[i] != first }) {
		return first
	}
	id := page
	for _, i := range group {
		if _, ok := variantGTIN(offers[i]); ok {
			return ids[i]
		}
		if c := code(offers[i]); c != "" {
			id = page + "|sku:" + c
		}
	}
	return id
}

func code(o commerce.Offer) string {
	if o.SKU == nil || o.SKU.Value == nil {
		return ""
	}
	return strings.TrimSpace(*o.SKU.Value)
}
