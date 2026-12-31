package jsonld

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// ldShipping is a schema.org OfferShippingDetails that applies to all of
// Brazil: one way to have the offer delivered, with its price.
type ldShipping struct {
	label    string
	rate     json.Number
	currency string
	days     *commerce.DayRange
}

// shippingDetails reads the deliveries an offer states. Those limited to a
// region or to postal codes are left out: they may not be for the person
// asking, and saying so needs more than the page. So are those without a
// destination, those with a condition that is not understood, and collecting
// the item in the shop, which is not a delivery.
func shippingDetails(v any) []ldShipping {
	var out []ldShipping
	for _, x := range list(v) {
		m, ok := x.(map[string]any)
		if !ok || !allOfBrazil(m["shippingDestination"]) || m["doesNotShip"] == true || str(m["doesNotShip"]) == "true" ||
			!onlyKeys(m, "shippingDestination", "shippingRate", "deliveryTime", "shippingLabel", "name", "shippingOrigin", "doesNotShip") ||
			pickup.MatchString(str(m["shippingLabel"])+" "+str(m["name"])) {
			continue
		}
		rate, ok := m["shippingRate"].(map[string]any)
		if !ok || !onlyKeys(rate, "value", "currency", "name") {
			continue
		}
		out = append(out, ldShipping{label: str(m["shippingLabel"]), rate: m2num(rate["value"]), currency: str(rate["currency"]), days: deliveryDays(m["deliveryTime"])})
	}
	return out
}

// pickup is how shops name collecting the item there.
var pickup = regexp.MustCompile(`(?i)\b(?:retir|pick-?\s?up|colet[ae]\b|balc[aã]o)`)

// onlyKeys reports whether m has nothing but these keys: another one may say
// for whom, or from what amount, the rest holds.
func onlyKeys(m map[string]any, known ...string) bool {
	for k := range m {
		if !strings.HasPrefix(k, "@") && !slices.Contains(known, k) {
			return false
		}
	}
	return true
}

func list(v any) []any {
	switch t := v.(type) {
	case nil:
		return nil
	case []any:
		return t
	}
	return []any{v}
}

func allOfBrazil(v any) bool {
	for _, x := range list(v) {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		if c := str(m["addressCountry"]); onlyKeys(m, "addressCountry", "name") && (strings.EqualFold(c, "BR") || strings.EqualFold(c, "BRA")) {
			return true
		}
	}
	return false
}

// deliveryDays adds the time to hand the parcel over and the time in transit.
// With only one of them the total is not known.
func deliveryDays(v any) *commerce.DayRange {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	var sum commerce.DayRange
	for _, k := range []string{"handlingTime", "transitTime"} {
		t, ok := m[k].(map[string]any)
		if !ok {
			return nil
		}
		lo, err1 := strconv.Atoi(string(m2num(t["minValue"])))
		hi, err2 := strconv.Atoi(string(m2num(t["maxValue"])))
		if u := strings.ToUpper(str(t["unitCode"])); err1 != nil || err2 != nil || lo < 0 || hi < lo || hi > 365 || u != "" && u != "DAY" && u != "D" {
			return nil
		}
		sum.Min, sum.Max = sum.Min+lo, sum.Max+hi
	}
	return &sum
}

// addShipping states the deliveries of p for cep. Offers of one product that
// state different ones, or none, leave it unknown: the price may be of another.
func addShipping(o *commerce.Offer, p ldProduct, cep commerce.CEP) {
	if cep == "" || len(p.offers) == 0 {
		return
	}
	first := p.offers[0].shipping
	for _, x := range p.offers[1:] {
		if !sameShipping(first, x.shipping) {
			return
		}
	}
	for _, s := range first {
		cost, err := commerce.Parse(string(s.rate), commerce.BRL)
		if err != nil || cost.AmountMinor < 0 || s.currency != string(commerce.BRL) {
			continue
		}
		q := commerce.ShippingQuote{
			DestinationCEP: cep, Service: s.label,
			Cost: commerce.Known(commerce.StatusVerified, cost, evidenceID), DeliveryDays: commerce.Unknown[commerce.DayRange](),
		}
		if s.days != nil {
			q.DeliveryDays = commerce.Known(commerce.StatusVerified, *s.days, evidenceID)
		}
		o.Shipping = append(o.Shipping, q)
	}
}

func sameShipping(a, b []ldShipping) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].rate != b[i].rate || a[i].currency != b[i].currency {
			return false
		}
	}
	return true
}
