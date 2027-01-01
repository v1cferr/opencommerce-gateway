package remote

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

func TestTheLogSaysOnlyWhatIsListed(t *testing.T) {
	var b buffer
	l := NewLogger(&b, slog.LevelDebug)
	secret := "https://loja.example/p/presente"
	l.Warn("provider returned an invalid offer", "provider", "s", "offer", secret, "error", errors.New("bad "+secret))
	l.With("url", secret).Warn("read", "error", fmt.Errorf("%w: %w", provider.ErrUnavailable, &url.Error{Op: "Get", URL: secret, Err: errors.New("reset")}))
	l.Info("x", slog.Group("request", "path", secret))
	got := b.String()
	if strings.Contains(got, "presente") {
		t.Errorf("%s", got)
	}
	for _, want := range []string{`"provider":"s"`, `"error":"*errors.errorString"`, `"error":"network"`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
}
