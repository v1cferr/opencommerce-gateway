package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/bench"
	"github.com/v1cferr/opencommerce-gateway/internal/inference"
	"github.com/v1cferr/opencommerce-gateway/internal/reviewui"
)

const pilotHelp = `say what to do with the pilot:
  pilot check   -set FILE                       is the file of requests right?
  pilot capture -set FILE -dir D -lists L ...   ask real stores once, and keep their pages
  pilot run     -dir D -strategy A              answer from the kept pages
  pilot run     -dir D -strategy D -estimate    what strategy D would ask, and the most it could cost
  pilot run     -dir D -strategy D -spend-up-to-usd 1.00
  pilot review  -dir D                          a local page on which a person judges the offers
  pilot score   -dir D                          the strategies side by side`

const (
	setFile     = "set.yaml" // the requests, as they were when the pages were kept
	answersFile = "answers.json"
)

func runPilot(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New(pilotHelp)
	}
	name, args := args[0], args[1:] //nolint:gosec // G602: there is one, as checked above.
	var o options
	var set, lists, addr string
	var estimate bool
	f := flag.NewFlagSet("pilot "+name, flag.ContinueOnError)
	f.SetOutput(stderr)
	if name != "check" {
		f.StringVar(&o.dir, "dir", "", "private folder of the pages, results and answers")
	}
	switch name {
	case "check", "capture":
		f.StringVar(&set, "set", "", "file of requests")
	case "run":
		f.StringVar(&o.strategy, "strategy", "A", "A or D: see strategies")
		f.StringVar(&o.reason, "reason", "", "why held-out requests are used")
		f.BoolVar(&estimate, "estimate", false, "D: ask no model, only say how much would be asked")
		o.modelFlags(f)
	case "review":
		f.StringVar(&addr, "addr", "127.0.0.1:0", "where the page is, on this machine only")
	case "score":
		f.StringVar(&o.reason, "reason", "", "why held-out requests are used")
	default:
		return fmt.Errorf("unknown command %q: %s", name, pilotHelp)
	}
	if name == "capture" {
		f.StringVar(&lists, "lists", "", "folder of the stores' lists, to use them again")
		f.StringVar(&o.stores, "stores", "", "stores to ask, separated by commas")
		f.IntVar(&o.maxRequests, "max-requests", 0, "stop after this many requests to stores")
		f.DurationVar(&o.gap, "gap", 10*time.Second, "time between two requests to one store")
		f.DurationVar(&o.refresh, "refresh", 0, "time to read the stores' lists again; 0 uses those there are")
	}
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() > 0 {
		return fmt.Errorf("%q was not understood", f.Arg(0))
	}
	if name == "check" {
		p, err := bench.LoadPilot(set)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "%d requests, %s set, version %d\n", len(p.Needs), p.Split, p.Version)
		return err
	}
	if o.dir == "" {
		return errors.New("-dir is needed")
	}
	logger := slog.New(slog.NewTextHandler(stderr, nil))
	if name == "capture" {
		return o.pilotCapture(ctx, set, lists, getenv("OCG_BENCH_CEP"), stdout, logger)
	}
	p, err := bench.LoadPilot(filepath.Join(o.dir, setFile))
	if err != nil {
		return err
	}
	if name != "review" && p.Split == bench.HeldOut && o.reason == "" {
		return errors.New("held-out requests need -reason: each use makes them less independent")
	}
	switch name {
	case "run":
		return o.pilotRun(ctx, p, estimate, getenv, stdout, logger)
	case "review":
		return o.pilotReview(ctx, p, addr, stdout)
	}
	return o.pilotScore(p, stdout)
}

func (o options) pilotCapture(ctx context.Context, set, lists, cep string, stdout io.Writer, logger *slog.Logger) error {
	p, err := bench.LoadPilot(set)
	if err != nil {
		return err
	}
	if cep != "" {
		p.SetCEP(cep)
	}
	if _, err := os.Stat(filepath.Join(o.dir, "manifest.jsonl")); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s already has pages, and what was answered is about those: use another folder", o.dir)
	}
	w, rec, err := o.live(kept{p.Name(), p.Split})
	if err != nil {
		return err
	}
	if lists != "" {
		if err := copyLists(lists, filepath.Join(o.dir, "lists")); err != nil {
			return err
		}
	}
	b, err := os.ReadFile(set) //nolint:gosec // G304: the operator chooses the file.
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(o.dir, setFile), b, 0o600); err != nil { //nolint:gosec // G703: as above.
		return err
	}
	if p.Split == bench.HeldOut { // what the stores say would tell what is asked
		logger = slog.New(slog.DiscardHandler)
	}
	r, err := bench.RunPilot(ctx, p, w, logger)
	if err != nil {
		return err
	}
	r.Requests = rec.Requests()
	if err := errors.Join(describe(o.dir), save(o.dir, "result-live.json", r)); err != nil {
		return err
	}
	return pilotTotals(stdout, r)
}

// copyLists keeps the age of each list: an old one is not to be taken for new.
func copyLists(from, to string) error {
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	es, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range es {
		if !e.Type().IsRegular() {
			continue
		}
		i, err := e.Info()
		if err != nil {
			return err
		}
		b, err := os.ReadFile(filepath.Join(from, e.Name())) //nolint:gosec // G304: the operator chooses the folder.
		if err != nil {
			return err
		}
		path := filepath.Join(to, e.Name())
		if err := errors.Join(os.WriteFile(path, b, 0o600), os.Chtimes(path, i.ModTime(), i.ModTime())); err != nil { //nolint:gosec // G703: the operator chooses the folder.
			return err
		}
	}
	return nil
}

// pilotTotals says how a run went, and nothing about a single request.
func pilotTotals(w io.Writer, r bench.Result) error {
	picked, failed := 0, 0
	for _, a := range r.Answers {
		if a.Output.Pick != nil || a.Basket != nil && len(a.Basket.Offers) > 0 {
			picked++
		}
		if a.Error != "" {
			failed++
		}
	}
	from := "%d requests to stores."
	if r.Mode == "replay" {
		from = "%d answers of stores, from the kept pages."
	}
	_, err := fmt.Fprintf(w, "%s, strategy %s, %s: %d requests, %d with something to recommend, %d failed. "+from+"\n", r.Case, r.Strategy, r.Mode, len(r.Answers), picked, failed, r.Requests)
	if s := r.Metrics.SourcesAnswered; err == nil && s.Right < s.Of {
		_, err = fmt.Fprintf(w, "In %d of %d searches of one store, it did not answer for all of its pages.\n", s.Of-s.Right, s.Of)
	}
	if err == nil && r.Inference != nil {
		_, err = fmt.Fprintf(w, "%d questions to %s (%d from kept answers), US$ %.4f\n", r.Inference.Calls, r.Inference.Model, r.Inference.Replayed, float64(r.Inference.CostMicroUSD)/1e6)
	}
	return err
}

func (o options) pilotRun(ctx context.Context, p bench.Pilot, estimate bool, getenv func(string) string, stdout io.Writer, logger *slog.Logger) error {
	k := kept{p.Name(), p.Split}
	w, rep, err := o.replay(&k)
	if err != nil {
		return err
	}
	if k.Split != p.Split {
		return fmt.Errorf("the pages in %s are of the %s set", o.dir, k.Split)
	}
	if p.Split == bench.HeldOut {
		logger = slog.New(slog.DiscardHandler)
	}
	if estimate {
		if o.strategy != "D" || o.spend != "" {
			return errors.New("-estimate is for strategy D, without -spend-up-to-usd")
		}
		e := &inference.Estimate{}
		w.Meaning = &inference.Meaning{Completer: e, Model: o.model, Effort: o.effort, Task: "estimate"}
		r, err := bench.RunPilot(ctx, p, w, logger)
		if p.Split == bench.HeldOut {
			err = errors.Join(err, logHeldOut(o.dir, "estimate", o, r, err != nil))
		}
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "%d questions to %s. Nothing was asked. They would cost no more than US$ %s, which is what the budget would reserve.\n", e.Calls, o.model, atMost(e.MostMicroUSD))
		return err
	}
	m, err := o.meaning(getenv)
	if err != nil {
		return err
	}
	w.Meaning = m()
	of, err := inputs(o.dir)
	if err != nil {
		return err
	}
	r, err := bench.RunPilot(ctx, p, w, logger)
	r.Requests, r.Inputs = rep.Requests(), of
	if p.Split == bench.HeldOut {
		err = errors.Join(err, logHeldOut(o.dir, "run", o, r, err != nil))
	}
	if err != nil {
		return err
	}
	if err := save(o.dir, "result-"+o.strategy+".json", r); err != nil {
		return err
	}
	return pilotTotals(stdout, r)
}

// atMost is an amount in dollars, rounded up to the cent.
func atMost(micro int64) string {
	cents := (micro + 9_999) / 10_000
	return fmt.Sprintf("%d.%02d", cents/100, cents%100)
}

// inputs is a short name for the requests and the pages of a folder, which
// changes with any of them.
func inputs(dir string) (string, error) {
	lists, err := filepath.Glob(filepath.Join(dir, "lists", "*.urls"))
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, path := range append([]string{filepath.Join(dir, setFile), filepath.Join(dir, "manifest.jsonl"), filepath.Join(dir, "stores.json")}, lists...) {
		b, err := os.ReadFile(path) //nolint:gosec // G304: the operator chooses the folder.
		if err != nil {
			return "", err
		}
		if _, err := fmt.Fprintf(h, "%s %x\n", filepath.Base(path), sha256.Sum256(b)); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:4]), nil
}

// pilotResults reads the results of the strategies that were run, which have
// to be of the requests and the pages in the folder.
func (o options) pilotResults() (rs []bench.Result, err error) {
	of, err := inputs(o.dir)
	if err != nil {
		return nil, err
	}
	for _, s := range []string{"A", "D"} {
		var r bench.Result
		switch err := read(o.dir, "result-"+s+".json", &r); {
		case err == nil && r.Inputs != of:
			return nil, fmt.Errorf("the result of strategy %s is of other requests or pages: run it again", s)
		case err == nil && len(rs) > 0 && (r.Revision != rs[0].Revision || r.Extractor != rs[0].Extractor):
			return nil, fmt.Errorf("the result of strategy %s is of another version of this program than that of %s: run both again. Kept answers cost nothing", s, rs[0].Strategy)
		case err == nil:
			rs = append(rs, r)
		case !errors.Is(err, os.ErrNotExist):
			return nil, err
		}
	}
	if len(rs) == 0 {
		return nil, errors.New("there is no result yet: see pilot run")
	}
	return rs, nil
}

func (o options) pilotReview(ctx context.Context, p bench.Pilot, addr string, stdout io.Writer) error {
	rs, err := o.pilotResults()
	if err != nil {
		return err
	}
	var old reviewui.Sheet
	if err := read(o.dir, "sheet.json", &old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s := bench.PilotSheet(p, old, rs...)
	// Before the old sheet is gone: are the answers about this one?
	if _, err := reviewui.LoadAnswers(filepath.Join(o.dir, answersFile), s); err != nil {
		return err
	}
	if err := save(o.dir, "sheet.json", s); err != nil {
		return err
	}
	var lc net.ListenConfig
	l, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stdout, "Open http://%s in a browser of this machine. Answers are kept as you give them. Ctrl+C ends it.\n", l.Addr()); err != nil {
		return errors.Join(err, l.Close())
	}
	return reviewui.Serve(ctx, l, s, filepath.Join(o.dir, answersFile))
}

func (o options) pilotScore(p bench.Pilot, stdout io.Writer) error {
	rs, err := o.pilotResults()
	if err != nil {
		return err
	}
	var s reviewui.Sheet
	if err := read(o.dir, "sheet.json", &s); err != nil {
		return fmt.Errorf("there is no review yet: see pilot review: %w", err)
	}
	if n := bench.Unlisted(s, rs...); n > 0 {
		return fmt.Errorf("%d offers of the results are not on the sheet that was judged: see pilot review", n)
	}
	a, err := reviewui.LoadAnswers(filepath.Join(o.dir, answersFile), s)
	if err != nil {
		return err
	}
	scores := p.Judge(s, a, rs...)
	for _, x := range scores {
		if p.Split == bench.HeldOut {
			if err := logHeldOut(o.dir, "score", o, x.Result, false); err != nil {
				return err
			}
		}
	}
	return bench.PilotReport(stdout, p, scores, a, s)
}
