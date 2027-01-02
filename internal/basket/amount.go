// Package basket finds where to buy a list of things for the least money: how
// many packs of what, and in which markets. It only plans. A person decides,
// and nothing here can buy.
package basket

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Unit is what an amount is counted in.
type Unit string

// Weight, volume and pieces are never turned into each other: it would need
// to know what the thing is.
const (
	Gram       Unit = "g"
	Millilitre Unit = "ml"
	Piece      Unit = "un"
)

// Amount is an exact quantity.
type Amount struct {
	N    int64 `json:"n"`
	Unit Unit  `json:"unit"`
}

func (a Amount) String() string { return strconv.FormatInt(a.N, 10) + " " + string(a.Unit) }

// maxAmount is a tonne, a thousand litres or a million pieces.
const maxAmount = 1_000_000

const (
	number     = `(\d+(?:[.,]\d+)?)`
	containers = `(?:latas?|lts|caixas?|caixinhas?|cxs?|garrafas?|pacotes?|pcts?|potes?|sach[eê]s?|envelopes?|frascos?|vidros?|sacos?|bandejas?|barras?|embalage(?:m|ns)|engradados?|fds?|refis|refil)`
	measures   = `(kg|quilos?|kilos?|gramas?|grs?|g|ml|litros?|lts?|l)`
)

var (
	several = regexp.MustCompile(`\b(\d+) ?(?:x|(?:un|und|unid|unidades?|latas?|caixas?|garrafas?|pacotes?|potes?|sach[eê]s?|frascos?)\.? (?:de|c/|com|x)) ?` + number + ` ?` + measures + `\b`)
	single  = regexp.MustCompile(`(?:^|[^\d.,])` + number + ` ?` + measures + `\b`)
	anySize = regexp.MustCompile(number + ` ?` + measures + `\b`)
	pieces  = regexp.MustCompile(`\b(\d+) ?(?:un|und|unid|unidades?|ovos?|rolos?|pe[cç]as?|pcs)\b`)
	dozens  = regexp.MustCompile(`(?:\b(\d+|uma|meia) ?)?d[uú]zias?`)
	// bundles hold a number of packs that the title may state in any way.
	bundles = regexp.MustCompile(`\b(?:kit|combo|pack|fardo|leve ?(?:mais|\d+)|pague|gr[aá]tis|b[oô]nus|display|duo|trio|dz)\b`)
	// packed is a number of packs next to a measure, but not in a form that
	// says what the measure is of: one pack or all of them.
	packed = regexp.MustCompile(`(?:^|[^\d.,])(?:(\d+) ?(?:x|` + containers + `)\b|\b(?:x|c/|cxs?|` + containers + `)(?: ?(?:com|c/|de|x))? ?(\d+)\b|\bcom (\d+) ?\W*(?:#|$))|^ *(\d+) +\pL|[(](\d+)[)]|\b(\d+)/ *#`)
	// inOne counts what a thing does, not packs: "2 em 1". Larger numbers may
	// be packs.
	inOne = regexp.MustCompile(`\b\d ?em ?1\b`)
	added = regexp.MustCompile(`# *\+`) // 1L+1L
	// tetra is a kind of carton, and not a pack of several.
	tetra = regexp.MustCompile(`\btetra ?pac?k\b`)
	// named numbers tell a grade or a shape: "Arroz Tipo 2", "Espaguete nº 8".
	named = regexp.MustCompile(`\btipo \d\b|\bn[º°] ?\d+\b`)
	// weighed goods have only an approximate size. What is paid is known at the
	// scale, and the price may be that of a kilo.
	weighed = regexp.MustCompile(`\baprox\b|\baproximad|\bpeso (?:m[eé]dio|vari[aá]vel)`)
	// loose is a number after the measure, unless it is a percentage.
	loose = regexp.MustCompile(`^\pL?(\d+)\pL*$`)
	whole = regexp.MustCompile(`^(?:` + number + ` ?` + measures + `|(\d+) ?un|(?:(?:\d+|uma|meia) )?d[uú]zias?)$`)
)

// SizeOf reads how much is in a pack from its title. Titles that state more
// than one size, a bundle without its sum, or about how much there is, state
// none.
func SizeOf(title string) (Amount, bool) {
	s := strings.ToLower(title)
	for _, not := range []*regexp.Regexp{inOne, tetra, named} {
		s = not.ReplaceAllString(s, " ")
	}
	if bundles.MatchString(s) || weighed.MatchString(s) {
		return Amount{}, false
	}
	var measured, counted []Amount
	add := func(to *[]Amount, a Amount, ok bool) {
		if !ok {
			a = Amount{} // cannot be a size, and spoils the others
		}
		if len(*to) == 0 || (*to)[len(*to)-1] != a {
			*to = append(*to, a)
		}
	}
	if m := several.FindStringSubmatch(s); m != nil {
		a, ok := measure(m[2], m[3])
		n, err := strconv.ParseInt(m[1], 10, 32)
		ok = ok && err == nil && n > 0 && n <= maxAmount/a.N
		add(&measured, Amount{a.N * n, a.Unit}, ok)
		s = strings.Replace(s, m[0], " ", 1)
	}
	for _, m := range single.FindAllStringSubmatch(s, -1) {
		a, ok := measure(m[1], m[2])
		add(&measured, a, ok)
	}
	rest := anySize.ReplaceAllString(s, " # ")
	for _, m := range pieces.FindAllStringSubmatch(s, -1) {
		n, err := strconv.ParseInt(m[1], 10, 32)
		add(&counted, Amount{n, Piece}, err == nil && n > 0 && n <= maxAmount)
	}
	for _, m := range dozens.FindAllStringSubmatch(s, -1) {
		n := int64(12)
		switch m[1] {
		case "", "uma":
		case "meia":
			n = 6
		default:
			d, err := strconv.ParseInt(m[1], 10, 32)
			if err != nil || d > maxAmount/12 {
				d = 0
			}
			n = 12 * d
		}
		add(&counted, Amount{n, Piece}, n > 0)
	}
	one := func(as []Amount) (Amount, bool) {
		if len(as) != 1 || as[0].N == 0 {
			return Amount{}, false
		}
		return as[0], true
	}
	switch {
	case len(measured) == 0:
		return one(counted)
	case len(counted) == 0 || len(counted) == 1 && counted[0].N == 1:
		if severalPacks(rest) {
			return Amount{}, false
		}
		return one(measured)
	}
	return Amount{}, false
}

// severalPacks says whether a title, with "#" for its measure, may be of more
// than one pack. After the measure any whole number may be how many there are.
func severalPacks(title string) bool {
	if added.MatchString(title) {
		return true
	}
	for _, m := range packed.FindAllStringSubmatch(title, -1) {
		if strings.Join(m[1:], "") != "1" {
			return true
		}
	}
	_, after, _ := strings.Cut(title, "#")
	for _, w := range strings.FieldsFunc(after, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(".,%", r)
	}) {
		if m := loose.FindStringSubmatch(strings.Trim(w, ".,")); m != nil && m[1] != "1" {
			return true
		}
	}
	return false
}

// ParseAmount reads what somebody needs, such as "395 g", "1,5 kg" or "3 un".
func ParseAmount(s string) (Amount, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if whole.MatchString(s) {
		if a, ok := SizeOf(s); ok {
			return a, nil
		}
	}
	return Amount{}, fmt.Errorf("basket: %q is not an amount such as 395 g, 1.5 l or 3 un", s)
}

// each is one measured amount, which may hold a fraction of a gram.
var each = regexp.MustCompile(`^` + number + ` ?` + measures + `$`)

// ParseEach reads what one of something holds, such as 12.5 g, and says what n
// of them hold, rounded up to a whole gram or millilitre.
func ParseEach(s string, n int64) (Amount, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	var (
		one *big.Rat
		u   Unit
	)
	if m := each.FindStringSubmatch(s); m != nil {
		one, u = quantity(m[1], m[2])
	} else {
		a, err := ParseAmount(s)
		if err != nil {
			return Amount{}, err
		}
		one, u = new(big.Rat).SetInt64(a.N), a.Unit
	}
	all := one.Mul(one, new(big.Rat).SetInt64(n))
	if all.Sign() <= 0 || all.Cmp(big.NewRat(maxAmount, 1)) > 0 {
		return Amount{}, fmt.Errorf("basket: %d x %q is nothing, or more than a list can have of one thing", n, s)
	}
	up := new(big.Int).Add(all.Num(), new(big.Int).Sub(all.Denom(), big.NewInt(1)))
	return Amount{up.Quo(up, all.Denom()).Int64(), u}, nil
}

// measure turns a number and its unit into whole grams or millilitres.
func measure(n, unit string) (Amount, bool) {
	v, u := quantity(n, unit)
	if !v.IsInt() || !v.Num().IsInt64() || v.Num().Int64() < 1 || v.Num().Int64() > maxAmount {
		return Amount{}, false
	}
	return Amount{v.Num().Int64(), u}, true
}

// quantity is a number that the expressions above found, in grams or
// millilitres. Nothing is 0 in them that is not written as 0.
func quantity(n, unit string) (*big.Rat, Unit) {
	factor, u := int64(1), Gram
	switch unit[0] {
	case 'k', 'q':
		factor = 1000
	case 'm':
		u = Millilitre
	case 'l':
		factor, u = 1000, Millilitre
	}
	n = strings.Replace(n, ",", ".", 1)
	if i := strings.IndexByte(n, '.'); factor == 1 && i >= 0 && len(n)-i == 4 {
		n = n[:i] + n[i+1:] // 1.000 g
	}
	v, ok := new(big.Rat).SetString(n)
	if !ok {
		return new(big.Rat), u
	}
	return v.Mul(v, big.NewRat(factor, 1)), u
}
