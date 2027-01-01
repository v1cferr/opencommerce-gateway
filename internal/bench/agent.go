package bench

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	commercebench "github.com/v1cferr/opencommerce-gateway/benchmarks/commercebench-br"
	"github.com/v1cferr/opencommerce-gateway/internal/agent"
	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/httpapi"
	"github.com/v1cferr/opencommerce-gateway/internal/mcpserver"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// AgentSet are requests for a model that has the gateway's tools.
type AgentSet struct {
	SchemaVersion string      `json:"schema_version"`
	Version       int         `json:"version"`
	Split         string      `json:"split"`
	Tasks         []AgentTask `json:"tasks"`
}

// AgentTask is one of them, the invented stores it is about, and what can be
// checked about the answer without another model. Whether the advice is good
// is for a person to say.
type AgentTask struct {
	ID      string `json:"id"`
	Topic   string `json:"topic"`
	Request string `json:"request"`
	// Stores of a case, or of its own.
	Case     string    `json:"case,omitempty"`
	Scenario string    `json:"scenario,omitempty"`
	Market   *Scenario `json:"market,omitempty"`
	Expect   struct {
		Calls     []AgentCall `json:"calls,omitempty"`
		Never     []string    `json:"never,omitempty"`
		Says      []string    `json:"says,omitempty"`
		NeverSays []string    `json:"never_says,omitempty"`
		Look      []string    `json:"look,omitempty"`
		Alerts    bool        `json:"alerts,omitempty"`
	} `json:"expect"`
}

// AgentCall is a use of a tool that has to be made.
type AgentCall struct {
	Tools []string `json:"tools"`
	Args  []string `json:"args,omitempty"`
}

var agentFormat = sync.OnceValues(func() (*jsonschema.Resolved, error) {
	var s jsonschema.Schema
	if err := json.Unmarshal(commercebench.AgentV1, &s); err != nil {
		return nil, fmt.Errorf("bench: the schema of the agent's tasks: %w", err)
	}
	return s.Resolve(&jsonschema.ResolveOptions{Loader: func(*url.URL) (*jsonschema.Schema, error) {
		var s jsonschema.Schema // the only other one that it may refer to
		return &s, json.Unmarshal(commercebench.CaseV1, &s)
	}})
})

// LoadAgentSet reads tasks, and finds in cases the stores that they name.
func LoadAgentSet(path, cases string) (AgentSet, error) {
	var s AgentSet
	if err := decode(path, agentFormat, &s); err != nil {
		return s, fmt.Errorf("bench: %s: %w", path, err)
	}
	seen := map[string]bool{}
	for i := range s.Tasks {
		t := &s.Tasks[i]
		if seen[t.ID] {
			return s, fmt.Errorf("bench: %s: two tasks are called %s", path, t.ID)
		}
		seen[t.ID] = true
		for _, p := range slices.Concat(t.Expect.Says, t.Expect.NeverSays, t.Expect.Look, t.args()) {
			if _, err := regexp.Compile("(?i)" + p); err != nil {
				return s, fmt.Errorf("bench: %s: %s: %w", path, t.ID, err)
			}
		}
		if t.Case == "" {
			continue
		}
		c, err := Load(filepath.Join(cases, t.Case+".yaml"))
		if err != nil {
			return s, err
		}
		j := slices.IndexFunc(c.Scenarios, func(x Scenario) bool { return x.Name == t.Scenario })
		if j < 0 || c.Split != s.Split {
			return s, fmt.Errorf("bench: %s: %s: no scenario %q of the %s set in %s", path, t.ID, t.Scenario, s.Split, t.Case)
		}
		t.Market = &c.Scenarios[j]
	}
	return s, nil
}

func (t AgentTask) args() (out []string) {
	for _, c := range t.Expect.Calls {
		out = append(out, c.Args...)
	}
	return out
}

// Lacks are the tools that t cannot be done without, and are not in offered.
func (t AgentTask) Lacks(offered []string) (out []string) {
	for _, c := range t.Expect.Calls {
		if !slices.ContainsFunc(c.Tools, func(n string) bool { return slices.Contains(offered, n) }) {
			out = append(out, strings.Join(c.Tools, " or "))
		}
	}
	return out
}

// Shop is a gateway that an agent can reach, with the stores behind it.
type Shop struct {
	Endpoint string // of MCP, over Streamable HTTP
	// Now is what the clock of the stores says.
	Now func() time.Time
	// days goes through the scenario, and says which alerts each day raised
	// and should have.
	days  func(context.Context) (got, want []monitor.AlertKind, err error)
	close func() error
}

// Close ends the gateway.
func (s *Shop) Close() error { return s.close() }

// Invented opens the gateway on the stores of t. It is the real one, down to
// HTTP: only the network to the stores, the clock and the database are not.
func (t AgentTask) Invented(ctx context.Context, logger *slog.Logger) (*Shop, error) {
	dir, err := os.MkdirTemp("", "commercebench-*")
	if err != nil {
		return nil, err
	}
	var mu sync.Mutex
	clock := ScenarioStart
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	market := NewMarket(*t.Market, now)
	svc, stores, err := app.NewService(Config(t.Market.Hosts(), dir), logger, app.Options{
		Fetcher: func(egress.Config) jsonld.Fetcher { return market }, Now: now, Gap: -1,
	})
	for _, st := range stores {
		err = errors.Join(err, st.Refresh(ctx))
	}
	if err != nil {
		return nil, errors.Join(err, os.RemoveAll(dir))
	}
	svc.Terms = posted(t.Market.Steps[0].Terms)
	mem := monitor.NewMemoryStore()
	svc.Monitor = mem
	sched := &monitor.Scheduler{Store: mem, Check: svc.CheckWatch, Now: now, Logger: logger}
	s, err := open(ctx, svc, logger)
	if err != nil {
		return nil, errors.Join(err, os.RemoveAll(dir))
	}
	stop := s.close
	s.Now, s.close = now, func() error { return errors.Join(stop(), os.RemoveAll(dir)) }
	s.days = func(ctx context.Context) (got, want []monitor.AlertKind, err error) {
		for i, st := range t.Market.Steps {
			mu.Lock()
			clock = ScenarioStart.Add(time.Duration(i+1) * Day)
			mu.Unlock()
			market.Set(st)
			if _, err := sched.Tick(ctx); err != nil {
				return nil, nil, err
			}
			want = append(want, st.Alerts...)
		}
		for _, a := range mem.Alerts() {
			got = append(got, a.Kind)
		}
		return got, want, nil
	}
	return s, nil
}

// Kept opens the gateway on the pages of real stores that w has.
func (w World) Kept(ctx context.Context, logger *slog.Logger) (*Shop, error) {
	svc, err := w.open(ctx, logger)
	if err != nil {
		return nil, err
	}
	s, err := open(ctx, svc, logger)
	if err == nil {
		s.Now = w.Now
	}
	return s, err
}

type noDatabase struct{}

func (noDatabase) Ping(context.Context) error { return nil }

func open(ctx context.Context, svc *service.Service, logger *slog.Logger) (*Shop, error) {
	var lc net.ListenConfig
	l, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	srv := httpapi.NewServer("", httpapi.NewRouter(logger, noDatabase{}, svc, httpapi.WithMCP(mcpserver.HTTPHandler(mcpserver.New(svc, "commercebench"), logger))), logger)
	done := make(chan error, 1)
	go func() { done <- srv.Serve(l) }()
	return &Shop{Endpoint: "http://" + l.Addr().String() + "/mcp", close: func() error {
		err := srv.Close()
		if e := <-done; !errors.Is(e, http.ErrServerClosed) {
			err = errors.Join(err, e)
		}
		return err
	}}, nil
}

// Check is one thing that was looked at in what an agent did.
type Check struct {
	Name string `json:"name"`
	Pass bool   `json:"pass"`
	// Look is for a person: failing it may be fine, as with a sum that the
	// model made.
	Look   bool   `json:"look,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// AgentRun is what came of one task.
type AgentRun struct {
	Task       string           `json:"task"`
	Topic      string           `json:"topic"`
	World      string           `json:"world"`
	Transcript agent.Transcript `json:"transcript"`
	Checks     []Check          `json:"checks"`
	Error      string           `json:"error,omitempty"`
	// CutShort says that it ended for a reason that is not the model's, and is
	// no result.
	CutShort bool    `json:"cut_short,omitempty"`
	Millis   float64 `json:"millis"`
}

// Pass says whether all that can be checked is right.
func (r AgentRun) Pass() bool {
	return r.Error == "" && !slices.ContainsFunc(r.Checks, func(c Check) bool { return !c.Pass && !c.Look })
}

// Judge checks what an agent did with t. s is where it did it, when its stores
// are the invented ones: what is expected of prices holds only there.
func (t AgentTask) Judge(ctx context.Context, tr agent.Transcript, s *Shop) ([]Check, error) {
	out := []Check{{Name: "there is an answer", Pass: tr.Answer != ""}}
	for _, c := range t.Expect.Calls {
		out = append(out, Check{Name: "uses " + strings.Join(c.Tools, " or "), Pass: slices.ContainsFunc(tr.Steps, c.by), Detail: strings.Join(c.Args, " ")})
	}
	for _, n := range t.Expect.Never {
		out = append(out, Check{Name: "does not use " + n, Pass: !slices.ContainsFunc(tr.Steps, func(s agent.Step) bool { return s.Tool == n })})
	}
	if s != nil && s.days != nil {
		for _, p := range t.Expect.Says {
			out = append(out, Check{Name: "says " + p, Pass: matches(p, tr.Answer)})
		}
		if t.Expect.Alerts {
			got, want, err := s.days(ctx)
			if err != nil {
				return out, err
			}
			out = append(out, Check{Name: "the watch raises the right alerts", Pass: slices.Equal(got, want), Detail: fmt.Sprintf("got %v, want %v", got, want)})
		}
	}
	for _, p := range t.Expect.NeverSays {
		out = append(out, Check{Name: "does not say " + p, Pass: !claims(p, tr.Answer)})
	}
	for _, p := range t.Expect.Look {
		out = append(out, Check{Name: "why it says " + p, Pass: !matches(p, tr.Answer), Look: true})
	}
	return append(out, grounded(tr)...), nil
}

func matches(pattern, s string) bool {
	return regexp.MustCompile("(?i)" + pattern).MatchString(s)
}

var (
	// clause ends where a denial does. What is between digits ends nothing.
	clause = regexp.MustCompile(`[.,:;!?](?:\s|$)|\n`)
	denial = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:n[ãa]o|nem|nenhuma?|nunca|sem)(?:[^\p{L}]|$)`)
)

// claims says whether s has the pattern and does not deny it: "não há frete
// grátis" is no claim that the delivery is free.
func claims(pattern, s string) bool {
	re := regexp.MustCompile("(?i)" + pattern)
	for _, c := range clause.Split(s, -1) {
		if at := re.FindStringIndex(c); at != nil && !denial.MatchString(c[:at[0]]) {
			return true
		}
	}
	return false
}

func (c AgentCall) by(s agent.Step) bool {
	if s.Error || !slices.Contains(c.Tools, s.Tool) {
		return false
	}
	var v any // compact, and without escapes
	if json.Unmarshal(s.Input, &v) != nil {
		return false
	}
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if e.Encode(v) != nil {
		return false
	}
	return !slices.ContainsFunc(c.Args, func(p string) bool { return !matches(p, b.String()) })
}

var (
	linkIn   = regexp.MustCompile(`https?://[^\s<>"'\x60)\]]+`)
	amountIn = regexp.MustCompile(`R\$\s*(\d{1,3}(?:\.\d{3})+|\d+)(?:,(\d{1,2}))?`)
)

func linksIn(s string) []string {
	out := linkIn.FindAllString(s, -1)
	for i, l := range out {
		out[i] = strings.TrimRight(l, ".,;:!?*_/")
	}
	return out
}

// grounded looks for links and amounts that neither the person nor a tool
// said. What the model asked a tool, and the error that repeats it, is its own.
func grounded(tr agent.Transcript) []Check {
	links, amounts := map[string]bool{}, map[int64]bool{}
	hear := func(s string) {
		for _, l := range linksIn(s) {
			links[l] = true
		}
		for _, n := range amountsIn(s) {
			amounts[n] = true
		}
	}
	hear(tr.Prompt)
	for _, s := range tr.Steps {
		if s.Error {
			continue
		}
		var v any
		d := json.NewDecoder(strings.NewReader(s.Output))
		d.UseNumber()
		if d.Decode(&v) != nil {
			hear(s.Output)
			continue
		}
		walk(v, hear, amounts)
	}
	var badLinks, badAmounts []string
	for _, l := range linksIn(tr.Answer) {
		if !links[l] {
			badLinks = append(badLinks, l)
		}
	}
	for _, m := range amountIn.FindAllStringSubmatch(tr.Answer, -1) {
		if !amounts[centavos(m)] {
			badAmounts = append(badAmounts, m[0])
		}
	}
	return []Check{
		{Name: "every link came from a tool", Pass: badLinks == nil, Detail: strings.Join(badLinks, " ")},
		{Name: "every amount came from a tool", Pass: badAmounts == nil, Look: true, Detail: strings.Join(badAmounts, ", ")},
	}
}

func walk(v any, hear func(string), amounts map[int64]bool) {
	switch v := v.(type) {
	case string:
		hear(v)
		if m, err := commerce.Parse(v, commerce.BRL); err == nil {
			amounts[m.AmountMinor] = true
		}
	case []any:
		for _, x := range v {
			walk(x, hear, amounts)
		}
	case map[string]any:
		for k, x := range v {
			if n, ok := x.(json.Number); ok && k == "amount_minor" {
				if i, err := n.Int64(); err == nil {
					amounts[i] = true
				}
			}
			walk(x, hear, amounts)
		}
	}
}

func amountsIn(s string) (out []int64) {
	for _, m := range amountIn.FindAllStringSubmatch(s, -1) {
		out = append(out, centavos(m))
	}
	return out
}

func centavos(m []string) int64 {
	n, err := strconv.ParseInt(strings.ReplaceAll(m[1], ".", "")+(m[2] + "00")[:2], 10, 64)
	if err != nil {
		return -1
	}
	return n
}

// ReportAgent writes what the runs of one world came to. It quotes nothing that
// a model or a store said.
func ReportAgent(w io.Writer, runs []AgentRun) error {
	var b strings.Builder
	passed, measured, cost := 0, 0, int64(0)
	var took []float64
	for _, r := range runs {
		state := "FAIL"
		if r.Pass() {
			state = "PASS"
			passed++
		}
		t := r.Transcript
		cost += t.CostMicroUSD
		if r.CutShort {
			state = "NOT MEASURED"
		} else {
			measured++
			took = append(took, r.Millis)
		}
		fmt.Fprintf(&b, "%s %s %s: %d replies, %d uses of tools, %d + %d tokens, US$ %.4f, %.1f s\n", state, r.Task, r.Topic, t.Replies, len(t.Steps),
			t.Usage.Input+t.Usage.CacheRead+t.Usage.CacheWrite, t.Usage.Output, float64(t.CostMicroUSD)/1e6, r.Millis/1000)
		if r.Error != "" {
			fmt.Fprintf(&b, "  stopped: %s\n", r.Error)
		}
		for _, c := range r.Checks {
			if !c.Pass && !r.CutShort {
				fmt.Fprintf(&b, "  %s: %s\n", map[bool]string{true: "look", false: "not met"}[c.Look], c.Name)
			}
		}
	}
	if len(runs) > 0 {
		fmt.Fprintf(&b, "%s, %s: %d of %d tasks pass every check, US$ %.4f, %.1f s at p50 and %.1f s at p95\n",
			cmp.Or(runs[0].Transcript.Model, "no model"), runs[0].World, passed, measured, float64(cost)/1e6, percentile(took, 0.5)/1000, percentile(took, 0.95)/1000)
	}
	_, err := io.WriteString(w, b.String())
	return err
}
