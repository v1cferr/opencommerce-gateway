// Package bench is CommerceBench-BR: shopping requests with a known answer,
// and what the gateway makes of them. It runs the gateway's own use cases,
// built by internal/app, against one of three worlds: invented stores,
// recorded pages of real ones, or the stores themselves.
package bench

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/config"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// Case is one shopping request.
type Case struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Request string `json:"request"` // in the words of the person
	// Queries are ways to ask the gateway for it. The first is the one whose
	// pick the scenarios judge.
	Queries []Query            `json:"queries"`
	Watch   service.WatchInput `json:"watch"`
	// Given are pages that somebody pointed to. The gateway did not find them,
	// and reading them says nothing about its search.
	Given     []string   `json:"given,omitempty"`
	Scenarios []Scenario `json:"scenarios"`
}

// Query is one way to ask for the product.
type Query struct {
	Name string `json:"name"`
	service.RecommendInput
}

// Scenario is a market that changes, a day per step, while a watch runs.
type Scenario struct {
	Name  string `json:"name"`
	Steps []Step `json:"steps"`
}

// Step is the market on one day and the right answer to it.
type Step struct {
	Offers []Offer  `json:"offers"`
	Down   []string `json:"down,omitempty"` // stores that do not answer
	// Pick is the page to recommend; empty when nothing should be.
	Pick string `json:"pick,omitempty"`
	// Alerts are the ones to raise on this day.
	Alerts []monitor.AlertKind `json:"alerts,omitempty"`
}

var caseID = regexp.MustCompile(`^[A-Z0-9]+(-[A-Z0-9]+)+$`)

// Load reads a case. Unknown fields are errors: a misspelled expectation
// would be one that never fails.
func Load(path string) (Case, error) {
	var c Case
	b, err := os.ReadFile(path) //nolint:gosec // G304: the operator chooses the case.
	if err != nil {
		return c, fmt.Errorf("bench: %w", err)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return c, fmt.Errorf("bench: %s: %w", path, err)
	}
	if !caseID.MatchString(c.ID) || c.Request == "" || len(c.Queries) == 0 {
		return c, fmt.Errorf("bench: %s: a case needs an id, a request and a query", path)
	}
	for _, s := range c.Scenarios {
		if s.Name == "" || len(s.Steps) == 0 {
			return c, fmt.Errorf("bench: %s: a scenario needs a name and a step", path)
		}
		for _, st := range s.Steps {
			if st.Pick != "" && !slices.ContainsFunc(st.Offers, func(o Offer) bool { return o.Page == st.Pick && o.Match }) {
				return c, fmt.Errorf("bench: %s: %s: the pick is not an offer that matches", path, s.Name)
			}
			for _, o := range st.Offers {
				for _, m := range []*string{&o.Price, o.Shipping} {
					if m == nil {
						continue
					}
					if _, err := commerce.Parse(*m, commerce.BRL); err != nil {
						return c, fmt.Errorf("bench: %s: %s: %q is not a price", path, s.Name, *m)
					}
				}
			}
		}
	}
	return c, nil
}

// SetCEP replaces the public CEP of the case with another.
func (c *Case) SetCEP(cep string) {
	c.Queries = slices.Clone(c.Queries)
	for i := range c.Queries {
		if c.Queries[i].CEP != "" {
			c.Queries[i].CEP = cep
		}
	}
	if c.Watch.CEP != "" {
		c.Watch.CEP = cep
	}
}

// Hosts lists the stores of a scenario.
func (s Scenario) Hosts() []string {
	var out []string
	for _, st := range s.Steps {
		for _, o := range st.Offers {
			if h := o.host(); !slices.Contains(out, h) {
				out = append(out, h)
			}
		}
	}
	return out
}

// Config is a gateway that discovers products in hosts and has no credentials.
// Stores redirect between their address with and without "www.".
func Config(hosts []string, dir string) config.Config {
	domains := make([]string, len(hosts))
	for i, h := range hosts {
		domains[i] = strings.TrimPrefix(h, "www.")
	}
	return config.Config{EgressAllowedDomains: domains, DiscoveryStores: hosts, DiscoveryDir: dir, Country: "BR", Locale: "pt-BR"}
}
