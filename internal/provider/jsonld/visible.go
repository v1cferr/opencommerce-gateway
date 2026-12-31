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
	pixLabel  = regexp.MustCompile(`(?i)^\s*\(?\s*(?:[-–]\s*\d+\s*%\s*)?(?:à vista\s+)?(?:no|via|com|pelo)\s+pix\b`)
	pixBefore = regexp.MustCompile(`(?i)\b(?:no|via|com|pelo)\s+pix\s*(:|por|de)?\s*$`)
	anyPrice  = regexp.MustCompile(`R\$\s*\d[\d.]*(?:\s*,\s*\d{2})?`)
	// told is somebody who writes about a price they paid.
	told      = regexp.MustCompile(`(?i)\b(?:paguei|pagou|pagamos|comprei|comprou|custou|consegui)\b[^$]{0,30}$`)
	cardLabel = regexp.MustCompile(`(?i)^\s*(?:ou\s+)?(?:em\s+(?:até\s+)?\d+\s*x|\d+\s*x|no\s+cart[aã]o)`)
	// Up to the next price, so another product's plan is not read.
	plan         = regexp.MustCompile(`(?i)^[^$]{0,80}?\b(\d{1,2})\s*x\s*(?:de\s*)?R\$\s*([\d.]+,\d{2})\s*(?:s/|sem)\s*juros`)
	sellerLabel  = regexp.MustCompile(`(?i)^vendido(?: e entregue)? por:?\s*(.*)$`)
	warrantyText = regexp.MustCompile(`(?i)\bgarantia\s*(?::|de)?\s*(\d{1,3})\s*(dias|m[eê]s|meses|anos?)\b`)
)

// maxSeller bounds a seller's name; a longer text is not one.
const maxSeller = 80

// addVisible completes o with what the page shows next to the price that its
// structured data states: whether that is the Pix price, an interest-free
// plan, who sells, and the warranty. It never takes a price from the text.
func addVisible(o *commerce.Offer, page []byte, sellerKnown bool) {
	texts := visibleText(page)
	all := strings.Join(texts, " ")
	used := false
	if o.ListPrice.Status == commerce.StatusVerified && o.ListPrice.Value != nil {
		price := *o.ListPrice.Value
		pix, card := false, false
		for _, m := range mentions(all, price) {
			pix = pix || pixLabel.MatchString(m.after) || labelledBefore(m.before)
			card = card || cardLabel.MatchString(m.after)
			// A plan that adds up to less than the price is for something
			// else, such as an extended warranty. Each part may be rounded.
			if p, ok := interestFree(m.after); ok && o.Installments.Value == nil && p.Total.AmountMinor+int64(p.Count) >= price.AmountMinor {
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
// reviews and other products.
const (
	maxMentions = 20
	mainArea    = 400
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
		before, after := text[:at[0]], text[at[1]:]
		if after != "" && isDigit(after[0]) || told.MatchString(before) {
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

// labelledBefore reports whether the text that ends in before calls the next
// price the Pix one, as in "no Pix: R$ 90,00". In "R$ 90,00 no Pix R$ 100,00"
// the label belongs to the price before it.
func labelledBefore(before string) bool {
	before = before[max(0, len(before)-120):]
	m := pixBefore.FindStringSubmatch(before)
	if m == nil {
		return false
	}
	if at := anyPrice.FindAllStringIndex(before, -1); m[1] == "" && len(at) > 0 {
		return !pixLabel.MatchString(before[at[len(at)-1][1]:])
	}
	return true
}

func interestFree(after string) (commerce.InstallmentPlan, bool) {
	m := plan.FindStringSubmatch(after)
	if m == nil {
		return commerce.InstallmentPlan{}, false
	}
	n, _ := strconv.Atoi(m[1])
	each, err := commerce.Parse(strings.ReplaceAll(strings.ReplaceAll(m[2], ".", ""), ",", "."), commerce.BRL)
	if err != nil || n < 1 || n > 48 || each.AmountMinor <= 0 {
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
