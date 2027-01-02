// Command commercebench runs the cases of CommerceBench-BR.
//
//	commercebench list                          the cases, and what each is for
//	commercebench strategies                    the ways to compare
//	commercebench run                           every ready case, in invented stores, offline
//	commercebench run -case ID                  one of them; or -category C, or -split S
//	commercebench run -mode live -dir D ...     one case in real stores, keeping their pages in D
//	commercebench run -mode replay -dir D       one case in the pages kept in D, offline
//	commercebench run -strategy D               with a model that matches titles, from kept answers
//	commercebench run -strategy D -spend-up-to-usd 2   the same, paying for new answers
//	commercebench compare OLD NEW               two results: versions, or strategies
//	commercebench record -strategy G -dir D     what a person or another system answered
//	commercebench review -dir D                 a blind sheet for a person to fill in
//	commercebench score -dir D                  what the person said
//	commercebench report -dir D                 all of a folder, in Markdown
//	commercebench pilot                         requests that a person judges: see its own help
//	commercebench agent                         requests to a model that has the gateway's tools, over MCP
//	commercebench ledger                        what was paid to models, and out of how much
package main

import (
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/bench"
	"github.com/v1cferr/opencommerce-gateway/internal/capture"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/inference"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
)

const defaultCases = "benchmarks/commercebench-br/cases"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "commercebench:", err)
		os.Exit(1) //nolint:gocritic // exitAfterDefer: nothing is left to stop.
	}
}

type options struct {
	cases                                   string
	id, domain, category, split, status     string
	mode, dir, stores, reason, captureSplit string
	maxRequests                             int
	gap, refresh                            time.Duration
	strategy, result                        string
	humanMinutes                            float64
	interventions                           int
	model, effort, answers, spend, spendDay string
	maxCalls                                int
	ledger                                  string
}

func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("say list, strategies, run, compare, record, review, score, report, ledger, pilot, agent or coverage")
	}
	if args[0] == "pilot" {
		return runPilot(ctx, args[1:], getenv, stdout, stderr)
	}
	if args[0] == "coverage" {
		return runCoverage(ctx, args[1:], stdout, stderr, app.Options{})
	}
	if args[0] == "agent" {
		return runAgent(ctx, args[1:], getenv, stdout, stderr)
	}
	var o options
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	f.SetOutput(stderr)
	if slices.Contains([]string{"list", "run", "record", "report"}, args[0]) {
		f.StringVar(&o.cases, "cases", defaultCases, "folder of the cases")
		f.StringVar(&o.id, "case", "", "id of one case")
	}
	if !slices.Contains([]string{"list", "strategies", "compare", "ledger"}, args[0]) {
		f.StringVar(&o.dir, "dir", "", "folder of the results; with real pages, inside a private place such as data/")
	}
	if args[0] == "list" || args[0] == "run" {
		f.StringVar(&o.domain, "domain", "", "only the cases of this domain")
		f.StringVar(&o.category, "category", "", "only the cases of this category")
		f.StringVar(&o.split, "split", "", "only the cases of this split: development, validation or held_out")
	}
	switch args[0] {
	case "ledger":
		f.StringVar(&o.ledger, "new", "", "start this file, to write all spending down in; it must not exist yet. Without it, show the one in OCG_INFERENCE_LEDGER")
		f.StringVar(&o.spend, "total-limit-usd", "", "with -new: the most to ever spend from it")
		f.StringVar(&o.spendDay, "day-limit-usd", "", "with -new: the most to spend from it in one day")
	case "list":
		f.StringVar(&o.status, "status", "", "ready or backlog")
	case "run":
		f.StringVar(&o.mode, "mode", "deterministic", "deterministic, replay or live")
		f.StringVar(&o.reason, "reason", "", "held_out: why it is used now; it is kept on record")
		f.StringVar(&o.stores, "stores", "", "live: hosts of the stores to search, comma separated")
		f.IntVar(&o.maxRequests, "max-requests", 0, "live: the most requests the run may make; it does not start without")
		f.DurationVar(&o.gap, "gap", 10*time.Second, "live: time between two requests to one store, at least 5s")
		f.DurationVar(&o.refresh, "refresh", 15*time.Minute, "live: time to read the stores' lists of pages")
		f.StringVar(&o.captureSplit, "capture-split", bench.Development, "live: what the kept pages may be used for: development, validation or held_out")
		f.StringVar(&o.strategy, "strategy", "A", "A or D: see strategies")
		o.modelFlags(f)
	case "record":
		f.StringVar(&o.strategy, "strategy", "", "strategy whose answers are recorded: see strategies")
		f.StringVar(&o.reason, "reason", "", "held_out: why it is used now; it is kept on record")
		f.StringVar(&o.result, "result", "", "result of the gateway to add the effort of a person to")
		f.Float64Var(&o.humanMinutes, "human-minutes", -1, "with -result: minutes of a person's attention, by the clock")
		f.IntVar(&o.interventions, "interventions", -1, "with -result: times a person had to step in")
	}
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if args[0] != "compare" && f.NArg() > 0 {
		return fmt.Errorf("%q was not understood", f.Arg(0))
	}
	switch args[0] {
	case "list":
		cs, err := o.choose()
		if err != nil {
			return err
		}
		return bench.List(stdout, cs)
	case "ledger":
		return o.runLedger(getenv, stdout)
	case "strategies":
		return bench.ListStrategies(stdout)
	case "run":
		return runCases(ctx, o, getenv, stdout, slog.New(slog.NewTextHandler(stderr, nil)))
	case "compare":
		if f.NArg() != 2 {
			return errors.New("compare needs two results: the old one and the new one")
		}
		return compare(f.Arg(0), f.Arg(1), stdout)
	case "record":
		if o.result != "" {
			return effort(o)
		}
		return record(o, stdout)
	case "review":
		return review(o.dir, stdout)
	case "score":
		return score(o.dir, stdout)
	case "report":
		return report(o, stdout)
	}
	return fmt.Errorf("unknown command %q", args[0])
}

// choose lists the cases that the options ask for. None is an error: an empty
// run would look like one where nothing failed.
func (o options) choose() ([]bench.Case, error) {
	all, err := bench.LoadAll(o.cases)
	if err != nil {
		return nil, err
	}
	is := func(want, got string) bool { return want == "" || want == got }
	cs := slices.DeleteFunc(all, func(c bench.Case) bool {
		return !is(o.id, c.ID) || !is(o.domain, c.Domain) || !is(o.category, c.Category) || !is(o.split, c.Split) || !is(o.status, c.Status)
	})
	if len(cs) == 0 {
		return nil, fmt.Errorf("no case in %s is like that", o.cases)
	}
	return cs, nil
}

// one is the case that the options ask for.
func (o options) one() (bench.Case, error) {
	if o.id == "" {
		return bench.Case{}, errors.New("-case is needed")
	}
	cs, err := o.choose()
	if err != nil {
		return bench.Case{}, err
	}
	if !cs[0].Ready() {
		return bench.Case{}, fmt.Errorf("%s is in the backlog: it cannot be run yet", o.id)
	}
	return cs[0], nil
}

func runCases(ctx context.Context, o options, getenv func(string) string, stdout io.Writer, logger *slog.Logger) error {
	meaning, err := o.meaning(getenv)
	if err != nil {
		return err
	}
	if o.mode != "deterministic" {
		c, err := o.one()
		if err != nil {
			return err
		}
		return runPages(ctx, o, c, meaning(), getenv("OCG_BENCH_CEP"), stdout, logger)
	}
	cs, err := o.choose()
	if err != nil {
		return err
	}
	cs = slices.DeleteFunc(cs, func(c bench.Case) bool { return !c.Ready() || c.Split == bench.HeldOut && o.split != bench.HeldOut })
	if len(cs) == 0 {
		return errors.New("no such case is ready; held-out ones need -split held_out")
	}
	if o.split == bench.HeldOut && o.reason == "" {
		return errors.New("held-out cases need -reason: each use makes them less independent")
	}
	known, err := bench.LoadKnownFailures(o.cases)
	if err != nil {
		return err
	}
	failed := 0
	for _, c := range cs {
		r, err := bench.Deterministic(ctx, c, meaning(), slog.New(slog.DiscardHandler))
		if err != nil {
			if c.Split == bench.HeldOut { // it was used, and its scenarios stay unnamed
				return errors.Join(errors.Unwrap(err), onRecord(o, r, true))
			}
			return err
		}
		fresh, _ := known.Check(r)
		if c.Split == bench.HeldOut {
			if err := onRecord(o, r, false); err != nil {
				return err
			}
			fresh = nil // the totals tell
		}
		if o.strategy == "D" {
			fresh = nil // an experiment is measured, not required to pass
		}
		failed += len(fresh)
		r = r.Shareable()
		if o.dir != "" {
			dir := o.dir
			if len(cs) > 1 {
				dir = filepath.Join(dir, c.ID)
			}
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return err
			}
			if err := save(dir, o.resultName(), r); err != nil {
				return err
			}
		}
		if err := bench.Report(stdout, c, r); err != nil {
			return err
		}
		for _, k := range known[c.ID] {
			if o.strategy == "D" {
				break // the list is of strategy A
			}
			if _, err := fmt.Fprintf(stdout, "  known to fail: %s\n", k); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintln(stdout); err != nil {
			return err
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d scenarios failed that are not known to fail", failed)
	}
	return nil
}

// onRecord notes the use of a held-out case next to the cases.
func onRecord(o options, r bench.Result, failed bool) error {
	return logHeldOut(filepath.Dir(filepath.Clean(o.cases)), "run", o, r, failed)
}

func logHeldOut(dir, use string, o options, r bench.Result, failed bool) error {
	strategy, model := cmp.Or(o.strategy, r.Strategy), ""
	if r.Inference != nil {
		model = r.Inference.Model
	} else if o.strategy == "D" {
		model = o.model
	}
	b, err := json.Marshal(map[string]any{
		"case": r.Case, "case_version": r.CaseVersion, "mode": r.Mode, "use": use, "strategy": strategy, "model": model, "failed": failed, "revision": r.Revision, "at": r.StartedAt, "reason": o.reason,
		"scenario_days": r.Metrics.Scenarios, "tasks_done": r.Metrics.Success,
	})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "held-out-log.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // G304: the operator chooses the folder.
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return errors.Join(err, f.Close())
}

// kept says what the pages of a folder are of.
type kept struct {
	Case  string `json:"case"`
	Split string `json:"split"`
}

// live is the world of real stores, whose pages are kept in -dir as pages of k.
func (o options) live(k kept) (bench.World, *capture.Recorder, error) {
	w := bench.World{Mode: "live", Dir: o.dir}
	if o.maxRequests <= 0 || o.stores == "" || o.gap < 5*time.Second {
		return w, nil, errors.New("live needs -stores, -max-requests, and a -gap of at least 5s")
	}
	// Pages for validation do not become pages for development by being read again.
	var old kept
	switch err := read(o.dir, "capture.json", &old); {
	case err == nil && old != k:
		return w, nil, fmt.Errorf("the pages in %s are of %s, for %s: use another folder", o.dir, old.Case, old.Split)
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return w, nil, err
	}
	w.Stores, w.Gap, w.Refresh = strings.Split(o.stores, ","), o.gap, o.refresh
	rec, err := capture.NewRecorder(nil, o.dir, o.maxRequests)
	if err != nil {
		return w, nil, err
	}
	w.Fetcher = func(e egress.Config) jsonld.Fetcher { return rec.With(egress.New(e)) }
	return w, rec, errors.Join(save(o.dir, "stores.json", w.Stores), save(o.dir, "capture.json", k))
}

// replay is the world of the pages that are kept in -dir, which have to be of
// the case that k names. Their split comes with them.
func (o options) replay(k *kept) (bench.World, *capture.Replayer, error) {
	w := bench.World{Mode: "replay", Dir: o.dir, Gap: -1}
	if err := capture.Protect(o.dir); err != nil { // a copy may have lost this
		return w, nil, err
	}
	rep, err := capture.Open(o.dir)
	if err != nil {
		return w, nil, err
	}
	if err := read(o.dir, "stores.json", &w.Stores); err != nil {
		return w, nil, err
	}
	want := k.Case
	if err := read(o.dir, "capture.json", k); err != nil && !errors.Is(err, os.ErrNotExist) {
		return w, nil, err
	}
	if k.Case != want {
		return w, nil, fmt.Errorf("the pages in %s are of %s", o.dir, k.Case)
	}
	at := rep.Time()
	w.Now = func() time.Time { return at }
	w.Fetcher = func(egress.Config) jsonld.Fetcher { return rep }
	return w, rep, nil
}

func runPages(ctx context.Context, o options, c bench.Case, m *inference.Meaning, cep string, stdout io.Writer, logger *slog.Logger) error {
	if o.dir == "" {
		return errors.New("-dir is needed to keep or replay pages")
	}
	if cep != "" {
		c.SetCEP(cep)
	}
	var truth []bench.Truth
	if err := read(o.dir, "truth.json", &truth); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var w bench.World
	var requests func() int
	switch o.mode {
	case "live":
		if !slices.Contains([]string{bench.Development, bench.Validation, bench.HeldOut}, o.captureSplit) {
			return fmt.Errorf("unknown -capture-split %q", o.captureSplit)
		}
		c.Split = bench.Stricter(c.Split, o.captureSplit)
		world, rec, err := o.live(kept{c.ID, c.Split})
		if err != nil {
			return err
		}
		w, requests = world, rec.Requests
	case "replay":
		k := kept{c.ID, bench.Development} // folders older than capture.json
		world, rep, err := o.replay(&k)
		if err != nil {
			return err
		}
		w, requests = world, rep.Requests
		c.Split = bench.Stricter(c.Split, k.Split)
	default:
		return fmt.Errorf("unknown mode %q", o.mode)
	}
	if c.Split == bench.HeldOut && o.reason == "" {
		return errors.New("held-out pages need -reason: each use makes them less independent")
	}
	w.Truth, w.Meaning = truth, m
	r, err := bench.Pages(ctx, c, w, logger)
	if err != nil {
		if c.Split == bench.HeldOut {
			err = errors.Join(err, onRecord(o, r, true))
		}
		return err
	}
	r.Requests = requests()
	if o.mode == "live" {
		if err := describe(o.dir); err != nil {
			return err
		}
	}
	if c.Split == bench.HeldOut {
		if err := onRecord(o, r, false); err != nil {
			return err
		}
	}
	r = r.Shareable()
	if err := save(o.dir, o.resultName(), r); err != nil {
		return err
	}
	return bench.Report(stdout, c, r)
}

func compare(old, fresh string, stdout io.Writer) error {
	var a, b bench.Result
	if err := errors.Join(read("", old, &a), read("", fresh, &b)); err != nil {
		return err
	}
	d, err := bench.Compare(a, b)
	if err != nil {
		return err
	}
	if err := d.Print(stdout); err != nil {
		return err
	}
	if len(d.Lost) > 0 {
		return fmt.Errorf("%d scenario days passed before and fail now", len(d.Lost))
	}
	return nil
}

// record writes an empty sheet for the answers of a strategy, or turns the
// filled one into a result.
func record(o options, stdout io.Writer) error {
	c, err := o.one()
	if err != nil {
		return err
	}
	if !bench.Recorded(o.strategy) || o.dir == "" {
		return errors.New("-dir is needed, and a -strategy that is recorded by hand: see strategies")
	}
	if c.Split == bench.HeldOut && o.reason == "" {
		return errors.New("held-out cases need -reason: each use makes them less independent")
	}
	name := "answers-" + o.strategy + ".yaml"
	path := filepath.Join(o.dir, name)
	f, err := os.Open(path) //nolint:gosec // G304: the operator chooses the folder.
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(o.dir, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(bench.AnswersTemplate(c, o.strategy)), 0o600); err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "Fill in %s and run this again.\n", path)
		return err
	}
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	var truth []bench.Truth
	if err := read(o.dir, "truth.json", &truth); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	r, err := bench.ReadAnswers(f, c, truth)
	if err != nil {
		return err
	}
	if c.Split == bench.HeldOut {
		if err := onRecord(o, r, false); err != nil {
			return err
		}
	}
	r = r.Shareable()
	if err := save(o.dir, "result-"+o.strategy+".json", r); err != nil {
		return err
	}
	return bench.Report(stdout, c, r)
}

// effort adds to a result what it took from a person.
func effort(o options) error {
	if o.humanMinutes < 0 || o.interventions < 0 {
		return errors.New("-human-minutes and -interventions are needed: what was not measured is not zero")
	}
	var r bench.Result
	if err := read("", o.result, &r); err != nil {
		return err
	}
	r.Effort.HumanMinutes, r.Effort.Interventions = &o.humanMinutes, &o.interventions
	return save("", o.result, r)
}

func report(o options, stdout io.Writer) error {
	if o.dir == "" {
		return errors.New("-dir is needed")
	}
	paths, err := filepath.Glob(filepath.Join(o.dir, "result-*.json"))
	if err != nil || len(paths) == 0 {
		return errors.Join(err, fmt.Errorf("there are no results in %s", o.dir))
	}
	var rs []bench.Result
	for _, p := range paths {
		var r bench.Result
		if err := read("", p, &r); err != nil {
			return err
		}
		rs = append(rs, r)
		if r.Case != rs[0].Case {
			return fmt.Errorf("%s has results of %s and of %s: a report is about one case", o.dir, rs[0].Case, r.Case)
		}
	}
	o.id = rs[0].Case
	c, err := o.one()
	if err != nil {
		return err
	}
	h, err := human(o.dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return bench.Markdown(stdout, c, rs, h)
}

// describe writes pages.json: the metadata of every product page kept.
func describe(dir string) error {
	rep, err := capture.Open(dir)
	if err != nil {
		return err
	}
	pages := []capture.Page{}
	for _, e := range rep.Entries() {
		if e.File == "" || e.Status != 200 {
			continue
		}
		b, err := rep.Read(e)
		if err != nil {
			return err
		}
		if p := capture.Describe(e, b); len(p.JSONLD)+len(p.Microdata)+len(p.Meta) > 0 {
			pages = append(pages, p)
		}
	}
	slices.SortFunc(pages, func(a, b capture.Page) int { return strings.Compare(a.URL, b.URL) })
	return save(dir, "pages.json", pages)
}

func review(dir string, stdout io.Writer) error {
	if dir == "" {
		return errors.New("-dir is needed")
	}
	path := filepath.Join(dir, "review.csv")
	// The key goes with its sheet: a new one would give the answers in the old
	// sheet to other offers.
	for _, p := range []string{path, filepath.Join(dir, "review-key.json")} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s exists: move review.csv and review-key.json away together first", p)
		}
	}
	var rs []bench.Result
	for _, strategy := range []string{"", "-D"} {
		for _, mode := range []string{"live", "replay"} {
			var r bench.Result
			err := read(dir, "result-"+mode+strategy+".json", &r)
			if err == nil {
				rs = append(rs, r)
				break // a replay repeats the live run
			}
			if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	if len(rs) == 0 {
		return errors.New("there is no result to review: run the case first")
	}
	s := bench.NewSheet(rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())), rs...) //nolint:gosec // G404: an order, not a secret.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)           //nolint:gosec // G304: the operator chooses the folder.
	if err != nil {
		return err
	}
	if err := errors.Join(csv.NewWriter(f).WriteAll(s.Rows), f.Close()); err != nil {
		return err
	}
	if err := save(dir, "review-key.json", s.Key); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "%d offers in %s. Answer yes, no or unsure, and do not open review-key.json before.\n", len(s.Rows)-1, path)
	return err
}

func score(dir string, stdout io.Writer) error {
	h, err := human(dir)
	if err != nil {
		return err
	}
	e := json.NewEncoder(stdout)
	e.SetIndent("", "  ")
	return e.Encode(h)
}

// human reads what a person answered in the review sheet of a folder.
func human(dir string) (bench.Human, error) {
	var key map[string][]bench.Source
	if err := read(dir, "review-key.json", &key); err != nil {
		return bench.Human{}, err
	}
	f, err := os.Open(filepath.Join(dir, "review.csv")) //nolint:gosec // G304: the operator chooses the folder.
	if err != nil {
		return bench.Human{}, err
	}
	defer func() { _ = f.Close() }()
	return bench.Score(f, key)
}

func save(dir, name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	// A program that ends half-way leaves the old file.
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path+".tmp", append(b, '\n'), 0o600); err != nil { //nolint:gosec // G703: the operator chooses the folder.
		return err
	}
	return os.Rename(path+".tmp", path) //nolint:gosec // G703: as above.
}

func read(dir, name string, v any) error {
	b, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // G304: the operator chooses the folder.
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// modelFlags are the options of strategy D.
func (o *options) modelFlags(f *flag.FlagSet) {
	f.StringVar(&o.model, "model", "claude-opus-5-6", "the model")
	f.StringVar(&o.effort, "effort", "medium", "how much the model thinks: low, medium, high, xhigh or max")
	f.StringVar(&o.answers, "answers", "", "D: folder of the kept answers; by default inference/answers in the data folder of this project")
	f.StringVar(&o.spend, "spend-up-to-usd", "", "pay for answers of the model that are not kept, up to this much in this run; without it nothing is paid")
	f.StringVar(&o.spendDay, "day-limit-usd", "", "the most to pay in one day, over all runs, when it is less than the ledger allows")
	f.IntVar(&o.maxCalls, "max-calls", 200, "the most questions to pay for in this run")
}
