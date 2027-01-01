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
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/monitor"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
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
		{27000, 1000, 2, 2}, // it states the delivery again
		{27000, -1, 2, 3},   // and stops: that is news
		{27000, -1, 2, 3},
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
	same, _ := s.WatchProduct(context.Background(), WatchInput{Query: base.Query, MPN: "ab01 04640100", PriceBasis: BasisItem})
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

// One of several stores fails every other day. Its price never changed, so
// there is one alert.
func TestAStoreThatComesAndGoesAlertsOnce(t *testing.T) {
	for _, basis := range []string{BasisItem, BasisDelivered} {
		s, f := svc()
		st, clock := monitor.NewMemoryStore(), now
		s.Monitor, s.Now, s.WatchInterval = st, func() time.Time { return clock }, time.Hour
		in := WatchInput{Query: "exemplo viper m3", TargetPrice: "299.99", PriceBasis: basis}
		if basis == BasisDelivered {
			in.CEP = testCEP // no shop states the delivery
		}
		if _, err := s.WatchProduct(context.Background(), in); err != nil {
			t.Fatal(err)
		}
		sched := &monitor.Scheduler{Store: st, Check: s.CheckWatch, Now: s.Now}
		day := func(i int, a, b int64, partial bool) int {
			clock = now.Add(time.Duration(i*24) * time.Hour)
			f.res = federation.Result{Partial: partial, Sources: []federation.SourceReport{{ProviderID: "p", Outcome: federation.OutcomeOK}}}
			for d, price := range map[string]int64{"a.example": a, "b.example": b} {
				if price > 0 {
					o := mouse(d, "Mouse Exemplo Viper M3", price)
					o.ObservedAt, o.Evidence[0].RetrievedAt = clock, clock
					f.res.Offers = append(f.res.Offers, o)
				}
			}
			if _, err := sched.Tick(context.Background()); err != nil {
				t.Fatal(err)
			}
			return len(st.Alerts())
		}
		for i := range 5 {
			a := int64(25000)
			if i%2 == 1 {
				a = 0
			}
			if n := day(i, a, 31000, i%2 == 1); n != 1 {
				t.Fatalf("%s, day %d: %d alerts: %+v", basis, i, n, st.Alerts())
			}
		}
		// It really gets dearer while a third store is down, then cheaper.
		day(5, 35000, 31000, true)
		if n := day(6, 25000, 31000, false); n < 2 {
			t.Errorf("%s: a real fall was missed", basis)
		}
	}
}

// A cheaper total in another shop hides an offer that does not state its
// delivery. The offer is still there, so it is no news when it shows again. It
// is after a rise above the target, hidden or not.
func TestAHiddenOfferIsNotNews(t *testing.T) {
	s, f := svc()
	st, clock := monitor.NewMemoryStore(), now
	s.Monitor, s.Now, s.WatchInterval = st, func() time.Time { return clock }, time.Hour
	if _, err := s.WatchProduct(context.Background(), WatchInput{Query: "exemplo viper m3", TargetPrice: "299.99", PriceBasis: BasisDelivered, CEP: testCEP}); err != nil {
		t.Fatal(err)
	}
	sched := &monitor.Scheduler{Store: st, Check: s.CheckWatch, Now: s.Now}
	for i := range 12 {
		clock = now.Add(time.Duration(i*24) * time.Hour)
		price, total, want := int64(28000), 31000-int64(i%2)*3500, 1
		switch i {
		case 10:
			price, total = 35000, 31000
		case 11:
			total, want = 31000, 2
		}
		f.res.Offers = nil
		for _, o := range []commerce.Offer{
			mouse("a.example", "Mouse Exemplo Viper M3", price), mouse("c.example", "Mouse Exemplo Viper M3", 36000),
			ship(mouse("b.example", "Mouse Exemplo Viper M3", total-1000), "13560000", 1000, commerce.StatusVerified),
		} {
			o.ObservedAt, o.Evidence[0].RetrievedAt = clock, clock
			f.res.Offers = append(f.res.Offers, o)
		}
		if _, err := sched.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, a := range st.Alerts() {
			if a.Kind == monitor.AlertItemBelowTarget {
				n++
			}
		}
		if n != want {
			t.Fatalf("day %d: %d alerts", i, n)
		}
	}
}

func TestDeliveryTextIsCleaned(t *testing.T) {
	o := ship(mouse("a.example", "Mouse Exemplo Viper M3", 27000), "13560000", 0, commerce.StatusVerified)
	o.Shipping[0].Service = "Sedex\u202e\a" + strings.Repeat("x", 5000)
	out := delivered(t, o)
	if got := out.Pick.Shipping.Service; strings.ContainsAny(got, "\u202e\a") || len(got) > maxTextRunes {
		t.Errorf("service = %q", got)
	}
	if !strings.Contains(o.Shipping[0].Service, "\u202e") {
		t.Error("the provider's own copy was changed")
	}
}

func TestWatchRefusesAPartNumberThatIsNotOne(t *testing.T) {
	s, _ := svc()
	s.Monitor = monitor.NewMemoryStore()
	for _, mpn := range []string{"AB01-04640100\x00", "AB01-04640100" + strings.Repeat("-", 100)} {
		if _, err := s.WatchProduct(context.Background(), WatchInput{Query: "x", MPN: mpn}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%q: %v", mpn, err)
		}
	}
}

// Every check confirms the item's price, so the watch is not stale.
func TestWatchWithoutStatedDeliveryIsNotStale(t *testing.T) {
	s, f := svc()
	st, clock := monitor.NewMemoryStore(), now
	s.Monitor, s.Now, s.WatchInterval = st, func() time.Time { return clock }, time.Hour
	if _, err := s.WatchProduct(context.Background(), WatchInput{Query: "exemplo viper m3", PriceBasis: BasisDelivered, CEP: testCEP}); err != nil {
		t.Fatal(err)
	}
	sched := &monitor.Scheduler{Store: st, Check: s.CheckWatch, Now: s.Now}
	for i := range 6 {
		clock = now.Add(time.Duration(i*24) * time.Hour)
		o := mouse("a.example", "Mouse Exemplo Viper M3", 38999)
		o.ObservedAt, o.Evidence[0].RetrievedAt = clock, clock
		f.res.Offers = []commerce.Offer{o}
		if _, err := sched.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if l, err := s.ListWatches(context.Background(), ListWatchesInput{}); err != nil || l.Watches[0].Stale {
		t.Errorf("watch = %+v, %v", l.Watches, err)
	}
}

func TestSearchTermsLeaveThePriceOut(t *testing.T) {
	for in, want := range map[string]string{
		"Exemplo Viper M3":                "Exemplo Viper M3",
		"exemplo viper 4500 até R$ 4500":  "exemplo viper 4500",
		"exemplo viper m3 até 4500 reais": "exemplo viper m3",
	} {
		if got := strings.Join(strings.Fields(SearchTerms(in)), " "); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}

// stores drives a watch over two shops, day by day. A price of 0 is a shop
// that does not answer.
type stores struct {
	t     *testing.T
	s     *Service
	f     *fakeSearch
	st    *monitor.MemoryStore
	sched *monitor.Scheduler
	clock time.Time
}

func watchStores(t *testing.T, in WatchInput) *stores {
	s, f := svc()
	w := &stores{t: t, s: s, f: f, st: monitor.NewMemoryStore(), clock: now}
	s.Monitor, s.Now, s.WatchInterval = w.st, func() time.Time { return w.clock }, time.Hour
	if _, err := s.WatchProduct(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	w.sched = &monitor.Scheduler{Store: w.st, Check: s.CheckWatch, Now: s.Now}
	return w
}

func (w *stores) day(i int, a, b int64) (alerts int) {
	w.t.Helper()
	w.clock = now.Add(time.Duration(i*24) * time.Hour)
	w.f.res = federation.Result{Partial: a == 0 || b == 0, Sources: []federation.SourceReport{{ProviderID: "p", Outcome: federation.OutcomeOK}}}
	for d, price := range map[string]int64{"a.example": a, "b.example": b} {
		if price > 0 {
			o := mouse(d, "Mouse Exemplo Viper M3", price)
			o.ObservedAt, o.Evidence[0].RetrievedAt = w.clock, w.clock
			w.f.res.Offers = append(w.f.res.Offers, o)
		}
	}
	if _, err := w.sched.Tick(context.Background()); err != nil {
		w.t.Fatal(err)
	}
	return len(w.st.Alerts())
}

// A shop that never comes back does not hold the watch for ever.
func TestAStoreThatIsGoneLetsTheWatchGoOn(t *testing.T) {
	for _, in := range []WatchInput{
		{Query: "exemplo viper m3", TargetPrice: "299.99"},
		{Query: "exemplo viper m3", TargetPrice: "299.99", PriceBasis: BasisDelivered, CEP: testCEP},
	} {
		w := watchStores(t, in)
		if n := w.day(0, 25000, 40000); n != 1 {
			t.Fatalf("day 0: %d alerts", n)
		}
		w.day(1, 0, 40000)
		if l, err := w.s.ListWatches(context.Background(), ListWatchesInput{}); err != nil || !l.Watches[0].LastConfirmedAt.Equal(now) {
			t.Errorf("a price that was put aside counts as confirmed: %+v, %v", l.Watches, err)
		}
		for i := 2; i < 5; i++ {
			w.day(i, 0, 40000)
		}
		if n := w.day(5, 0, 26000); n < 2 {
			t.Errorf("%q: no alert for the shop that is left", in.PriceBasis)
		}
	}
}

func TestANewTargetIsMetWhileAStoreIsDown(t *testing.T) {
	in := WatchInput{Query: "exemplo viper m3", TargetPrice: "200.00"}
	w := watchStores(t, in)
	w.day(0, 25000, 31000)
	in.TargetPrice = "320.00"
	if _, err := w.s.WatchProduct(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if n := w.day(1, 0, 31000); n != 1 {
		t.Errorf("%d alerts", n)
	}
}

// The offer behind the last alert may move from one shop to another.
func TestTheLeadMovesToAnotherShop(t *testing.T) {
	w := watchStores(t, WatchInput{Query: "exemplo viper m3", TargetPrice: "299.99", PriceBasis: BasisDelivered, CEP: testCEP})
	for i, p := range [][2]int64{{25000, 40000}, {35000, 26000}, {35000, 0}, {35000, 26000}} {
		if n := w.day(i, p[0], p[1]); n != 1 {
			t.Errorf("day %d: %d alerts", i, n)
		}
	}
}

// onePage answers every address with one offer.
type onePage struct{ o commerce.Offer }

func (*onePage) Info() provider.Info { return provider.Info{ID: "p"} }
func (p *onePage) LookupOffer(context.Context, provider.OfferRef) (commerce.Offer, error) {
	return p.o, nil
}

// watched runs a daily check of a query watch on what shops offer each day.
func watched(t *testing.T, basis string, days ...[]commerce.Offer) []monitor.Alert {
	t.Helper()
	return watchedFor(t, WatchInput{Query: "exemplo viper m3", PriceBasis: basis}, -1, days...)
}

// watchedFor does it for any watch. On the day partial, a source fails.
func watchedFor(t *testing.T, in WatchInput, partial int, days ...[]commerce.Offer) []monitor.Alert {
	t.Helper()
	s, f := svc()
	st, clock := monitor.NewMemoryStore(), now
	s.Monitor, s.Now, s.WatchInterval = st, func() time.Time { return clock }, time.Hour
	in.TargetPrice = "299.99"
	if in.PriceBasis == BasisDelivered {
		in.CEP = testCEP
	}
	page := &onePage{}
	s.Verifier = page
	if _, err := s.WatchProduct(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	sched := &monitor.Scheduler{Store: st, Check: s.CheckWatch, Now: s.Now}
	for i, offers := range days {
		clock = now.Add(time.Duration(i*24) * time.Hour)
		f.res = federation.Result{Partial: i == partial, Sources: []federation.SourceReport{{ProviderID: "p", Outcome: federation.OutcomeOK}}}
		for _, o := range offers {
			o.ObservedAt, o.Evidence[0].RetrievedAt = clock, clock
			page.o = o
			f.res.Offers = append(f.res.Offers, o)
		}
		if _, err := sched.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	return st.Alerts()
}

func TestAQueryWatchSeesARestock(t *testing.T) {
	in := mouse("a.example", "Mouse Exemplo Viper M3", 25000)
	gone := mouse("a.example", "Mouse Exemplo Viper M3", 25000)
	gone.Stock = commerce.Known(commerce.StatusVerified, commerce.StockOutOfStock, "e1")
	unsure := mouse("b.example", "Mouse Exemplo Viper M3", 24000)
	unsure.Stock = commerce.Unknown[commerce.StockState]()
	var kinds []monitor.AlertKind
	for _, a := range watched(t, BasisItem, []commerce.Offer{in}, []commerce.Offer{gone}, []commerce.Offer{gone}, []commerce.Offer{in}, []commerce.Offer{in}) {
		kinds = append(kinds, a.Kind)
	}
	if !slices.Equal(kinds, []monitor.AlertKind{monitor.AlertBelowTarget, monitor.AlertBackInStock}) {
		t.Errorf("alerts: %v", kinds)
	}
	// Nor is it known when a shop did not answer.
	if got := watchedFor(t, WatchInput{Query: "exemplo viper m3", PriceBasis: BasisItem}, 1, []commerce.Offer{in}, []commerce.Offer{gone}, []commerce.Offer{in}); len(got) != 1 {
		t.Errorf("alerts: %+v", got)
	}
	// Another shop may have it: nobody knows that it is sold out.
	if got := watched(t, BasisItem, []commerce.Offer{in}, []commerce.Offer{gone, unsure}, []commerce.Offer{in}); len(got) != 1 {
		t.Errorf("alerts: %+v", got)
	}
}

// The item costs the same all the time. Only what is known of its delivery
// changes.
func TestDeliveryThatComesAndGoesIsNotNews(t *testing.T) {
	silent := func(price int64) []commerce.Offer {
		return []commerce.Offer{mouse("a.example", "Mouse Exemplo Viper M3", price)}
	}
	stated := func(price int64) []commerce.Offer {
		return []commerce.Offer{ship(mouse("a.example", "Mouse Exemplo Viper M3", price), "13560000", 6000, commerce.StatusVerified)}
	}
	if got := watched(t, BasisDelivered, silent(25000), stated(25000), silent(25000), stated(25000), silent(25000)); len(got) != 1 {
		t.Errorf("alerts: %+v", got)
	}
	page := WatchInput{URL: silent(25000)[0].URL, PriceBasis: BasisDelivered}
	if got := watchedFor(t, page, -1, silent(25000), stated(25000), silent(25000)); len(got) != 1 {
		t.Errorf("alerts of a page: %+v", got)
	}
	// It got dearer in between, so the second fall is news.
	if got := watched(t, BasisDelivered, silent(25000), stated(32000), silent(25000)); len(got) != 2 {
		t.Errorf("alerts: %+v", got)
	}
}

// The shop of the item in the first alert never answers again. Whatever the
// other shop did in the meantime, its item within the target is told once.
func TestASecondItemIsToldWhenTheFirstShopIsGone(t *testing.T) {
	const gone = 1 // the first day without an answer
	at := func(price int64) *commerce.Offer {
		o := mouse("b.example", "Mouse Exemplo Viper M3", price)
		return &o
	}
	total := func(price, delivery int64) *commerce.Offer {
		o := ship(*at(price), "13560000", delivery, commerce.StatusVerified)
		return &o
	}
	shapes := map[string]func(day int) *commerce.Offer{
		"it was there all along": func(int) *commerce.Offer { return at(26000) },
		"it came later": func(day int) *commerce.Offer {
			if day < 10 {
				return nil
			}
			return at(26000)
		},
		"it had a dearer total": func(day int) *commerce.Offer {
			if day < 10 {
				return total(31000, 1000)
			}
			return at(26000)
		},
		"it was dearer": func(day int) *commerce.Offer {
			if day < 10 {
				return at(31000)
			}
			return at(26000)
		},
		"its total comes and goes": func(day int) *commerce.Offer {
			if day%2 == 0 {
				return total(26000, 6000)
			}
			return at(26000)
		},
	}
	// The shop fails, or nobody asks it any more.
	for _, fails := range []bool{true, false} {
		for name, second := range shapes {
			theSecondIsTold(t, name, fails, gone, second)
		}
	}
}

func theSecondIsTold(t *testing.T, name string, fails bool, gone int, second func(day int) *commerce.Offer) {
	t.Helper()
	w := watchStores(t, WatchInput{Query: "exemplo viper m3", TargetPrice: "299.99", PriceBasis: BasisDelivered, CEP: testCEP})
	for day := range 31 {
		w.clock = now.Add(time.Duration(day*24) * time.Hour)
		w.f.res = federation.Result{Partial: fails && day >= gone, Sources: []federation.SourceReport{{ProviderID: "p", Outcome: federation.OutcomeOK}}}
		offers := []*commerce.Offer{second(day)}
		if day < gone {
			a := mouse("a.example", "Mouse Exemplo Viper M3", 25000)
			offers = append(offers, &a)
		}
		for _, o := range offers {
			if o != nil {
				o.ObservedAt, o.Evidence[0].RetrievedAt = w.clock, w.clock
				w.f.res.Offers = append(w.f.res.Offers, *o)
			}
		}
		if _, err := w.sched.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
		if n := len(w.st.Alerts()); day < gone+1 && n != 1 {
			t.Fatalf("%s: %d alerts on day %d: the shop may still come back", name, n, day)
		}
	}
	var got []string
	for _, a := range w.st.Alerts() {
		got = append(got, string(a.Kind)+" "+a.OfferID)
	}
	a, b := mouse("a.example", "", 1).ID, mouse("b.example", "", 1).ID
	if want := []string{"item_below_target " + a, "item_below_target " + b}; !slices.Equal(got, want) {
		t.Errorf("%s, fails %v: alerts = %v, want %v", name, fails, got, want)
	}
}

// A shop that is down for less than that is not gone: the item that it had is
// still the one that was told.
func TestAShortOutageDoesNotTellASecondItem(t *testing.T) {
	w := watchStores(t, WatchInput{Query: "exemplo viper m3", TargetPrice: "299.99", PriceBasis: BasisDelivered, CEP: testCEP})
	for day := range 30 {
		a := int64(25000)
		if day%2 == 1 {
			a = 0
		}
		if n := w.day(day, a, 26000); n != 1 {
			t.Fatalf("day %d: %d alerts: %+v", day, n, w.st.Alerts())
		}
	}
}
