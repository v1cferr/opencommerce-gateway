package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/sitemap"
	"github.com/v1cferr/opencommerce-gateway/internal/resolve"
)

// Where an answer puts an offer.
const (
	accepted = "accepted" // the pick or an alternative
	unsure   = "unsure"   // to check, because it may be another product
	other    = "other"
)

// listing is one offer of an invented store, and where it belongs.
type listing struct {
	title            string
	want             string
	brand, gtin, mpn string
}

func (l listing) offer(i int) commerce.Offer {
	o := jar(fmt.Sprintf("loja%d.example", i), l.title, int64(10000-100*i), commerce.StatusVerified)
	known := func(s string) *commerce.Field[string] {
		f := commerce.Known(commerce.StatusVerified, s, "e1")
		return &f
	}
	if l.brand != "" {
		o.Brand = known(l.brand)
	}
	if l.mpn != "" {
		o.MPN = known(l.mpn)
	}
	if l.gtin != "" {
		o.VariantID = "gtin:" + l.gtin
	}
	return o
}

// placed asks for query and says where each listing went.
func placed(t *testing.T, query string, ls []listing) (map[int]string, RecommendOutput) {
	t.Helper()
	offers := make([]commerce.Offer, len(ls))
	for i, l := range ls {
		offers[i] = l.offer(i)
	}
	rel := relevances(query, offers)
	s, _ := svc(offers...)
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: query, Alternatives: MaxAlternatives})
	if err != nil {
		t.Fatal(err)
	}
	got := map[int]string{}
	for i, o := range offers {
		switch rel[o.ID] {
		case relevanceMatch:
			got[i] = accepted
		case relevanceOther:
			got[i] = other
		default:
			got[i] = unsure
		}
	}
	return got, out
}

// The names are invented, and no word of them is in the code: what is known of
// a version is only where its name stands.
func TestVersionsThatOnlyTheirMakerNames(t *testing.T) {
	for name, tc := range map[string]struct {
		query string
		ls    []listing
	}{
		"a mouse and its versions": {"zentro falco v3", []listing{
			{title: "Mouse Gamer Zentro Falco V3, 30.000 DPI, Preto", want: accepted},
			{title: "Mouse Zentro Falco V3 Preto", want: accepted},
			{title: "Mouse Gamer Zentro Falco V3 Ultraleve Branco", want: accepted},
			{title: "Zentro Falco V3 Mouse Gamer RGB", want: accepted},
			{title: "Mouse Zentro Falco V3 com fio USB", want: accepted},
			{title: "Mouse Zentro Falco V3 - ZF01-0300100", want: accepted},
			{title: "Mouse Zentro Falco V3 ZF01-0300100", want: accepted},
			{title: "Mouse Zentro Falco V3 HyperGlide", want: unsure},
			{title: "Mouse Zentro Falco V3 Wireless HyperGlide", want: unsure},
			{title: "Mouse Zentro Falco V3 Basilar com fio", want: unsure},
			{title: "Mouse Zentro Falco V3 II", want: unsure},
			{title: "Mouse Zentro Falco V3 Air", want: unsure},
			{title: "Mouse Zentro Falco V3 Slim", want: unsure},
			{title: "Mouse Zentro Falco V3 Silent", want: unsure},
			{title: "Mouse Zentro Falco V3 Pro", want: other},
			{title: "Mouse Zentro Falco V2", want: other},
			{title: "Mouse Zentro Falco Basilar", want: other},
			{title: "Grip Tape Zentro Falco V3", want: other},
			{title: "Mouse Zentro Falco V3 + Mousepad", want: unsure},
			{title: "Mouse Zentro Falco V3 Kit com Mousepad", want: unsure},
		}},
		"a version that was asked for": {"zentro falco v3 hyperglide", []listing{
			{title: "Mouse Zentro Falco V3 HyperGlide Preto", want: accepted},
			{title: "Mouse Zentro Falco V3 Preto", want: other},
			{title: "Mouse Zentro Falco V3 Pro", want: other},
		}},
		"what connects it was asked for": {"zentro falco v3 sem fio", []listing{
			{title: "Mouse Zentro Falco V3 sem Fio Preto", want: accepted},
			{title: "Mouse Zentro Falco V3 sem Fio HyperGlide", want: unsure},
		}},
		"a word that one title shows to be a version, in another place of the next": {"zentro falco v3", []listing{
			{title: "Mouse Zentro Falco V3 HyperGlide", want: unsure},
			{title: "Mouse Zentro Falco V3, HyperGlide, Preto", want: unsure},
			{title: "Mouse Zentro Falco V3, Preto", want: accepted},
		}},
		"the next generation": {"zentro plumalux", []listing{
			{title: "Mouse Zentro Plumalux Preto", want: accepted},
			{title: "Mouse Zentro Plumalux 2 Preto", want: unsure},
			{title: "Mouse Zentro Plumalux II", want: unsure},
			{title: "Mouse Zentro Plumalux V2", want: unsure},
			{title: "Mouse Zentro Plumalux 2 botões extras", want: accepted},
		}},
		"only numbered generations, and none was asked for": {"leitor orvalho", []listing{
			{title: "Leitor Orvalho 11ª Geração", want: accepted},
			{title: "Leitor Orvalho 12ª Geração", want: accepted},
		}},
		"the maker after the model": {"falco v3", []listing{
			{title: "Mouse Falco V3 Zentro Preto", want: accepted, brand: "Zentro"},
			{title: "Mouse Falco V3 Zentro", want: accepted},
			{title: "Mouse Falco V3 Zentro HyperGlide", want: unsure},
		}},
		"a class that several makers sell": {"roteador wi-fi 6 ax1500", []listing{
			{title: "Roteador Wi-Fi 6 AX1500 Lumina N10", want: accepted, brand: "Kravo"},
			{title: "Roteador Wi-Fi 6 AX1500 Corsel", want: accepted, brand: "Ferrum"},
		}},
		"cards by others with the chip that was asked for": {"rx 7600", []listing{
			{title: "Placa de Vídeo RX 7600 Ventania 8GB", want: accepted},
			{title: "Placa de Vídeo RX 7600 XT Ventania", want: other},
		}},
		"what is inside a computer": {"notebook ferrum aero t480", []listing{
			{title: "Notebook Ferrum Aero T480 Nucleon Core i5 8GB", want: accepted},
			{title: "Notebook Ferrum Aero T480 Criativa 16GB", want: unsure},
			{title: "Notebook Ferrum Aero T480 Criativa 16GB i5", want: unsure},
			{title: "Notebook Ferrum Aero T480 V2", want: unsure},
		}},
		"one item by its GTIN": {"zentro falco v3", []listing{
			{title: "Mouse Zentro Falco V3 Preto", want: accepted, gtin: "7891234567895"},
			{title: "Mouse Zentro Falco V3 Ergoforma", want: accepted, gtin: "07891234567895"},
			{title: "Mouse Zentro Falco V3 HyperGlide", want: unsure, gtin: "7891234567888"},
		}},
		"one item by its part number": {"zentro falco v3", []listing{
			{title: "Mouse Zentro Falco V3 Preto", want: accepted, mpn: "ZF01-0300100"},
			{title: "Mouse Zentro Falco V3 Ergoforma", want: accepted, mpn: "ZF010300100"},
			{title: "Mouse Zentro Falco V3 HyperGlide", want: unsure, mpn: "ZF01-0300900"},
		}},
		"a title without the version and with its GTIN": {"zentro falco v3", []listing{
			{title: "Mouse Zentro Falco V3 Preto", want: accepted, gtin: "7891234567895"},
			{title: "Mouse Zentro Falco V3 sem fio", want: accepted, gtin: "7891234567888"}, // no title says more
			{title: "Mouse Zentro Falco V3 HyperGlide", want: unsure, gtin: "7891234567888"},
		}},
		"sizes, voltages and packs": {"furadeira kravo k500 220v", []listing{
			{title: "Furadeira Kravo K500 220V", want: accepted},
			{title: "Furadeira Kravo K500 127V", want: other},
			{title: "Furadeira Kravo K500 Torquemax 220V", want: unsure},
		}},
		"a number that is a size": {"smart tv 50 4k", []listing{
			{title: "Smart TV 50 4K Lumina Clarea", want: accepted},
			{title: "Smart TV Lumina 50 polegadas 4K", want: accepted},
		}},
		"the size of a wheel": {"bicicleta aro 29", []listing{
			{title: "Bicicleta Aro 29 Kravo Trilha", want: accepted},
		}},
		"the size of a tyre": {"pneu 175/70 r13", []listing{
			{title: "Pneu 175/70 R13 Kravo Asfalto", want: accepted},
			{title: "Pneu 175/70 R14 Kravo Asfalto", want: other},
		}},
		"the socket of a lamp": {"lampada e27 9w", []listing{
			{title: "Lâmpada Bulbo E27 Lumina 9W", want: accepted},
		}},
		"a card by its short name": {"gpu rx 9999", []listing{
			{title: "GPU Kravo RX 9999 Ventania 8GB", want: accepted},
		}},
		"used ones": {"zentro falco v3 novo", []listing{
			{title: "Mouse Zentro Falco V3 Usado", want: other},
			{title: "Mouse Zentro Falco V3 Lacrado", want: accepted},
		}},
	} {
		got, out := placed(t, tc.query, tc.ls)
		for i, l := range tc.ls {
			if got[i] != l.want {
				t.Errorf("%s: %q is %s, want %s", name, l.title, got[i], l.want)
			}
		}
		for _, c := range append(slices.Clone(out.Alternatives), deref(out.Pick)...) {
			if i := slices.IndexFunc(tc.ls, func(l listing) bool { return l.title == *c.Offer.Title.Value }); tc.ls[i].want != accepted {
				t.Errorf("%s: %q was recommended", name, tc.ls[i].title)
			}
		}
		if slices.Contains(out.Caveats, CaveatVersion) != slices.ContainsFunc(tc.ls, func(l listing) bool { return l.want == unsure }) {
			t.Errorf("%s: %q", name, out.Caveats)
		}
	}
}

func deref(c *Choice) []Choice {
	if c == nil {
		return nil
	}
	return []Choice{*c}
}

// What may be another version is shown, with what would settle it.
func TestAnUnclearVersionIsShownAndSettled(t *testing.T) {
	version := mpn(jar("a.example", "Mouse Zentro Falco V3 HyperGlide ZF01-0300900", 9900, commerce.StatusVerified), "ZF01-0300900")
	s, _ := svc(version)
	ask := func(in RecommendInput) RecommendOutput {
		t.Helper()
		out, err := s.RecommendProducts(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	out := ask(RecommendInput{Query: "zentro falco v3"})
	if out.Pick != nil || out.OtherProducts != 0 || len(out.ToCheck) != 1 || out.ToCheck[0].Code != CheckProduct || !strings.Contains(out.ToCheck[0].Reason, "version") {
		t.Errorf("pick %v, to check %+v", out.Pick, out.ToCheck)
	}
	if out := ask(RecommendInput{Query: "zentro falco v3", MPN: "ZF01-0300900"}); out.Pick == nil {
		t.Errorf("the part number does not settle it: %+v", out.ToCheck)
	}
	if out := ask(RecommendInput{Query: "zentro falco v3 hyperglide"}); out.Pick == nil {
		t.Errorf("the full name does not settle it: %+v", out.ToCheck)
	}
}

// In a list, too, it waits for the person instead of disappearing.
func TestAnUnclearVersionInAList(t *testing.T) {
	w := BasketWant{Query: "filtro zentro k3"}
	for title, want := range map[string]resolve.Sameness{
		"Filtro Zentro K3 Branco": resolve.Same, "Filtro Zentro K3 HyperGlide": resolve.Unclear, "Filtro Zentro K3 Pro": resolve.Different,
	} {
		if got, reason := w.named(title, ""); got != want || got == resolve.Unclear && reason == "" {
			t.Errorf("%q: %s, %q", title, got, reason)
		}
	}
}

// A price that is not confirmed is no reason to leave out that it may be of
// another version.
func TestTheCaveatOfAVersionWithoutAPrice(t *testing.T) {
	s, _ := svc(jar("a.example", "Mouse Zentro Falco V3 HyperGlide", 9900, commerce.StatusInferred))
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "zentro falco v3"})
	if err != nil || !slices.Contains(out.Caveats, CaveatVersion) {
		t.Errorf("%q, %v", out.Caveats, err)
	}
}

// An address with an unknown word after the model is read, after the ones that
// fit for certain.
func TestAnUnclearVersionInAnAddress(t *testing.T) {
	for address, want := range map[string]sitemap.Fit{
		"mouse zentro falco v3 preto":      sitemap.Fits,
		"mouse zentro falco v3 hyperglide": sitemap.Maybe,
		"mouse zentro falco v3 pro":        sitemap.Other,
	} {
		if got := AddressFit("zentro falco v3", address); got != want {
			t.Errorf("%q: %v, want %v", address, got, want)
		}
	}
}
