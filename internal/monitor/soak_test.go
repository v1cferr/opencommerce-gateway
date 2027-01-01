package monitor_test

import (
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor/monitortest"
)

// Acceptance: over simulated weeks each change of the market is told once,
// whatever goes wrong on the way.
func TestSoak(t *testing.T) {
	monitortest.Soak(t, monitor.NewMemoryStore(), 200, 21)
}
