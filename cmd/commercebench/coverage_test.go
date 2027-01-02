package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/bench"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
)

func TestCoverageOfStoresOfTheCatalog(t *testing.T) {
	market := bench.NewMarket(bench.Scenario{Steps: []bench.Step{{Offers: []bench.Offer{
		{Page: "www.kabum.com.br/produto/1/mouse-exemplo-m1", Title: "Mouse Exemplo M1", Price: "20.00"},
		{Page: "patoloco.com.br/produto/1/mouse-exemplo-m1", Title: "Mouse Exemplo M1", Price: "15.00"},
	}}}}, time.Now)
	o := app.Options{Gap: -1, Fetcher: func(egress.Config) jsonld.Fetcher { return market }}
	dir := t.TempDir()
	file := filepath.Join(dir, "questions.txt")
	if err := os.WriteFile(file, []byte("mouse exemplo m1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	right := []string{"-dir", dir, "-questions", file, "-max-requests", "50", "-stores", "one=kabum", "-stores", "two=kabum,patoloco"}
	if err := runCoverage(context.Background(), right, &out, &out, o); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if s := out.String(); !strings.Contains(s, "| one | two |") || !strings.Contains(s, "15.00") {
		t.Error(s)
	}
	if kept, _ := filepath.Glob(filepath.Join(dir, "coverage-*.json")); len(kept) != 1 {
		t.Errorf("kept %v", kept)
	}
	before := market.Requests()
	for _, bad := range [][]string{{}, right[:8], {"-dir", dir, "-stores", "one=kabum"}, {"-dir", dir, "-max-requests", "5", "-stores", "kabum"}, {"-dir", dir, "-max-requests", "5", "-stores", "one=no-such-store"}} {
		if len(bad) == 8 {
			bad = append(append([]string{}, bad[:4]...), bad[6:8]...) // no limit
		}
		if err := runCoverage(context.Background(), bad, &out, &out, o); err == nil {
			t.Errorf("%v: accepted", bad)
		}
	}
	if market.Requests() != before {
		t.Error("stores were asked by a command that is wrong")
	}
}
