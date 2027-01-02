//go:build integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/config"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/mcpserver"
	"github.com/v1cferr/opencommerce-gateway/internal/postgres"
	"github.com/v1cferr/opencommerce-gateway/internal/postgres/pgtest"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// The role of deploy/postgres/remote-reader.sql is enough for the remote
// gateway, and for nothing else.
func TestRemoteReadsWithItsOwnRole(t *testing.T) {
	dsn := pgtest.URL(t)
	ctx := t.Context()
	admin, err := postgres.Open(ctx, dsn, "")
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if _, err := postgres.Migrate(ctx, admin, discardLogger()); err != nil {
		t.Fatal(err)
	}
	sql, err := os.ReadFile("../../deploy/postgres/remote-reader.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, string(sql)); err != nil {
		t.Fatal(err)
	}
	const password = "only-for-this-test"
	if _, err := admin.Exec(ctx, `ALTER ROLE ocg_remote PASSWORD '`+password+`'`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, err := postgres.Open(context.Background(), dsn, "")
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		if _, err := c.Exec(context.Background(), `DROP OWNED BY ocg_remote; DROP ROLE ocg_remote`); err != nil {
			t.Error(err)
		}
	})

	price, _ := commerce.New(34990, commerce.BRL)
	title := commerce.Known(commerce.StatusVerified, "Fone Exemplo ZX-900", "e1")
	at := time.Now().UTC().Truncate(time.Second)
	store := postgres.NewOfferStore(admin)
	o := commerce.Offer{
		SchemaVersion: commerce.SchemaVersion, ID: "remote:1", URL: "https://loja.example/p/1", ObservedAt: at, Title: &title,
		Merchant:  commerce.Merchant{ID: "loja.example", Name: "Loja", Domain: "loja.example"},
		ListPrice: commerce.Known(commerce.StatusVerified, price, "e1"), PixPrice: commerce.Unknown[commerce.Money](),
		Installments: commerce.Unknown[commerce.InstallmentPlan](), Stock: commerce.Unknown[commerce.StockState](),
		Evidence: []commerce.Evidence{{ID: "e1", ProviderID: "p", SourceURL: "https://loja.example/p/1", RetrievedAt: at, Method: commerce.MethodJSONLD}},
	}
	if err := store.RecordOffers(ctx, []commerce.Offer{o}); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordDeliveries(ctx, []service.Delivery{{OfferID: o.ID, Destination: "13560-***", Cost: &price, ObservedAt: at}}); err != nil {
		t.Fatal(err)
	}

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("ocg_remote", password)
	env := remoteEnv(t)
	env["OCG_DATABASE_URL"] = u.String()
	var logs safeBuffer
	cs := startRemote(t, env, &logs)
	for _, tool := range []string{"get_offer", "price_history"} {
		r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: map[string]any{"id": o.ID}})
		if err != nil || r.IsError {
			t.Fatalf("%s: %v %+v", tool, err, r)
		}
		b, _ := json.Marshal(r)
		if !strings.Contains(string(b), "34990") || strings.Contains(string(b), "13560") {
			t.Errorf("%s: %s", tool, b)
		}
	}
	if strings.Contains(logs.String(), password) {
		t.Error("the password is in the log")
	}

	// What the role may do is the database's word, and not the gateway's.
	reader, err := postgres.Open(ctx, u.String(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	// Its searches look again at what the local gateway read, and keep nothing.
	known, ok := mcpserver.RemoteService(&service.Service{Store: postgres.NewOfferStore(reader)}).Store.(service.ListingStore)
	if !ok {
		t.Fatal("remote searches cannot ask for known listings")
	}
	if got, err := known.KnownListings(ctx, []string{"zx900"}, 5); err != nil || len(got) != 1 || got[0].URL != o.URL {
		t.Errorf("known listings: %v, %v", got, err)
	}
	remembers(t, postgres.NewOfferStore(admin), postgres.NewOfferStore(reader))
	for _, table := range []string{"watches", "alerts", "delivery_observations"} {
		if _, err := reader.Exec(ctx, `SELECT count(*) FROM commerce.`+table); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("%s: %v", table, err)
		}
	}
	var may bool
	if err := admin.QueryRow(ctx, `SELECT has_table_privilege('ocg_remote', 'commerce.offer_observations', 'INSERT, UPDATE, DELETE, TRUNCATE')`).Scan(&may); err != nil || may {
		t.Errorf("it can change offers: %v %v", may, err)
	}
	// With another role the connection itself only reads.
	ro, err := openHistory(ctx, config.Config{DatabaseURL: config.Secret(dsn)})
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	if _, err := ro.Exec(ctx, `DELETE FROM commerce.offer_observations`); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Errorf("the owner can write through it: %v", err)
	}
}

// soldOutShop has two pages of a model that are sold out, and that its list
// leaves out. The model is another one in each run: the database may not be new.
type soldOutShop struct{ model string }

func (s soldOutShop) Get(_ context.Context, raw string, _ egress.RedirectCheck) (egress.Response, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return egress.Response{}, err
	}
	r := egress.Response{URL: u, StatusCode: http.StatusOK, FetchedAt: time.Now().UTC()}
	page := func(name, mpn string) {
		r.Body = fmt.Appendf(nil, `<script type="application/ld+json">{"@type":"Product","name":%q,"mpn":%q,"offers":{"@type":"Offer","price":"1899.90","priceCurrency":"BRL","availability":"https://schema.org/OutOfStock"}}</script>`, name, mpn)
	}
	switch u.Path {
	case "/sitemap.xml":
		r.Body = []byte("<urlset><url><loc>https://loja.example/produto/teclado-exemplo</loc></url></urlset>")
	case "/produto/placa-exemplo-" + s.model + "-aurora":
		page("Placa de Vídeo Exemplo "+s.model+" Aurora 12GB", "77-EX5AAA-00")
	case "/produto/placa-exemplo-" + s.model + "-boreal":
		page("Placa de Vídeo Exemplo "+s.model+" Boreal 12GB", "77-EX5BBB-00")
	default:
		r.StatusCode = http.StatusNotFound
	}
	return r, nil
}

// remembers checks the whole way of a listing that no list has: a person gives
// its page to the local gateway once, and remote searches find it from then on,
// without writing anything.
func remembers(t *testing.T, local, reader *postgres.OfferStore) {
	t.Helper()
	ctx := t.Context()
	shop := soldOutShop{fmt.Sprintf("q%d", time.Now().UnixMilli())}
	gateway := func(store service.Store) *service.Service {
		cfg := config.Config{DiscoveryStores: []string{"loja.example"}, EgressAllowedDomains: []string{"loja.example"}, DiscoveryDir: t.TempDir()}
		svc, lists, err := app.NewService(cfg, discardLogger(), app.Options{Fetcher: func(egress.Config) jsonld.Fetcher { return shop }, Gap: -1})
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range lists {
			if err := l.Refresh(ctx); err != nil {
				t.Fatal(err)
			}
		}
		svc.Store = store
		return svc
	}
	mine, remote := gateway(local), mcpserver.RemoteService(gateway(reader))
	ask := func(in service.SearchInput) service.SearchOutput {
		out, err := remote.SearchProducts(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := ask(service.SearchInput{Query: "placa " + shop.model}); len(out.Offers) != 0 {
		t.Fatalf("found before anybody read it: %+v", out.Offers)
	}
	for _, name := range []string{"aurora", "boreal"} {
		// A remote client reads the page too, and that is not kept.
		if _, err := remote.VerifyOffer(ctx, service.VerifyInput{URL: "https://loja.example/produto/placa-exemplo-" + shop.model + "-" + name}); err != nil {
			t.Fatal(err)
		}
	}
	if out := ask(service.SearchInput{Query: "placa " + shop.model}); len(out.Offers) != 0 {
		t.Errorf("a remote client added to what is known: %+v", out.Offers)
	}
	for _, name := range []string{"aurora", "boreal"} {
		if _, err := mine.VerifyOffer(ctx, service.VerifyInput{URL: "https://loja.example/produto/placa-exemplo-" + shop.model + "-" + name}); err != nil {
			t.Fatal(err)
		}
	}
	for name, x := range map[string]struct {
		in     service.SearchInput
		offers int
	}{
		"both by their name": {service.SearchInput{Query: "Exemplo " + shop.model}, 2},
		"one by its name":    {service.SearchInput{Query: "Exemplo " + shop.model + " Aurora"}, 1},
		"one by its number":  {service.SearchInput{Query: "Exemplo " + shop.model, MPN: "77-EX5BBB-00"}, 1},
		"only in stock":      {service.SearchInput{Query: "Exemplo " + shop.model, InStock: true}, 0},
	} {
		out := ask(x.in)
		fit := 0
		for _, o := range out.Offers {
			if a, ok := out.Assessments[o.ID]; (!ok || a.Verdict == resolve.Match) && strings.Contains(strings.ToLower(*o.Title.Value), strings.ToLower(lastWord(x.in))) {
				fit++
			}
		}
		if fit != x.offers || out.Availability.Conclusion != service.FoundSoldOut {
			t.Errorf("%s: %d offers, %+v", name, fit, out.Availability)
		}
	}
	if best, err := remote.RecommendProducts(ctx, service.RecommendInput{Query: "Exemplo " + shop.model}); err != nil || best.Pick != nil || len(best.SoldOut) != 2 {
		t.Errorf("recommended %+v, sold out %d, %v", best.Pick, len(best.SoldOut), err)
	}
}

func lastWord(in service.SearchInput) string {
	if in.MPN != "" {
		return "boreal"
	}
	w := strings.Fields(in.Query)
	return w[len(w)-1]
}
