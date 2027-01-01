package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/sitemap"
)

// market is a synthetic search result shaped like a refurbished-laptop
// search: one item at two merchants, a cheaper Pix price elsewhere, and
// cheap offers whose stock or price is not confirmed.
func market() []commerce.Offer {
	x1 := offer("lomadee", "gtin:7891234567895", "a.example", 219900, commerce.StatusVerified)
	x2 := offer("lomadee", "gtin:7891234567895", "b.example", 209900, commerce.StatusVerified)
	noStock := offer("lomadee", "gtin:7891234567888", "c.example", 189900, commerce.StatusVerified)
	noStock.Stock = commerce.Unknown[commerce.StockState]()
	noGTIN := offer("lomadee", "lomadee:opt-7", "d.example", 239900, commerce.StatusVerified)
	inferred := offer("lomadee", "gtin:7896543210982", "e.example", 150000, commerce.StatusInferred)
	pix := offer("lomadee", "gtin:7890000000013", "f.example", 229900, commerce.StatusVerified)
	pix.PixPrice = commerce.Known(commerce.StatusVerified, brl(199900), "e1")
	offers := []commerce.Offer{x1, x2, noStock, noGTIN, inferred, pix}
	for i := range offers {
		offers[i] = titled(offers[i], "Notebook Lenovo ThinkPad T480 i5")
	}
	return offers
}

func mpn(o commerce.Offer, n string) commerce.Offer {
	f := commerce.Known(commerce.StatusVerified, n, "e1")
	o.MPN = &f
	return o
}

func titled(o commerce.Offer, title string) commerce.Offer {
	t := commerce.Known(commerce.StatusVerified, title, "e1")
	o.Title = &t
	return o
}

func soldOut(o commerce.Offer) commerce.Offer {
	o.Stock = commerce.Known(commerce.StatusVerified, commerce.StockOutOfStock, "e1")
	return o
}

func TestRecommendListsOnlyWhatIsWorthChecking(t *testing.T) {
	add := func(domain string, minor int64, status commerce.Status) commerce.Offer {
		return titled(offer("lomadee", "lomadee:"+domain, domain, minor, status), "ThinkPad T480")
	}
	noPrice := add("noprice.example", 1, commerce.StatusVerified)
	noPrice.ListPrice = commerce.Unknown[commerce.Money]()
	// Its value is dearer than the pick, but one of the prices is not.
	conflict := add("conflict.example", 1, commerce.StatusVerified)
	conflict.ListPrice = commerce.Field[commerce.Money]{Status: commerce.StatusConflicting, Candidates: []commerce.Candidate[commerce.Money]{
		{Value: brl(500000), Evidence: []string{"e1"}}, {Value: brl(170000), Evidence: []string{"e1"}}}}
	offers := append(market(),
		soldOut(add("gone1.example", 1000, commerce.StatusVerified)),
		soldOut(add("gone2.example", 2000, commerce.StatusVerified)),
		add("dearer.example", 900000, commerce.StatusInferred), conflict, noPrice)
	s, _ := svc(offers...)
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "thinkpad t480", Alternatives: 4})
	if err != nil {
		t.Fatal(err)
	}
	var check []string
	for _, c := range out.ToCheck {
		check = append(check, c.Offer.Merchant.Domain)
	}
	if !slices.Equal(check, []string{"e.example", "conflict.example", "c.example", "noprice.example"}) {
		t.Errorf("to_check = %v", check)
	}
	if out.Unavailable != 2 {
		t.Errorf("unavailable = %d, want 2", out.Unavailable)
	}
}

func TestRecommendNeverPicksAnAccessory(t *testing.T) {
	phone := titled(offer("lomadee", "lomadee:1", "phone.example", 500000, commerce.StatusVerified), "Apple iPhone 15 128 GB Preto")
	cover := titled(offer("lomadee", "gtin:7891234567895", "case.example", 2990, commerce.StatusVerified), "Capa de silicone para iPhone 15")
	other := titled(offer("lomadee", "lomadee:3", "other.example", 250000, commerce.StatusVerified), "Apple iPhone 13 128GB")
	untitled := offer("lomadee", "lomadee:4", "untitled.example", 1990, commerce.StatusVerified)

	s, _ := svc(cover, other, untitled, phone)
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "iphone 15"})
	if err != nil || out.Pick == nil || out.Pick.Offer.Merchant.Domain != "phone.example" || len(out.Alternatives) != 0 {
		t.Fatalf("pick = %+v, alternatives = %v, err = %v", out.Pick, ids(out.Alternatives), err)
	}
	if out.OtherProducts != 2 || !slices.Contains(out.Caveats, CaveatOther) || !slices.Contains(out.Caveats, CaveatRelevance) {
		t.Errorf("other_products = %d, caveats = %v", out.OtherProducts, out.Caveats)
	}
	if len(out.ToCheck) != 1 || out.ToCheck[0].Offer.Merchant.Domain != "untitled.example" {
		t.Errorf("to_check = %+v, want the offer without a title", out.ToCheck)
	}

	// Asked for by GTIN, the case is what the person wants.
	out, _ = s.RecommendProducts(context.Background(), RecommendInput{Query: "iphone 15", GTIN: "7891234567895"})
	if out.Pick == nil || out.Pick.Offer.Merchant.Domain != "case.example" || slices.Contains(out.Caveats, CaveatRelevance) {
		t.Errorf("by GTIN: pick = %+v, caveats = %v", out.Pick, out.Caveats)
	}
	// Offers without a GTIN may still be the item, if their title says so.
	noGTIN := cover
	noGTIN.VariantID, noGTIN.ID, noGTIN.Merchant.Domain = "lomadee:9", "lomadee:9", "case2.example"
	s, _ = svc(noGTIN, phone)
	out, _ = s.RecommendProducts(context.Background(), RecommendInput{Query: "iphone 15", GTIN: "7891234567888"})
	if out.OtherProducts != 1 || len(out.ToCheck) != 1 || out.ToCheck[0].Offer.Merchant.Domain != "phone.example" {
		t.Errorf("without GTIN: other_products = %d, to_check = %+v", out.OtherProducts, out.ToCheck)
	}
	// A price in the text is not a limit, and the answer says so.
	out, _ = s.RecommendProducts(context.Background(), RecommendInput{Query: "iphone 15 até 3000 reais"})
	if out.Pick == nil || !slices.Contains(out.Caveats, CaveatQueryPrice) {
		t.Errorf("price in the query: pick = %+v, caveats = %v", out.Pick, out.Caveats)
	}
}

func TestTitleRelevance(t *testing.T) {
	for _, tc := range []struct {
		query, title string
		want         relevance
	}{
		{"thinkpad t480", "Notebook Lenovo ThinkPad T480 i5", relevanceMatch},
		{"thinkpad t480", "Notebook Lenovo ThinkPad T480s i5", relevanceOther},
		{"thinkpad t480", "Bateria ThinkPad T480 01AV489", relevanceOther},
		{"thinkpad t480", "Notebook ThinkPad T480 com carregador", relevanceMatch},
		{"bateria thinkpad t480", "Bateria para ThinkPad T480", relevanceMatch},
		{"suporte para notebook", "Suporte de alumínio para notebook", relevanceMatch},
		{"notebook", "Suporte de alumínio para notebook", relevanceOther},
		{"melhor chaleira elétrica", "Chaleira Eletrica 1,8 L", relevanceMatch},
		{"chaleira ele\u0301trica", "Chaleira elétrica", relevanceMatch},
		{"fones de ouvido", "Fone de Ouvido Bluetooth", relevanceMatch},
		{"iphone 15 128gb", "iPhone 15 (128 GB)", relevanceMatch},
		{"iphone 15 128 gb", "iPhone 15 128GB", relevanceMatch},
		{"iphone 15", "iPhone 13 com 15% de desconto", relevanceOther},
		{"jbl go 4", "Caixa JBL Go 3 Bluetooth 4 W", relevanceOther},
		{"jbl go 4", "Caixa de Som JBL Go 4 Azul", relevanceMatch},
		{"playstation 5", "Console PlayStation 5 Slim", relevanceMatch},
		{"playstation 5", "Jogo EA Sports FC 25 - PlayStation 5", relevanceOther},
		{"nintendo switch", "Console Nintendo Switch Lite", relevanceOther},
		{"nintendo switch lite", "Console Nintendo Switch Lite", relevanceMatch},
		{"galaxy s24", "Samsung Galaxy S24 5G 256GB", relevanceMatch},
		{"galaxy s24", "Samsung Galaxy S24 FE", relevanceOther},
		{"galaxy s24", "Samsung Galaxy S24 5G Ultra", relevanceOther},
		{"galaxy s24", "Samsung Galaxy S24+ 256GB", relevanceOther},
		{"galaxy s24+", "Samsung Galaxy S24 Plus 256GB", relevanceMatch},
		{"macbook", "Apple MacBook Pro 14", relevanceMatch},
		{"thinkpad t480", "ThinkPad T480 i5 Windows 11 Pro", relevanceMatch},
		{"notebook dell", "Memória RAM 8GB Notebook Dell", relevanceOther},
		{"air fryer", "Forro Papel Air Fryer 100 un", relevanceOther},
		{"air fryer 12 litros", "Air Fryer Mondial 12 Litros", relevanceMatch},
		{"tv 55", "Smart TV Samsung 55 polegadas", relevanceMatch},
		{"notebook até 3000 reais", "Notebook Dell Inspiron", relevanceMatch},
		{"notebook até R$ 3.000,00", "Notebook Dell Inspiron", relevanceMatch},
		{"notebook ate 3000", "Notebook Dell Inspiron", relevanceMatch},
		{"quero comprar um iphone 15", "Apple iPhone 15 128GB", relevanceMatch},
		{"iphone 15 novo", "Apple iPhone 15 128GB", relevanceMatch},
		{"iphone 15 novo", "Apple iPhone 15 128GB Seminovo", relevanceOther},
		{"iphone 15 usado", "Apple iPhone 15 128GB", relevanceOther},
		{"mouse sem fio", "Mouse com Fio USB Preto", relevanceOther},
		{"mouse sem fio", "Mouse Logitech Wireless M170", relevanceMatch},
		{"mouse com fio", "Mouse sem Fio Logitech", relevanceOther},
		{"iphone 15 pro", "Apple iPhone 15 Pro Max 256GB", relevanceOther},
		{"iphone 15 pro", "Apple iPhone 15 Pro 256GB", relevanceMatch},
		{"ps5", "Marvel's Spider-Man 2 - PS5", relevanceOther},
		{"ps5", "Controle DualSense PS5", relevanceOther},
		{"ps5", "Sony PS5 Slim Digital", relevanceMatch},
		{"playstation 5", "PlayStation 5 Slim 1TB", relevanceMatch},
		{"xbox series x", "Console Microsoft Xbox Series X 1TB", relevanceMatch},
		{"xbox series x", "Halo Infinite Xbox Series X", relevanceOther},
		{"spider-man 2 ps5", "Marvel's Spider-Man 2 - PS5", relevanceMatch},
		{"elden ring", "Jogo Elden Ring", relevanceMatch},
		{"dualsense", "Controle DualSense Branco", relevanceMatch},
		{"rtx 4060", "Placa de Vídeo RTX 4060 8GB", relevanceMatch},
		{"rtx 4060", "Notebook Gamer Acer Nitro RTX 4060", relevanceOther},
		{"notebook rtx 4060", "Notebook Gamer Acer Nitro RTX 4060", relevanceMatch},
		{"logitech mx keys", "Teclado Logitech MX Keys", relevanceMatch},
		{"kingston nv2", "SSD Kingston NV2 1TB", relevanceMatch},
		{"canon t7", "Câmera Canon T7", relevanceMatch},
		{"thinkpad t480", "Teclado ThinkPad T480 ABNT2", relevanceOther},
		{"iphone 15", "Câmera Traseira iPhone 15", relevanceOther},
		{"tv 50 polegadas", "Smart TV Samsung 50\" 4K", relevanceMatch},
		{"tv 50 polegadas", "Smart TV Samsung 50 4K", relevanceMatch},
		{"notebook 14 polegadas", "Notebook Dell 14\" i5", relevanceMatch},
		{"tv 50 polegadas", "Smart TV Samsung 43\" 4K", relevanceOther},
		{"geladeira 375 litros", "Geladeira Consul 375L", relevanceMatch},
		{"echo dot 5", "Echo Dot 5ª Geração", relevanceMatch},
		{"ipad 10", "iPad Apple (10ª geração) 64GB", relevanceMatch},
		{"ipad 10", "iPad Apple (9ª geração) 64GB", relevanceOther},
		{"fogão 4 bocas", "Fogão Atlas 4 Bocas", relevanceMatch},
		{"fogão 4 bocas", "Fogão Atlas 5 Bocas 4 Prateleiras", relevanceOther},
		{"ar condicionado 12.000 btus", "Ar Condicionado LG 12000 BTUs", relevanceMatch},
		{"notebook até 3 mil", "Notebook Dell Inspiron", relevanceMatch},
		{"notebook entre 2000 e 3000 reais", "Notebook Dell Inspiron", relevanceMatch},
		{"camisa 10 real madrid", "Camisa Atlético de Madrid 10", relevanceOther},
		{"ar condicionado lg", "Controle Remoto Ar Condicionado LG", relevanceOther},
		{"maquina de lavar electrolux", "Placa Máquina de Lavar Electrolux", relevanceOther},
		{"parafusadeira dewalt", "Carregador Parafusadeira DeWalt", relevanceOther},
		{"impressora hp", "Fonte Impressora HP", relevanceOther},
		{"canon t7", "Lente 50mm Canon T7", relevanceOther},
		{"cama casal", "Jogo de Cama Casal", relevanceOther},
		{"ventilador de teto", "Controle Ventilador de Teto Universal", relevanceOther},
		{"microondas electrolux", "Placa Microondas Electrolux", relevanceOther},
		{"power bank 10000mah", "Power Bank Baseus 10.000mAh", relevanceMatch},
		{"ipad 10", "iPad 10.2\" 9ª Geração", relevanceOther},
		{"ipad 10.2", "Apple iPad 10,2 64GB", relevanceMatch},
		{"mouse gamer", "Mouse Pad Gamer", relevanceOther},
		{"pc gamer", "Gabinete PC Gamer", relevanceOther},
		{"notebook gamer", "Mouse Gamer Notebook", relevanceOther},
		{"chuveiro lorenzetti", "Resistência Chuveiro Lorenzetti", relevanceOther},
		{"rtx 4060", "Placa de Vídeo RTX 4060 Ti", relevanceOther},
		{"processador ryzen 5", "PC Gamer Processador Ryzen 5", relevanceOther},
		{"tv samsung 55", "Smart TV Samsung 55 Ultra HD", relevanceMatch},
		{"notebook 15 polegadas", "Notebook Dell 15.6\" i5", relevanceMatch},
		{"garrafa termica 1,5 litros", "Garrafa Térmica Stanley 1.5L", relevanceMatch},
		{"ventilador 6 pas", "Ventilador Mondial 6 Pás", relevanceMatch},
		{"cabo hdmi 2 metros", "Cabo HDMI 2.1 2m", relevanceMatch},
		{"capinha iphone 15", "Capa Capinha Case iPhone 15", relevanceMatch},
		{"carregador notebook dell", "Fonte Carregador Notebook Dell", relevanceMatch},
		{"notebook abaixo de 3000", "Notebook Dell Inspiron", relevanceMatch},
		{"mouse até 50", "Mouse Logitech M90", relevanceMatch},
		{"air fryer até 12 litros", "Air Fryer Mondial 5 Litros", relevanceOther},
		{"air fryer até 12 litros", "Air Fryer Mondial 12 Litros", relevanceMatch},
		{"melhor", "O melhor produto", relevanceMatch},
		// One size in other units is the same size.
		{"hd externo 4tb", "HD Externo Seagate 4000GB", relevanceMatch},
		{"hd externo 4000 gb", "HD Externo Seagate 4 TB", relevanceMatch},
		{"hd externo 4tb", "HD Externo Seagate 4.096 GB", relevanceMatch},
		{"hd externo 4tb", "HD Externo Seagate 4500GB", relevanceOther},
		{"hd externo 4tb", "HD Externo Seagate 400GB", relevanceOther},
		{"ssd 500gb", "SSD Aurora 0,5TB", relevanceMatch},
		{"ssd 512gb", "SSD Aurora 0,5TB", relevanceOther},
		{"memoria 16gb", "Memória Aurora 16384 MB", relevanceMatch},
		{"arroz 5kg", "Arroz Aurora 5000 g", relevanceMatch},
		{"arroz 1,5 kg", "Arroz Aurora 1500g", relevanceMatch},
		{"refrigerante 1,5 l", "Refrigerante Aurora 1500ml", relevanceMatch},
		{"refrigerante 1.5 litros", "Refrigerante Aurora 1.500 ml", relevanceMatch},
		{"leite 1l", "Leite Aurora 1000ml", relevanceMatch},
		{"leite 1l", "Leite Aurora 200ml", relevanceOther},
		{"cafe 500g", "Café Aurora 0,5 kg", relevanceMatch},
		{"ssd 1gb", "SSD Aurora 480 GB 1000MB/s", relevanceOther}, // a speed
		{"cafe 500g", "Café Aurora 500 gramas", relevanceMatch},
		{"arroz 5 quilos", "Arroz Aurora 5kg", relevanceMatch},
		{"caixa d'agua 1000 l", "Caixa d'Água Aurora 1000 litros", relevanceMatch},
		{"iphone 5g", "iPhone 5G 0g", relevanceMatch},
		// A smaller number of bytes next to the capacity is a speed or a cache.
		{"pen drive 2gb", "Pen Drive Aurora 64GB leitura 2000MB", relevanceOther},
		{"pen drive 1gb", "Pen Drive 64GB 1000 MB por segundo", relevanceOther},
		{"ssd 6gb", "SSD 480GB SATA 6000Mb", relevanceOther},
		{"adaptador 1gb", "Adaptador Aurora 1000MB/s", relevanceOther},
		{"racao 15kg", "Ração Aurora 1-15000g", relevanceMatch},
		{"hd externo 4tb", "HD Externo Seagate 4000GB cache 256MB", relevanceMatch},
		// The G of a part number is not a gram.
		{"ssd kingston snv3s2000g", "SSD Kingston NV3 SNV3S/2000G", relevanceMatch},
		{"ssd kingston snv3s/2000g", "SSD Kingston NV3 SNV3S2000G", relevanceMatch},
		{"ssd kingston snv3s/2000g", "SSD Kingston SNV3S 2kg", relevanceOther},
		{"ssd kingston snv3s 2000g", "SSD Kingston NV3 SNV3S/2000G", relevanceMatch},
		{"ssd kingston snv3s/2000g", "SSD Kingston NV3 SNV3S 2000G", relevanceMatch},
		{"ssd kingston nv3 2000g", "SSD Kingston NV3 SNV3S/2000G", relevanceMatch},
		{"ssd kingston nv3 2tb", "SSD Kingston NV3 SNV3S/2000G 2000GB", relevanceMatch},
		{"ssd kingston sa400s37 960gb", "SSD Kingston A400 SA400S37 960G", relevanceOther},
		// A word with a number before a weight is not a part number.
		{"arroz 5kg", "Arroz Tipo1 5000g", relevanceMatch},
		{"racao 15kg", "Racao Golden N1 15000g", relevanceMatch},
		{"whey 1kg", "Whey Protein W100 1000g", relevanceMatch},
		{"acucar 1kg", "Acucar Aurora 10x 1000g", relevanceMatch},
		// Each of two sizes is read, wherever the first one is.
		{"ssd 2tb", "SSD Aurora (2000GB 550MB)", relevanceMatch},
		{"memoria 8gb ddr4 2666", "Memória Aurora 8GB DDR4 2666MHz", relevanceMatch},
		{"memoria 8gb ddr4 2666mhz", "Memória Aurora 8GB DDR4 2666", relevanceMatch},
		{"memoria 8gb ddr5 5600 mhz", "Memória Aurora 8GB DDR5 5600MT/s", relevanceMatch},
		{"memoria 8gb ddr4 2666", "Memória Aurora 8GB DDR4 3000MHz", relevanceOther},
		{"memoria 8gb ddr5 5600mt/s", "Memória Aurora 8GB DDR5 5600MHz", relevanceMatch},
		{"memoria ddr4 8gb 2666", "Memória Aurora 8GB 2666MHz DDR4", relevanceMatch},
		{"memoria ddr4 8gb 2666", "Memória Aurora DDR4 8GB 2666", relevanceMatch},
		// The speed of a memory is not the name of a processor.
		{"processador ryzen 5 5600", "Processador AMD Ryzen 5 7600 com memória DDR5 5600MHz", relevanceOther},
		{"processador ryzen 5 5600", "Processador AMD Ryzen 5 7600 DDR5 5600", relevanceOther},
		{"processador ryzen 5 5600", "Processador AMD Ryzen 5 5600 DDR4 3200MHz", relevanceMatch},
		{"pc gamer ryzen 5 5600 16gb ddr4 3200", "PC Gamer Ryzen 5 5600 16GB DDR4 3200MHz", relevanceMatch},
		{"pc gamer ryzen 5 5600 16gb ram", "PC Gamer Ryzen 5 7600 16GB RAM 5600MHz", relevanceOther},
		{"ssd 1tb", "1000GB 3500MB SSD Kingston", relevanceMatch},
		{"pen drive 2gb", "Pen Drive Aurora (64GB 2000MB)", relevanceOther},
		{"notebook 8gb", "Notebook Aurora 8192MB RAM 256GB SSD", relevanceMatch},
		{"notebook 8gb", "Notebook Aurora 256GB SSD 8192 MB de memória", relevanceMatch},
		// The size is one word, which is not the number of a model.
		{"galaxy s24 1tb", "Galaxy S24 1000GB Ultra", relevanceOther},
		{"echo dot 5", "Echo Dot 5000 g", relevanceOther},
		{"moto g 5", "Moto G 5000g", relevanceOther},
		// 1024 only where a thousand does not divide it.
		{"celular 128gb", "Celular Aurora 128000 MB", relevanceMatch},
		{"celular 125gb", "Celular Aurora 128000 MB", relevanceOther},
		{"memoria 3gb", "Memória Aurora 3072MB", relevanceMatch},
		// So these are one size, although one is 2.4% larger.
		{"ssd 1tb", "SSD Aurora 1024GB", relevanceMatch},
		{"ssd 1000gb", "SSD Aurora 1024GB", relevanceMatch},
		{"!!!", "Produto", relevanceUnknown},
	} {
		title := commerce.Known(commerce.StatusVerified, tc.title, "e1")
		if got := titleRelevance(tc.query, &title); got != tc.want {
			t.Errorf("%q in %q = %v, want %v", tc.query, tc.title, got, tc.want)
		}
	}
	if got := titleRelevance("fone", nil); got != relevanceUnknown {
		t.Errorf("no title = %v", got)
	}
}

func ids(cs []Choice) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Offer.Merchant.Domain)
	}
	return out
}

func TestRecommendPicksLowestConfirmedPrice(t *testing.T) {
	s, _ := svc(market()...)
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "thinkpad t480"})
	if err != nil {
		t.Fatal(err)
	}
	// The Pix price (R$1999) beats every confirmed list price.
	if out.Pick == nil || out.Pick.Offer.Merchant.Domain != "f.example" || out.Pick.PriceKind != "pix" || out.Pick.Price != brl(199900) {
		t.Fatalf("pick = %+v", out.Pick)
	}
	// Same item at two merchants is one choice, represented by the cheaper.
	if got := ids(out.Alternatives); !slices.Equal(got, []string{"b.example", "d.example"}) {
		t.Fatalf("alternatives = %v", got)
	}
	x := out.Alternatives[0]
	if x.Product != "gtin:07891234567895" || x.OtherMerchants != 1 || *x.NextPrice != brl(219900) {
		t.Errorf("grouped choice = %+v", x)
	}
	// Cheaper but unconfirmed offers are only to check, cheapest first.
	var check []string
	for _, c := range out.ToCheck {
		check = append(check, c.Offer.Merchant.Domain)
	}
	if !slices.Equal(check, []string{"e.example", "c.example"}) {
		t.Errorf("to_check = %v", check)
	}
	if out.Method != RecommendMethod || !slices.Contains(out.Caveats, CaveatPriceOnly) || out.Notice == "" {
		t.Errorf("method/caveats = %s %v", out.Method, out.Caveats)
	}
}

func TestRecommendIsDeterministic(t *testing.T) {
	offers := market()
	s, _ := svc(offers...)
	first, _ := s.RecommendProducts(context.Background(), RecommendInput{Query: "thinkpad t480"})
	slices.Reverse(offers)
	s, _ = svc(offers...)
	second, _ := s.RecommendProducts(context.Background(), RecommendInput{Query: "thinkpad t480"})
	if first.Pick.Offer.ID != second.Pick.Offer.ID || !slices.Equal(ids(first.Alternatives), ids(second.Alternatives)) {
		t.Errorf("order of provider results changed the answer: %v vs %v", ids(first.Alternatives), ids(second.Alternatives))
	}
}

func TestRecommendBudgetAndLimits(t *testing.T) {
	s, _ := svc(market()...)
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "thinkpad t480", MaxPrice: "2100.00", Alternatives: 1})
	if err != nil {
		t.Fatal(err)
	}
	// Over budget: the R$2199 and R$2399 offers. The R$2299 one costs R$1999
	// by Pix, which is within it.
	if out.Pick == nil || out.Pick.Offer.Merchant.Domain != "f.example" || !slices.Equal(ids(out.Alternatives), []string{"b.example"}) || out.Rejected != 2 {
		t.Fatalf("pick %+v alternatives %v rejected %d", out.Pick, ids(out.Alternatives), out.Rejected)
	}
	if len(out.ToCheck) > 1 {
		t.Errorf("to_check not limited: %d", len(out.ToCheck))
	}
	for _, n := range []int{-1, MaxAlternatives + 1} {
		if _, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "thinkpad t480", Alternatives: n}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("alternatives %d: %v", n, err)
		}
	}
}

func TestRecommendWithNothingConfirmed(t *testing.T) {
	s, _ := svc()
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "thinkpad t480"})
	if err != nil || out.Pick != nil || !slices.Contains(out.Caveats, CaveatNoSources) {
		t.Fatalf("no sources: %+v %v", out, err)
	}
	only := titled(offer("lomadee", "gtin:7891234567895", "a.example", 100, commerce.StatusInferred), "ThinkPad T480")
	s, f := svc(only)
	f.res.Sources = []federation.SourceReport{{ProviderID: "lomadee", Outcome: federation.OutcomeOK}}
	out, _ = s.RecommendProducts(context.Background(), RecommendInput{Query: "thinkpad t480"})
	if out.Pick != nil || !slices.Contains(out.Caveats, CaveatNoConfirmed) || len(out.ToCheck) != 1 {
		t.Fatalf("nothing confirmed: %+v", out)
	}
}

func TestRecommendCleansTitles(t *testing.T) {
	o := offer("lomadee", "gtin:7891234567895", "a.example", 100, commerce.StatusVerified)
	title := commerce.Known(commerce.StatusVerified, "ThinkPad\u202e T480\x07", "e1")
	o.Title = &title
	s, _ := svc(o)
	out, _ := s.RecommendProducts(context.Background(), RecommendInput{Query: "thinkpad t480"})
	if got := *out.Pick.Offer.Title.Value; got != "ThinkPad T480" {
		t.Errorf("title = %q", got)
	}
}

// An address is asked only for words that it cannot leave out.
func TestAddressTermsOfASpeed(t *testing.T) {
	const query, address = "memoria ddr4 8gb 2666mhz", "memoria aurora 8gb ddr4 2666"
	if AddressFit(query, address) != sitemap.Fits {
		t.Fatal("the address does not fit")
	}
	for _, w := range AddressTerms(query) {
		if !strings.Contains(address, w) {
			t.Errorf("%q is not in an address that fits", w)
		}
	}
}

// Seen with a real store: both offers of the mouse were over the limit, and
// the answer said that no price was confirmed.
func TestRecommendSaysWhatIsOverTheBudget(t *testing.T) {
	a := titled(offer("lomadee", "lomadee:a", "a.example", 35990, commerce.StatusVerified), "Mouse Exemplo Viper M3")
	b := titled(offer("lomadee", "lomadee:b", "b.example", 34990, commerce.StatusVerified), "Mouse Exemplo Viper M3")
	gone := soldOut(titled(offer("lomadee", "lomadee:c", "c.example", 30000, commerce.StatusVerified), "Mouse Exemplo Viper M3"))
	other := titled(offer("lomadee", "lomadee:d", "d.example", 30500, commerce.StatusVerified), "Mousepad para Exemplo Viper M3")
	s, _ := svc(a, b, gone, other)
	ask := func(in RecommendInput) RecommendOutput {
		t.Helper()
		in.Query = "exemplo viper m3"
		out, err := s.RecommendProducts(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	out := ask(RecommendInput{MaxPrice: "299.99"})
	if out.Pick != nil || out.OverBudget == nil || out.OverBudget.Price != brl(34990) || out.OverBudget.Total != nil {
		t.Fatalf("pick %v, over the budget %+v", out.Pick, out.OverBudget)
	}
	if !slices.Contains(out.Caveats, CaveatOverBudget) || slices.Contains(out.Caveats, CaveatNoConfirmed) {
		t.Errorf("%q", out.Caveats)
	}
	// With something to recommend, what costs more is not news.
	if out := ask(RecommendInput{MaxPrice: "350.00"}); out.Pick == nil || out.OverBudget != nil {
		t.Errorf("pick %v, over the budget %+v", out.Pick, out.OverBudget)
	}
}

func TestRecommendSaysWhatIsOverTheBudgetWithDelivery(t *testing.T) {
	near := ship(titled(offer("lomadee", "lomadee:near", "near.example", 28000, commerce.StatusVerified), "Mouse Exemplo Viper M3"), "13560000", 2500, commerce.StatusVerified) // 305.00: only the delivery is too much
	far := ship(titled(offer("lomadee", "lomadee:far", "far.example", 30100, commerce.StatusVerified), "Mouse Exemplo Viper M3"), "13560000", 1000, commerce.StatusVerified)    // 311.00
	s, _ := svc(far, near)
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "exemplo viper m3", MaxPrice: "299.99", PriceBasis: BasisDelivered, CEP: testCEP})
	if err != nil {
		t.Fatal(err)
	}
	if out.Pick != nil || out.OverBudget == nil || out.OverBudget.Price != brl(28000) || out.OverBudget.Total == nil || *out.OverBudget.Total != brl(30500) {
		t.Errorf("pick %v, over the budget %+v", out.Pick, out.OverBudget)
	}
}

// What is said to be over the budget is the product that was asked for.
func TestOverTheBudgetIsTheSameProduct(t *testing.T) {
	cover := mpn(titled(offer("lomadee", "lomadee:cover", "a.example", 30500, commerce.StatusVerified), "Capa para mouse Exemplo Viper M3 CD02-77"), "CD02-77")
	mouse := mpn(titled(offer("lomadee", "lomadee:mouse", "b.example", 35000, commerce.StatusVerified), "Mouse Exemplo Viper M3 CD02-77"), "CD02-77")
	another := mpn(titled(offer("lomadee", "lomadee:other", "c.example", 30600, commerce.StatusVerified), "Mouse Exemplo Viper M3 CD02-99"), "CD02-99")
	s, _ := svc(cover, mouse, another)
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "mouse exemplo viper m3", MPN: "CD02-77", MaxPrice: "299.99"})
	if err != nil || out.OverBudget == nil || out.OverBudget.Offer.ID != mouse.ID {
		t.Errorf("%+v, %v", out.OverBudget, err)
	}
}

// A price without the delivery is not compared with a total.
func TestOverTheBudgetPrefersATotal(t *testing.T) {
	open := titled(offer("lomadee", "lomadee:open", "a.example", 31000, commerce.StatusVerified), "Mouse Exemplo Viper M3")
	whole := ship(titled(offer("lomadee", "lomadee:whole", "b.example", 30500, commerce.StatusVerified), "Mouse Exemplo Viper M3"), "13560000", 1000, commerce.StatusVerified) // 315.00
	for _, c := range []struct {
		offers []commerce.Offer
		want   string
	}{{[]commerce.Offer{open, whole}, whole.ID}, {[]commerce.Offer{whole, open}, whole.ID}, {[]commerce.Offer{open}, open.ID}} {
		s, _ := svc(c.offers...)
		out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "exemplo viper m3", MaxPrice: "299.99", PriceBasis: BasisDelivered, CEP: testCEP})
		if err != nil || out.OverBudget == nil || out.OverBudget.Offer.ID != c.want {
			t.Errorf("%+v, %v", out.OverBudget, err)
		}
	}
}

func TestRecommendDoesNotContradictItself(t *testing.T) {
	dear := titled(offer("lomadee", "lomadee:dear", "a.example", 35000, commerce.StatusVerified), "Mouse Exemplo Viper M3")
	open := titled(offer("lomadee", "lomadee:open", "b.example", 20000, commerce.StatusInferred), "Mouse Exemplo Viper M3")
	s, f := svc(dear, open)
	f.res.Sources = []federation.SourceReport{{ProviderID: "lomadee", Outcome: federation.OutcomeOK}}
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "exemplo viper m3", MaxPrice: "299.99"})
	if err != nil || out.OverBudget == nil || len(out.ToCheck) != 1 || slices.Contains(out.Caveats, CaveatNoConfirmed) {
		t.Errorf("over %v, to check %d, %q, %v", out.OverBudget, len(out.ToCheck), out.Caveats, err)
	}
	s, f = svc()
	f.res.Sources = []federation.SourceReport{{ProviderID: "lomadee", Outcome: federation.OutcomeOK, Unread: 10}}
	out, err = s.RecommendProducts(context.Background(), RecommendInput{Query: "exemplo viper m3"})
	if err != nil || slices.Contains(out.Caveats, CaveatNothing) || !slices.Contains(out.Caveats, CaveatUnread) {
		t.Errorf("%q, %v", out.Caveats, err)
	}
}

func TestRecommendSaysWhyThereIsNothing(t *testing.T) {
	gone := soldOut(titled(offer("lomadee", "lomadee:c", "c.example", 30000, commerce.StatusVerified), "Mouse Exemplo Viper M3"))
	for want, offers := range map[string][]commerce.Offer{CaveatNothing: nil, CaveatNoneFits: {gone}} {
		s, f := svc(offers...)
		f.res.Sources = []federation.SourceReport{{ProviderID: "lomadee", Outcome: federation.OutcomeOK}}
		out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "exemplo viper m3"})
		if err != nil || !slices.Contains(out.Caveats, want) || slices.Contains(out.Caveats, CaveatNoConfirmed) {
			t.Errorf("want %q, got %q, %v", want, out.Caveats, err)
		}
	}
}

func TestRecommendSaysThatPagesWereNotRead(t *testing.T) {
	s, f := svc(market()...)
	for _, n := range []int{0, 3} {
		f.res.Sources = []federation.SourceReport{{ProviderID: "lomadee", Outcome: federation.OutcomeOK, Unread: n}}
		out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "thinkpad t480"})
		if err != nil || slices.Contains(out.Caveats, CaveatUnread) != (n > 0) {
			t.Errorf("%d: %q, %v", n, out.Caveats, err)
		}
	}
	plan, err := s.PlanBasket(context.Background(), BasketInput{Needs: []BasketNeed{{Name: "a", Query: "thinkpad", Amount: "1 un"}, {Name: "b", Query: "t480", Amount: "1 un"}}})
	if err != nil || !slices.Contains(plan.Caveats, CaveatUnread) || plan.Sources[0].Unread != 6 {
		t.Errorf("%+v, %v", plan.Sources, err)
	}
}
