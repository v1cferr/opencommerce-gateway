package sitemap_test

import (
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/provider/sitemap"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// The cheap filter never drops an address that the full comparison accepts.
func TestFilterDropsNothingThatFits(t *testing.T) {
	fits := 0
	for _, q := range []string{
		"ps5", "console ps5", "tv lg 50", "tv lg 50 polegadas", "galaxy s24", "galaxy s24+", "mouse viper m3 sem fio", "mouse viper com fio",
		"mouse wireless viper", "hd externo 4000gb", "hd externo 4000 gb", "hd externo 4tb", "arroz 5000g", "arroz 5 quilos", "leite 1000ml", "leite 1 lt",
		"capa iphone 15", "case iphone 15", "fonte carregador notebook", "promocao viper m3", "melhor preco viper m3", "comprar uma tv lg 50 ate 3000 reais",
		"mouse pad xl", "echo dot 5", "ryzen 5 7600", "pc gamer", "promoção de tv lg",
		"exemplo viper m3 até 4500 reais", "máquina de café", "maquina cafe", "gopro 12", "fones jbl", "galaxy s24 5g", "leite 1,5 litro", "chave 13,5cm", "mouse 2,4ghz",
	} {
		for _, path := range []string{
			"console-ps5-slim", "console-ps-5", "smart-tv-lg-50-4k", "smart-tv-lg-50-polegadas", "galaxy-s24-256gb", "galaxy-s-24", "galaxy-s24-plus",
			"mouse-viper-m3", "mouse-viper-m3-wireless", "mouse-viper-m3-sem-fio", "mouse-viper-cabeado", "hd-externo-4tb", "hd-externo-4000gb", "arroz-5kg", "arroz-5000g",
			"leite-1l", "leite-1000ml", "capinha-iphone-15", "capa-iphone-15", "carregador-notebook", "mousepad-xl", "mouse-pad-xl", "echo-dot-5-geracao",
			"processador-ryzen-5-7600", "pc-gamer", "exemplo-viper-m3", "m%C3%A1quina-de-caf%C3%A9", "maquina-cafe", "gopro-hero-12", "fone-jbl", "fones-jbl",
			"galaxy-s24-5g", "leite-1500ml", "Console-PS5", "chave-13,5cm", "mouse-2,4ghz",
		} {
			address := "https://www.loja.example/" + path
			if service.AddressFit(q, sitemap.Words(address)) == sitemap.Other {
				continue
			}
			fits++
			if !sitemap.Passes(service.AddressTerms(q), address) {
				t.Errorf("%q fits %q and was dropped", path, q)
			}
		}
	}
	if fits < 30 {
		t.Errorf("only %d pairs fit", fits)
	}
	// It is there to spare the full comparison.
	for q, path := range map[string]string{"ps5": "console-ps4", "tv lg 50": "geladeira-brastemp", "galaxy s24": "galaxy-a15", "promocao ps5": "promocao-ps4"} {
		if sitemap.Passes(service.AddressTerms(q), "https://www.loja.example/"+path) {
			t.Errorf("%q passes for %q", path, q)
		}
	}
}
