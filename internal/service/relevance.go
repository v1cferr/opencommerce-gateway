package service

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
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
	// relevanceMatch: the title has every term of the query.
	relevanceMatch
)

// fillers are query words that describe the wish, not the product.
var fillers = wordSet(`a o as os e ou de do da dos das em no na nos nas com sem por para pra um uma
	the an of for with and or to
	quero queria preciso procuro comprar ate abaixo menos acima entre novo nova new
	melhor melhores barato barata baratos baratas bom boa preco oferta promocao best cheap buy price`)

// accessories come before the product's name in the title of something made
// for it: "Capa para iPhone 15", "Bateria ThinkPad T480", "Jogo FC 25 PS5".
var accessories = wordSet(`para pra p compativel compatible for
	capa capinha case cover pelicula protetor cabo carregador charger fonte adaptador adapter
	suporte base dock bateria battery teclado tela display lcd peca pecas kit controle bolsa mochila
	pulseira almofada espuma refil cartucho toner antena parafuso tampa carcaca dobradica cooler
	jogo jogos game vidro memoria estojo cesto forro papel grade filtro placa flex conector botao
	camera lente alto cartao skin adesivo strap correia ventoinha ssd hd`)

// Versions of a model are other products, and their titles have every word of
// the base model's: "Galaxy S24" is in "Galaxy S24 FE". Those in lineVersions
// also follow a name without a number, as in "Switch Lite"; a "MacBook Pro" is
// still what someone asking for a MacBook wants.
var (
	modelVersions = wordSet(`fe lite pro max plus ultra mini`)
	lineVersions  = wordSet(`lite mini`)
)

// used words contradict a query that asks for a new product.
var usedWords = wordSet(`usado usada seminovo seminova recondicionado recondicionada refurbished vitrine`)

// units follow a number that is a size, not part of a model's name.
var units = wordSet(`gb tb mb l lt litro ml kg g w v hz mah cm mm m pol polegada btu btus peca un`)

// queryPrice is a price limit written in the query.
var queryPrice = regexp.MustCompile(`(\bate )?(r\$ ?)?\d[\d.,]* ?(reais|real|contos?)\b|(\bate )?r\$ ?\d[\d.,]*|\bate \d[\d.]{2,}(,\d\d)?`)

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// terms returns the words of query that a title must have, whether it asks
// for a new product, and whether it names a price limit.
func terms(query string) (ts []string, isNew, hasPrice bool) {
	q := fold(query)
	hasPrice = queryPrice.MatchString(q)
	all := words(queryPrice.ReplaceAllString(q, " "))
	for _, w := range all {
		isNew = isNew || w == "novo" || w == "nova" || w == "new"
		if !fillers[w] {
			ts = append(ts, w)
		}
	}
	if len(ts) == 0 {
		ts = all
	}
	return ts, isNew, hasPrice
}

// titleRelevance compares words, not meaning. It errs towards "other": a
// product left out is a gap, an accessory recommended is a wrong answer.
func titleRelevance(query string, title *commerce.Field[string]) relevance {
	if title == nil || title.Value == nil {
		return relevanceUnknown
	}
	ts, isNew, _ := terms(query)
	in := words(*title.Value)
	if len(ts) == 0 || len(in) == 0 {
		return relevanceUnknown
	}
	first := len(in)
	for i, term := range ts {
		at := find(in, ts, i)
		if at < 0 {
			return relevanceOther
		}
		first = min(first, at)
		next := at + 1
		for next < len(in) && (in[next] == "5g" || in[next] == "4g") {
			next++
		}
		if next < len(in) && !slices.Contains(ts, in[next]) &&
			(lineVersions[in[next]] || hasDigit(term) && modelVersions[in[next]]) {
			return relevanceOther
		}
	}
	for i, w := range in {
		if i < first && accessories[w] || isNew && usedWords[w] {
			return relevanceOther
		}
	}
	return relevanceMatch
}

// find is where ts[i] is in the title, or -1. "16 GB" and "16GB" are the same
// term. A small number is part of the name before it, unless a unit follows:
// the 4 of "Go 4" is not the 4 of "Go 3 4W".
func find(in, ts []string, i int) int {
	term := ts[i]
	size := i+1 < len(ts) && units[ts[i+1]]
	if n, err := strconv.Atoi(term); err == nil && n < 20 && i > 0 && !size {
		for j := range in {
			if in[j] == ts[i-1]+term || j > 0 && in[j] == term && in[j-1] == ts[i-1] {
				return j
			}
		}
		return -1
	}
	at := position(in, term)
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

// plusModel is a "+" that ends a model's name, as in "Galaxy S24+".
var plusModel = regexp.MustCompile(`([a-z0-9])\+([^a-z0-9]|$)`)

// words splits s into lowercase words without accents. The plural "s" is
// dropped only from words without digits: a T480s is not a T480.
func words(s string) []string {
	s = plusModel.ReplaceAllString(fold(s), "$1 plus $2")
	ws := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for i, w := range ws {
		if len(w) > 3 && w != "plus" && !hasDigit(w) {
			ws[i] = strings.TrimSuffix(w, "s")
		}
	}
	return ws
}
