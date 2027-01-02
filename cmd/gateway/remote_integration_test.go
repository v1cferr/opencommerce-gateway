//go:build integration

package main

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/config"
	"github.com/v1cferr/opencommerce-gateway/internal/mcpserver"
	"github.com/v1cferr/opencommerce-gateway/internal/postgres"
	"github.com/v1cferr/opencommerce-gateway/internal/postgres/pgtest"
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
