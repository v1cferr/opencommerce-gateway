// Package bench is CommerceBench-BR: shopping requests with a known answer,
// and what the gateway makes of them. It runs the gateway's own use cases,
// built by internal/app, against one of three worlds: invented stores,
// recorded pages of real ones, or the stores themselves.
package bench

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
	"go.yaml.in/yaml/v3"

	commercebench "github.com/v1cferr/opencommerce-gateway/benchmarks/commercebench-br"
	"github.com/v1cferr/opencommerce-gateway/internal/config"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// Case is one real need of a person, how to ask the gateway for it, and how to
// tell whether it was met. The format is in
// benchmarks/commercebench-br/schema.
type Case struct {
	SchemaVersion string `json:"schema_version"`
	ID            string `json:"id"`
	// Version goes up when the right answers change.
	Version  int    `json:"version"`
	Status   string `json:"status"` // "ready" or "backlog"
	Domain   string `json:"domain"`
	Category string `json:"category"`
	// Split says what the case may be used for: see the format.
	Split   string `json:"split,omitempty"`
	Title   string `json:"title"`
	Request string `json:"request"` // in the words of the person
	// OpenQuestions keep a backlog case from being ready.
	OpenQuestions []string `json:"open_questions,omitempty"`
	// Assumptions stand for what the person has not said.
	Assumptions []string    `json:"assumptions,omitempty"`
	Acceptance  []Criterion `json:"acceptance,omitempty"`
	// Queries are ways to ask the gateway for it. The first is the one whose
	// pick the scenarios judge.
	Queries []Query            `json:"queries,omitempty"`
	Watch   service.WatchInput `json:"watch,omitzero"`
	// Basket is a list to buy together, in the place of Queries.
	Basket *service.BasketInput `json:"basket,omitempty"`
	// Given are pages that somebody pointed to. The gateway did not find them,
	// and reading them says nothing about its search.
	Given     []string   `json:"given,omitempty"`
	Scenarios []Scenario `json:"scenarios,omitempty"`
}

// Stricter is the split that allows less. What was kept from a case is not
// freer to use than the case, nor the other way around.
func Stricter(a, b string) string {
	order := []string{Development, Validation, HeldOut}
	if slices.Index(order, a) > slices.Index(order, b) {
		return a
	}
	return b
}

// Splits of the cases.
const (
	Development = "development"
	Validation  = "validation"
	HeldOut     = "held_out"
)

// Ready says whether the case can be run.
func (c Case) Ready() bool { return c.Status == "ready" }

// Criterion is one condition for the need to be met. Scenarios prove it, or
// it needs real stores or a person.
type Criterion struct {
	ID        string   `json:"id"`
	Text      string   `json:"text"`
	Scenarios []string `json:"scenarios,omitempty"`
	Needs     string   `json:"needs,omitempty"`
}

// CriterionState is what a run says about a criterion: "met", "not met",
// "not measured", "needs live" or "needs human".
type CriterionState struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	State string `json:"state"`
}

func (c Case) criteria(vs []Verdict) []CriterionState {
	var out []CriterionState
	for _, a := range c.Acceptance {
		s := CriterionState{ID: a.ID, Text: a.Text, State: "met"}
		if a.Needs != "" {
			s.State = "needs " + a.Needs
		}
		for _, name := range a.Scenarios {
			ran := false
			for _, v := range vs {
				if v.Scenario == name {
					ran = true
					if !v.Pass {
						s.State = "not met"
					}
				}
			}
			if !ran && s.State == "met" {
				s.State = "not measured"
			}
		}
		out = append(out, s)
	}
	return out
}

// Query is one way to ask for the product.
type Query struct {
	Name string `json:"name"`
	service.RecommendInput
}

// Scenario is a market that changes, a day per step, while a watch runs.
type Scenario struct {
	Name string `json:"name"`
	// RegressionOf is the real mistake that this scenario repeats.
	RegressionOf string `json:"regression_of,omitempty"`
	// MaxMarkets replaces the one of the basket.
	MaxMarkets int    `json:"max_markets,omitempty"`
	Steps      []Step `json:"steps"`
}

// Step is the market on one day and the right answer to it.
type Step struct {
	Offers []Offer  `json:"offers"`
	Down   []string `json:"down,omitempty"` // stores that do not answer
	// Pick is the page to recommend; empty when nothing should be.
	Pick string `json:"pick,omitempty"`
	// SoldOut are the pages to show as sold out, whatever the way to ask.
	SoldOut []string `json:"sold_out,omitempty"`
	// Alerts are the ones to raise on this day.
	Alerts []monitor.AlertKind `json:"alerts,omitempty"`
	// Terms and Plan are of a basket. NoPlan says instead why there should be
	// none, for each market that is compared.
	Terms  map[string]Terms    `json:"terms,omitempty"`
	Plan   *Plan               `json:"plan,omitempty"`
	NoPlan map[string][]string `json:"no_plan,omitempty"`
}

// format is the schema of the cases, ready to validate with.
var format = sync.OnceValues(func() (*jsonschema.Resolved, error) {
	var s jsonschema.Schema
	if err := json.Unmarshal(commercebench.CaseV1, &s); err != nil {
		return nil, fmt.Errorf("bench: the schema of the cases: %w", err)
	}
	return s.Resolve(nil)
})

// Load reads a case and checks it against the format. A misspelled
// expectation would be one that never fails, so anything unknown is an error.
func Load(path string) (Case, error) {
	c, err := load(path)
	if err != nil {
		return c, fmt.Errorf("bench: %s: %w", path, err)
	}
	return c, nil
}

func load(path string) (c Case, err error) {
	if err := decode(path, format, &c); err != nil {
		return c, err
	}
	if want := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)); c.ID != want {
		return c, fmt.Errorf("the id is %s: it must be the name of the file", c.ID)
	}
	return c, c.check()
}

// decode reads the one document of a YAML file into v, after checking it
// against a schema.
func decode(path string, format func() (*jsonschema.Resolved, error), v any) error {
	b, err := os.ReadFile(path) //nolint:gosec // G304: the operator chooses the file.
	if err != nil {
		return err
	}
	d := yaml.NewDecoder(bytes.NewReader(b))
	var doc map[string]any
	if err := d.Decode(&doc); err != nil {
		return err
	}
	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("one file has one document")
	}
	// Through JSON, the schema and the types see the same values.
	b, err = json.Marshal(doc)
	if err != nil {
		return err
	}
	var plain any
	if err := json.Unmarshal(b, &plain); err != nil {
		return err
	}
	schema, err := format()
	if err != nil {
		return err
	}
	if err := schema.Validate(plain); err != nil {
		return err
	}
	j := json.NewDecoder(bytes.NewReader(b))
	j.DisallowUnknownFields()
	return j.Decode(v)
}

var alertKinds = []monitor.AlertKind{monitor.AlertBelowTarget, monitor.AlertItemBelowTarget, monitor.AlertPriceDrop, monitor.AlertBackInStock}

// check finds what the schema cannot.
func (c Case) check() error {
	names := map[string]bool{} // and whether a criterion needs it
	for _, s := range c.Scenarios {
		if _, twice := names[s.Name]; twice {
			return fmt.Errorf("two scenarios are called %q", s.Name)
		}
		names[s.Name] = false
		if err := c.checkBasket(s); err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}
		for _, st := range s.Steps {
			if st.Pick != "" && !slices.ContainsFunc(st.Offers, func(o Offer) bool {
				t := o.truth()
				return o.Page == st.Pick && t.Match && !t.Hidden && !slices.Contains(st.Down, o.host())
			}) {
				return fmt.Errorf("%s: the pick is not an offer that matches and is on sale", s.Name)
			}
			for _, h := range st.Down {
				if !slices.Contains(s.Hosts(), h) {
					return fmt.Errorf("%s: %s is down, and sells nothing on any day", s.Name, h)
				}
			}
			for _, a := range st.Alerts {
				if !slices.Contains(alertKinds, a) {
					return fmt.Errorf("%s: there is no alert %q", s.Name, a)
				}
			}
		}
	}
	for _, a := range c.Acceptance {
		for _, n := range a.Scenarios {
			if _, ok := names[n]; !ok {
				return fmt.Errorf("criterion %s: there is no scenario %q", a.ID, n)
			}
			names[n] = true
		}
	}
	for n, needed := range names {
		if !needed {
			return fmt.Errorf("no criterion needs the scenario %q", n)
		}
	}
	return nil
}

// LoadAll reads every case of a folder, in the order of their ids.
func LoadAll(dir string) ([]Case, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, fmt.Errorf("bench: %w", err)
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("bench: there are no cases in %s", dir)
	}
	out := make([]Case, 0, len(paths))
	for _, p := range paths { // sorted, and named like their ids
		c, err := Load(p)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// SetCEP replaces the public CEP of the case with another.
func (c *Case) SetCEP(cep string) {
	c.Queries = slices.Clone(c.Queries)
	for i := range c.Queries {
		if c.Queries[i].CEP != "" {
			c.Queries[i].CEP = cep
		}
	}
	if c.Basket != nil && c.Basket.CEP != "" {
		b := *c.Basket
		b.CEP = cep
		c.Basket = &b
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
