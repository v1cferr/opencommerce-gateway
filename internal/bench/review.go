package bench

import (
	"encoding/csv"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// The questions a person answers about each offer: yes, no or unsure. The
// last is about the whole search. Nothing here answers them for anyone.
var questions = []string{
	"exact_product", "price_right", "available_now", "seller_trustworthy", "shipping_right",
	"useful", "would_buy", "better_option_missed", "saved_time",
}

// Source is where an offer of a review sheet came from.
type Source struct {
	Mode string `json:"mode"`
	// Strategy is left out for A.
	Strategy string `json:"strategy,omitempty"`
	Query    string `json:"query"` // or "given"
	Rank     int    `json:"rank"`  // 1 is the pick; 0 is an offer to check
}

// Sheet is a blind review: the rows, and apart from them, who said what.
type Sheet struct {
	Rows [][]string
	Key  map[string][]Source
}

// NewSheet collects the offers of runs, each page once and in random order.
// Nothing in the rows says which run, query or rank an offer had.
func NewSheet(rng *rand.Rand, results ...Result) Sheet {
	offers := map[string]commerce.Offer{}
	from := map[string][]Source{}
	add := func(o commerce.Offer, s Source) {
		if _, ok := offers[o.URL]; !ok {
			offers[o.URL] = o
		}
		from[o.URL] = append(from[o.URL], s)
	}
	for _, r := range results {
		by := r.Strategy
		if by == "A" {
			by = ""
		}
		for _, a := range r.Answers {
			for i, c := range shown(a.Output) {
				add(c.Offer, Source{r.Mode, by, a.Query, i + 1})
			}
			for _, c := range a.Output.ToCheck {
				add(c.Offer, Source{r.Mode, by, a.Query, 0})
			}
		}
		for _, g := range r.Given {
			if g.Offer != nil {
				add(*g.Offer, Source{r.Mode, by, "given", 0})
			}
		}
	}
	urls := make([]string, 0, len(offers))
	for u := range offers {
		urls = append(urls, u)
	}
	slices.Sort(urls)
	rng.Shuffle(len(urls), func(i, j int) { urls[i], urls[j] = urls[j], urls[i] })
	s := Sheet{Key: map[string][]Source{}}
	s.Rows = append(s.Rows, append([]string{"item", "title", "url", "seller", "pix_price", "card_price", "instalments", "shipping", "in_stock", "warranty_months", "seen_at"}, append(slices.Clone(questions), "notes")...))
	for i, u := range urls {
		id := fmt.Sprintf("item-%02d", i+1)
		s.Key[id] = from[u]
		s.Rows = append(s.Rows, append(row(id, offers[u]), make([]string, len(questions)+1)...))
	}
	return s
}

func row(id string, o commerce.Offer) []string {
	money := func(f commerce.Field[commerce.Money]) string {
		if f.Value == nil {
			return "not stated"
		}
		return f.Value.String()
	}
	title, warranty, plan, ship, stock := "not stated", "not stated", "not stated", "not stated", "not stated"
	if o.Title != nil && o.Title.Value != nil {
		title = *o.Title.Value
	}
	if o.WarrantyMonths != nil && o.WarrantyMonths.Value != nil {
		warranty = strconv.Itoa(*o.WarrantyMonths.Value)
	}
	if p := o.Installments.Value; p != nil {
		plan = fmt.Sprintf("%d x %s = %s", p.Count, p.Installment, p.Total)
	}
	if len(o.Shipping) > 0 {
		ship = money(o.Shipping[0].Cost)
	}
	if o.Stock.Value != nil {
		stock = string(*o.Stock.Value)
	}
	cells := []string{id, title, o.URL, o.Merchant.Name, money(o.PixPrice), money(o.ListPrice), plan, ship, stock, warranty, o.ObservedAt.Format("2006-01-02 15:04 MST")}
	for i, c := range cells {
		// Titles come from stores: a spreadsheet must not run them.
		if strings.HasPrefix(c, "=") || strings.HasPrefix(c, "+") || strings.HasPrefix(c, "-") || strings.HasPrefix(c, "@") {
			cells[i] = "'" + c
		}
	}
	return cells
}

// Human is what people answered, by way of asking and question.
type Human struct {
	Reviewed int                         `json:"reviewed"` // items with at least one answer
	Of       int                         `json:"of"`
	Overall  map[string]Share            `json:"overall"`  // each item once; "unsure" does not count
	ByQuery  map[string]map[string]Share `json:"by_query"` // an item counts for each query that found it
}

// Score reads a sheet that a person filled in and says who was right.
func Score(sheet io.Reader, key map[string][]Source) (Human, error) {
	h := Human{Overall: map[string]Share{}, ByQuery: map[string]map[string]Share{}}
	rows, err := csv.NewReader(sheet).ReadAll()
	if err != nil || len(rows) == 0 {
		return h, fmt.Errorf("bench: the sheet cannot be read: %w", err)
	}
	for _, r := range rows[1:] {
		from, ok := key[r[0]]
		if !ok {
			return h, fmt.Errorf("bench: %q is not an item of this review", r[0])
		}
		h.Of++
		answered := false
		for _, q := range questions {
			i := slices.Index(rows[0], q)
			if i < 0 {
				return h, fmt.Errorf("bench: the sheet has no column %q", q)
			}
			var yes bool
			switch strings.ToLower(strings.TrimSpace(r[i])) {
			case "yes", "y", "sim", "s":
				yes = true
			case "no", "n", "não", "nao":
			case "":
				continue
			case "unsure", "?", "não sei", "nao sei":
				answered = true
				continue
			default:
				return h, fmt.Errorf("bench: %s, %s: %q is not yes, no or unsure", r[0], q, r[i])
			}
			answered = true
			once := h.Overall[q]
			once.add(yes)
			h.Overall[q] = once
			for _, s := range from {
				name := s.Query
				if s.Strategy != "" {
					name = s.Strategy + ": " + name
				}
				if h.ByQuery[name] == nil {
					h.ByQuery[name] = map[string]Share{}
				}
				sh := h.ByQuery[name][q]
				sh.add(yes)
				h.ByQuery[name][q] = sh
			}
		}
		if answered {
			h.Reviewed++
		}
	}
	return h, nil
}
