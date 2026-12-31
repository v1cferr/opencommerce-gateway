package service

import (
	"context"
	"errors"
	"net/http"

	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/melhorenvio"
)

// Describe classifies an operation error for any adapter. The status uses
// HTTP semantics as a shared vocabulary (MCP reports it in the message).
// Input and configuration errors carry our own text; everything else gets
// a fixed message, never a third party's response or an internal detail.
func Describe(err error) (status int, message string) {
	switch {
	case errors.Is(err, ErrInvalidInput):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, ErrDisabled):
		return http.StatusNotImplemented, err.Error()
	case errors.Is(err, egress.ErrBlocked):
		return http.StatusUnprocessableEntity, "url is not on the egress allowlist or resolves to a disallowed address"
	case errors.Is(err, jsonld.ErrDisallowed):
		return http.StatusUnprocessableEntity, "the site does not allow automated or AI-agent access to this page"
	case errors.Is(err, jsonld.ErrRedirectedAway):
		return http.StatusUnprocessableEntity, "the site redirected away from the product page; it may require a human check or login"
	case errors.Is(err, jsonld.ErrNoProductData):
		return http.StatusUnprocessableEntity, "the page has no machine-readable product data (JSON-LD, microdata or OpenGraph)"
	case errors.Is(err, jsonld.ErrAmbiguous):
		return http.StatusUnprocessableEntity, "the page describes several products and the URL does not identify one"
	case errors.Is(err, melhorenvio.ErrRejected):
		return http.StatusUnprocessableEntity, "the carrier rejected the request"
	case errors.Is(err, provider.ErrNotFound):
		return http.StatusNotFound, "not found"
	case errors.Is(err, provider.ErrRateLimited):
		return http.StatusTooManyRequests, "provider rate limit reached; try again later"
	case errors.Is(err, provider.ErrUnavailable), errors.Is(err, context.DeadlineExceeded):
		return http.StatusBadGateway, "provider unavailable"
	}
	return http.StatusInternalServerError, "internal error"
}
