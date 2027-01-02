package service

import (
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/sitemap"
)

// relevance says how well an offer's title answers the query. Providers
// return loose matches, and accessories are the cheapest of them: without
// this check a phone case would be the "best phone".
type relevance int

const (
	// relevanceUnknown: the source gives no title to compare.
	relevanceUnknown relevance = iota
	// relevanceOther: a term is missing, or the title names something for
	// the product instead of the product.
	relevanceOther
	// relevanceSilent: the title fits, but it does not say whether the
	// product is wired or wireless, and the query does.
	relevanceSilent
	// relevanceVersion: the title fits, and a word that was not asked for
	// follows the model. It may be the name of another version.
	relevanceVersion
	// relevanceMatch: the title has every term of the query.
	relevanceMatch
)

// fillers are query words that describe the wish, not the product.
var fillers = wordSet(`a o as os e ou de do da dos das em no na nos nas com sem por para pra um uma
	the an of for with and or to
	quero queria preciso procuro comprar ate abaixo menos acima entre novo nova new
	melhor melhores barato barata baratos baratas bom boa preco oferta promocao best cheap buy price`)

// accessories come before the product's name in the title of something made
// for it: "Capa para iPhone 15", "Forro Air Fryer".
var accessories = wordSet(`para pra p compativel compativei compatible for
	capa capinha case cover pelicula protetor cabo adaptador adapter
	suporte base dock bateria battery tela display lcd peca pecas kit bolsa mochila
	pulseira almofada espuma refil cartucho toner antena parafuso tampa carcaca dobradica
	vidro estojo cesto forro papel grade filtro flex conector botao
	alto skin adesivo strap correia ventoinha gabinete painel prateleira
	grip griptape skate feet mousepad dongle receptor
	carregador charger fonte cartao cooler lente resistencia helice borracha mangueira`)

// spares follow the product's name as often as they come before it: "Viper M3
// Mouse Skates". A title with one is never the product.
var spares = wordSet(`griptape skate feet reposicao replacement`)

// connections contradict each other. A title may leave both out.
var connections = map[string]string{"comfio": "semfio", "semfio": "comfio"}

// goods are products of their own, "Teclado Logitech MX Keys", but parts or
// extras next to a device's name: "Teclado ThinkPad T480", "Jogo FC 25 PS5".
var (
	goods   = wordSet(`teclado mouse camera controle memoria placa ssd hd jogo game`)
	devices = wordSet(`notebook laptop computador pc desktop celular smartphone tablet tv
	iphone ipad macbook galaxy moto motorola redmi xiaomi echo kindle airpod
	condicionado maquina lavadora geladeira impressora drone cama
	ventilador climatizador microonda micro lava freezer refrigerador soundbar projetor portao berco
	thinkpad ideapad inspiron vostro latitude vivobook aspire nitro
	playstation ps4 ps5 xbox nintendo switch`)
)

// components are sold alone and inside computers. Someone who starts a query
// with one is not asking for the computer.
var (
	components = wordSet(`placa processador rtx gtx rx geforce radeon ryzen ssd hd nvme memoria ram ddr3 ddr4 ddr5`)
	computers  = wordSet(`notebook laptop computador pc desktop`)
)

// Games have the console's name in their titles, mostly without "jogo".
// Someone who asks only for the console, in these words and numbers, gets
// titles that say "console" or start with its name.
var (
	consoles     = wordSet(`playstation ps4 ps5 xbox switch`)
	consoleWords = wordSet(`playstation ps4 ps5 xbox switch nintendo sony microsoft serie one x s slim pro oled lite digital edition`)
)

// Versions of a model are other products, and their titles have every word of
// the base model's: "Galaxy S24" is in "Galaxy S24 FE". Those in lineVersions
// also follow a name without a number, as in "Switch Lite"; a "MacBook Pro" is
// still what someone asking for a MacBook wants.
var (
	modelVersions = wordSet(`fe lite pro max plus ultra mini ti super xt xtx gre gt`)
	lineVersions  = wordSet(`lite mini`)
	// letterVersions are often written apart: "12400 F", "G502 X".
	letterVersions = wordSet(`f k kf x s x3d 3d`)
)

// used words contradict a query that asks for a new product.
var usedWords = wordSet(`usado usada used seminovo seminova recondicionado recondicionada
	remanufaturado remanufaturada recertificado recertificada refurbished vitrine`)

// denied may stand between "não" and what it denies: "não é um produto usado".
var denied = wordSet(`foi foram e um uma produto item aparelho semi open`)

// titleSaysUsed reports whether a title names a used or refurbished unit. A
// "vitrine" may be the product itself.
func titleSaysUsed(title *commerce.Field[string]) bool {
	if title == nil || title.Value == nil {
		return false
	}
	in := words(*title.Value)
	for i, w := range in {
		if w != "vitrine" && saysUsed(in, i) {
			return true
		}
	}
	return false
}

// saysUsed reports whether the word at i says that the unit is not new. "Nunca
// usado" and "não é recondicionado" say the opposite, but "nunca consertado,
// usado" does not.
func saysUsed(in []string, i int) bool {
	after := func(w string) bool { return i > 0 && in[i-1] == w }
	switch w := in[i]; {
	case usedWords[w], (w == "novo" || w == "nova") && after("semi"), w == "box" && after("open"), w == "mao" && after("segunda"):
	default:
		return false
	}
	for i--; i >= 0 && denied[in[i]]; i-- { //nolint:revive // the loop only moves i
	}
	return i < 0 || in[i] != "nunca" && in[i] != "nao"
}

// isSubstitute reports whether a title is of something compatible with what
// was asked for, made by others. "Compatível com" says so only before a part
// number: a mouse is compatible with Windows, and a charger with a phone.
func isSubstitute(ts, in []string) bool {
	compatible := func(w string) bool { return w == "compativel" || w == "compativei" }
	if slices.ContainsFunc(ts, compatible) {
		return false
	}
	for i, w := range in {
		if !compatible(w) {
			continue
		}
		if i+1 == len(in) || in[i+1] != "com" && in[i+1] != "para" && in[i+1] != "pra" && in[i+1] != "p" {
			return true
		}
		for _, t := range ts {
			if isPart(t) && slices.Contains(in[i:], t) && !slices.Contains(in[:i], t) {
				return true
			}
		}
	}
	return false
}

// isPart tells a part number, "CF258A", from a word, a size and a short name.
func isPart(s string) bool {
	return len(s) >= 6 && hasDigit(s) && strings.ContainsFunc(s, unicode.IsLetter) && !amount.MatchString(s)
}

// statesPartOfOther reports whether the title has the part number only as what
// it is compatible with.
func statesPartOfOther(query, mpn string, title *commerce.Field[string]) bool {
	if title == nil || title.Value == nil || strings.Contains(fold(query), "compative") {
		return false
	}
	s := strings.Join(words(*title.Value), "")
	part, at := strings.Index(s, strings.Join(words(mpn), "")), strings.Index(s, "compative")
	return at >= 0 && part > at
}

// units follow a number that is a size, not part of a model's name.
var units = wordSet(`gb tb mb l lt litro ml kg g w v hz mah cm mm m pol polegada btu peca un boca porta lugare velocidade`)

// queryPrice is a price limit written in the query. The last group is the
// word after a number that has no currency: "até 12 litros" is no price.
var queryPrice = regexp.MustCompile(`(?:\b(?:ate|abaixo de|menos de|no maximo|entre (?:r\$ ?)?\d[\d.,]*(?: ?mil| ?k)? e) )?(?:r\$ ?\d[\d.,]*(?: ?mil\b| ?k\b)?(?: ?reais\b)?|\d[\d.,]*(?: ?mil| ?k)? ?(?:reais|contos?)\b)|\b(?:ate|abaixo de|menos de|no maximo) \d[\d.,]*(?: ?mil\b| ?k\b)?( ?[a-z"”]+)?`)

// withoutPrice removes price limits from a folded query.
func withoutPrice(q string) (rest string, found bool) {
	rest = queryPrice.ReplaceAllStringFunc(q, func(m string) string {
		next := queryPrice.FindStringSubmatch(m)[1]
		if w := strings.TrimSpace(next); units[w] || units[strings.TrimSuffix(w, "s")] || strings.ContainsAny(w, `"”`) {
			return m
		}
		found = true
		return " " + next + " "
	})
	return rest, found
}

// ofMemory starts a query for a memory. A bare number of the length of speed
// is how fast it is.
var (
	ofMemory = regexp.MustCompile(`^(?:memoria|pente|ram|ddr\d)$`)
	speed    = regexp.MustCompile(`^\d{4,5}$`)
)

// wordSet lists words as words() returns them: no accents, no plural "s".
func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// dots is a resolution in numbers. In a query its name says the same, and a
// title may have only the name.
var dots = regexp.MustCompile(`\b(?:1920|2560|3840) ?x ?(?:1080|1440|2160) (qhd|fullhd|4k)\b`)

// terms returns the words of query that a title must have, whether it asks
// for a new product, and whether it names a price limit.
func terms(query string) (ts []string, isNew, hasPrice bool) {
	q := fold(query)
	q, hasPrice = withoutPrice(q)
	all := strings.Fields(dots.ReplaceAllString(strings.Join(words(q), " "), "$1"))
	for _, w := range all {
		isNew = isNew || w == "novo" || w == "nova" || w == "new"
		if !fillers[w] {
			ts = append(ts, w)
		}
	}
	if len(ts) == 0 {
		ts = all
	}
	if len(ts) > 0 && ofMemory.MatchString(ts[0]) {
		for i, t := range ts {
			if speed.MatchString(t) {
				ts[i] = t + "mhz"
			}
		}
	}
	return ts, isNew, hasPrice
}

// titleRelevance compares words, not meaning. It errs towards "other": a
// product left out is a gap, an accessory recommended is a wrong answer.
func titleRelevance(query string, title *commerce.Field[string]) relevance {
	return readTitle(query, title, answer{}).relevance
}

// readTitle is titleRelevance with what the title adds.
func readTitle(query string, title *commerce.Field[string], known answer) naming {
	if title == nil || title.Value == nil {
		return naming{}
	}
	ts, isNew, _ := terms(query)
	n := naming{in: words(*title.Value)}
	if len(ts) == 0 || len(n.in) == 0 {
		return naming{}
	}
	ends := make([]int, len(ts))
	if n.relevance = compareWords(ts, n.in, isNew, ends); n.relevance == relevanceMatch && !onlyConsole(ts) {
		if n.afterModel(ts, ends, *title.Value, known); n.added != "" {
			n.relevance = relevanceVersion
		}
	}
	return n
}

// compareWords compares the terms of a query with the words of a title, and
// sets where each of ts that is there ends.
func compareWords(ts, in []string, isNew bool, ends []int) relevance {
	first, silent := len(in), false
	for i, term := range ts {
		at := find(in, ts, i)
		if at < 0 && term == "polegada" && i > 0 && hasDigit(ts[i-1]) {
			continue // "TV 50" is a size without its unit
		}
		if other := connections[term]; at < 0 && other != "" && !slices.Contains(in, other) {
			silent = true
			continue
		}
		if at < 0 {
			return relevanceOther
		}
		first = min(first, at)
		next := at + 1
		if in[at] != term && next < len(in) && in[at]+in[next] == term {
			next++ // one word of the query, two of the title
		}
		ends[i] = next
		for next < len(in) && (in[next] == "5g" || in[next] == "4g" || capacity.MatchString(in[next])) {
			next++
		}
		ultraHD := next+1 < len(in) && in[next+1] == "hd" // a resolution
		if next < len(in) && !ultraHD && !slices.Contains(ts, in[next]) &&
			(lineVersions[in[next]] || (hasDigit(term) || modelVersions[term]) && modelVersions[in[next]] || isLetterVersion(term, in[next:])) {
			return relevanceOther
		}
	}
	if slices.ContainsFunc(in, func(w string) bool { return spares[w] && !slices.Contains(ts, w) }) {
		return relevanceOther
	}
	if isSubstitute(ts, in) {
		return relevanceOther
	}
	forDevice := slices.ContainsFunc(ts, func(t string) bool { return devices[t] })
	for i, w := range in {
		if i < first && (accessories[w] || goods[w] && forDevice || components[ts[0]] && computers[w]) || isNew && saysUsed(in, i) && (w != "vitrine" || !slices.Contains(ts, w)) {
			return relevanceOther
		}
	}
	if onlyConsole(ts) && !slices.Contains(in, "console") && slices.ContainsFunc(in[:first], func(w string) bool { return !consoleWords[w] }) {
		return relevanceOther
	}
	if silent {
		return relevanceSilent
	}
	return relevanceMatch
}

// isLetterVersion reports whether rest starts with a letter that makes another
// model of term: the F of "12400 F". In "1920 x 1080" it does not, and "50 3D"
// is a television.
func isLetterVersion(term string, rest []string) bool {
	if !letterVersions[rest[0]] || !hasDigit(term) || amount.MatchString(term) {
		return false
	}
	if rest[0] == "3d" {
		return strings.ContainsFunc(term, unicode.IsLetter)
	}
	return len(rest) == 1 || !unicode.IsDigit(rune(rest[1][0]))
}

func onlyConsole(ts []string) bool {
	named := false
	for _, t := range ts {
		if _, err := strconv.Atoi(t); err != nil && !consoleWords[t] {
			return false
		}
		named = named || consoles[t]
	}
	return named
}

// find is where ts[i] is in the title, or -1. "16 GB" and "16GB" are the same
// term. A number with a unit needs that unit in the title too. Any other
// small number is part of the name before it, or a generation: the 4 of
// "Go 4" is not the 4 of "Go 3 4W".
func find(in, ts []string, i int) int {
	term := ts[i]
	if n, err := strconv.Atoi(term); err == nil && i > 0 {
		unit := ""
		if i+1 < len(ts) && units[ts[i+1]] && ts[i+1] != "polegada" {
			unit = ts[i+1]
		}
		inches := i+1 < len(ts) && ts[i+1] == "polegada"
		if unit != "" || n < 20 && !inches {
			for j, w := range in {
				next := ""
				if j+1 < len(in) {
					next = in[j+1]
				}
				switch {
				case unit != "":
					if w == term && next == unit || w == term+unit {
						return j
					}
				case w == term && i+1 < len(ts) && next == ts[i+1], w == ts[i-1]+term, w == term && (next == "geracao" || j > 0 && in[j-1] == ts[i-1]):
					return j
				}
			}
			return -1
		}
	}
	at := position(in, term)
	if at < 0 && i+1 < len(ts) && ts[i+1] == "polegada" { // 15 inches are also 15.6
		at = slices.IndexFunc(in, func(w string) bool { return strings.HasPrefix(w, term+"d") })
	}
	if bare, ok := strings.CutSuffix(term, "mhz"); ok && at < 0 {
		at = position(in, bare)
	}
	if at < 0 && i > 0 {
		at = position(in, ts[i-1]+term)
	}
	if at < 0 && i+1 < len(ts) {
		at = position(in, term+ts[i+1])
	}
	return at
}

// position is the index of term in ws, as one word or as two joined, or -1.
func position(ws []string, term string) int {
	for i, w := range ws {
		if w == term || i+1 < len(ws) && w+ws[i+1] == term {
			return i
		}
	}
	return -1
}

func hasDigit(s string) bool { return strings.ContainsFunc(s, unicode.IsDigit) }

var foldAccents = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "î", "i", "ï", "i", "ó", "o", "ô", "o", "õ", "o", "ö", "o", "ú", "u", "ü", "u", "ç", "c", "ñ", "n",
)

// fold lowercases s and drops accents, also those written as separate
// characters.
func fold(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, foldAccents.Replace(strings.ToLower(s)))
}

// ordinal is a generation, as in "Echo Dot 5ª Geração".
var ordinal = regexp.MustCompile(`(\d)[ªº°]`)

// secondHand is another way to write "segunda mão". "2 mãos" is not.
var secondHand = regexp.MustCompile(`\b2 ?[ªa] mao\b`)

// spellings are ways to write the same thing, made equal in queries and
// titles: "sem fio" as one word, so that a mouse "com fio" is not one, "50\""
// and "50 polegadas", "375L" and "375 litros".
var spellings = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile(`\bs/ ?`), "sem "},
	{regexp.MustCompile(`\bc/ ?`), "com "},
	{regexp.MustCompile(`\b(?:sem fios?|wireless)\b`), "semfio"},
	{regexp.MustCompile(`\b(?:com fios?|wired|cabead[oa]s?)\b`), "comfio"},
	// How many dots a screen has. The numbers stay next to the name, for who
	// asks for one of them. "Dual QHD" is two screens wide, and "2K" is more
	// than one of these.
	{regexp.MustCompile(`\b2560 ?x ?1440\b`), "$0 qhd"},
	{regexp.MustCompile(`\b1920 ?x ?1080\b`), "$0 fullhd"},
	{regexp.MustCompile(`\b3840 ?x ?2160\b`), "$0 4k"},
	{regexp.MustCompile(`\bdual (?:qhd|quad hd|wqhd)\b`), "dqhd"},
	{regexp.MustCompile(`\b(?:w?qhd|quad ?hd|1440p)\b`), "qhd"},
	{regexp.MustCompile(`\b(?:fhd|full ?hd|1080p)\b`), "fullhd"},
	{regexp.MustCompile(`\b(?:uhd|ultra ?hd|2160p)\b`), "4k"},
	{regexp.MustCompile(`\bgrip tapes?\b`), "griptape"},
	{regexp.MustCompile(`(\d)(?: ?["”]| ?''| ?pol(?:egadas?)?\b)`), "$1 polegada "},
	{regexp.MustCompile(`(\d) ?(?:litros?|lts?|l)\b`), "$1 l "},
	// The speed of a memory is "DDR4 3200", "3200MHz" and "3200MT/s", and it is
	// not the 5600 of a processor.
	{regexp.MustCompile(`(\d{3}) ?(?:mhz|mt/s)\b`), "${1}mhz "},
	{regexp.MustCompile(`\b(ddr\d)[ -](\d{4,5})\b`), "$1 ${2}mhz"},
	{regexp.MustCompile(`(\d) ?(?:metros?|mts?|m)\b`), "$1 m "},
	// A decimal stays one word: an iPad 10.2 is not an iPad 10.
	{regexp.MustCompile(`(\d)[.,](\d)`), "${1}d$2"},
	{regexp.MustCompile(`\bmouse pads?\b`), "mousepad"},
	{regexp.MustCompile(`\b(?:capinhas?|cases?)\b`), "capa"},
	{regexp.MustCompile(`\bfonte carregador\b`), "carregador"},
	// A "+" that ends a model's name, as in "Galaxy S24+".
	{regexp.MustCompile(`([a-z0-9])\+([^a-z0-9]|$)`), "$1 plus $2"},
}

// resolutions are the words that spellings makes of them.
var resolutions = wordSet(`dqhd qhd fullhd 4k`)

// thousands is how "12.000" is made "12000".
var thousands = regexp.MustCompile(`\b(\d{1,3})\.(\d{3})(\D|$)`)

// sizes are amounts that one title writes in one unit and another in the next:
// 4TB and 4000GB. What follows tells a speed from a size, and memory from a
// cache. What is before tells the end of a part number from grams: SNV3S/2000G
// and SNV3S 2000G, but not "Tipo1 5000g". No disk is sold by weight, so next
// to one any model will do, as in "SSD NV3 2000G".
var (
	sizes  = regexp.MustCompile(`\b(\d+(?:[.,]\d+)?) ?(tb|gb|mb|kg|quilos?|kilos?|gramas?|g|ml|litros?|lts?|l)\b(/s| ?(?:de )?(?:memoria|ram|ddr\d?)\b)?`)
	ofPart = regexp.MustCompile(`(?:[a-z]\d[a-z0-9]*|\d[a-z][a-z0-9]*)[/-]$|\b[a-z]+\d+[a-z][a-z0-9]* $`)
	ofDisk = regexp.MustCompile(`\b(?:ssd|hd|nvme)\b.*(?:[a-z]\d|\d[a-z])[a-z0-9]* $`)
	scales = [][]string{{"mb", "gb", "tb"}, {"g", "kg"}, {"ml", "l"}}
)

// size is one amount found in a text.
type size struct {
	from, to int // where it is
	n        *big.Rat
	scale    []string
	at       int // its unit in the scale
	memory   bool
}

// sameSizes writes each size in the largest unit that leaves one or more of
// it, as one word. Of several sizes in bytes, only the largest is a capacity:
// the others are speeds and caches, except memory that is called so.
func sameSizes(s string) string {
	var found []size
	most := new(big.Rat)
	for _, m := range sizes.FindAllStringSubmatchIndex(s, -1) {
		unit, after := s[m[4]:m[5]], ""
		if m[6] >= 0 {
			after = s[m[6]:m[7]]
		}
		n, ok := new(big.Rat).SetString(strings.Replace(s[m[2]:m[3]], ",", ".", 1))
		if !ok || after == "/s" || unit == "g" && (ofPart.MatchString(s[:m[2]]) || ofDisk.MatchString(s[:m[2]])) {
			continue
		}
		x := size{from: m[2], to: m[5], n: n, memory: after != ""}
		x.normalize(unit)
		if x.scale[0] == "mb" {
			if b := x.inFirstUnit(); b.Cmp(most) > 0 {
				most = b
			}
		}
		found = append(found, x)
	}
	var b strings.Builder
	at := 0
	for _, x := range found {
		if x.scale[0] == "mb" && !x.memory && x.inFirstUnit().Cmp(most) < 0 {
			continue
		}
		b.WriteString(s[at:x.from])
		b.WriteString(strings.TrimRight(strings.TrimRight(x.n.FloatString(6), "0"), "."))
		b.WriteString(x.scale[x.at])
		at = x.to
	}
	return b.String() + s[at:]
}

// normalize finds the largest unit that leaves one or more of x.
func (x *size) normalize(unit string) {
	switch {
	case strings.HasPrefix(unit, "l"):
		unit = "l"
	case strings.HasPrefix(unit, "gr"):
		unit = "g"
	case strings.HasPrefix(unit, "q"), strings.HasPrefix(unit, "ki"):
		unit = "kg"
	}
	i := slices.IndexFunc(scales, func(scale []string) bool { return slices.Contains(scale, unit) })
	x.scale = scales[i]
	x.at = slices.Index(x.scale, unit)
	thousand, binary, one := big.NewRat(1000, 1), big.NewRat(1024, 1), big.NewRat(1, 1)
	divides := func(by *big.Rat) bool { return new(big.Rat).Quo(x.n, by).IsInt() }
	for ; x.at+1 < len(x.scale) && x.n.Cmp(thousand) >= 0; x.at++ {
		// Boxes count bytes in thousands, and computers in 1024.
		if x.scale[0] == "mb" && divides(binary) && !divides(thousand) {
			x.n.Quo(x.n, binary)
		} else {
			x.n.Quo(x.n, thousand)
		}
	}
	for ; x.at > 0 && x.n.Cmp(one) < 0; x.at-- {
		x.n.Mul(x.n, thousand)
	}
}

func (x *size) inFirstUnit() *big.Rat {
	n := new(big.Rat).Set(x.n)
	for range x.at {
		n.Mul(n, big.NewRat(1000, 1))
	}
	return n
}

// words splits s into lowercase words without accents. The plural "s" is
// dropped only from words without digits: a T480s is not a T480.
func words(s string) []string {
	s = secondHand.ReplaceAllString(fold(s), "segunda mao")
	s = ordinal.ReplaceAllString(s, "$1 ")
	s = sameSizes(thousands.ReplaceAllString(s, "$1$2$3"))
	for _, x := range spellings {
		s = x.re.ReplaceAllString(s, x.to)
	}
	ws := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for i, w := range ws {
		if len(w) > 3 && w != "plus" && !hasDigit(w) {
			ws[i] = strings.TrimSuffix(w, "s")
		}
	}
	return ws
}

// SearchTerms is query without the price limit written in it.
func SearchTerms(query string) string {
	rest, found := withoutPrice(fold(query))
	if !found {
		return query
	}
	return rest
}

// amount is a size as one word, or starts with a decimal number.
var amount = regexp.MustCompile(`^\d+(?:tb|gb|mb|kg|g|ml|l)$|^\d+d\d`)

// capacity may come between a model and its version: "RTX 4070 12GB Super".
var capacity = regexp.MustCompile(`^\d+(?:tb|gb)$`)

// AddressTerms are the words of a query that every address AddressFit accepts
// has in it, once what separates words is taken out. What an address may leave
// out or write in another way is not among them: how the product connects,
// sizes, resolutions, covers, and the words that describe the wish.
func AddressTerms(query string) []string {
	ts, _, _ := terms(query)
	var out []string
	for _, t := range ts {
		if units[t] || connections[t] != "" || t == "capa" || resolutions[t] || amount.MatchString(t) {
			continue
		}
		out = append(out, strings.TrimSuffix(t, "mhz")) // find does without it
	}
	return out
}

// AddressFit compares a query with the words of a page's address, which is
// all that is known of a product before its page is read.
func AddressFit(query, address string) sitemap.Fit {
	switch titleRelevance(query, &commerce.Field[string]{Status: commerce.StatusInferred, Value: &address}) {
	case relevanceMatch:
		return sitemap.Fits
	case relevanceSilent, relevanceVersion:
		return sitemap.Maybe
	}
	return sitemap.Other
}
