package service

import "testing"

func TestCategoryFit(t *testing.T) {
	type page struct{ path, last string }
	for _, c := range []struct {
		query string
		best  page
		worse []page // in any order, all below best
		never []page
	}{
		{
			"ssd nvme 1tb", page{"hardware ssd 2 5", "ssd 2 5"},
			[]page{{"armazenamento ssd externo", "ssd externo"}},
			[]page{{"hardware ssd 2 5 acessorios", "acessorios"}, {"hardware", "hardware"}, {"ssd cases", "ssd cases"}, {"hardware memoria ram", "memoria ram"}, {"ssd hawking 240gb sata", "ssd hawking 240gb sata"}},
		},
		{
			"mouse gamer ergonômico com fio", page{"perifericos mouse gamer html", "mouse gamer html"},
			[]page{{"Informatica Acessorios e Perifericos Mouse", "Mouse"}, {"perifericos mouses", "mouses"}},
			[]page{{"perifericos mouse pad", "mouse pad"}, {"kit teclado e mouse", "kit teclado e mouse"}, {"perifericos teclado gamer", "teclado gamer"}},
		},
		{
			"memória ddr4 32gb", page{"hardware memoria ram ddr 4", "ddr 4"},
			[]page{{"hardware memoria ram", "memoria ram"}},
			[]page{{"hardware memoria ram ddr 3 1600 mhz", "1600 mhz"}},
		},
		{"celular 128gb", page{"telefonia celulares", "celulares"}, nil, []page{{"telefonia celulares capas", "capas"}}},
		{"", page{}, nil, []page{{"hardware", "hardware"}}},
	} {
		best := CategoryFit(c.query, c.best.path, c.best.last)
		if best == 0 && c.best.path != "" {
			t.Errorf("%q: %v does not fit", c.query, c.best)
		}
		for _, w := range c.worse {
			if n := CategoryFit(c.query, w.path, w.last); n == 0 || n >= best {
				t.Errorf("%q: %v = %d, and the best is %d", c.query, w, n, best)
			}
		}
		for _, w := range c.never {
			if n := CategoryFit(c.query, w.path, w.last); n != 0 {
				t.Errorf("%q: %v = %d", c.query, w, n)
			}
		}
	}
}
