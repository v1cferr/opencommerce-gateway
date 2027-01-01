package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
)

const testCEP = "13560-000" // a public CEP of São Carlos, SP

func ship(o commerce.Offer, cep string, minor int64, status commerce.Status) commerce.Offer {
	o.Shipping = append(slices.Clone(o.Shipping), commerce.ShippingQuote{
		DestinationCEP: commerce.CEP(cep), Cost: commerce.Known(status, brl(minor), "e1"), DeliveryDays: commerce.Unknown[commerce.DayRange](),
	})
	return o
}

func delivered(t *testing.T, offers ...commerce.Offer) RecommendOutput {
	t.Helper()
	s, _ := svc(offers...)
	out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "exemplo viper m3", CEP: testCEP, PriceBasis: BasisDelivered})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRanksByWhatTheBuyerPaysAtTheDoor(t *testing.T) {
	near := ship(mouse("a.example", "Mouse Exemplo Viper M3", 27000), "13560000", 4000, commerce.StatusVerified)
	free := ship(mouse("b.example", "Mouse Exemplo Viper M3", 29000), "13560000", 0, commerce.StatusVerified)
	out := delivered(t, near, free)
	if out.Pick == nil || out.Pick.Offer.Merchant.Domain != "b.example" || out.Pick.Total.AmountMinor != 29000 {
		t.Fatalf("pick = %+v", out.Pick)
	}
	if len(out.Alternatives) != 1 || out.Alternatives[0].Total.AmountMinor != 31000 || out.Alternatives[0].Price.AmountMinor != 27000 {
		t.Errorf("alternatives = %+v", out.Alternatives)
	}
	if out.Method != DeliveredMethod || slices.Contains(out.Caveats, CaveatNoShipping) {
		t.Errorf("method = %s, caveats = %q", out.Method, out.Caveats)
	}
}

func TestDeliveryThatIsNotConfirmed(t *testing.T) {
	item := mouse("a.example", "Mouse Exemplo Viper M3", 27000)
	stale := ship(item, "13560000", 1000, commerce.StatusStale)
	for name, c := range map[string]struct {
		offer     commerce.Offer
		reason    string
		estimated int64
	}{
		"not stated":  {item, "does not state", 0},
		"estimated":   {ship(item, "13560000", 1500, commerce.StatusInferred), "estimate", 28500},
		"another CEP": {ship(item, "01001000", 0, commerce.StatusVerified), "does not state", 0},
		"outdated":    {stale, "does not state", 0},
	} {
		out := delivered(t, c.offer)
		if out.Pick != nil || len(out.ToCheck) != 1 || out.ToCheck[0].Code != CheckDelivery || !strings.Contains(out.ToCheck[0].Reason, c.reason) {
			t.Errorf("%s: pick = %+v, to_check = %+v", name, out.Pick, out.ToCheck)
			continue
		}
		var got int64
		if e := out.ToCheck[0].EstimatedTotal; e != nil {
			got = e.AmountMinor
		}
		if got != c.estimated {
			t.Errorf("%s: estimated total = %d, want %d", name, got, c.estimated)
		}
	}
}

func TestDeliveredBudgetIncludesShipping(t *testing.T) {
	s, _ := svc(ship(mouse("a.example", "Mouse Exemplo Viper M3", 27900), "13560000", 2100, commerce.StatusVerified))
	for max, want := range map[string]bool{"300.00": true, "299.99": false} {
		out, err := s.RecommendProducts(context.Background(), RecommendInput{Query: "exemplo viper m3", CEP: testCEP, PriceBasis: BasisDelivered, MaxPrice: max})
		if err != nil || (out.Pick != nil) != want || out.Rejected != map[bool]int{true: 0, false: 1}[want] {
			t.Errorf("max %s: pick = %+v, rejected = %d, %v", max, out.Pick, out.Rejected, err)
		}
	}
	for _, in := range []RecommendInput{{Query: "x", PriceBasis: BasisDelivered}, {Query: "x", PriceBasis: "door", CEP: testCEP}} {
		if _, err := s.RecommendProducts(context.Background(), in); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%+v: %v", in, err)
		}
	}
}

// The matrix of OCB-BR-HW-001: a watch for R$ 299.99 delivered.
func TestDeliveredWatchMatrix(t *testing.T) {
	const cep = "13560000"
	title := "Mouse Exemplo Viper M3 com fio"
	at := func(minor int64) commerce.Offer { return mouse("a.example", title, minor) }
	conflict := ship(at(1), cep, 0, commerce.StatusVerified)
	conflict.ListPrice = commerce.Field[commerce.Money]{Status: commerce.StatusConflicting, Candidates: []commerce.Candidate[commerce.Money]{
		{Value: brl(25000), Evidence: []string{"e1"}}, {Value: brl(38900), Evidence: []string{"e1"}}}}
	old := ship(at(25000), cep, 0, commerce.StatusVerified)
	old.ObservedAt = now.Add(-25 * time.Hour)
	used := ship(at(18000), cep, 0, commerce.StatusVerified)
	u := commerce.Known(commerce.StatusVerified, commerce.ConditionUsed, "e1")
	used.Condition = &u
	other := func(name string, minor int64) commerce.Offer {
		return ship(mouse("a.example", name, minor), cep, 0, commerce.StatusVerified)
	}
	const total, item = monitor.AlertBelowTarget, monitor.AlertItemBelowTarget
	for name, c := range map[string]struct {
		offer commerce.Offer
		want  []monitor.AlertKind
	}{
		"279 + 15":             {ship(at(27900), cep, 1500, commerce.StatusVerified), []monitor.AlertKind{total}},
		"279 + 21":             {ship(at(27900), cep, 2100, commerce.StatusVerified), nil},
		"279 + 30":             {ship(at(27900), cep, 3000, commerce.StatusVerified), nil},
		"299.99, free":         {ship(at(29999), cep, 0, commerce.StatusVerified), []monitor.AlertKind{total}},
		"300, free":            {ship(at(30000), cep, 0, commerce.StatusVerified), nil},
		"V3 Pro":               {other("Mouse Exemplo Viper M3 Pro sem fio", 19900), nil},
		"V3 fast wireless":     {other("Mouse sem fio Exemplo Viper M3 HyperFast", 19900), nil},
		"V2":                   {other("Mouse Exemplo Viper M2 com fio", 15000), nil},
		"accessory":            {other("Cabo para Mouse Exemplo Viper M3 com fio", 2900), nil},
		"used":                 {used, nil},
		"sold out":             {soldOut(ship(at(25000), cep, 0, commerce.StatusVerified)), nil},
		"outdated price":       {old, nil},
		"conflicting prices":   {conflict, nil},
		"shipping unknown":     {at(27900), []monitor.AlertKind{item}},
		"shipping estimated":   {ship(at(27900), cep, 500, commerce.StatusInferred), []monitor.AlertKind{item}},
		"shipping, other CEP":  {ship(at(27900), "01001000", 0, commerce.StatusVerified), []monitor.AlertKind{item}},
		"unknown, over target": {at(30000), nil},
	} {
		s, _ := svc(c.offer)
		st := monitor.NewMemoryStore()
		s.Monitor = st
		if _, err := s.WatchProduct(context.Background(), WatchInput{Query: "Exemplo Viper M3 wired", TargetPrice: "299.99", PriceBasis: BasisDelivered, CEP: testCEP, NewOnly: true}); err != nil {
			t.Fatal(err)
		}
		sched := &monitor.Scheduler{Store: st, Check: s.CheckWatch, Now: s.Now}
		if _, err := sched.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
		var got []monitor.AlertKind
		for _, a := range st.Alerts() {
			got = append(got, a.Kind)
			if a.Kind == item && a.Price.AmountMinor != 27900 {
				t.Errorf("%s: alert price %v is not the item's", name, a.Price)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: alerts = %v, want %v", name, got, c.want)
		}
	}
}

func TestDeliveredAlertsOncePerFall(t *testing.T) {
	s, f := svc()
	st, clock := monitor.NewMemoryStore(), now
	s.Monitor, s.Now, s.WatchInterval = st, func() time.Time { return clock }, time.Hour
	if _, err := s.WatchProduct(context.Background(), WatchInput{Query: "exemplo viper m3", TargetPrice: "299.99", PriceBasis: BasisDelivered, CEP: testCEP}); err != nil {
		t.Fatal(err)
	}
	sched := &monitor.Scheduler{Store: st, Check: s.CheckWatch, Now: s.Now}
	for i, step := range []struct {
		price, shipping int64
		total, item     int // below_target and item_below_target alerts so far
	}{
		{28000, 1000, 1, 0},
		{28000, 1000, 1, 0},
		{28000, 5000, 1, 0}, // only the freight rose
		{28000, 1000, 2, 0},
		{28000, -1, 2, 1}, // the shop stopped stating it
		{28000, -1, 2, 1},
		{35000, -1, 2, 1},
		{27000, -1, 2, 2},
	} {
		clock = now.Add(time.Duration(i*24) * time.Hour)
		o := mouse("a.example", "Mouse Exemplo Viper M3", step.price)
		o.ObservedAt, o.Evidence[0].RetrievedAt = clock, clock
		if step.shipping >= 0 {
			o = ship(o, "13560000", step.shipping, commerce.StatusVerified)
		}
		f.res.Offers = []commerce.Offer{o}
		if _, err := sched.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
		n := map[monitor.AlertKind]int{}
		for _, a := range st.Alerts() {
			n[a.Kind]++
		}
		if n[monitor.AlertBelowTarget] != step.total || n[monitor.AlertItemBelowTarget] != step.item {
			t.Fatalf("step %d: %v", i, n)
		}
	}
}

// The CEP says where someone lives. It is used for the check and shown back
// only in part, and it never reaches the offer history.
func TestCEPStaysPrivate(t *testing.T) {
	s, _ := svc(ship(mouse("a.example", "Mouse Exemplo Viper M3", 27900), "13560000", 1500, commerce.StatusVerified))
	mem := &memStore{}
	s.Monitor, s.Store = monitor.NewMemoryStore(), mem
	w, err := s.WatchProduct(context.Background(), WatchInput{Query: "exemplo viper m3", PriceBasis: BasisDelivered, CEP: testCEP, TargetPrice: "299.99"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckWatch(context.Background(), w.Watch); err != nil {
		t.Fatal(err)
	}
	list, _ := s.ListWatches(context.Background(), ListWatchesInput{})
	stored, _ := json.Marshal(mem.recorded())
	shown, _ := json.Marshal([]any{w, list})
	if len(mem.recorded()) == 0 {
		t.Fatal("nothing was recorded")
	}
	for what, b := range map[string][]byte{"history": stored, "watches": shown} {
		if strings.Contains(string(b), "13560000") || strings.Contains(string(b), "13560-000") {
			t.Errorf("%s has the CEP: %s", what, b)
		}
	}
	if !strings.Contains(string(shown), `"destination":"13560-***"`) {
		t.Errorf("watch = %s", shown)
	}
}

func TestWatchContextsAreSeparate(t *testing.T) {
	s, _ := svc()
	s.Monitor = monitor.NewMemoryStore()
	base := WatchInput{Query: "exemplo viper m3"}
	inputs := []WatchInput{base,
		{Query: base.Query, PriceBasis: BasisDelivered, CEP: testCEP},
		{Query: base.Query, PriceBasis: BasisDelivered, CEP: "01001-000"},
		{Query: base.Query, MPN: "AB01-04640100"},
		{Query: base.Query, NewOnly: true},
	}
	ids := map[int64]bool{}
	for range 2 {
		for _, in := range inputs {
			w, err := s.WatchProduct(context.Background(), in)
			if err != nil {
				t.Fatal(err)
			}
			ids[w.Watch.ID] = true
		}
	}
	if len(ids) != len(inputs) {
		t.Errorf("%d watches for %d contexts", len(ids), len(inputs))
	}
	same, _ := s.WatchProduct(context.Background(), WatchInput{Query: base.Query, MPN: "ab01-04640100", PriceBasis: BasisItem})
	if !ids[same.Watch.ID] {
		t.Error("the same part number in lower case made another watch")
	}
	for _, in := range []WatchInput{
		{Query: "x", PriceBasis: BasisDelivered}, {Query: "x", CEP: testCEP}, {Query: "x", PriceBasis: "door"},
		{Query: "x", PriceBasis: BasisDelivered, CEP: "123"}, {Query: "x", MPN: "V3"},
	} {
		if _, err := s.WatchProduct(context.Background(), in); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%+v: %v", in, err)
		}
	}
}
