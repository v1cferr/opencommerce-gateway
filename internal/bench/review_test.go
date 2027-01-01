package bench

import (
	"bytes"
	"encoding/csv"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

func TestReviewIsBlindAndLeftToPeople(t *testing.T) {
	offer := func(u, title string) commerce.Offer {
		f := commerce.Known(commerce.StatusVerified, title, "e")
		return commerce.Offer{URL: u, Title: &f}
	}
	a, b := offer("https://a.example/p", "=HYPERLINK(1)"), offer("https://b.example/p", "Mouse")
	r := Result{Mode: "live", Answers: []Answer{
		{Query: "exact secret", Output: service.RecommendOutput{Pick: &service.Choice{Offer: a}, Alternatives: []service.Choice{{Offer: b}}}},
		{Query: "loose secret", Output: service.RecommendOutput{ToCheck: []service.ToCheck{{Offer: b}}}},
	}, Given: []Given{{URL: a.URL, Offer: &a}}}
	s := NewSheet(rand.New(rand.NewPCG(1, 2)), r)
	if len(s.Rows) != 3 {
		t.Fatalf("%d rows, want a header and each page once", len(s.Rows))
	}
	var buf bytes.Buffer
	if err := csv.NewWriter(&buf).WriteAll(s.Rows); err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"secret", "live", "given", ",=HYPER"} {
		if strings.Contains(buf.String(), leak) {
			t.Errorf("the sheet shows %q", leak)
		}
	}
	for _, r := range s.Rows[1:] {
		for i, q := range s.Rows[0] {
			if i > 10 && r[i] != "" {
				t.Errorf("%s was answered for the person: %q", q, r[i])
			}
		}
	}
	if h, err := Score(bytes.NewReader(buf.Bytes()), s.Key); err != nil || h.Reviewed != 0 || h.Of != 2 || len(h.ByQuery) != 0 {
		t.Errorf("an empty sheet scored %+v, %v", h, err)
	}

	col := map[string]int{}
	for i, q := range s.Rows[0] {
		col[q] = i
	}
	for _, r := range s.Rows[1:] {
		r[col["useful"]] = "unsure"
		if r[col["url"]] == b.URL {
			r[col["exact_product"]] = "não"
		}
	}
	buf.Reset()
	_ = csv.NewWriter(&buf).WriteAll(s.Rows)
	h, err := Score(&buf, s.Key)
	if err != nil || h.Reviewed != 2 || h.Overall["exact_product"] != (Share{0, 1}) || h.ByQuery["exact secret"]["exact_product"] != (Share{0, 1}) || h.ByQuery["loose secret"]["exact_product"] != (Share{0, 1}) || len(h.ByQuery["given"]) != 0 {
		t.Errorf("scored %+v, %v", h, err)
	}
	if _, err := Score(strings.NewReader("item\nitem-99\n"), s.Key); err == nil {
		t.Error("an unknown item was accepted")
	}
}
