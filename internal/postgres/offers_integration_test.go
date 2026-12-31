//go:build integration

package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

func testStore(t *testing.T) *OfferStore {
	t.Helper()
	dsn := os.Getenv("OCG_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("OCG_TEST_DATABASE_URL is required for integration tests (see docs/DEVELOPMENT.md)")
	}
	ctx := context.Background()
	pool, err := Open(ctx, dsn, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	return NewOfferStore(pool)
}

func observed(id string, at time.Time, priceMinor int64, stock commerce.StockState) commerce.Offer {
	m, _ := commerce.New(priceMinor, commerce.BRL)
	alt, _ := commerce.New(priceMinor+100, commerce.BRL)
	return commerce.Offer{
		SchemaVersion: commerce.SchemaVersion, ID: id, VariantID: "gtin:7891234567895",
		Merchant: commerce.Merchant{ID: "loja.example", Name: "Loja", Domain: "loja.example"},
		URL:      "https://loja.example/p/1", ObservedAt: at,
		ListPrice: commerce.Field[commerce.Money]{Status: commerce.StatusConflicting, Candidates: []commerce.Candidate[commerce.Money]{
			{Value: m, Evidence: []string{"e1"}}, {Value: alt, Evidence: []string{"e2"}},
		}},
		PixPrice:     commerce.Known(commerce.StatusVerified, m, "e1"),
		Installments: commerce.Unknown[commerce.InstallmentPlan](),
		Stock:        commerce.Known(commerce.StatusVerified, stock, "e1"),
		Evidence: []commerce.Evidence{
			{ID: "e1", ProviderID: "lomadee", SourceURL: "https://loja.example/p/1", RetrievedAt: at, Method: commerce.MethodOfficialAPI},
			{ID: "e2", ProviderID: "jsonld-verifier", SourceURL: "https://loja.example/p/1", RetrievedAt: at, Method: commerce.MethodJSONLD},
		},
	}
}

func TestOfferStore(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	id := fmt.Sprintf("test:%d", time.Now().UnixNano())
	t0 := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Hour)

	if _, err := s.LatestOffer(ctx, id); !errors.Is(err, provider.ErrNotFound) {
		t.Fatalf("unknown offer: %v", err)
	}
	first := observed(id, t0, 34990, commerce.StockInStock)
	if err := s.RecordOffers(ctx, []commerce.Offer{first}); err != nil {
		t.Fatal(err)
	}
	if first.ListPrice.Candidates[0].Evidence == nil {
		t.Fatal("recording mutated the caller's offer")
	}
	got, err := s.LatestOffer(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, first) {
		t.Fatalf("round trip differs:\n got  %+v\n want %+v", got, first)
	}

	// Same substance, later: not a new row.
	again := observed(id, t0.Add(10*time.Minute), 34990, commerce.StockInStock)
	// Changed price: a new row, and the latest.
	cheaper := observed(id, t0.Add(20*time.Minute), 32990, commerce.StockInStock)
	if err := s.RecordOffers(ctx, []commerce.Offer{again}); err != nil {
		t.Fatal(err)
	}
	// The unchanged offer was confirmed again, so it is that recent...
	got, err = s.LatestOffer(ctx, id)
	if err != nil || !reflect.DeepEqual(got, again) {
		t.Fatalf("latest = %+v, %v; want the second observation", got, err)
	}
	// ...and an older observation arriving late does not undo that.
	if err := s.RecordOffers(ctx, []commerce.Offer{first}); err != nil {
		t.Fatal(err)
	}
	if got, err = s.LatestOffer(ctx, id); err != nil || !got.ObservedAt.Equal(again.ObservedAt) {
		t.Fatalf("observed_at went back to %s, %v", got.ObservedAt, err)
	}
	if err := s.RecordOffers(ctx, []commerce.Offer{cheaper}); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM commerce.offer_observations WHERE offer_id = $1`, id).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 2 {
		t.Errorf("rows = %d, want 2 (one per distinct price)", rows)
	}
	got, err = s.LatestOffer(ctx, id)
	if err != nil || got.PixPrice.Value.AmountMinor != 32990 {
		t.Errorf("latest = %+v, %v", got.PixPrice, err)
	}
	hist, err := s.OfferHistory(ctx, id, 10)
	if err != nil || len(hist) != 2 || hist[0].PixPrice.Value.AmountMinor != 32990 {
		t.Fatalf("history = %d %v", len(hist), err)
	}
	// Retention removes old rows but keeps the latest observation.
	if _, err := s.pool.Exec(ctx, `UPDATE commerce.offer_observations SET recorded_at = now() - interval '400 days' WHERE offer_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PurgeObservations(ctx, time.Now().Add(-180*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if hist, err = s.OfferHistory(ctx, id, 10); err != nil || len(hist) != 1 || hist[0].PixPrice.Value.AmountMinor != 32990 {
		t.Fatalf("after purge = %d %v", len(hist), err)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM commerce.offer_observations WHERE offer_id = $1`, id); err != nil {
		t.Fatal(err)
	}
}
