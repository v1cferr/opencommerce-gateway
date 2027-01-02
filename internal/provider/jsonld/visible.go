package jsonld

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// textEvidenceID marks what comes from the text a visitor reads, and not from
// the data published for machines.
const textEvidenceID = "ev-text"

// Brazilian shops publish their lowest price in structured data without
// saying that it is only for Pix. The text right after that same price does.
// The patterns are narrow on purpose: "R$ 100,00 5% de desconto no Pix" says
// that Pix is still to be discounted.
var (
	pixLabel = regexp.MustCompile(`(?i)^\s*\(?\s*(?:[-–]\s*\d+\s*%\s*)?(?:à vista\s+)?(?:no|via|com|pelo)\s+(?:boleto\s+ou\s+)?pix\b`)
	// Without ":" or "por" it may be a badge or belong to the price before.
	pixBefore = regexp.MustCompile(`(?i)\bpix\s*:\s*$|\b(?:no|via|com|pelo)\s+pix\s+por\s*$|\bpre[cç]o\s+(?:no|via|com)\s+pix\s*$`)
	// The label belongs to the price after it, or tells what Pix would give:
	// "R$ 299,90 no Pix: R$ 284,90", "com Pix você ganha 5% de desconto".
	pixGives = regexp.MustCompile(`(?i)^[\s,]*(?:voc[eê]\s+)?ganh[ae]\s+(?:mais\s+|at[eé]\s+)?(?:\d+\s*%|R\$\s*[\d.,]+)\s*(?:de\s+desconto|off)\b`)
	// condition makes that a discount that not everybody gets.
	condition = regexp.MustCompile(`(?i)^[^$.]{0,60}?(?:cupom|c[oó]digo|primeira|pr[oó]xim)`)
	nextPrice = regexp.MustCompile(`(?i)^\s*(:|por\b)?\s*R\$\s*(\d[\d.\s]*,\s*\d{2})`)
	// limit is an amount to spend, as in "frete grátis acima de R$ 199,00".
	limit = regexp.MustCompile(`(?i)(?:\bacima de|\bcompras? (?:de|a partir de)|\bm[ií]nim[oa](?: de)?|\bfrete[^$]{0,20} a partir de)\s*:?\s*$`)
	// other is what shops sell next to the product.
	other = regexp.MustCompile(`(?i)garantia|seguro|prote[cç][aã]o`)
	// told is somebody who writes about a price they paid.
	told      = regexp.MustCompile(`(?i)\b(?:paguei|pagou|pagamos|comprei|comprou|custou|consegui)\b[^$]{0,30}$`)
	cardLabel = regexp.MustCompile(`(?i)^\s*(?:ou\s+)?(?:em\s+(?:até\s+)?\d+\s*x|\d+\s*x|no\s+cart[aã]o)`)
	// Up to the next price, so another product's plan is not read.
	plan        = regexp.MustCompile(`(?i)^[^$]{0,80}?\b(\d{1,2})\s*x\s*(?:de\s*)?R\$\s*([\d.]+,\d{2})\s*(?:s/|sem)\s*juros`)
	sellerLabel = regexp.MustCompile(`(?i)^vendido(?: e entregue)? por:?\s*(.*)$`)
	// hidden asks the visitor for a postal code, or to sign in, before it shows
	// what things cost.
	hidden = regexp.MustCompile(`(?i)\b(?:informe|digite|insira|coloque|preencha)\s+(?:o\s+)?(?:seu\s+)?cep\s+(?:para|e)\s+(?:ver|veja|visualizar|visualize|conferir|confira|consultar|consulte|saber)\s+(?:os?\s+)?(?:seus?\s+)?pre[cç]os?\b|` +
		`\b(?:fa[cç]a|efetue)\s+(?:o\s+|seu\s+)?login\s+(?:para|e)\s+(?:ver|veja|visualizar|visualize|conferir|confira|consultar|consulte)\s+(?:os?\s+)?pre[cç]os?\b|` +
		`\bpara\s+(?:ver|visualizar|consultar|conferir)\s+(?:os?\s+)?pre[cç]os?\b[^.!?$]{0,40},\s*(?:fa[cç]a\s+(?:o\s+|seu\s+)?login|(?:informe|digite|insira)\s+(?:o\s+)?(?:seu\s+)?cep)\b`)
	warrantyText = regexp.MustCompile(`(?i)\bgarantia\s*(?::|de)?\s*(\d{1,3})\s*(dias|m[eê]s|meses|anos?)\b`)
)

// maxSeller bounds a seller's name; a longer text is not one.
const maxSeller = 80

// addVisible completes o with what the page shows next to the price that its
// structured data states: whether that is the Pix price, an interest-free
// plan, who sells, and the warranty. It never takes a price from the text.
func addVisible(o *commerce.Offer, texts []string, sellerKnown bool) {
	all := strings.Join(texts, " ")
	used := false
	if o.ListPrice.Status == commerce.StatusVerified && o.ListPrice.Value != nil {
		price := *o.ListPrice.Value
		pix, card := false, false
		for _, m := range mentions(all, price) {
			pix = pix || labelledPix(m.after, price) || pixBefore.MatchString(m.before)
			card = card || cardLabel.MatchString(m.after)
			// A plan that adds up to less than the price, or to much more, is
			// for something else. Each part may be rounded, and the price may
			// be the one with the Pix discount.
			if p, ok := interestFree(m.after); ok && o.Installments.Value == nil &&
				p.Total.AmountMinor+int64(p.Count) >= price.AmountMinor && p.Total.AmountMinor/3 <= price.AmountMinor/2 {
				o.Installments = commerce.Known(commerce.StatusVerified, p, textEvidenceID)
				used = true
			}
		}
		if pix {
			o.PixPrice = commerce.Known(commerce.StatusVerified, price, evidenceID, textEvidenceID)
			used = true
			if !card {
				o.ListPrice = commerce.Unknown[commerce.Money]()
			}
		}
	}
	if s := sellerIn(texts); s != "" && !sellerKnown {
		o.Merchant.Name = s
	}
	if n := warrantyMonths(all); n > 0 {
		f := commerce.Known(commerce.StatusVerified, n, textEvidenceID)
		o.WarrantyMonths = &f
		used = true
	}
	if used {
		e := o.Evidence[0]
		e.ID, e.Method = textEvidenceID, commerce.MethodDeterministic
		o.Evidence = append(o.Evidence, e)
	}
}

// hideRegional leaves out the prices of o when the page shows none of them, and
// asks for a postal code or a login first: for whom they are, nobody said.
func hideRegional(o *commerce.Offer, texts []string) {
	all := strings.Join(texts, " ")
	for _, f := range []commerce.Field[commerce.Money]{o.ListPrice, o.PixPrice} {
		if f.Value != nil && len(mentions(all, *f.Value)) > 0 {
			return
		}
	}
	if !asksFirst(strings.ToLower(all)) {
		return
	}
	o.ListPrice, o.PixPrice = commerce.Unknown[commerce.Money](), commerce.Unknown[commerce.Money]()
	o.Installments = commerce.Unknown[commerce.InstallmentPlan]()
}

// asksFirst reports whether the text says that prices come after a postal code
// or a login. It looks only around the first mentions of a price, because the
// expression is slow on a long text.
func asksFirst(low string) bool {
	const before, after, most = 120, 80, 200
	for at, n := 0, 0; n < most; n++ {
		i := strings.Index(low[at:], "pre")
		for i >= 0 && !strings.HasPrefix(low[at+i:], "preço") && !strings.HasPrefix(low[at+i:], "preco") {
			at += i + len("pre")
			i = strings.Index(low[at:], "pre")
		}
		if i < 0 {
			return false
		}
		at += i
		if hidden.MatchString(strings.ToValidUTF8(low[max(0, at-before):min(len(low), at+after)], " ")) {
			return true
		}
		at += len("preço") - 1
	}
	return false
}

// labelledPix reports whether the text after price says that it is the Pix
// price. A lower price right after the label is the one the label is for only
// if ":" or "por" says so. In doubt the price is the Pix one: a buyer must not
// count on paying it with a card.
func labelledPix(after string, price commerce.Money) bool {
	label := pixLabel.FindString(after)
	if label == "" {
		return false
	}
	rest := after[len(label):]
	if gain := pixGives.FindString(rest); gain != "" && !condition.MatchString(rest[len(gain):]) {
		return false
	}
	m := nextPrice.FindStringSubmatch(rest)
	if m == nil {
		return true
	}
	next, ok := parseBRL(m[2])
	return !ok || next.AmountMinor >= price.AmountMinor || m[1] == ""
}

// parseBRL reads "1.389,99", also with spaces between its parts.
func parseBRL(s string) (commerce.Money, bool) {
	s = strings.NewReplacer(".", "", ",", ".").Replace(strings.Join(strings.Fields(s), ""))
	m, err := commerce.Parse(s, commerce.BRL)
	return m, err == nil
}

// visibleText lists the page's texts in order, without scripts and styles.
func visibleText(page []byte) []string {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return nil
	}
	var out []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "noscript", "template", "head":
				return
			}
		}
		if n.Type == html.TextNode {
			if s := strings.Join(strings.Fields(n.Data), " "); s != "" {
				out = append(out, s)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return out
}

// maxMentions bounds how many times one price is looked at on a page, and
// mainArea how far from the first one, in bytes: further down there are
// reviews and other products. nearText is how much of the text before a price
// is about it.
const (
	maxMentions = 20
	mainArea    = 400
	nearText    = 200
)

type mention struct{ before, after string }

// mentions returns the text around each mention of price in the main area.
// Shops often put the parts of a price in elements of their own.
func mentions(text string, price commerce.Money) []mention {
	reais := strconv.FormatInt(price.AmountMinor/100, 10)
	for i := len(reais) - 3; i > 0; i -= 3 {
		reais = reais[:i] + `\s*\.\s*` + reais[i:]
	}
	re, err := regexp.Compile(`R\$\s*` + reais + fmt.Sprintf(`\s*,\s*%02d`, price.AmountMinor%100))
	if err != nil {
		return nil
	}
	var out []mention
	first := -1
	for _, at := range re.FindAllStringIndex(text, maxMentions) {
		before, after := text[max(0, at[0]-nearText):at[0]], text[at[1]:]
		if after != "" && isDigit(after[0]) || told.MatchString(before) || limit.MatchString(before) {
			continue
		}
		if first < 0 {
			first = at[0]
		}
		if at[0]-first > mainArea {
			break
		}
		out = append(out, mention{before, after})
	}
	return out
}

func interestFree(after string) (commerce.InstallmentPlan, bool) {
	m := plan.FindStringSubmatch(after)
	if m == nil || other.MatchString(m[0]) {
		return commerce.InstallmentPlan{}, false
	}
	n, _ := strconv.Atoi(m[1])
	each, ok := parseBRL(m[2])
	if !ok || n < 1 || n > 48 || each.AmountMinor <= 0 {
		return commerce.InstallmentPlan{}, false
	}
	total, err := each.Mul(int64(n))
	if err != nil {
		return commerce.InstallmentPlan{}, false
	}
	return commerce.InstallmentPlan{Count: n, Installment: each, Total: total, InterestFree: true}, true
}

func sellerIn(texts []string) string {
	for i, s := range texts {
		m := sellerLabel.FindStringSubmatch(s)
		if m == nil {
			continue
		}
		name := strings.TrimSpace(m[1])
		if name == "" && i+1 < len(texts) {
			name = texts[i+1]
		}
		if len(name) <= maxSeller {
			return name
		}
		return ""
	}
	return ""
}

// warrantyMonths is the one warranty the page states, or 0. With several, the
// text does not say which one is this product's.
func warrantyMonths(text string) int {
	got := 0
	for _, m := range warrantyText.FindAllStringSubmatch(text, maxMentions) {
		n, _ := strconv.Atoi(m[1])
		switch u := strings.ToLower(m[2]); {
		case strings.HasPrefix(u, "d"):
			n /= 30
		case strings.HasPrefix(u, "a"):
			n *= 12
		}
		if n < 1 || n > commerce.MaxWarrantyMonths || got != 0 && got != n {
			return 0
		}
		got = n
	}
	return got
}
