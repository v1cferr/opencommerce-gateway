package bench

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/stores"
)

// platform is a market where some stores answer searches, as those on Tray do:
// with every product that has one of the words.
type platform struct {
	*Market
	unlisted []string // pages that the sitemap of their store leaves out
	asked    map[string]int
}

func (p *platform) Get(ctx context.Context, raw string, r egress.RedirectCheck) (egress.Response, error) {
	resp, err := p.Market.Get(ctx, raw, r)
	if strings.HasSuffix(raw, "/sitemap.xml") {
		for _, u := range p.unlisted {
			resp.Body = bytes.ReplaceAll(resp.Body, []byte("<url><loc>https://"+u+"</loc></url>"), nil)
		}
		if strings.HasPrefix(raw, "https://sem-lista.") {
			resp.StatusCode = http.StatusNotFound
		}
	}
	return resp, err
}

func (p *platform) Post(_ context.Context, raw string, body []byte) (egress.Response, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return egress.Response{}, err
	}
	var a struct {
		Params struct {
			Name      string `json:"name"`
			Arguments struct {
				Query string `json:"query"`
				ID    int    `json:"id"`
			} `json:"arguments"`
		} `json:"params"`
	}
	if err := json.Unmarshal(body, &a); err != nil {
		return egress.Response{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests++
	p.asked[u.Host]++
	var answer any
	products := []any{}
	for i, o := range p.offers {
		if o.host() != u.Host {
			continue
		}
		if a.Params.Name == "products" && a.Params.Arguments.ID == i+1 {
			answer = map[string]any{"Product": map[string]any{"id": i + 1, "price": o.Price, "available": "1"}}
		}
		title := strings.Fields(strings.ToLower(o.Title))
		if slices.ContainsFunc(strings.Fields(a.Params.Arguments.Query), func(w string) bool { return len(w) > 3 && slices.Contains(title, w) }) {
			products = append(products, map[string]any{"product_id": i + 1, "name": o.Title, "url": o.URL(), "price": map[string]any{"value": o.Price, "currency": "BRL"}})
		}
	}
	if a.Params.Name == "product-search" {
		answer = map[string]any{"products": products}
	}
	text, _ := json.Marshal(answer)
	b, _ := json.Marshal(map[string]any{"result": map[string]any{"content": []any{map[string]any{"text": string(text)}}}})
	return egress.Response{URL: u, StatusCode: http.StatusOK, Body: b, FetchedAt: p.now()}, nil
}

// town has stores that read like shops of these kinds. What is invented here is
// the shape of the problem, and says nothing of how often it happens.
func town() (p *platform, sitemaps, trays []string) {
	shelves := map[string][]string{
		"papelaria":   {"Caderno Universitário Capa Dura 200 Folhas", "Caneta Esferográfica Azul 50 Unidades", "Mochila Escolar Infantil", "Apontador Com Depósito"},
		"calcados":    {"Tênis de Corrida Masculino Leve", "Sandália Feminina Salto Bloco", "Bota de Couro Masculina"},
		"ferramentas": {"Furadeira de Impacto 650W 220V", "Lixadeira Orbital 200W", "Jogo de Chaves Combinadas 12 Peças"},
		"pets":        {"Ração para Cães Adultos 15kg", "Arranhador para Gatos", "Coleira de Couro"},
		"bebe":        {"Carrinho de Bebê Dobrável", "Cadeira de Alimentação Infantil", "Banheira de Bebê com Suporte"},
		"cozinha":     {"Panela de Pressão Alumínio 4,5 Litros", "Jogo de Facas Inox", "Forma de Bolo Redonda"},
		"jardim":      {"Mangueira de Jardim 30 Metros", "Cortador de Grama Elétrico 1000W", "Vaso de Cerâmica Grande"},
	}
	m := Scenario{Steps: []Step{{}}}
	add := func(host string, price int, titles ...string) {
		for i, t := range titles {
			m.Steps[0].Offers = append(m.Steps[0].Offers, Offer{
				Page: fmt.Sprintf("%s/produto/%s", host, url.PathEscape(strings.ReplaceAll(strings.ToLower(t), " ", "-"))), Title: t, Price: fmt.Sprintf("%d.90", price+i),
			})
		}
	}
	for i, k := range []string{"papelaria", "calcados", "ferramentas", "pets", "bebe", "cozinha", "jardim"} {
		lists, answers := k+"-um.example", k+"-dois.example"
		sitemaps, trays = append(sitemaps, lists), append(trays, answers)
		add(lists, 50+i, shelves[k]...)
		add(answers, 40+i, shelves[k]...)
	}
	// A store of one kind with a thing of another, which no label would say.
	add("pets-dois.example", 20, "Cortador de Grama Elétrico 1000W")
	// A store whose list cannot be read, and the only one with something.
	trays = append(trays, "sem-lista.example")
	add("sem-lista.example", 10, "Violão Acústico de Nylon")
	// The only store with something does not have it in its list.
	add("bebe-dois.example", 99, "Berço Portátil Dobrável")
	p = &platform{Market: NewMarket(m, time.Now), asked: map[string]int{}}
	p.unlisted = []string{"bebe-dois.example/produto/" + url.PathEscape("berço-portátil-dobrável")}
	return p, sitemaps, trays
}

func TestChoosingStoresLosesNoOffer(t *testing.T) {
	market, sitemaps, trays := town()
	cfg := Config(append(slices.Clone(sitemaps), trays...), t.TempDir())
	cfg.DiscoveryStores, cfg.AgentLists, cfg.AgentStores = sitemaps, trays, map[stores.Search][]string{stores.Tray: trays}
	var kept bytes.Buffer
	in := CoverageInput{
		Questions: []Question{
			{Text: "caderno universitário"}, {Text: "tênis de corrida masculino"}, {Text: "furadeira de impacto 220v"}, {Text: "ração para cães 15kg"},
			{Text: "cortador de grama elétrico"}, {Text: "panela de pressão 4,5 litros"}, {Text: "violão nylon"}, {Text: "berço portátil"}, {Text: "telescópio refletor"},
		},
		Sets:    []StoreSet{{Name: "everyone", Config: cfg, Everyone: true}, {Name: "chosen", Config: cfg}},
		Options: app.Options{Gap: -1, Fetcher: func(egress.Config) jsonld.Fetcher { return market }}, Keep: &kept,
	}
	got, err := Coverage(context.Background(), in, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	everyone, chosen := got.Sets[0], got.Sets[1]
	if chosen.Serving != chosen.Known || chosen.Answered < everyone.Answered || chosen.Answered != 8 {
		t.Errorf("found %d of %d, and %d recommendations instead of %d", chosen.Serving, chosen.Known, chosen.Answered, everyone.Answered)
	}
	if chosen.Requests*4 > everyone.Requests*3 || chosen.NotAsked == 0 || everyone.NotAsked != 0 {
		t.Errorf("%d requests instead of %d, %d left out", chosen.Requests, everyone.Requests, chosen.NotAsked)
	}
	t.Logf("requests %d and %d, serving %d and %d of %d, unique %d and %d", everyone.Requests, chosen.Requests, everyone.Serving, chosen.Serving, chosen.Known, everyone.Unique, chosen.Unique)
	for i, q := range chosen.Questions {
		// The last three are in one store or none, so nobody stays out.
		if all := i >= 6; all != (q.NotAsked == 0) {
			t.Errorf("%q: %d stores were left out", q.Question, q.NotAsked)
		}
	}

	// The same again, from what was kept.
	before := market.Requests()
	in.Keep, in.Replay = nil, &kept
	again, err := Coverage(context.Background(), in, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if s := again.Sets[1]; market.Requests() != before || s.Serving != chosen.Serving || s.Answered != chosen.Answered || s.NotAsked != chosen.NotAsked {
		t.Errorf("replay: %+v", s)
	}
	in.Questions, in.Replay = []Question{{Text: "vaso de cerâmica"}}, bytes.NewReader(nil)
	if _, err := Coverage(context.Background(), in, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("nothing was kept, and there is an answer")
	}
}

// Without lists the gateway learns from what it asked: the same question goes
// only to those that had something for it. One that is narrower is another
// question, and may find what the first did not.
func TestTheSameQuestionAsksFewer(t *testing.T) {
	market, sitemaps, trays := town()
	cfg := Config(append(slices.Clone(sitemaps), trays...), t.TempDir())
	cfg.DiscoveryStores, cfg.AgentStores = sitemaps, map[stores.Search][]string{stores.Tray: trays}
	got, err := Coverage(context.Background(), CoverageInput{
		Questions: []Question{
			{Text: "furadeira"}, {Text: "furadeira impacto"}, {Text: "furadeira de impacto 220v"}, {Text: "cortador de grama"}, {Text: "cortador de grama elétrico"},
			{Text: "ração"}, {Text: "ração para cães", Max: "60.00"}, {Text: "bota"}, {Text: "bota de couro"}, {Text: "coleira de couro"},
		},
		Sets:    []StoreSet{{Name: "everyone", Config: cfg, Everyone: true}, {Name: "chosen", Config: cfg, Strategy: "fast"}},
		Options: app.Options{Gap: -1, Fetcher: func(egress.Config) jsonld.Fetcher { return market }},
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	everyone, chosen := got.Sets[0], got.Sets[1]
	t.Logf("requests %d and %d, again %d and %d", everyone.Requests, chosen.Requests, everyone.Again, chosen.Again)
	if chosen.Serving != chosen.Known || chosen.Answered != everyone.Answered || chosen.Answered != len(chosen.Questions) {
		t.Errorf("found %d of %d, %d recommendations", chosen.Serving, chosen.Known, chosen.Answered)
	}
	if chosen.Requests > everyone.Requests || chosen.Again*2 > everyone.Again {
		t.Errorf("%d requests instead of %d, and %d instead of %d", chosen.Requests, everyone.Requests, chosen.Again, everyone.Again)
	}
}
