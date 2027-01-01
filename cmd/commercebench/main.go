// Command commercebench runs the cases of CommerceBench-BR.
//
//	commercebench run                          invented stores, offline
//	commercebench run -mode live -dir D ...    real stores, keeping their pages in D
//	commercebench run -mode replay -dir D      the pages kept in D, offline
//	commercebench review -dir D                a blind sheet for a person to fill in
//	commercebench score -dir D                 what the person said
package main

import (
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

	"github.com/v1cferr/opencommerce-gateway/internal/bench"
	"github.com/v1cferr/opencommerce-gateway/internal/capture"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
)

const defaultCase = "benchmarks/commercebench-br/cases/OCB-BR-HW-001.json"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "commercebench:", err)
		os.Exit(1) //nolint:gocritic // exitAfterDefer: nothing is left to stop.
	}
}

type options struct {
	mode, casePath, dir, stores string
	maxRequests                 int
	gap, refresh                time.Duration
}

func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("say run, review or score")
	}
	var o options
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	f.SetOutput(stderr)
	f.StringVar(&o.dir, "dir", "", "folder of a run with real pages, inside a private place such as data/")
	if args[0] == "run" {
		f.StringVar(&o.mode, "mode", "deterministic", "deterministic, replay or live")
		f.StringVar(&o.casePath, "case", defaultCase, "file of the case")
		f.StringVar(&o.stores, "stores", "", "live: hosts of the stores to search, comma separated")
		f.IntVar(&o.maxRequests, "max-requests", 0, "live: the most requests the run may make; it does not start without")
		f.DurationVar(&o.gap, "gap", 10*time.Second, "live: time between two requests to one store, at least 5s")
		f.DurationVar(&o.refresh, "refresh", 15*time.Minute, "live: time to read the stores' lists of pages")
	}
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	switch args[0] {
	case "run":
		return runCase(ctx, o, getenv("OCG_BENCH_CEP"), stdout, slog.New(slog.NewTextHandler(stderr, nil)))
	case "review":
		return review(o.dir, stdout)
	case "score":
		return score(o.dir, stdout)
	}
	return fmt.Errorf("unknown command %q", args[0])
}

func runCase(ctx context.Context, o options, cep string, stdout io.Writer, logger *slog.Logger) error {
	c, err := bench.Load(o.casePath)
	if err != nil {
		return err
	}
	if o.mode == "deterministic" {
		r, err := bench.Deterministic(ctx, c, slog.New(slog.DiscardHandler))
		if err != nil {
			return err
		}
		if o.dir != "" {
			if err := os.MkdirAll(o.dir, 0o700); err != nil {
				return err
			}
			if err := save(o.dir, "result-deterministic.json", r); err != nil {
				return err
			}
		}
		if err := bench.Report(stdout, c, r); err != nil {
			return err
		}
		if s := r.Metrics.Scenarios; s.Right != s.Of {
			return fmt.Errorf("%d of %d scenario steps failed", s.Of-s.Right, s.Of)
		}
		return nil
	}
	if o.dir == "" {
		return errors.New("-dir is needed to keep or replay pages")
	}
	if cep != "" {
		c.SetCEP(cep)
	}
	w := bench.World{Mode: o.mode, Dir: o.dir}
	if err := read(o.dir, "truth.json", &w.Truth); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var requests func() int
	switch o.mode {
	case "live":
		if o.maxRequests <= 0 || o.stores == "" || o.gap < 5*time.Second {
			return errors.New("live needs -stores, -max-requests, and a -gap of at least 5s")
		}
		w.Stores, w.Gap, w.Refresh = strings.Split(o.stores, ","), o.gap, o.refresh
		rec, err := capture.NewRecorder(nil, o.dir, o.maxRequests)
		if err != nil {
			return err
		}
		w.Fetcher = func(e egress.Config) jsonld.Fetcher { return rec.With(egress.New(e)) }
		requests = rec.Requests
		if err := save(o.dir, "stores.json", w.Stores); err != nil {
			return err
		}
	case "replay":
		rep, err := capture.Open(o.dir)
		if err != nil {
			return err
		}
		if err := read(o.dir, "stores.json", &w.Stores); err != nil {
			return err
		}
		at := rep.Time()
		w.Now, w.Gap = func() time.Time { return at }, -1
		w.Fetcher = func(egress.Config) jsonld.Fetcher { return rep }
		requests = rep.Requests
	default:
		return fmt.Errorf("unknown mode %q", o.mode)
	}
	r, err := bench.Pages(ctx, c, w, logger)
	if err != nil {
		return err
	}
	r.Requests = requests()
	if o.mode == "live" {
		if err := describe(o.dir); err != nil {
			return err
		}
	}
	if err := save(o.dir, "result-"+o.mode+".json", r); err != nil {
		return err
	}
	return bench.Report(stdout, c, r)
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
		b, err := os.ReadFile(filepath.Join(dir, e.File)) //nolint:gosec // G304: Open checked that the file is in the folder.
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
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s exists and may have answers: move it away first", path)
	}
	var rs []bench.Result
	for _, mode := range []string{"live", "replay"} {
		var r bench.Result
		if err := read(dir, "result-"+mode+".json", &r); err == nil {
			rs = append(rs, r)
			break // a replay repeats the live run
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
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
	var key map[string][]bench.Source
	if err := read(dir, "review-key.json", &key); err != nil {
		return err
	}
	f, err := os.Open(filepath.Join(dir, "review.csv")) //nolint:gosec // G304: the operator chooses the folder.
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	h, err := bench.Score(f, key)
	if err != nil {
		return err
	}
	e := json.NewEncoder(stdout)
	e.SetIndent("", "  ")
	return e.Encode(h)
}

func save(dir, name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name), append(b, '\n'), 0o600) //nolint:gosec // G703: the operator chooses the folder.
}

func read(dir, name string, v any) error {
	b, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // G304: the operator chooses the folder.
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
