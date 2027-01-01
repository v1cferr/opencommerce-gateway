// Package melhorenvio estimates delivery cost and time through the official
// Melhor Envio API (https://docs.melhorenvio.com.br). Its quotes are what a
// shipper would pay Melhor Envio's carriers, not the merchant's own freight,
// so every value is reported as inferred, never verified.
package melhorenvio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// ID is the provider ID.
const ID = "melhorenvio"

// Hosts documented by Melhor Envio.
const (
	ProductionURL = "https://melhorenvio.com.br"
	SandboxURL    = "https://sandbox.melhorenvio.com.br"
)

// RatePerMinute is the documented limit of requests for one account.
const RatePerMinute = 250

const (
	calculatePath = "/api/v2/me/shipment/calculate"
	maxBody       = 1 << 20
)

// ErrRejected means the API refused the request as invalid (HTTP 422).
var ErrRejected = errors.New("melhorenvio: request rejected")

// Client implements provider.ShippingQuoter.
type Client struct {
	baseURL   string
	token     string
	userAgent string
	http      *http.Client
	now       func() time.Time
}

// New returns a client for baseURL (ProductionURL or SandboxURL). The API
// requires a User-Agent naming the application and a contact e-mail; it is
// configuration, never hard-coded.
func New(baseURL, token, userAgent string) *Client {
	return &Client{
		baseURL: strings.TrimSuffix(baseURL, "/"), token: token, userAgent: userAgent,
		now: time.Now,
		http: &http.Client{
			Timeout: 10 * time.Second,
			// Never repeat the token or the CEPs to a redirect target.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Info describes the provider.
func (c *Client) Info() provider.Info {
	return provider.Info{
		ID: ID, Name: "Melhor Envio shipping estimate", Kind: provider.KindOfficialAPI,
		TermsURL: "https://docs.melhorenvio.com.br/",
	}
}

// --- wire types, as documented for POST /api/v2/me/shipment/calculate ---

type calcRequest struct {
	From     postal        `json:"from"`
	To       postal        `json:"to"`
	Products []calcProduct `json:"products"`
}

type postal struct {
	PostalCode string `json:"postal_code"`
}

type calcProduct struct {
	ID             string      `json:"id"`
	Width          int         `json:"width"`  // cm
	Height         int         `json:"height"` // cm
	Length         int         `json:"length"` // cm
	Weight         json.Number `json:"weight"` // kg
	InsuranceValue json.Number `json:"insurance_value"`
	Quantity       int         `json:"quantity"`
}

type dayRange struct {
	Min *int `json:"min"`
	Max *int `json:"max"`
}

type service struct {
	ID                  int       `json:"id"`
	Name                string    `json:"name"`
	Price               string    `json:"price"`
	CustomPrice         string    `json:"custom_price"`
	DeliveryRange       *dayRange `json:"delivery_range"`
	CustomDeliveryRange *dayRange `json:"custom_delivery_range"`
	Error               string    `json:"error"`
	Company             struct {
		Name string `json:"name"`
	} `json:"company"`
}

// QuoteShipping prices one parcel from req.Origin to req.Destination.
// Services the API cannot quote (no price, or an error) are left out.
func (c *Client) QuoteShipping(ctx context.Context, req provider.ShippingRequest) ([]commerce.ShippingQuote, []commerce.Evidence, error) {
	if err := req.Validate(); err != nil {
		return nil, nil, err
	}
	p := req.Parcel
	body, err := json.Marshal(calcRequest{
		From: postal{string(req.Origin)}, To: postal{string(req.Destination)},
		Products: []calcProduct{{
			ID: "parcel", Width: p.WidthCM, Height: p.HeightCM, Length: p.LengthCM,
			Weight:         json.Number(decimal(int64(p.WeightGrams), 3)),
			InsuranceValue: json.Number(decimal(p.DeclaredValue.AmountMinor, 2)),
			Quantity:       1,
		}},
	})
	if err != nil {
		return nil, nil, err
	}
	endpoint := c.baseURL + calculatePath
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	hr.Header.Set("Accept", "application/json")
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Authorization", "Bearer "+c.token)
	hr.Header.Set("User-Agent", c.userAgent)
	resp, err := c.http.Do(hr)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", provider.ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", provider.ErrUnavailable, err)
	}
	if err := statusErr(resp.StatusCode); err != nil {
		return nil, nil, err
	}
	var services []service
	if err := json.Unmarshal(raw, &services); err != nil {
		return nil, nil, fmt.Errorf("melhorenvio: unexpected response: %w", err)
	}

	ev := commerce.Evidence{
		ID: "ev-melhorenvio", ProviderID: ID, SourceURL: endpoint,
		RetrievedAt: c.now().UTC(), Method: commerce.MethodOfficialAPI,
	}
	var quotes []commerce.ShippingQuote
	for _, s := range services {
		if s.Error != "" {
			continue
		}
		// The docs ask integrations to prefer the custom_* values, which
		// include the account's own fees and discounts.
		cost, err := commerce.Parse(firstNonEmpty(s.CustomPrice, s.Price), commerce.BRL)
		if err != nil {
			continue
		}
		q := commerce.ShippingQuote{
			DestinationCEP: req.Destination,
			Service:        strings.TrimSpace(s.Company.Name + " " + s.Name),
			Cost:           commerce.Known(commerce.StatusInferred, cost, ev.ID),
			DeliveryDays:   commerce.Unknown[commerce.DayRange](),
		}
		if r := firstRange(s.CustomDeliveryRange, s.DeliveryRange); r != nil {
			q.DeliveryDays = commerce.Known(commerce.StatusInferred, *r, ev.ID)
		}
		quotes = append(quotes, q)
	}
	if len(quotes) == 0 {
		return nil, nil, provider.ErrNotFound
	}
	return quotes, []commerce.Evidence{ev}, nil
}

func statusErr(code int) error {
	switch {
	case code == http.StatusOK:
		return nil
	case code == http.StatusUnprocessableEntity:
		// The body echoes the CEPs, which are personal data: not repeated.
		return ErrRejected
	case code == http.StatusTooManyRequests:
		return provider.ErrRateLimited
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return fmt.Errorf("%w: token rejected or missing scope (HTTP %d)", provider.ErrUnavailable, code)
	case code >= 500:
		return fmt.Errorf("%w: HTTP %d", provider.ErrUnavailable, code)
	}
	return fmt.Errorf("melhorenvio: unexpected HTTP %d", code)
}

// decimal renders v / 10^scale without floating point, e.g. (400, 3) -> "0.400".
func decimal(v int64, scale int) string {
	div := int64(1)
	for range scale {
		div *= 10
	}
	return fmt.Sprintf("%d.%0*d", v/div, scale, v%div)
}

func firstRange(rs ...*dayRange) *commerce.DayRange {
	for _, r := range rs {
		if r != nil && r.Min != nil && r.Max != nil && *r.Min >= 0 && *r.Max >= *r.Min {
			return &commerce.DayRange{Min: *r.Min, Max: *r.Max}
		}
	}
	return nil
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			return strings.TrimSpace(x)
		}
	}
	return ""
}
