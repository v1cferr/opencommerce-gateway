package app

import (
	"log/slog"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/config"
	"github.com/v1cferr/opencommerce-gateway/internal/httpapi"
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
