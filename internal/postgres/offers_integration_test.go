//go:build integration

package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/postgres/pgtest"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

func testStore(t *testing.T) *OfferStore {
	t.Helper()
	ctx := context.Background()
	pool, err := Open(ctx, pgtest.URL(t), "")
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
	if err != nil || len(hist) != 2 || hist[0].Offer.PixPrice.Value.AmountMinor != 32990 {
		t.Fatalf("history = %d %v", len(hist), err)
	}
	if since := hist[1].Since; !since.After(hist[1].Offer.ObservedAt) { // recorded now, observed in the past
		t.Errorf("since = %s", since)
	}
	// First seen long ago, but confirmed since: retention keeps it.
	if _, err := s.pool.Exec(ctx, `UPDATE commerce.offer_observations SET recorded_at = now() - interval '400 days' WHERE offer_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PurgeObservations(ctx, time.Now().Add(-180*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if hist, err = s.OfferHistory(ctx, id, 10); err != nil || len(hist) != 2 {
		t.Fatalf("recently confirmed rows were purged: %d %v", len(hist), err)
	}
	// Retention removes old rows but keeps the latest observation.
	if _, err := s.pool.Exec(ctx, `UPDATE commerce.offer_observations SET observed_at = observed_at - interval '400 days' WHERE offer_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PurgeObservations(ctx, time.Now().Add(-180*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if hist, err = s.OfferHistory(ctx, id, 10); err != nil || len(hist) != 1 || hist[0].Offer.PixPrice.Value.AmountMinor != 32990 {
		t.Fatalf("after purge = %d %v", len(hist), err)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM commerce.offer_observations WHERE offer_id = $1`, id); err != nil {
		t.Fatal(err)
	}
}

func TestOverlappingRecordings(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	prefix := fmt.Sprintf("overlap:%d:", time.Now().UnixNano())
	t0 := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Hour)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM commerce.offer_observations WHERE offer_id LIKE $1`, prefix+"%")
	})
	rows := func(id string) (n int) {
		t.Helper()
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM commerce.offer_observations WHERE offer_id = $1`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Searches that overlap record the same offers, in any order.
	const rounds, size = 10, 20
	for round := range rounds {
		at := t0.Add(time.Duration(round) * time.Minute)
		var batch []commerce.Offer
		for i := range size {
			batch = append(batch, observed(fmt.Sprintf("%s%02d", prefix, i), at, 34990, commerce.StockInStock))
		}
		reversed := slices.Clone(batch)
		slices.Reverse(reversed)
		errs := make(chan error, 2)
		for _, b := range [][]commerce.Offer{batch, reversed} {
			go func() { errs <- s.RecordOffers(ctx, b) }()
		}
		if err := errors.Join(<-errs, <-errs); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
	}
	for i := range size {
		if n := rows(fmt.Sprintf("%s%02d", prefix, i)); n != 1 {
			t.Errorf("offer %d has %d rows, want 1", i, n)
		}
	}

	// A late, different observation is history, once.
	id := prefix + "00"
	late := observed(id, t0.Add(-time.Hour), 39990, commerce.StockInStock)
	for range 3 {
		if err := s.RecordOffers(ctx, []commerce.Offer{late}); err != nil {
			t.Fatal(err)
		}
	}
	// One offer twice in a batch: the newest counts.
	newer := observed(id, t0.Add(2*time.Hour), 34990, commerce.StockInStock)
	older := observed(id, t0.Add(time.Hour), 31990, commerce.StockInStock)
	if err := s.RecordOffers(ctx, []commerce.Offer{older, newer}); err != nil {
		t.Fatal(err)
	}
	if n := rows(id); n != 2 {
		t.Errorf("%d rows, want the current price and the late one", n)
	}
	if got, err := s.LatestOffer(ctx, id); err != nil || !got.ObservedAt.Equal(newer.ObservedAt) {
		t.Errorf("latest = %s %v", got.ObservedAt, err)
	}
}

// A provider may state a new value without a new time. The last one said wins.
func TestChangeWithTheSameObservationTime(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	id := fmt.Sprintf("sametime:%d", time.Now().UnixNano())
	at := time.Now().UTC().Truncate(time.Microsecond)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM commerce.offer_observations WHERE offer_id = $1`, id)
	})
	for _, minor := range []int64{10000, 20000, 10000} {
		if err := s.RecordOffers(ctx, []commerce.Offer{observed(id, at, minor, commerce.StockInStock)}); err != nil {
			t.Fatal(err)
		}
		if got, err := s.LatestOffer(ctx, id); err != nil || got.PixPrice.Value.AmountMinor != minor {
			t.Fatalf("latest = %+v %v, want %d", got.PixPrice.Value, err, minor)
		}
	}
}

// The history holds changes of value, not of how well a value is known.
func TestHistoryIgnoresWhatIsNotAChange(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	id := fmt.Sprintf("nochange:%d", time.Now().UnixNano())
	at := time.Now().UTC().Truncate(time.Microsecond).Add(-24 * time.Hour)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM commerce.offer_observations WHERE offer_id = $1`, id)
	})
	rows := func() (n int) {
		t.Helper()
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM commerce.offer_observations WHERE offer_id = $1`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	stale := observed(id, at, 10000, commerce.StockInStock)
	stale.PixPrice.Status, stale.Stock.Status = commerce.StatusStale, commerce.StatusStale
	for i, o := range []commerce.Offer{
		observed(id, at, 10000, commerce.StockInStock),
		stale, // the same observation, seen again when it is old
		observed(id, at.Add(-time.Hour), 10000, commerce.StockInStock), // arrives late
	} {
		if err := s.RecordOffers(ctx, []commerce.Offer{o}); err != nil {
			t.Fatal(err)
		}
		if n := rows(); n != 1 {
			t.Fatalf("after observation %d: %d rows", i, n)
		}
	}
	unknown := observed(id, at.Add(time.Hour), 10000, commerce.StockInStock)
	unknown.Stock = commerce.Unknown[commerce.StockState]()
	if err := s.RecordOffers(ctx, []commerce.Offer{unknown}); err != nil {
		t.Fatal(err)
	}
	if n := rows(); n != 2 {
		t.Errorf("a stock no longer stated is a change: %d rows", n)
	}
	// Late news of the first state, from before it was last confirmed.
	if err := s.RecordOffers(ctx, []commerce.Offer{observed(id, at.Add(-2*time.Hour), 10000, commerce.StockInStock)}); err != nil {
		t.Fatal(err)
	}
	if n := rows(); n != 2 {
		t.Errorf("a late observation of a known state added a row: %d rows", n)
	}
}

// Pages that were read before are found by the words of their titles.
func TestKnownListings(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	n := time.Now().UnixNano()
	title := func(text string) *commerce.Field[string] {
		f := commerce.Known(commerce.StatusVerified, text, "e1")
		return &f
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	var all []commerce.Offer
	for i, c := range []struct {
		title string
		age   time.Duration
	}{
		{"Placa de Vídeo ASRock Arc B580 Steel Legend", time.Hour},
		{"Placa de Vídeo ASRock Arc B-580 Challenger", 48 * time.Hour},
		{"Placa de Vídeo ASRock Arc B580 antiga", listingAge + time.Hour},
		{"Placa de Vídeo ASRock Arc A380", time.Hour},
	} {
		o := observed(fmt.Sprintf("known:%d:%d", n, i), now.Add(-c.age), 189990, commerce.StockOutOfStock)
		o.URL, o.Title = fmt.Sprintf("https://loja.example/known/%d/%d", n, i), title(c.title)
		all = append(all, o)
	}
	// The same page again, later and with another price, is one listing.
	again := all[1]
	again.ObservedAt = now.Add(-24 * time.Hour)
	again.PixPrice = commerce.Unknown[commerce.Money]()
	if err := errors.Join(s.RecordOffers(ctx, all), s.RecordOffers(ctx, []commerce.Offer{again})); err != nil {
		t.Fatal(err)
	}
	mine := func(ls []provider.Listing) (out []string) {
		for _, l := range ls {
			if strings.Contains(l.URL, fmt.Sprintf("/known/%d/", n)) {
				out = append(out, l.Title)
			}
		}
		return out
	}
	got, err := s.KnownListings(ctx, []string{"video", "arc", "b580"}, 1000)
	if want := []string{*all[0].Title.Value, *all[1].Title.Value}; err != nil || !slices.Equal(mine(got), want) {
		t.Errorf("got %q, %v", mine(got), err)
	}
	// What a caller writes is text, and not a pattern.
	for _, terms := range [][]string{{"%"}, {"_"}, {`\\`}, nil} {
		if got, err := s.KnownListings(ctx, terms, 10); err != nil || len(got) != 0 {
			t.Errorf("%q: %v, %v", terms, got, err)
		}
	}
	if got, err := s.KnownListings(ctx, []string{"asrock"}, 1); err != nil || len(got) != 1 {
		t.Errorf("limit: %v, %v", got, err)
	}
}
