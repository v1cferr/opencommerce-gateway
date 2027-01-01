//go:build integration

package postgres

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

func TestDeliveryHistory(t *testing.T) {
	s, ctx := testStore(t), context.Background()
	id := fmt.Sprintf("delivery:%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM commerce.delivery_observations WHERE offer_id = $1`, id)
		_, _ = s.pool.Exec(ctx, `DELETE FROM commerce.offer_observations WHERE offer_id = $1`, id)
	})
	t0 := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Hour)
	const here, there = "13560-***", "01001-***"
	record := func(minutes int, to string, cost *commerce.Money) {
		t.Helper()
		d := service.Delivery{OfferID: id, Destination: to, Cost: cost, ObservedAt: t0.Add(time.Duration(minutes) * time.Minute)}
		if err := s.RecordDeliveries(ctx, []service.Delivery{d}); err != nil {
			t.Fatal(err)
		}
	}
	history := func(limit int) (out []string) {
		t.Helper()
		ds, err := s.DeliveryHistory(ctx, id, limit)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range ds {
			cost := "unknown"
			if d.Cost != nil {
				cost = fmt.Sprint(d.Cost.AmountMinor)
			}
			out = append(out, fmt.Sprintf("%s %s %d", d.Destination, cost, int(d.ObservedAt.Sub(t0).Minutes())))
			if d.OfferID != id || d.Since.IsZero() {
				t.Errorf("delivery = %+v", d)
			}
		}
		return out
	}

	record(0, here, nil)
	if got := history(10); len(got) != 0 {
		t.Errorf("kept a place without a cost: %q", got)
	}
	record(1, here, brlMoney(1500))
	record(2, there, brlMoney(0)) // free, and not a change of the other
	record(3, here, brlMoney(1500))
	record(4, here, nil)
	record(5, here, nil)
	record(2, here, brlMoney(900)) // arrives late
	record(6, there, brlMoney(0))
	want := []string{there + " 0 6", here + " unknown 5", here + " 1500 3"}
	if got := history(10); !slices.Equal(got, want) {
		t.Errorf("history = %q, want %q", got, want)
	}
	if got := history(1); !slices.Equal(got, want[:1]) {
		t.Errorf("limited history = %q", got)
	}

	// The database itself refuses a whole CEP.
	for _, to := range []string{"13560000", "13560-000", ""} {
		if err := s.RecordDeliveries(ctx, []service.Delivery{{OfferID: id, Destination: to, Cost: brlMoney(1), ObservedAt: t0}}); err == nil {
			t.Errorf("stored a delivery to %q", to)
		}
	}

	// Old ones go, the latest too.
	if _, err := s.PurgeObservations(ctx, t0.Add(330*time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := history(10); !slices.Equal(got, want[:1]) {
		t.Errorf("after the purge: %q", got)
	}
}

// The delivery to one place does not add to the history of the price, and the
// service reads back what it recorded.
func TestDeliveriesAreApartFromPrices(t *testing.T) {
	s, ctx := testStore(t), context.Background()
	id := fmt.Sprintf("apart:%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM commerce.delivery_observations WHERE offer_id = $1`, id)
		_, _ = s.pool.Exec(ctx, `DELETE FROM commerce.offer_observations WHERE offer_id = $1`, id)
	})
	now := time.Now().UTC().Truncate(time.Microsecond)
	for i, cost := range []int64{1500, 900} {
		at := now.Add(time.Duration(i) * time.Second)
		if err := s.RecordOffers(ctx, []commerce.Offer{observed(id, at, 34990, commerce.StockInStock)}); err != nil {
			t.Fatal(err)
		}
		if err := s.RecordDeliveries(ctx, []service.Delivery{{OfferID: id, Destination: "01001-***", Cost: brlMoney(cost), ObservedAt: at}}); err != nil {
			t.Fatal(err)
		}
	}
	out, err := (&service.Service{Store: s}).PriceHistory(ctx, service.PriceHistoryInput{ID: id})
	if err != nil || len(out.Points) != 1 || len(out.Deliveries) != 1 || len(out.Deliveries[0].Points) != 2 {
		t.Fatalf("history = %+v %v", out, err)
	}
	if p := out.Deliveries[0].Points[0]; p.Status != commerce.StatusVerified || p.Cost.AmountMinor != 900 {
		t.Errorf("latest delivery = %+v", p)
	}
}

func TestDeliveryMigrationGoesDown(t *testing.T) {
	s, ctx := monitorStore(t), context.Background()
	t.Cleanup(func() { migrateTo(t, s, 7) })
	for _, version := range []int64{6, 7} {
		migrateTo(t, s, version)
		var there bool
		if err := s.pool.QueryRow(ctx, `SELECT to_regclass('commerce.delivery_observations') IS NOT NULL`).Scan(&there); err != nil || there != (version == 7) {
			t.Errorf("version %d: table %v, %v", version, there, err)
		}
	}
}
