package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/config"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/httpapi"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/melhorenvio"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
	"github.com/v1cferr/opencommerce-gateway/internal/stores"
)

// A list has less time than the API gives a request, unless it is part of a
// measurement, where half of an answer would be a wrong number.
func TestOnlyAMeasurementWaitsForAWholeList(t *testing.T) {
	for patient, want := range map[bool]bool{false: true, true: false} {
		svc, _, err := NewService(config.Config{}, slog.New(slog.DiscardHandler), Options{Patient: patient})
		if err != nil || svc.BasketTime > 0 != want {
			t.Errorf("patient %v: %s, %v", patient, svc.BasketTime, err)
		}
		if svc.BasketTime > httpapi.RequestTimeout-3*time.Second {
			t.Errorf("a list may take %s, and the API ends a request after %s", svc.BasketTime, httpapi.RequestTimeout)
		}
	}
}

// web counts the pages that are read, and answers each with a status.
type web struct {
	allowed []string
	status  int
	pages   int
}

func (w *web) Get(_ context.Context, raw string, _ egress.RedirectCheck) (egress.Response, error) {
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return egress.Response{}, err
	case egress.DomainOf(u.Hostname(), w.allowed) == "":
		return egress.Response{}, egress.ErrBlocked
	case u.Path == "/robots.txt":
		return egress.Response{URL: u, StatusCode: http.StatusOK, Body: []byte("User-agent: *\nDisallow: /conta"), FetchedAt: time.Now()}, nil
	}
	w.pages++
	page := `<script type="application/ld+json">{"@type":"Product","name":"Fone","offers":{"@type":"Offer","price":"349.90","priceCurrency":"BRL"}}</script>`
	return egress.Response{URL: u, StatusCode: w.status, Body: []byte(page), FetchedAt: time.Now()}, nil
}

func reader(t *testing.T, w *web, o Options) *service.Service {
	t.Helper()
	w.allowed = []string{"loja.example", "outra.example"}
	o.Fetcher = func(egress.Config) jsonld.Fetcher { return w }
	svc, _, err := NewService(config.Config{EgressAllowedDomains: w.allowed}, slog.New(slog.DiscardHandler), o)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func verify(svc *service.Service, u string) int {
	_, err := svc.VerifyOffer(context.Background(), service.VerifyInput{URL: u})
	if err == nil {
		return http.StatusOK
	}
	code, _ := service.Describe(err)
	return code
}

// An agent may read the few offers that it is about to show, and not the store.
func TestReadingPagesHasALimitForEachStore(t *testing.T) {
	w := &web{status: http.StatusOK}
	svc := reader(t, w, Options{})
	for i := range pagePolicy.Burst {
		// Names of one store share its limit.
		u := fmt.Sprintf("https://%sloja.example/p/%d", []string{"", "www."}[i%2], i)
		if code := verify(svc, u); code != http.StatusOK {
			t.Fatalf("page %d: %d", i, code)
		}
	}
	if code := verify(svc, "https://loja.example/p/more"); code != http.StatusTooManyRequests || w.pages != pagePolicy.Burst {
		t.Errorf("one more: %d, after %d pages", code, w.pages)
	}
	if code := verify(svc, "https://outra.example/p/1"); code != http.StatusOK {
		t.Errorf("another store: %d", code)
	}

	// Stores that are not real, and measurements, have no such limit.
	for _, o := range []Options{{Gap: -1}, {Patient: true}} {
		w := &web{status: http.StatusOK}
		svc := reader(t, w, o)
		for i := range 3 * pagePolicy.Burst {
			if code := verify(svc, fmt.Sprintf("https://loja.example/p/%d", i)); code != http.StatusOK {
				t.Fatalf("%+v: page %d: %d", o, i, code)
			}
		}
	}
}

func TestAStoreThatFailsGetsAPause(t *testing.T) {
	w := &web{status: http.StatusServiceUnavailable}
	svc := reader(t, w, Options{})
	for range pagePolicy.FailureThreshold + 1 {
		if code := verify(svc, "https://loja.example/p/1"); code != http.StatusBadGateway {
			t.Errorf("code = %d", code)
		}
	}
	if w.pages != pagePolicy.FailureThreshold {
		t.Errorf("%d pages were asked for", w.pages)
	}
}

// What is refused before a page is asked for says nothing about the store.
func TestRefusalsDoNotPauseAStore(t *testing.T) {
	w := &web{status: http.StatusOK}
	svc := reader(t, w, Options{})
	for range pagePolicy.FailureThreshold + 1 {
		for _, u := range []string{"https://loja.example/conta", "https://loja.example.evil.test/p/1"} {
			if code := verify(svc, u); code != http.StatusUnprocessableEntity {
				t.Errorf("%s: %d", u, code)
			}
		}
	}
	for _, err := range pagePolicy.Answers {
		if code, _ := service.Describe(err); code != http.StatusUnprocessableEntity {
			t.Errorf("%v counts as an answer, and clients see %d", err, code)
		}
	}
	w = &web{status: http.StatusForbidden}
	svc = reader(t, w, Options{})
	for range pagePolicy.FailureThreshold + 1 {
		if code := verify(svc, "https://loja.example/p/1"); code != http.StatusUnprocessableEntity {
			t.Errorf("a page that is refused to us: %d", code)
		}
	}
}

// Melhor Envio counts the requests of any minute, a burst included.
func TestQuotesStayUnderTheDocumentedLimit(t *testing.T) {
	if most := float64(quotePolicy.Burst) + 60*quotePolicy.RatePerSecond; most > melhorenvio.RatePerMinute || most < 1 {
		t.Errorf("%.1f requests in a minute, and the limit is %d", most, melhorenvio.RatePerMinute)
	}
	svc, _, err := NewService(config.Config{MelhorEnvioToken: "t", MelhorEnvioUserAgent: "x", MelhorEnvioSandbox: true}, slog.New(slog.DiscardHandler), Options{Patient: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := svc.Quoter.(*federation.Quoter); !ok {
		t.Errorf("quotes have no policy: %T", svc.Quoter)
	}
	if !errors.Is(quotePolicy.Answers[0], melhorenvio.ErrRejected) {
		t.Errorf("policy = %+v", quotePolicy)
	}
}

// The platforms whose stores answer agents do not say if their answers may be
// kept, so they are not. The other sources have no rule of their own.
func TestAnswersOfPlatformsAreNotKept(t *testing.T) {
	cfg := config.Config{
		LomadeeAPIKey: "k", EgressAllowedDomains: []string{"loja.example", "nuvem.example", "tray.example"},
		DiscoveryStores: []string{"loja.example"}, DiscoveryDir: t.TempDir(),
		AgentStores: map[stores.Search][]string{stores.Nuvemshop: {"nuvem.example"}, stores.Tray: {"tray.example"}},
	}
	svc, _, err := NewService(cfg, slog.New(slog.DiscardHandler), Options{})
	want := map[string]provider.DataRule{"store-nuvem-example": {NoStore: true}, "store-tray-example": {NoStore: true}}
	if err != nil || !maps.Equal(svc.Rules, want) {
		t.Errorf("rules = %+v, %v", svc.Rules, err)
	}
}

// A store that answers searches has its list read only when a review allows it,
// and when there are stores to choose among.
func TestTheListOfAStoreThatAnswersSearches(t *testing.T) {
	cfg := config.Config{
		EgressAllowedDomains: []string{"um.example", "nuvem.example", "tray.example", "outra.example"},
		DiscoveryStores:      []string{"um.example"}, DiscoveryDir: t.TempDir(),
		AgentStores: map[stores.Search][]string{stores.Nuvemshop: {"nuvem.example"}, stores.Tray: {"tray.example"}},
		AgentLists:  []string{"tray.example"},
	}
	lists := func(o Options) (ids []string) {
		t.Helper()
		_, all, err := NewService(cfg, slog.New(slog.DiscardHandler), o)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range all {
			ids = append(ids, l.Info().ID)
		}
		return ids
	}
	if got := lists(Options{}); !slices.Equal(got, []string{"store-um-example"}) {
		t.Errorf("few stores: %v", got)
	}
	cfg.AgentStores[stores.Tray] = append(cfg.AgentStores[stores.Tray], "outra.example")
	if got := lists(Options{}); !slices.Equal(got, []string{"store-um-example", "store-tray-example"}) {
		t.Errorf("more stores: %v", got)
	}
	for _, o := range []Options{{Patient: true}, {Everyone: true}} {
		if got := lists(o); len(got) != 1 {
			t.Errorf("%+v: %v", o, got)
		}
	}
	cfg.DiscoveryDir, cfg.DiscoveryStores = "", nil
	cfg.AgentStores[stores.Tray] = append(cfg.AgentStores[stores.Tray], "mais.example")
	if got := lists(Options{}); len(got) != 0 {
		t.Errorf("with no place to keep them: %v", got)
	}
}
