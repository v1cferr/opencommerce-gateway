package service

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

// Makers give versions names of their own, which no list can have: "V3
// HyperGlide" is not the V3. What tells them is where such a name stands, right
// after the model. A word there that titles do not use for every product leaves
// it open which product it is.

// colours and common are the words of Brazilian titles that describe a product
// of any maker, as words() returns them. A word that is missing here costs a
// question to the person. A name of a version in it would cost a wrong product,
// so words that makers also use as names ("air", "slim", "turbo") are left out.
var (
	colours = wordSet(`preto preta black branco branca white cinza gray grey grafite prata silver dourado dourada gold
		azul blue vermelho vermelha red verde green amarelo amarela yellow rosa pink roxo roxa purple lilas laranja orange
		marrom brown bege bordo vinho turquesa transparente colorido colorida titanio fosco fosca brilhante escuro escura claro clara`)
	common = wordSet(`mouse teclado headset fone ouvido monitor tv televisao televisor tela display notebook laptop computador pc desktop
		celular smartphone tablet telefone relogio smartwatch console camera webcam impressora multifuncional projetor
		roteador repetidor wi fi wifi bluetooth rede usb hdmi sata nvme pci pcie touchscreen ai ia ssd hd externo interno portatil
		memoria placa video processador fonte caixa som geladeira refrigerador freezer fogao cooktop forno microonda micro
		maquina lavadora secadora lava aspirador ventilador climatizador condicionado ar cafeteira liquidificador batedeira
		fritadeira fryer panela ferro furadeira parafusadeira serra lixadeira cadeira mesa camisa camiseta tenis
		gamer gaming jogo optico optica laser sensor botao cabo bateria pilha recarregavel dpi rgb led iluminacao
		ultraleve leve lightweight silencioso silenciosa ergonomico ergonomica ergonomic ambidestro optical
		keyboard headphone profissional compacto compacta fino fina
		original lacrado lacrada novo nova nunca nao semi gift box nacional importado importada global anatel
		garantia nf nota fiscal envio imediato pronta entrega frete gratis oferta promocao lancamento desbloqueado
		dual chip sim tipo modelo marca cor tamanho geracao polegada abnt abnt2 layout portugue ingle mecanico mecanica
		bivolt volt voltagem inox aco aluminio plastico vidro couro tecido madeira digital eletrico eletrica automatico automatica
		full ultrahd hdr fps ips va oled qled lcd par unidade peca robo tinta tanque magenta aro pneu lampada bulbo`)
)

// measure is a number with its unit, or a resolution: a size, not a model.
var measure = regexp.MustCompile(`^\d+(?:d\d+)?(?:tb|gb|mb|kg|g|ml|l|w|v|hz|k?mhz|ghz|mah|cm|mm|m|k|p|btu|dpi|fps|rpm|mp|va)$|^\d+d\d+$`)

// rim and socket are the sizes of tyres and lamps, which look like models.
var (
	rim    = regexp.MustCompile(`^r\d{2}$`)
	socket = regexp.MustCompile(`^e(?:14|27|40)$`)
)

// screens are sold by their inches, often without the unit.
var screens = wordSet(`tv televisao televisor monitor notebook laptop`)

// A generation is a number after a name. Alone it may count anything, as in
// "Plumalux 2 botões".
var (
	generationName = regexp.MustCompile(`^(?:ii|iii|iv|v\d|mk\d?|gen\d?)$`)
	bareGeneration = regexp.MustCompile(`^(?:[2-9]|1\d)$`)
	// partCode is how makers of processors name them: i5, m2, n4020.
	partCode = regexp.MustCompile(`^[a-z]\d{1,4}[a-z]{0,2}$`)
	specCode = regexp.MustCompile(`^[a-z]\d$`)
)

// boundary is what ends a name in a title. It is made a word of one letter that
// no language here has, so that words() keeps its place.
var boundary = regexp.MustCompile(`[;|:()\[\]–—•·!]|\s-|-\s|\s/\s|,(\D|$)|\.(\s|$)`)

const boundaryWord = "ǂ"

// boundaries are the indexes of in, the words of title, where a new part of
// the title begins.
func boundaries(title string, in []string) map[int]bool {
	at, n := map[int]bool{}, 0
	for _, w := range words(boundary.ReplaceAllString(title, " "+boundaryWord+" $1$2")) {
		if w == boundaryWord {
			at[n] = true
			continue
		}
		n++
	}
	if n != len(in) { // the marks came between words that belong together
		return nil
	}
	return at
}

// naming is how a title names the product that was asked for.
type naming struct {
	relevance relevance
	in        []string // its words
	end       int      // of the model in them, or 0
	// added is what follows the model and may be the name of a version.
	added string
	// newer: a generation follows a name that was asked for without one.
	newer bool
}

// answer is what the other offers of an answer say about one title.
type answer struct {
	makers   map[string]bool // the words of their brands
	computer bool            // what was asked for is a computer
}

// afterModel says what follows the words that were asked for in a title that
// has all of them. ends has where each of ts ends in the title.
func (n *naming) afterModel(ts []string, ends []int, title string, known answer) {
	var parts map[int]bool
	for i, t := range ts {
		next := ends[i]
		if next <= 0 {
			continue
		}
		model := isModel(ts, i, n.in, next)
		name := !hasDigit(t) && !common[t] && !colours[t] && !devices[t] && !units[t] && connections[t] == ""
		if model {
			n.end = max(n.end, next)
		}
		if !model && !name || next == len(n.in) {
			continue
		}
		if parts == nil {
			if parts = boundaries(title, n.in); parts == nil {
				parts = map[int]bool{}
			}
		}
		for model && next < len(n.in) && !parts[next] && (connections[n.in[next]] != "" || known.makers[n.in[next]] || !hasDigit(n.in[next]) && slices.Contains(ts, n.in[next])) {
			next++
		}
		if next == len(n.in) || parts[next] || slices.Contains(ts, n.in[next]) {
			continue
		}
		switch w := n.in[next]; {
		case !model:
			n.newer = n.newer || isGeneration(n.in, next, parts)
		case isGeneration(n.in, next, parts):
			n.added = w
		case isName(w) && (!known.computer || !leadsToPart(n.in, next)):
			n.added = w
		}
	}
}

// isModel reports whether ts[i], which ends at end in the title, is the number
// of a model. Sizes and speeds are not, and neither is a whole part number,
// after which there is nothing left to tell apart.
func isModel(ts []string, i int, in []string, end int) bool {
	t := ts[i]
	if !hasDigit(t) || isPart(t) || measure.MatchString(t) || components[t] || i+1 < len(ts) && units[ts[i+1]] {
		return false
	}
	says := func(set map[string]bool) bool {
		return slices.ContainsFunc(slices.Concat(ts, in), func(w string) bool { return set[w] })
	}
	if x, err := strconv.Atoi(t); err == nil { // it has to follow a name
		if i == 0 || common[ts[i-1]] || units[ts[i-1]] || measure.MatchString(ts[i-1]) || x >= 10 && x < 100 && says(screens) {
			return false
		}
		if i+1 < len(ts) && isName(ts[i+1]) && !modelVersions[ts[i+1]] {
			return false // the name goes on
		}
	}
	if rim.MatchString(t) && slices.Contains(in, "pneu") || socket.MatchString(t) && slices.Contains(in, "lampada") {
		return false
	}
	if specCode.MatchString(t) && says(computers) {
		return false // the i5 of a notebook
	}
	// Cards and processors are named after a chip, whose versions have the
	// common names. What else follows is the name that the maker of the card
	// gives to it.
	before := in[:end]
	return !slices.Contains(before, "processador") && !slices.Contains(before, "gpu") && (!slices.Contains(before, "placa") || !slices.Contains(before, "video"))
}

// isName reports whether w may be a name that a maker gave.
func isName(w string) bool {
	return len(w) > 1 && !hasDigit(w) && !common[w] && !colours[w] && !fillers[w] && !units[w] && !usedWords[w]
}

// isGeneration reports whether the word at i is the number of a generation.
func isGeneration(in []string, i int, parts map[int]bool) bool {
	if generationName.MatchString(in[i]) {
		return true
	}
	if !bareGeneration.MatchString(in[i]) {
		return false
	}
	return i+1 == len(in) || parts[i+1] || in[i+1] == "geracao" || colours[in[i+1]] || connections[in[i+1]] != ""
}

// leadsToPart reports whether the words at i come to the code of a processor.
func leadsToPart(in []string, i int) bool {
	for _, w := range in[i:min(i+3, len(in))] {
		if components[w] || hasDigit(w) {
			return components[w] || partCode.MatchString(w)
		}
	}
	return false
}

// relevances says how each offer's title answers the query, by offer ID. The
// offers of one answer say together what one title cannot: which words are
// brands, which tell products apart, and which are of one item.
func relevances(query string, offers []commerce.Offer) map[string]relevance {
	known, several := knownOf(query, offers)
	read := make([]naming, len(offers))
	names := map[string]bool{} // that may be of versions
	for i, o := range offers {
		read[i] = readTitle(query, o.Title, known)
		if several && read[i].relevance == relevanceVersion {
			read[i].relevance = relevanceMatch
		}
		if w := read[i].added; read[i].relevance == relevanceVersion && isName(w) {
			names[w] = true
		}
	}
	plain := func(n naming) bool { return n.relevance == relevanceMatch && !n.newer }
	for i := range read {
		// The name of a version, in another place of the title.
		if n := &read[i]; !several && plain(*n) && n.end > 0 && slices.ContainsFunc(n.in[n.end:], func(w string) bool { return names[w] }) {
			n.relevance = relevanceVersion
		}
	}
	// A number tells generations apart when there is one without it. Who asks
	// for a name that always has one wants any of them.
	if !several && slices.ContainsFunc(read, plain) {
		for i := range read {
			if read[i].relevance == relevanceMatch && read[i].newer {
				read[i].relevance = relevanceVersion
			}
		}
	}
	out := map[string]relevance{}
	for i, o := range offers {
		r := read[i].relevance
		if r == relevanceVersion && sameItem(o, offers, func(j int) bool { return plain(read[j]) }) {
			r = relevanceMatch
		}
		out[o.ID] = r
	}
	return out
}

// knownOf reads what the offers that answer the query say of each other, and
// whether what was asked for is made by several brands. A model is of one
// maker: what several sell is a class or a chip, and each gives its own a name.
func knownOf(query string, offers []commerce.Offer) (known answer, several bool) {
	known.makers = map[string]bool{}
	ts, _, _ := terms(query)
	var first []string
	for _, o := range offers {
		n := readTitle(query, o.Title, answer{})
		if n.relevance != relevanceMatch && n.relevance != relevanceVersion {
			continue
		}
		known.computer = known.computer || slices.ContainsFunc(n.in, func(w string) bool { return computers[w] })
		if o.Brand == nil || o.Brand.Value == nil {
			continue
		}
		ws := words(*o.Brand.Value)
		for _, w := range ws {
			known.makers[w] = true
		}
		if first == nil {
			first = ws
		}
		several = several || len(ws) > 0 && !slices.ContainsFunc(ws, func(w string) bool { return slices.Contains(first, w) })
	}
	return known, several && !slices.ContainsFunc(ts, func(t string) bool { return known.makers[t] })
}

// sameItem reports whether o states the GTIN or the part number of offers that
// are the product by their titles, and none of them states another.
func sameItem(o commerce.Offer, offers []commerce.Offer, plain func(int) bool) bool {
	for _, of := range []func(commerce.Offer) string{statedGTIN, statedPart} {
		mine, same, another := of(o), false, false
		for j, p := range offers {
			if n := of(p); mine != "" && n != "" && plain(j) {
				same, another = same || n == mine, another || n != mine
			}
		}
		if same && !another {
			return true
		}
	}
	return false
}

func statedGTIN(o commerce.Offer) string {
	g, ok := strings.CutPrefix(o.VariantID, "gtin:")
	if !ok {
		return ""
	}
	n, _ := resolve.GTIN14(g)
	return n
}

func statedPart(o commerce.Offer) string {
	if o.MPN == nil || o.MPN.Value == nil {
		return ""
	}
	return resolve.PartNumber(*o.MPN.Value)
}
