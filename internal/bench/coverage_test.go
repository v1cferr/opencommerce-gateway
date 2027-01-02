package bench

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
)

func TestCoverageComparesSetsOfStoresWithoutAskingTwice(t *testing.T) {
	market := NewMarket(Scenario{Steps: []Step{{Offers: []Offer{
		{Page: "um.example/p/1/mouse-exemplo-m1", Title: "Mouse Exemplo M1", Price: "20.00"},
		{Page: "dois.example/p/1/mouse-exemplo-m1", Title: "Mouse Exemplo M1", Price: "15.00"},
		{Page: "dois.example/p/2/teclado-exemplo-t1", Title: "Teclado Exemplo T1", Price: "50.00"},
		{Page: "tres.example/p/3/caneca-exemplo", Title: "Caneca Exemplo", Price: "5.00"},
	}, Down: []string{"tres.example"}}}}, time.Now)
	all := []string{"um.example", "dois.example", "tres.example"}
	in := CoverageInput{
		Questions: []Question{{Text: "mouse exemplo m1"}, {Text: "teclado exemplo t1"}, {Text: "mouse exemplo m1", Max: "10.00"}, {Text: "caneca exemplo"}},
		Sets:      []StoreSet{{Name: "first", Config: Config(all[:1], t.TempDir())}, {Name: "all", Config: Config(all, t.TempDir())}},
		Options:   app.Options{Gap: -1, Fetcher: func(egress.Config) jsonld.Fetcher { return market }},
	}
	got, err := Coverage(context.Background(), in, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	first, whole := got.Sets[0], got.Sets[1]
	if first.Answered != 1 || first.Merchants != 1 || whole.Answered != 2 {
		t.Errorf("first %+v\nall %+v", first, whole)
	}
	q := whole.Questions[0]
	if q.Raw != 2 || q.Unique != 2 || q.Merchants != 2 || q.Confirmed != 2 || q.Pick == nil || q.Pick.AmountMinor != 1500 || q.Store != "dois.example" {
		t.Errorf("%+v", q)
	}
	if p := first.Questions[0].Pick; p == nil || p.AmountMinor != 2000 {
		t.Errorf("first pick: %v", p)
	}
	if q := whole.Questions[2]; q.Pick != nil || !q.OverBudget {
		t.Errorf("a pick above what was asked for: %+v", q)
	}
	stores := map[string]StoreScore{}
	for _, s := range whole.Stores {
		stores[s.Store] = s
	}
	if s := stores["store-dois-example"]; s.Asked != 4 || s.Answered != 4 || s.WithOffers != 3 || s.Picks != 2 {
		t.Errorf("dois: %+v", s)
	}
	if s := stores["store-tres-example"]; s.Answered == s.Asked || s.Picks != 0 {
		t.Errorf("tres is down: %+v", s)
	}
	// Three robots.txt, three lists and four pages. Both sets use those of the
	// first store, which was asked once.
	if got.Requests != 10 || market.Requests() != 10 || first.Requests != 1 || whole.Requests != 4 {
		t.Errorf("%d requests, and %d at the stores; %d and %d for the questions", got.Requests, market.Requests(), first.Requests, whole.Requests)
	}
	var out bytes.Buffer
	if err := got.Write(&out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"| mouse exemplo m1 ", "15.00", "store-tres-example", "not a purchase"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("%q is missing:\n%s", want, out.String())
		}
	}
}

func TestQuestionsAreLinesOfText(t *testing.T) {
	got, err := Questions(strings.NewReader("# what people look for\nssd nvme 1tb\n\nmouse exemplo | 299.99\n"))
	if err != nil || len(got) != 2 || got[0] != (Question{Text: "ssd nvme 1tb"}) || got[1] != (Question{"mouse exemplo", "299.99"}) {
		t.Errorf("%+v, %v", got, err)
	}
	for _, bad := range []string{"", "# nothing\n", "mouse | cheap\n"} {
		if _, err := Questions(strings.NewReader(bad)); err == nil {
			t.Errorf("%q: accepted", bad)
		}
	}
}

func TestCoverageStopsAtItsLimit(t *testing.T) {
	market := NewMarket(Scenario{Steps: []Step{{Offers: []Offer{{Page: "um.example/p/1/mouse-exemplo-m1", Title: "Mouse Exemplo M1", Price: "20.00"}}}}}, time.Now)
	got, err := Coverage(context.Background(), CoverageInput{
		Questions: []Question{{Text: "mouse exemplo m1"}}, Sets: []StoreSet{{Name: "one", Config: Config([]string{"um.example"}, t.TempDir())}}, MaxRequests: 1,
		Options: app.Options{Gap: -1, Fetcher: func(egress.Config) jsonld.Fetcher { return market }},
	}, slog.New(slog.DiscardHandler))
	if market.Requests() != 1 || err == nil {
		t.Errorf("%d requests, %+v, %v", market.Requests(), got, err)
	}
}
