package sitemap_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/sitemap"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

func TestAListSaysWhatAStoreSellsWithoutARequest(t *testing.T) {
	read := time.Date(2027, 1, 2, 3, 0, 0, 0, time.UTC)
	dir, now := t.TempDir(), read.Add(time.Hour)
	list := func(addresses ...string) {
		t.Helper()
		file := filepath.Join(dir, "www.loja.example.urls")
		err := errors.Join(os.WriteFile(file, []byte("https://www.loja.example/"+strings.Join(addresses, "\nhttps://www.loja.example/")+"\n"), 0o600), os.Chtimes(file, read, read))
		if err != nil {
			t.Fatal(err)
		}
	}
	st, err := sitemap.New(sitemap.Config{Host: "www.loja.example", Dir: dir, Fits: service.AddressFit, Terms: service.AddressTerms, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	scout := func(q string) (provider.Sight, error) {
		return st.Scout(context.Background(), provider.SearchQuery{Text: q})
	}
	if _, err := scout("caneta azul"); err == nil {
		t.Error("there is no list")
	}
	list("papelaria", "papelaria/caneta-esferografica-azul-50-unidades", "papelaria/caderno-universitario-10-assuntos",
		"cozinha/panela-de-pressao-aluminio", "moda/t%C3%AAnis-de-corrida-masculino", "calcados/capa-para-tenis-infantil", "busca/caneta-azul-clara")
	for q, want := range map[string]provider.Sight{
		"caneta azul":                    {Fits: 1, Near: 1},
		"caneta vermelha":                {},
		"cadernos universitários":        {Fits: 1, Near: 1},
		"panela de pressão 4,5 litros":   {Near: 1}, // the address leaves the size out
		"tênis de corrida":               {Fits: 1, Near: 1},
		"papelaria":                      {Fits: 3, Near: 3},
		"furadeira de impacto 650w 220v": {},
	} {
		want.At = read
		if got, err := scout(q); err != nil || got.Fits != want.Fits || got.Near != want.Near || !got.At.Equal(read) {
			t.Errorf("%q: %+v, %v, want %+v", q, got, err, want)
		}
	}

	now = read.Add(8 * 24 * time.Hour)
	if _, err := scout("caneta azul"); err == nil {
		t.Error("a list of 8 days ago is too old")
	}
	now = read
	list("p/1001", "p/1002", "p/1003", "p/1004", "caneta-esferografica-azul")
	if _, err := scout("caderno"); err == nil {
		t.Error("addresses without names say nothing of what is sold")
	}

	// The date is that of the list, and not of the look: a list that was wrong
	// is known by it. What was read before counts, if the list has it or not.
	list("papelaria", "papelaria/caneta-azul")
	now = read.Add(time.Hour)
	before := []provider.Listing{{URL: "https://www.loja.example/cozinha/panela", Title: "Panela"}, {URL: "https://outra.example/panela", Title: "Panela"}}
	if got, err := st.Scout(context.Background(), provider.SearchQuery{Text: "panela", Known: before}); err != nil || got.Near != 1 || !got.At.Equal(read) {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := scout("1 kg"); err == nil {
		t.Error("a size alone says nothing, and takes long to look for")
	}
}
