package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/v1cferr/opencommerce-gateway/internal/agent"
	"github.com/v1cferr/opencommerce-gateway/internal/bench"
	"github.com/v1cferr/opencommerce-gateway/internal/capture"
	"github.com/v1cferr/opencommerce-gateway/internal/inference"
	"github.com/v1cferr/opencommerce-gateway/internal/inference/anthropic"
)

const defaultAgentTasks = "benchmarks/commercebench-br/agent/development.yaml"

// Where the stores of a run are. Results of one say nothing about another.
const (
	invented = "invented stores"
	keptOnes = "kept pages"
	running  = "a running gateway"
	local    = "a gateway over stdio"
)

// newTalker makes the model. Tests replace it.
var newTalker = func(keyFile string) (inference.Talker, error) { return anthropic.New(keyFile) }

type agentOptions struct {
	options
	tasks, out, endpoint, tokenFile, command string
	tools                                    bool
	maxReplies, maxResult                    int
	maxTokens                                int64
}

// runAgent gives requests to a model that has the gateway's tools.
func runAgent(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	var o agentOptions
	f := flag.NewFlagSet("agent", flag.ContinueOnError)
	f.SetOutput(stderr)
	f.StringVar(&o.tasks, "tasks", defaultAgentTasks, "file of requests")
	f.StringVar(&o.cases, "cases", defaultCases, "folder of the cases whose stores they use")
	f.StringVar(&o.id, "task", "", "id of one request")
	f.StringVar(&o.out, "out", "", "private folder for what was said: it has text of stores")
	f.StringVar(&o.dir, "dir", "", "answer from the pages of real stores kept in this folder, instead of invented ones")
	f.StringVar(&o.endpoint, "endpoint", "", "use a running gateway, such as http://127.0.0.1:8080/mcp: it asks real stores")
	f.StringVar(&o.tokenFile, "token-file", "", "with -endpoint: file with its token")
	f.StringVar(&o.command, "command", "", `start a gateway and use it over stdio, such as "bin/gateway mcp": it asks real stores`)
	f.BoolVar(&o.tools, "tools", false, "ask no model: only say which tools there are, and the most that a first reply could cost")
	f.IntVar(&o.maxReplies, "max-replies", 12, "end a conversation after this many replies of the model")
	f.IntVar(&o.maxResult, "max-result", 100_000, "the longest answer of a tool that the model gets, in bytes")
	f.Int64Var(&o.maxTokens, "max-tokens", 8_000, "the longest reply of the model")
	o.modelFlags(f)
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() > 0 {
		return fmt.Errorf("%q was not understood", f.Arg(0))
	}
	set, err := bench.LoadAgentSet(o.tasks, o.cases)
	if err != nil {
		return err
	}
	tasks := slices.DeleteFunc(set.Tasks, func(t bench.AgentTask) bool { return o.id != "" && t.ID != o.id })
	if len(tasks) == 0 {
		return fmt.Errorf("no request in %s is called %s", o.tasks, o.id)
	}
	world := invented
	for _, x := range []struct{ name, flag string }{{keptOnes, o.dir}, {running, o.endpoint}, {local, o.command}} {
		if x.flag == "" {
			continue
		}
		if world != invented {
			return errors.New("use one of -dir, -endpoint and -command")
		}
		world = x.name
	}
	if o.command != "" && strings.TrimSpace(o.command) == "" {
		return errors.New("-command is empty")
	}
	if world != invented && len(tasks) > 1 && !o.tools {
		return errors.New("with real stores, run one request at a time: -task is needed")
	}
	logger := slog.New(slog.DiscardHandler)
	if o.tools {
		return o.list(ctx, tasks[0], world, stdout, logger)
	}
	if o.out == "" {
		return errors.New("-out is needed: a private folder for what was said")
	}
	talker, run, err := o.talker(getenv)
	if err != nil {
		return err
	}
	if err := capture.Protect(o.out); err != nil {
		return err
	}
	var runs []bench.AgentRun
	for _, t := range tasks {
		r, err := o.one(ctx, t, world, talker, run, logger)
		if r.Task != "" { // it was paid for, whatever came after it
			runs = append(runs, r)
			name := fmt.Sprintf("%s-%s-%s.json", t.ID, strings.ReplaceAll(world, " ", "-"), time.Now().UTC().Format("20060102T150405.000"))
			err = errors.Join(err, save(o.out, name, r))
		}
		if r.CutShort {
			err = errors.Join(err, fmt.Errorf("%s was cut short, and nothing more was asked: %s", t.ID, r.Error))
		}
		if err != nil {
			return errors.Join(bench.ReportAgent(stdout, runs), err)
		}
	}
	return bench.ReportAgent(stdout, runs)
}

// talker is the model behind the budget. There is no answer of it to repeat:
// a conversation has the time and what stores say in it.
func (o agentOptions) talker(getenv func(string) string) (inference.Talker, string, error) {
	most, err := bench.ParseMicroUSD(o.spend)
	if err != nil || most == 0 {
		return nil, "", errors.New("a model costs money: -spend-up-to-usd says how much this run may use. -tools costs nothing")
	}
	day := inference.Ceiling // the ledger has its own
	if o.spendDay != "" {
		if day, err = bench.ParseMicroUSD(o.spendDay); err != nil {
			return nil, "", fmt.Errorf("-day-limit-usd: %w", err)
		}
	}
	key, ledger := getenv("OCG_ANTHROPIC_API_KEY_FILE"), getenv("OCG_INFERENCE_LEDGER")
	if key == "" || !filepath.IsAbs(ledger) {
		return nil, "", errors.New("paid answers need OCG_ANTHROPIC_API_KEY_FILE, and in OCG_INFERENCE_LEDGER the full path of the one file where all spending is written down")
	}
	client, err := newTalker(key)
	if err != nil {
		return nil, "", err
	}
	guard, err := inference.NewTalkGuard(client, ledger, inference.Limits{
		TotalMicroUSD: inference.Ceiling, DayMicroUSD: day, TaskMicroUSD: most, CallsPerTask: o.maxCalls, Concurrent: 1,
	})
	return guard, "commercebench agent " + time.Now().UTC().Format(time.RFC3339Nano), err
}

// connect reaches the gateway of a world as any other client would. shop is
// nil when the gateway is not ours.
func (o agentOptions) connect(ctx context.Context, t bench.AgentTask, world string, logger *slog.Logger) (s *mcp.ClientSession, shop *bench.Shop, done func() error, err error) {
	var tr mcp.Transport
	stop := func() error { return nil }
	switch world {
	case running:
		http := &mcp.StreamableClientTransport{Endpoint: o.endpoint}
		if o.tokenFile != "" {
			b, err := os.ReadFile(o.tokenFile)
			if err != nil {
				return nil, nil, nil, err
			}
			http.HTTPClient = withToken(strings.TrimSpace(string(b)))
		}
		tr = http
	case local:
		words := strings.Fields(o.command)
		tr = &mcp.CommandTransport{Command: exec.CommandContext(ctx, words[0], words[1:]...)} //nolint:gosec // G204: the operator chooses the command.
	case keptOnes:
		k := kept{}
		if err := read(o.dir, "capture.json", &k); err != nil {
			return nil, nil, nil, err
		}
		if k.Split != bench.Development {
			return nil, nil, nil, fmt.Errorf("the pages in %s are of the %s set: these requests are for development", o.dir, k.Split)
		}
		w, _, err := o.replay(&k)
		if err != nil {
			return nil, nil, nil, err
		}
		if shop, err = w.Kept(ctx, logger); err != nil {
			return nil, nil, nil, err
		}
	default:
		if shop, err = t.Invented(ctx, logger); err != nil {
			return nil, nil, nil, err
		}
	}
	if shop != nil {
		tr, stop = &mcp.StreamableClientTransport{Endpoint: shop.Endpoint}, shop.Close
	}
	s, err = mcp.NewClient(&mcp.Implementation{Name: "commercebench-agent", Version: "1"}, nil).Connect(ctx, tr, nil)
	if err != nil {
		return nil, nil, nil, errors.Join(err, stop())
	}
	return s, shop, func() error { return errors.Join(s.Close(), stop()) }, nil
}

type bearer struct {
	token string
	next  *http.Transport
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return b.next.RoundTrip(r)
}

// withToken is a client that never takes the token to another address, nor to
// a proxy.
func withToken(token string) *http.Client {
	next := http.DefaultTransport.(*http.Transport).Clone() //nolint:errcheck,forcetypeassert // nobody replaces it here.
	next.Proxy = nil
	return &http.Client{Transport: bearer{token, next}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (o agentOptions) agent(s *mcp.ClientSession, shop *bench.Shop, t inference.Talker) agent.Agent {
	a := agent.Agent{Session: s, Talker: t, Model: o.model, Effort: o.effort, MaxTokens: o.maxTokens, MaxReplies: o.maxReplies, MaxResult: o.maxResult}
	if shop != nil {
		a.Now = shop.Now
	}
	return a
}

func (o agentOptions) one(ctx context.Context, t bench.AgentTask, world string, talker inference.Talker, run string, logger *slog.Logger) (_ bench.AgentRun, err error) {
	s, shop, done, err := o.connect(ctx, t, world, logger)
	if err != nil {
		return bench.AgentRun{}, err
	}
	defer func() { err = errors.Join(err, done()) }()
	var offered []string
	for tool, err := range s.Tools(ctx, nil) {
		if err != nil {
			return bench.AgentRun{}, err
		}
		offered = append(offered, tool.Name)
	}
	if lacks := t.Lacks(offered); lacks != nil {
		return bench.AgentRun{}, fmt.Errorf("%s needs %s, which %s does not offer: nothing was asked", t.ID, strings.Join(lacks, " and "), world)
	}
	start := time.Now()
	tr, rerr := o.agent(s, shop, talker).Run(ctx, run, t.Request)
	r := bench.AgentRun{Task: t.ID, Topic: t.Topic, World: world, Transcript: tr, Millis: float64(time.Since(start).Microseconds()) / 1000}
	if rerr != nil {
		r.Error, r.CutShort = rerr.Error(), errors.Is(rerr, agent.ErrCutShort)
	}
	r.Checks, err = t.Judge(context.WithoutCancel(ctx), tr, shop) // an end to the run is no end to what it said
	return r, err
}

// asked keeps what a model would be asked, and asks nothing.
type asked struct{ chat inference.Chat }

func (a *asked) Talk(_ context.Context, c inference.Chat) (inference.Reply, error) {
	a.chat = c
	return inference.Reply{Stop: inference.StopEnd, Text: "-"}, nil
}

func (o agentOptions) list(ctx context.Context, t bench.AgentTask, world string, stdout io.Writer, logger *slog.Logger) (err error) {
	s, shop, done, err := o.connect(ctx, t, world, logger)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, done()) }()
	var a asked
	tr, err := o.agent(s, shop, &a).Run(ctx, "", t.Request)
	if err != nil {
		return err
	}
	most, err := inference.MostChat(a.chat)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "%s, %s: %d tools\n  %s\nThe first reply of %s could cost no more than US$ %.4f, which is what the budget would reserve. Nothing was asked.\n",
		cmp.Or(tr.Server, "a server"), world, len(tr.Tools), strings.Join(tr.Tools, "\n  "), o.model, float64(most)/1e6)
	return err
}
