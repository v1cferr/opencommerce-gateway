package basket

import "testing"

func TestSizeOfATitle(t *testing.T) {
	for title, want := range map[string]string{
		"Leite Condensado Aurora Lata 395g":          "395 g",
		"LEITE CONDENSADO AURORA 395 G LATA":         "395 g",
		"Açúcar Refinado Serra 1kg":                  "1000 g",
		"Açúcar Refinado Serra 1,5 Kg":               "1500 g",
		"Açúcar Refinado Serra 0,395 kg":             "395 g",
		"Açúcar Cristal 1.000 g":                     "1000 g",
		"Leite Integral Vale 1L":                     "1000 ml",
		"Leite Integral Vale 1 Litro":                "1000 ml",
		"Leite Integral Vale 200 ml":                 "200 ml",
		"Leite Integral Vale 12x1L":                  "12000 ml",
		"Leite Condensado Aurora 3 latas de 395 g":   "1185 g",
		"Leite Condensado Aurora 3 unidades de 395g": "1185 g",
		"Creme de Leite Leve Caixinha 200g":          "200 g", // light, not "take 3"
		"Ovos Brancos Granja Sol 12 unidades":        "12 un",
		"Ovos Brancos Granja Sol c/ 30 un.":          "30 un",
		"Ovos Vermelhos 20 Ovos":                     "20 un",
		"Ovos Caipira Dúzia":                         "12 un",
		"Ovos Caipira 1 dúzia":                       "12 un",
		"Ovos Caipira 2 dúzias":                      "24 un",
		"Ovos Caipira meia dúzia":                    "6 un",
		"Ovos Brancos 1 dúzia 12 unidades":           "12 un",
		"Leite Condensado Aurora 395g 1 unidade":     "395 g",
		"Leite Integral Vale 1L garrafa":             "1000 ml",
		"2 em 1 Shampoo Aurora 400ml":                "400 ml",
		"Café Aurora 3 em 1 Solúvel 500g":            "500 g",
		"3 Aurora Leite Condensado 395g":             "", // three of them, or a name such as "3 Corações"
		"Leite Integral Vale 1L 1 caixa":             "1000 ml",
		"Leite Integral Vale Caixa 1L":               "1000 ml",
		"Suco Aurora 200ml 12 em 1":                  "",
		"Caixa 12 em 1 Leite Aurora 1L":              "",
		"Achocolatado Lume 2 em 1 370g":              "370 g",
		"Leite Integral 3% Vale 1L":                  "1000 ml",
		"Creme de Leite Caixa com 24 Latas de 300g":  "7200 g",
		"Nescau 2.0 Lata 400g":                       "400 g",
		"Molho com 4 queijos 300g":                   "300 g",
		"Farinha de Trigo 1kg Tipo 1":                "1000 g",
		"Café 500g 100% Arábica":                     "500 g",
		"Leite 1L 3,5% de gordura":                   "1000 ml",
		"Papel Higiênico Folha Dupla 12 rolos 30m":   "12 un",
		"Papel Higiênico Macio 30m com 4 Rolos":      "4 un",
		"Papel Toalha Lume 1 rolo":                   "1 un",
		"Creme de Leite Vale Tetra Pack 200g":        "200 g", // a kind of box
		"Leite Integral Vale 1L Tetra Pak":           "1000 ml",
		"Arroz Agulhinha Serra 5kg Tipo 2":           "5000 g", // a grade
		"Massa com Ovos Lume 500g Espaguete Nº 8":    "500 g",  // a shape
		"Massa com Ovos Lume 500g Espaguete N.8":     "500 g",
		"Massa com Ovos Lume 500g n° 12":             "500 g",
		// It cannot be told, so nothing is said.
		"Batata Lavada 1 Unidade Aprox 180g":       "", // the price may be of a kilo
		"Batata Lavada Aprox. 180g":                "",
		"Presunto Serra 800g (Aprox.)":             "",
		"Presunto Serra aproximadamente 800 g":     "",
		"Queijo Minas Vale Peso Médio 500g":        "",
		"Queijo Minas Vale 500g peso variável":     "",
		"Leite Integral 1L Tetra Pack pack 12":     "",
		"Leite Integral 1L n 12 caixas":            "",
		"Papel Higiênico Leve 12 Pague 11 rolos":   "",
		"12 Leite Integral 1L":                     "",
		"4 Iogurtes Morango 170g":                  "",
		"Leite (12) 1L":                            "",
		"Leite 6/1L":                               "",
		"Leite condensado 395g duo":                "",
		"Leite 1L+1L":                              "",
		"Leite 1L dz":                              "",
		"Gelatina Lume 20g 12 envelopes":           "",
		"Sabonete Lume 90g 6 barras":               "",
		"Leite 1L engradado 12":                    "",
		"Leite 1L fd 12":                           "",
		"Leite 1L 12 embalagens":                   "",
		"Açúcar 1kg 10 sacos":                      "",
		"Café 500g 2 vidros":                       "",
		"Nescau 370g 2 refis":                      "",
		"Leite condensado 395g*3":                  "",
		"Leite condensado 395g (12)":               "",
		"Leite condensado 395g 12pct":              "",
		"6 barras de Sabonete 90g":                 "",
		"Leite c/ 12 1L":                           "",
		"Leite com 12 - 1L":                        "",
		"Creme de Leite Caixa com 24 Latas 300g":   "",
		"Leite Integral 1L Caixa 12":               "",
		"Leite Integral 1L Caixa com 12":           "",
		"Leite Integral 1L cx 12":                  "",
		"Leite Integral 1L cx c/ 12":               "",
		"Leite 1L x 12":                            "",
		"Leite 1L x12":                             "",
		"Leite 1L (12x)":                           "",
		"Leite Integral 1L 6 garrafas":             "",
		"Leite Integral 1L com 6":                  "",
		"Leite Condensado 395g - 3 latas":          "",
		"Leite Condensado 395g 3 lts":              "",
		"Leite Condensado Aurora":                  "",
		"Kit 3 Leite Condensado Aurora 395g":       "",
		"Leve 3 Pague 2 Leite Condensado 395g":     "",
		"Leite Condensado Aurora 395g Leve 3":      "",
		"Leite Condensado Aurora 395g 27 unidades": "",
		"Achocolatado Lume 370g grátis 40g":        "",
		"Leite Condensado Aurora 395g fardo":       "",
		"Açúcar 0,0005 kg":                         "",
		"Achocolatado Lume 2.0":                    "",
		"Açúcar 99999999999999999999 kg":           "",
		"Açúcar 0 kg":                              "",
	} {
		got, ok := SizeOf(title)
		if text := got.String(); ok != (want != "") || ok && text != want {
			t.Errorf("%q: %q, %v; want %q", title, text, ok, want)
		}
	}
}

func TestParseAmount(t *testing.T) {
	for s, want := range map[string]Amount{"395 g": {395, Gram}, "1,5 kg": {1500, Gram}, "1 l": {1000, Millilitre}, "3 un": {3, Piece}, "1 dúzia": {12, Piece}} {
		if got, err := ParseAmount(s); err != nil || got != want {
			t.Errorf("%q: %v, %v", s, got, err)
		}
	}
	for _, s := range []string{"", "3", "g", "3 xícaras", "0 g", "-1 g", "395 g de leite", "2 de 100 g e mais"} {
		if got, err := ParseAmount(s); err == nil {
			t.Errorf("%q was read as %v", s, got)
		}
	}
}

// A spoon often holds a fraction of a gram. What the recipe takes of it is
// rounded up once, after counting the spoons.
func TestParseEach(t *testing.T) {
	for _, c := range []struct {
		each string
		n    int64
		want Amount
	}{
		{"12.5 g", 16, Amount{200, Gram}},
		{"12,5 g", 3, Amount{38, Gram}},
		{"0.5 ml", 1, Amount{1, Millilitre}},
		{"0,0125 kg", 2, Amount{25, Gram}},
		{"24 g", 16, Amount{384, Gram}},
		{"1 dúzia", 2, Amount{24, Piece}},
		{"1.000 g", 2, Amount{2000, Gram}},
	} {
		if got, err := ParseEach(c.each, c.n); err != nil || got != c.want {
			t.Errorf("%d x %q: %v, %v", c.n, c.each, got, err)
		}
	}
	for each, n := range map[string]int64{"0 g": 4, "0.0 g": 4, "-1 g": 4, "1.5 un": 2, "12.5 g de Nescau": 1, "": 1, "24 g": 0, "500 kg": 3, "1 g": 1 << 62, "0.5 g": 1<<62 + 1} {
		if got, err := ParseEach(each, n); err == nil {
			t.Errorf("%d x %q was read as %v", n, each, got)
		}
	}
}
