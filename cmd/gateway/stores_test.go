package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/bench"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
)

func TestStoresSaysWhatItKnows(t *testing.T) {
	var out bytes.Buffer
	if err := runStores(context.Background(), nil, func(string) string { return "" }, &out, &out, app.Options{}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"STATUS", "ADVICE", "kabum", "live"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("%q is missing:\n%s", want, out.String())
		}
	}
}

func TestStoresSaysWhichAreOn(t *testing.T) {
	var out bytes.Buffer
	env := map[string]string{"OCG_STORES": "kabum", "OCG_DISCOVERY_STORES": "patoloco.com.br"}
	if err := runStores(context.Background(), nil, func(k string) string { return env[k] }, &out, &out, app.Options{}); err != nil {
		t.Fatal(err)
	}
	var on []string
	for l := range strings.Lines(out.String()) {
		if f := strings.Fields(l); f[1] == "on" {
			on = append(on, f[0])
		}
	}
	if strings.Join(on, " ") != "kabum patoloco" {
		t.Errorf("on: %q\n%s", on, out.String())
	}
}

func TestCheckReadsARealStoreOnlyAsAsked(t *testing.T) {
	market := bench.NewMarket(bench.Scenario{Steps: []bench.Step{{Offers: []bench.Offer{
		{Page: "loja.example/produto/1/mouse-exemplo-um", Title: "Mouse Exemplo Um", Price: "10.00"},
		{Page: "loja.example/produto/2/mouse-exemplo-dois", Title: "Mouse Exemplo Dois", Price: "20.00", SoldOut: true},
	}}}}, time.Now)
	o := app.Options{Gap: -1, Fetcher: func(egress.Config) jsonld.Fetcher { return market }}
	var out bytes.Buffer
	none := func(string) string { return "" }
	if err := runStores(context.Background(), []string{"check", "-pages", "2", "-dir", t.TempDir(), "loja.example"}, none, &out, &out, o); err != nil {
		t.Fatal(err)
	}
	var r checked
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	if r.Problem != "" || r.Listed != 2 || r.Read != 2 || r.Shows.Offers != 2 || r.Shows.Price != 2 || r.Shows.Stock != 2 || r.Shows.GTIN != 0 {
		t.Errorf("%+v", r)
	}
	before := market.Requests()
	for _, args := range [][]string{{"check"}, {"chek", "loja.example"}, {"check", "-pages", "0", "loja.example"}, {"check", "-dir", "x", "no-such-id"}, {"check", "loja.example"}} {
		if err := runStores(context.Background(), args, none, &out, &out, o); err == nil {
			t.Errorf("%v: accepted", args)
		}
	}
	if market.Requests() != before {
		t.Error("a store was asked by a command that is wrong")
	}
}
