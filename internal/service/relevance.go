package service

import (
	"slices"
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
	melhor melhores barato barata baratos baratas bom boa comprar preco oferta promocao best cheap buy price`)

// accessories come before the product's name in the title of something made
// for it: "Capa para iPhone 15", "Bateria ThinkPad T480".
var accessories = wordSet(`para pra p compativel compatible for
	capa capinha case cover pelicula protetor cabo carregador charger fonte adaptador adapter
	suporte base dock bateria battery teclado tela display lcd peca pecas kit controle bolsa mochila
	pulseira almofada espuma refil cartucho toner antena parafuso tampa carcaca dobradica cooler`)

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// titleRelevance compares words, not meaning. It errs towards "other": a
// product left out is a gap, an accessory recommended is a wrong answer.
func titleRelevance(query string, title *commerce.Field[string]) relevance {
	if title == nil || title.Value == nil {
		return relevanceUnknown
	}
	all := words(query)
	terms := slices.DeleteFunc(slices.Clone(all), func(w string) bool { return fillers[w] })
	if len(terms) == 0 {
		terms = all
	}
	in := words(*title.Value)
	if len(terms) == 0 || len(in) == 0 {
		return relevanceUnknown
	}
	first := len(in)
	for i, term := range terms {
		at := position(in, term)
		// "16 GB" and "16GB" are the same term.
		if at < 0 && i > 0 {
			at = position(in, terms[i-1]+term)
		}
		if at < 0 && i+1 < len(terms) {
			at = position(in, term+terms[i+1])
		}
		if at < 0 {
			return relevanceOther
		}
		first = min(first, at)
	}
	for _, w := range in[:first] {
		if accessories[w] {
			return relevanceOther
		}
	}
	return relevanceMatch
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

var foldAccents = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "î", "i", "ï", "i", "ó", "o", "ô", "o", "õ", "o", "ö", "o", "ú", "u", "ü", "u", "ç", "c", "ñ", "n",
)

// words splits s into lowercase words without accents. The plural "s" is
// dropped only from words without digits: a T480s is not a T480.
func words(s string) []string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1 // an accent written as a separate character
		}
		return r
	}, foldAccents.Replace(strings.ToLower(s)))
	ws := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for i, w := range ws {
		if len(w) > 3 && !strings.ContainsFunc(w, unicode.IsDigit) {
			ws[i] = strings.TrimSuffix(w, "s")
		}
	}
	return ws
}
