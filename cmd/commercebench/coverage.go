package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/bench"
	"github.com/v1cferr/opencommerce-gateway/internal/config"
)

// runCoverage asks the same questions to sets of stores of the catalog.
func runCoverage(ctx context.Context, args []string, stdout, stderr io.Writer, o app.Options) error {
	f := flag.NewFlagSet("coverage", flag.ContinueOnError)
	f.SetOutput(stderr)
	file := f.String("questions", "benchmarks/commercebench-br/coverage.txt", "file with a question in each line")
	dir := f.String("dir", "", "private folder, for the stores' lists of pages and the result")
	most := f.Int("max-requests", 0, "the most requests to stores; it does not start without")
	var sets []bench.StoreSet
	replay := f.String("replay", "", "file with the answers of a run before, which it keeps in -dir: no store is asked")
	set := func(everyone bool) func(string) error {
		return func(s string) error {
			name, ids, ok := strings.Cut(s, "=")
			name, strategy, _ := strings.Cut(name, ":")
			if !ok {
				return errors.New("say it as name=store,store or name:strategy=store,store")
			}
			env := map[string]string{"OCG_STORES": ids, "OCG_DISCOVERY_DIR": filepath.Join(*dir, "lists")}
			cfg, err := config.LoadTools(func(k string) string { return env[k] })
			if err != nil {
				return err
			}
			sets = append(sets, bench.StoreSet{Name: name, Config: cfg, Everyone: everyone, Strategy: strategy})
			return nil
		}
	}
	f.Func("stores", "ids of the catalog, separated by commas; give it once for each set, such as first=kabum,patoloco or quick:fast=kabum,patoloco", set(false))
	f.Func("everyone", "as -stores, and each question goes to all of them", set(true))
	if err := f.Parse(args); err != nil {
		return err
	}
	if *dir == "" || *most <= 0 && *replay == "" || len(sets) == 0 || f.NArg() > 0 {
		return errors.New("coverage needs -dir, then -max-requests and one -stores or more")
	}
	in, err := os.Open(*file)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	qs, err := bench.Questions(in)
	if err != nil {
		return err
	}
	input := bench.CoverageInput{Questions: qs, Sets: sets, Options: o, MaxRequests: *most}
	if *replay != "" {
		old, err := os.Open(*replay)
		if err != nil {
			return err
		}
		defer func() { _ = old.Close() }()
		input.Replay = old
	} else {
		if err := os.MkdirAll(*dir, 0o700); err != nil {
			return err
		}
		answers, err := os.OpenFile(filepath.Join(*dir, "answers-"+time.Now().UTC().Format("20060102T150405Z")+".jsonl.gz"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer func() { _ = answers.Close() }()
		input.Keep = answers
	}
	rep, err := bench.Coverage(ctx, input, slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))
	if len(rep.Sets) == 0 {
		return err
	}
	name := "coverage-" + rep.At.Format("20060102T150405Z") + ".json"
	if serr := save(*dir, name, rep); serr != nil {
		return errors.Join(err, serr)
	}
	if werr := rep.Write(stdout); werr != nil {
		return errors.Join(err, werr)
	}
	_, werr := fmt.Fprintf(stdout, "\nAll of it is in %s\n", filepath.Join(*dir, name))
	return errors.Join(err, werr)
}
