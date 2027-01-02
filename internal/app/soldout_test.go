package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/config"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// The case of 2027-01-02: two graphics cards that a store has, sold out, and
// that were reported as if nobody had them. Names, part numbers and the form of
// the addresses are the real ones. The pages were written for this test.
const shelf = "https://www.kabum.com.br"

var (
	steelLegend = listing{"688498/placa-de-video-asrock-intel-arc-b580-steel-legend-12g-oc-12gb-gddr6-2800mhz-90-ga5czz-00uanf", "Placa de Vídeo ASRock Intel Arc B580 Steel Legend 12G OC, 12GB GDDR6, 2800MHz - 90-GA5CZZ-00UANF", "90-GA5CZZ-00UANF"}
	challenger  = listing{"688497/placa-de-video-asrock-intel-arc-b580-challenger-12g-oc-12gb-gddr6-2740mhz-90-ga5lzz-00uanf", "Placa de Vídeo ASRock Intel Arc B580 Challenger 12G OC, 12GB GDDR6, 2740MHz - 90-GA5LZZ-00UANF", "90-GA5LZZ-00UANF"}
	another     = listing{"500001/placa-de-video-exemplo-geforce-rtx-4060-8gb", "Placa de Vídeo Exemplo GeForce RTX 4060 8GB", ""}
)

type listing struct{ path, title, mpn string }

func (l listing) url() string { return shelf + "/produto/" + l.path }

// forSale is a store whose sitemap has only what is for sale.
type forSale struct {
	now    time.Time
	listed []listing
	stock  map[string]string // by address
	asked  []string
}

func (s *forSale) Get(_ context.Context, raw string, _ egress.RedirectCheck) (egress.Response, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return egress.Response{}, err
	}
	s.asked = append(s.asked, raw)
	r := egress.Response{URL: u, StatusCode: http.StatusOK, FetchedAt: s.now}
	switch u.Path {
	case "/robots.txt":
		r.Body = []byte("User-agent: *\nDisallow: /carrinho\nSitemap: " + shelf + "/sitemap.xml")
		return r, nil
	case "/sitemap.xml":
		var b strings.Builder
		for _, l := range s.listed {
			b.WriteString("<url><loc>" + l.url() + "</loc></url>")
		}
		r.Body = []byte("<urlset>" + b.String() + "</urlset>")
		return r, nil
	}
	for _, l := range []listing{steelLegend, challenger, another} {
		if raw == l.url() {
			r.Body = fmt.Appendf(nil, `<script type="application/ld+json">{"@type":"Product","name":%q,"mpn":%q,"offers":{"@type":"Offer","price":"1899.90","priceCurrency":"BRL","availability":"https://schema.org/%s"}}</script>`, l.title, l.mpn, s.stock[raw])
			return r, nil
		}
	}
	r.StatusCode = http.StatusNotFound // its own search page too
	return r, nil
}

// before is what the gateway read earlier, as a database has it.
type before struct{ seen []provider.Listing }

func (b before) RecordOffers(context.Context, []commerce.Offer) error { return nil }
func (b before) LatestOffer(context.Context, string) (commerce.Offer, error) {
	return commerce.Offer{}, provider.ErrNotFound
}
func (b before) KnownListings(context.Context, []string, int) ([]provider.Listing, error) {
	return b.seen, nil
}

func gatewayOf(t *testing.T, s *forSale, dir string) *service.Service {
	t.Helper()
	cfg := config.Config{DiscoveryStores: []string{"www.kabum.com.br"}, EgressAllowedDomains: []string{"kabum.com.br"}, DiscoveryDir: dir}
	svc, lists, err := NewService(cfg, slog.New(slog.DiscardHandler), Options{
		Fetcher: func(egress.Config) jsonld.Fetcher { return s }, Now: func() time.Time { return s.now }, Gap: -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range lists {
		if err := l.Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	return svc
}

// wants asks by name and by part number, as people do.
func wants(t *testing.T, svc *service.Service, l listing, conclusion string) {
	t.Helper()
	for _, in := range []service.SearchInput{
		{Query: "Intel Arc B580"}, {Query: "placa de vídeo Arc B580", InStock: true},
		{Query: "ASRock Arc B580", MPN: l.mpn}, {Query: "Intel Arc B580 " + l.mpn},
	} {
		got, err := svc.SearchProducts(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		if got.Availability.Conclusion != conclusion {
			t.Errorf("%+v: %+v", in, got.Availability)
		}
		found := false
		for _, o := range got.Offers {
			found = found || o.URL == l.url()
		}
		if want := conclusion == service.FoundSoldOut && !in.InStock; found != want {
			t.Errorf("%+v: the listing is there: %v", in, found)
		}
	}
	rec, err := svc.RecommendProducts(context.Background(), service.RecommendInput{Query: "Intel Arc B580", MPN: l.mpn})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Pick != nil || len(rec.Alternatives) > 0 {
		t.Errorf("recommended: %+v", rec.Pick)
	}
	if shown := len(rec.SoldOut) > 0 && rec.SoldOut[0].URL == l.url(); shown != (conclusion == service.FoundSoldOut) {
		t.Errorf("sold out: %+v", rec.SoldOut)
	}
}

func TestSoldOutCardsAreFound(t *testing.T) {
	day := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	for _, card := range []listing{steelLegend, challenger} {
		t.Run(card.mpn, func(t *testing.T) {
			s := &forSale{now: day, listed: []listing{another}, stock: map[string]string{another.url(): "InStock", steelLegend.url(): "OutOfStock", challenger.url(): "OutOfStock"}}

			// Nobody told the gateway of it, and the store lists only what is for
			// sale. It cannot know, and says so.
			svc := gatewayOf(t, s, t.TempDir())
			wants(t, svc, card, service.FoundNothing)
			got, err := svc.SearchProducts(context.Background(), service.SearchInput{Query: "Intel Arc B580"})
			if err != nil || len(got.Availability.Limits) != 1 || !strings.Contains(got.Availability.Limits[0], "only what is for sale") {
				t.Errorf("limits: %q, %v", got.Availability.Limits, err)
			}

			// Somebody read its page once.
			svc.Store = before{[]provider.Listing{{URL: card.url(), Title: card.title}}}
			wants(t, svc, card, service.FoundSoldOut)

			// Or it was on the list when it was for sale.
			s.listed, s.stock[card.url()] = []listing{another, card}, "InStock"
			dir := t.TempDir()
			svc = gatewayOf(t, s, dir)
			rec, err := svc.RecommendProducts(context.Background(), service.RecommendInput{Query: "Intel Arc B580"})
			if err != nil || rec.Pick == nil || rec.Pick.Offer.URL != card.url() {
				t.Fatalf("for sale, and not the pick: %+v, %v", rec, err)
			}
			s.now, s.listed, s.stock[card.url()] = day.AddDate(0, 0, 2), []listing{another}, "OutOfStock"
			wants(t, gatewayOf(t, s, dir), card, service.FoundSoldOut)
		})
	}
}

// "Tell me when it is back", for a card that is sold out and that the store does
// not list: by its page, by its name and part number, and by its name alone.
func TestAWatchTellsWhenASoldOutCardIsBack(t *testing.T) {
	day := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	for _, card := range []listing{steelLegend, challenger} {
		for name, in := range map[string]service.WatchInput{
			"its page":             {URL: card.url()},
			"name and part number": {Query: "Intel Arc B580", MPN: card.mpn},
			"name alone":           {Query: "Intel Arc B580"},
		} {
			t.Run(card.mpn+" by "+name, func(t *testing.T) {
				s := &forSale{now: day, listed: []listing{another}, stock: map[string]string{another.url(): "InStock", steelLegend.url(): "OutOfStock", challenger.url(): "OutOfStock"}}
				svc := gatewayOf(t, s, t.TempDir())
				svc.Store = before{[]provider.Listing{{URL: steelLegend.url(), Title: steelLegend.title}, {URL: challenger.url(), Title: challenger.title}}}
				st := monitor.NewMemoryStore()
				svc.Monitor, svc.WatchInterval = st, time.Hour
				w, err := svc.WatchProduct(t.Context(), in)
				if err != nil {
					t.Fatal(err)
				}
				look := &monitor.Scheduler{Store: st, Check: svc.CheckWatch, Now: func() time.Time { return s.now }}
				later := func(stock string) []monitor.Alert {
					t.Helper()
					s.now, s.stock[card.url()] = s.now.Add(monitor.MaxIntervalFactor*time.Hour), stock
					if n, err := look.Tick(t.Context()); err != nil || n.Checked != 1 {
						t.Fatalf("%+v, %v", n, err)
					}
					out, err := svc.ListAlerts(t.Context(), service.ListAlertsInput{})
					if err != nil {
						t.Fatal(err)
					}
					return out.Alerts
				}
				for range 2 {
					if got := later("OutOfStock"); len(got) != 0 {
						t.Fatalf("it is still sold out: %+v", got)
					}
				}
				got := later("InStock")
				if len(got) != 1 || got[0].Kind != monitor.AlertBackInStock || got[0].WatchID != w.Watch.ID || !strings.Contains(got[0].OfferID, card.path) ||
					got[0].Price == nil || got[0].Price.AmountMinor != 189990 {
					t.Fatalf("it is back: %+v", got)
				}
				if got := later("InStock"); len(got) != 1 {
					t.Errorf("told again while nothing changed: %+v", got)
				}
				later("OutOfStock")
				if got := later("InStock"); len(got) != 2 || got[1].Kind != monitor.AlertBackInStock {
					t.Errorf("it came back a second time: %+v", got)
				}
			})
		}
	}
}
