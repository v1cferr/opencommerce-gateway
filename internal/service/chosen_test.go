package service

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

func TestWhatServesAQuestion(t *testing.T) {
	good := titled(offer("p", "url:1", "loja.example", 9000, commerce.StatusVerified), "Furadeira de Impacto Exemplo 650W")
	with := func(change func(*commerce.Offer)) commerce.Offer {
		o := good
		change(&o)
		return o
	}
	max := SearchInput{Query: "furadeira de impacto", MaxPrice: "80.00"}
	plain := SearchInput{Query: "furadeira de impacto"}
	item := SearchInput{Query: "qualquer coisa", GTIN: "7891234567895"}
	for name, x := range map[string]struct {
		in    SearchInput
		offer commerce.Offer
		want  bool
	}{
		"the product":          {plain, good, true},
		"over the limit":       {max, good, false},
		"another product":      {SearchInput{Query: "lixadeira"}, good, false},
		"no title":             {plain, with(func(o *commerce.Offer) { o.Title = nil }), false},
		"the price is a guess": {plain, with(func(o *commerce.Offer) { o.ListPrice.Status = commerce.StatusInferred }), false},
		"the stock is unknown": {plain, with(func(o *commerce.Offer) { o.Stock = commerce.Unknown[commerce.StockState]() }), false},
		"sold out": {plain, with(func(o *commerce.Offer) {
			o.Stock = commerce.Known(commerce.StatusVerified, commerce.StockOutOfStock, "e1")
		}), false},
		"the exact item":        {item, with(func(o *commerce.Offer) { o.VariantID = "gtin:7891234567895" }), true},
		"not known if the item": {item, good, false},
		"used, and new only": {SearchInput{Query: "furadeira de impacto", NewOnly: true},
			titled(good, "Furadeira de Impacto Exemplo 650W Usada"), false},
	} {
		t.Run(name, func(t *testing.T) {
			s, f := svc()
			if _, err := s.SearchProducts(context.Background(), x.in); err != nil {
				t.Fatal(err)
			}
			said, err := s.Serves(x.in)
			if err != nil || f.got.Aim.Serves(x.offer) != x.want || said(x.offer) != x.want {
				t.Errorf("serves: %v, %v, want %v", f.got.Aim.Serves(x.offer), err, x.want)
			}
		})
	}
}

// Every answer names the stores that were not asked.
func TestAnswersSayWhichStoresWereNotAsked(t *testing.T) {
	read := now.Add(-time.Hour)
	left := []federation.NotAsked{{ProviderID: "store-b", Reason: federation.ReasonNothingListed, AsOf: &read}}
	s, f := svc(titled(offer("store-a", "gtin:7891234567895", "a.example", 9000, commerce.StatusVerified), "Furadeira Exemplo"))
	f.res.NotAsked, f.res.Sources = left, []federation.SourceReport{{ProviderID: "store-a", Outcome: federation.OutcomeOK, Offers: 1}}
	ctx := context.Background()
	searched, err1 := s.SearchProducts(ctx, SearchInput{Query: "furadeira"})
	compared, err2 := s.CompareOffers(ctx, CompareInput{Query: "furadeira", GTIN: "7891234567895"})
	best, err3 := s.RecommendProducts(ctx, RecommendInput{Query: "furadeira"})
	list, err4 := s.PlanBasket(ctx, BasketInput{Needs: []BasketNeed{{Name: "um", BasketWant: BasketWant{Query: "furadeira", Amount: "1 un"}}, {Name: "dois", BasketWant: BasketWant{Query: "furadeira exemplo", Amount: "1 un"}}}})
	for name, x := range map[string]struct {
		got []federation.NotAsked
		err error
	}{"search": {searched.NotAsked, err1}, "compare": {compared.NotAsked, err2}, "recommend": {best.NotAsked, err3}, "basket": {list.NotAsked, err4}} {
		if x.err != nil || !slices.Equal(x.got, left) {
			t.Errorf("%s: %+v, %v", name, x.got, x.err)
		}
	}
	if best.Pick == nil || !slices.Contains(best.Caveats, CaveatNotAsked) || !slices.Contains(list.Caveats, CaveatNotAsked) {
		t.Errorf("%q, %q", best.Caveats, list.Caveats)
	}
}

// Nothing found, and a shop that was not asked: both are in one place.
func TestAvailabilitySaysThatShopsWereNotAsked(t *testing.T) {
	s, f := svc()
	f.res.NotAsked = []federation.NotAsked{{ProviderID: "store-a", Reason: federation.ReasonSharedLimit}}
	got, err := s.SearchProducts(context.Background(), SearchInput{Query: "intel arc b580"})
	if err != nil || !slices.Contains(got.Availability.Limits, "sources that were not asked: 1, see not_asked") {
		t.Errorf("%+v %v", got.Availability, err)
	}
}

// asks is a shop that takes a request for each search.
type asks struct {
	id    string
	calls int
	fn    func(q provider.SearchQuery) []commerce.Offer
}

func (s *asks) Info() provider.Info {
	return provider.Info{ID: s.id, Name: s.id, Kind: provider.KindMCP}
}

func (s *asks) Search(_ context.Context, q provider.SearchQuery) ([]commerce.Offer, error) {
	s.calls++
	if of := s.fn(q); len(of) > 0 {
		return of, nil
	}
	return nil, provider.ErrNotFound
}

// mall has three shops that have nothing, and zz.
func mall(t *testing.T, zz func(q provider.SearchQuery) []commerce.Offer) (*Service, *asks) {
	t.Helper()
	none := func(provider.SearchQuery) []commerce.Offer { return nil }
	last := &asks{id: "zz", fn: zz}
	reg := provider.NewRegistry()
	var opts []federation.Option
	for _, s := range []*asks{{id: "on-disk", fn: none}, {id: "bb", fn: none}, {id: "cc", fn: none}, last} {
		if err := reg.Register(s); err != nil {
			t.Fatal(err)
		}
		opts = append(opts, federation.WithPolicy(s.id, federation.Policy{Timeout: time.Second, RatePerSecond: 1000, Burst: 1000, FailureThreshold: 3, Cooldown: time.Minute, Asks: s.id != "on-disk"}))
	}
	return &Service{Searcher: federation.NewRouter(reg, provider.Region{Country: "BR", Locale: "pt-BR"}, slog.New(slog.DiscardHandler), opts...), Now: func() time.Time { return now }}, last
}

// What was found once is found again. Each of these was lost the second time in
// a review of 2027-01-02.
func TestWhatAShopHasIsFoundAgain(t *testing.T) {
	gives := func(title string) func(provider.SearchQuery) []commerce.Offer {
		return func(provider.SearchQuery) []commerce.Offer {
			o := titled(offer("zz", "gtin:7891234567895", "z.example", 50000, commerce.StatusVerified), title)
			m := commerce.Known(commerce.StatusVerified, "90-GA5DZZ-00UANF", "e1")
			o.MPN = &m
			return []commerce.Offer{o}
		}
	}
	strict := func(q provider.SearchQuery) []commerce.Offer {
		for _, w := range strings.Fields(strings.ToLower(q.Text)) {
			if !strings.Contains("notebook dell inspiron 15", w) {
				return nil
			}
		}
		return gives("Notebook Dell Inspiron 15")(q)
	}
	short := func(q provider.SearchQuery) []commerce.Offer {
		if q.Limit == 1 {
			return gives("Suporte articulado")(q)
		}
		return gives("Monitor LG 27 144hz")(q)
	}
	for name, x := range map[string]struct {
		shop          func(provider.SearchQuery) []commerce.Offer
		first, second SearchInput
	}{
		"a size without its unit": {gives("Smart TV 50 4K"), SearchInput{Query: "tv 50 polegadas"}, SearchInput{Query: "tv 50 polegadas"}},
		"a GTIN as the words":     {gives("Furadeira Exemplo"), SearchInput{Query: "7891234567895", GTIN: "7891234567895"}, SearchInput{Query: "7891234567895", GTIN: "7891234567895"}},
		"a part number":           {gives("Placa de Vídeo Exemplo"), SearchInput{Query: "90-GA5DZZ-00UANF", MPN: "90-GA5DZZ-00UANF"}, SearchInput{Query: "90-GA5DZZ-00UANF", MPN: "90-GA5DZZ-00UANF"}},
		"after a price":           {strict, SearchInput{Query: "notebook até 3000 reais"}, SearchInput{Query: "notebook dell"}},
		"after a sentence":        {strict, SearchInput{Query: "quero comprar um notebook barato"}, SearchInput{Query: "notebook dell"}},
		"another model":           {gives("Xiaomi Redmi Note 13 256GB"), SearchInput{Query: "redmi 13"}, SearchInput{Query: "redmi note 13"}},
		"after a short answer":    {short, SearchInput{Query: "monitor 27", Limit: 1}, SearchInput{Query: "monitor 27"}},
	} {
		t.Run(name, func(t *testing.T) {
			s, zz := mall(t, x.shop)
			for _, in := range []SearchInput{x.first, x.second} {
				if _, err := s.SearchProducts(t.Context(), in); err != nil {
					t.Fatal(err)
				}
			}
			if zz.calls != 2 {
				t.Errorf("asked %d times", zz.calls)
			}
		})
	}
	s, zz := mall(t, gives("Outra coisa"))
	s.Forgetful = true
	for range 2 {
		if out, err := s.SearchProducts(t.Context(), SearchInput{Query: "furadeira"}); err != nil || len(out.NotAsked) != 0 {
			t.Errorf("a client learns what another asked: %+v, %v", out.NotAsked, err)
		}
	}
	if zz.calls != 2 {
		t.Errorf("asked %d times", zz.calls)
	}
}

// What is too old to be a pick is not enough to ask nobody else.
func TestAnOldOfferDoesNotServe(t *testing.T) {
	old := titled(offer("lomadee", "x", "m.example", 90000, commerce.StatusVerified), "Furadeira Exemplo")
	s, _ := svc(old)
	serves, err := s.Serves(SearchInput{Query: "furadeira"})
	if err != nil || !serves(old) {
		t.Fatalf("a new one: %v", err)
	}
	old.ObservedAt = now.Add(-25 * time.Hour)
	if serves(old) {
		t.Error("an old one serves")
	}
}

// A shop that was not asked may have it: nothing is sold out everywhere then,
// and what is dearer elsewhere is no news.
func TestAWatchKnowsWhoWasNotAsked(t *testing.T) {
	for reason, sold := range map[federation.Reason]bool{federation.ReasonNothingBefore: false, federation.ReasonSharedLimit: false, federation.ReasonNotKept: true} {
		o := titled(offer("store-a", "x", "a.example", 90000, commerce.StatusVerified), "Furadeira Exemplo")
		o.Stock = commerce.Known(commerce.StatusVerified, commerce.StockOutOfStock, "e1")
		s, f := svc(o)
		f.res.Sources = []federation.SourceReport{{ProviderID: "store-a", Outcome: federation.OutcomeOK, Offers: 1}}
		f.res.NotAsked = []federation.NotAsked{{ProviderID: "lomadee", Reason: reason}}
		w := monitor.Watch{Kind: monitor.KindQuery, Target: "furadeira"}
		w.Last.OfferID = "lomadee:b.example:1"
		r, err := s.CheckWatch(t.Context(), w)
		if err != nil {
			t.Fatal(err)
		}
		if told := r.Available != nil && !*r.Available; told != sold || r.Unseen == sold {
			t.Errorf("%s: sold out %v, unseen %v", reason, told, r.Unseen)
		}
	}
}

// A store may have nothing for some words, and the product for others that mean
// the same here: what it was asked is what counts.
func TestOtherWordsAreAnotherQuestion(t *testing.T) {
	for name, x := range map[string]struct{ first, then, title string }{
		"synonym": {"mouse wireless", "mouse sem fio", "Mouse Sem Fio Exemplo"},
		"plural":  {"cadernos", "caderno", "Caderno Universitário"},
		"accent":  {"tenis corrida", "tênis corrida", "Tênis Corrida"},
		"hyphen":  {"wi-fi roteador", "wi fi roteador", "Roteador Wi Fi"},
		"size":    {"panela 5 litros", "panela 5l", "Panela 5L"},
	} {
		t.Run(name, func(t *testing.T) {
			s, zz := mall(t, func(q provider.SearchQuery) []commerce.Offer {
				if q.Text != x.then {
					return nil
				}
				return []commerce.Offer{titled(offer("zz", "x", "z.example", 50000, commerce.StatusVerified), x.title)}
			})
			for _, q := range []string{x.first, x.then} {
				if _, err := s.SearchProducts(t.Context(), SearchInput{Query: q}); err != nil {
					t.Fatal(err)
				}
			}
			if zz.calls != 2 {
				t.Errorf("asked %d times", zz.calls)
			}
		})
	}
}

// Who asks by a part number gets products whose titles do not have it, and many
// stores do not state it. Only a store that gave nothing had nothing.
func TestAPartNumberThatNoTitleHas(t *testing.T) {
	const code = "90-GA5DZZ-00UANF"
	for name, in := range map[string]SearchInput{
		"as words":     {Query: "asrock " + code},
		"as both":      {Query: code, MPN: code},
		"with a name":  {Query: "placa exemplo", MPN: code},
		"as a barcode": {Query: "placa exemplo", GTIN: "7891234567895"},
	} {
		t.Run(name, func(t *testing.T) {
			s, zz := mall(t, func(provider.SearchQuery) []commerce.Offer {
				return []commerce.Offer{titled(offer("zz", "x", "z.example", 50000, commerce.StatusVerified), "Placa de Vídeo 12GB")}
			})
			for range 2 {
				if _, err := s.SearchProducts(t.Context(), in); err != nil {
					t.Fatal(err)
				}
			}
			if zz.calls != 2 {
				t.Errorf("asked %d times", zz.calls)
			}
		})
	}
}

// An agent searches, and then asks for a recommendation, which takes more
// offers. A store that had fewer than it could give has no more.
func TestARecommendationAfterASearchAsksFewer(t *testing.T) {
	s, zz := mall(t, func(provider.SearchQuery) []commerce.Offer { return nil })
	if _, err := s.SearchProducts(t.Context(), SearchInput{Query: "Furadeira  exemplo"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecommendProducts(t.Context(), RecommendInput{Query: "furadeira exemplo"}); err != nil || zz.calls != 1 {
		t.Errorf("asked %d times, %v", zz.calls, err)
	}
}

// Every way to ask takes a strategy, and a word that is none is an error.
func TestTheStrategyReachesTheStores(t *testing.T) {
	s, f := svc()
	ctx := context.Background()
	for name, ask := range map[string]func(string) error{
		"search": func(x string) error {
			_, err := s.SearchProducts(ctx, SearchInput{Query: "mouse", Strategy: x})
			return err
		},
		"recommend": func(x string) error {
			_, err := s.RecommendProducts(ctx, RecommendInput{Query: "mouse", Strategy: x})
			return err
		},
		"compare": func(x string) error {
			_, err := s.CompareOffers(ctx, CompareInput{Query: "mouse", GTIN: "7891234567895", Strategy: x})
			return err
		},
	} {
		for _, x := range []provider.Strategy{"", provider.Fast, provider.Balanced, provider.Comprehensive} {
			if err := ask(string(x)); err != nil || f.got.Strategy != x {
				t.Errorf("%s %q: %v, got %q", name, x, err, f.got.Strategy)
			}
		}
		if err := ask("everything"); err == nil {
			t.Errorf("%s takes a word that is no strategy", name)
		}
	}
}
