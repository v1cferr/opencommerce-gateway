package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"slices"

	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
)

// told are the fields that a line may have. An address of a page says what
// somebody looked for, so what is not listed here is not written.
var told = []string{
	slog.TimeKey, slog.LevelKey, slog.MessageKey,
	"run", "client", "tool", "outcome", "bytes", "duration_ms",
	"provider", "store", "files", "pages", "files_left", "took", "timeout",
	"version", "addr", "clients", "history", "verify_offer", "egress_domains", "quote_shipping",
}

// NewLogger writes what happens, and not what was asked: of an error it says
// the kind, because its text has addresses.
func NewLogger(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level, ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if err, ok := a.Value.Any().(error); ok {
			return slog.String("error", kind(err))
		}
		if !slices.Contains(told, a.Key) {
			return slog.Attr{}
		}
		return a
	}}))
}

func kind(err error) string {
	var n net.Error
	switch {
	case errors.Is(err, jsonld.ErrDisallowed):
		return "not allowed by the site"
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &n) && n.Timeout():
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, provider.ErrRateLimited):
		return "rate limited"
	case errors.Is(err, provider.ErrNotFound):
		return "not found"
	case n != nil:
		return "network"
	case errors.Is(err, provider.ErrUnavailable):
		return "unavailable"
	}
	return fmt.Sprintf("%T", err)
}
