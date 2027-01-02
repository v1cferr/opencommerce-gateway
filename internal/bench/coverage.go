package bench

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/app"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/config"
	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// Question is something to look for, and the most to pay for it, if any.
type Question struct{ Text, Max string }

// Questions reads one from each line: what to look for, and after a "|" the
// most to pay.
func Questions(r io.Reader) ([]Question, error) {
	var out []Question
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		text, limit, has := strings.Cut(lines.Text(), "|")
		q := Question{strings.TrimSpace(text), strings.TrimSpace(limit)}
		if q.Text == "" || strings.HasPrefix(q.Text, "#") {
			continue
		}
		if has {
			if _, err := commerce.Parse(q.Max, commerce.BRL); err != nil {
				return nil, fmt.Errorf("bench: %q: %w", lines.Text(), err)
			}
		}
		out = append(out, q)
	}
	if len(out) == 0 && lines.Err() == nil {
		return nil, errors.New("bench: there are no questions")
	}
	return out, lines.Err()
}

// StoreSet is a gateway with some stores.
type StoreSet struct {
	Name   string
	Config config.Config
	// Strategy is that of its questions: service.SearchInput.
	Strategy string
	// Everyone asks all of the stores every question, instead of those that seem
	// to have what it is about.
	Everyone bool
}

// CoverageInput says what to compare.
type CoverageInput struct {
	Questions []Question
	Sets      []StoreSet
	Options   app.Options
	// MaxRequests bounds the requests to stores; 0 is no bound.
	MaxRequests int
	// Keep, when set, gets every answer of the stores, which Replay then gives
	// again without asking them. Its content is theirs, and stays private.
	Keep   io.Writer
	Replay io.Reader
}

// CoverageReport says what each set of stores gave.
type CoverageReport struct {
	At   time.Time     `json:"at"`
	Sets []SetCoverage `json:"sets"`
	// Requests that the stores got. What a set asks for after another one did
	// comes from memory, and takes the time that it took.
	Requests int `json:"requests"`
}

// SetCoverage is the sum of the questions of one set.
type SetCoverage struct {
	Name string `json:"name"`
	// Answered counts the questions with something to recommend.
	Answered  int `json:"answered"`
	Raw       int `json:"raw"`
	Unique    int `json:"unique"`
	Merchants int `json:"merchants"` // with any offer for any question
	// Confirmed sums, for each question, the offers that fit it with a price
	// and a stock that are confirmed.
	Confirmed int `json:"confirmed"`
	// Serving sums the offers of each question that its words, its price and its
	// stock speak for, and Known those of all sets together.
	Serving int `json:"serving"`
	Known   int `json:"known"`
	// NotAsked sums the stores that each question left out.
	NotAsked int                       `json:"not_asked"`
	Why      map[federation.Reason]int `json:"why_not_asked,omitempty"`
	// Compared counts the questions where two or more merchants have such offers.
	Compared int `json:"compared"`
	Requests int `json:"requests"`
	// Again are the requests when each question comes a second time at once, as
	// from an agent that looks closer.
	Again       int                `json:"requests_again"`
	AgainMilli  float64            `json:"median_again_ms"`
	MedianMilli float64            `json:"median_ms"`
	WorstMilli  float64            `json:"worst_ms"`
	Questions   []QuestionCoverage `json:"questions"`
	Stores      []StoreScore       `json:"stores"`
}

// QuestionCoverage is what one question gave.
type QuestionCoverage struct {
	Question  string `json:"question"`
	Raw       int    `json:"raw"`    // offers that the stores gave
	Unique    int    `json:"unique"` // after those of one page or item at one store are joined
	Merchants int    `json:"merchants"`
	Unread    int    `json:"unread"` // pages that fit, and were not read
	// Confirmed counts offers that could be recommended, and Sellers their
	// merchants.
	Confirmed int `json:"confirmed"`
	// Serving are the offers of SetCoverage.Serving.
	Serving     []string        `json:"serving,omitempty"`
	NotAsked    int             `json:"not_asked,omitempty"`
	Sellers     int             `json:"sellers"`
	ToCheck     int             `json:"to_check"`
	OverBudget  bool            `json:"over_budget,omitempty"`
	Pick        *commerce.Money `json:"pick,omitempty"`
	Store       string          `json:"store,omitempty"`
	Title       string          `json:"title,omitempty"`
	Partial     bool            `json:"partial"`
	Requests    int             `json:"requests"`
	Again       int             `json:"requests_again"`
	AgainMillis float64         `json:"again_ms"`
	Millis      float64         `json:"ms"`
	Error       string          `json:"error,omitempty"`
}

// StoreScore is how one store did in all the questions of a set.
type StoreScore struct {
	Store string `json:"store"`
	Asked int    `json:"asked"`
	// Answered counts the searches it answered, if only to say that it has
	// nothing. Partial ones are not among them.
	Answered   int                        `json:"answered"`
	WithOffers int                        `json:"with_offers"`
	Offers     int                        `json:"offers"`
	Picks      int                        `json:"picks"`
	Failures   map[federation.Outcome]int `json:"failures,omitempty"`
	WorstMilli float64                    `json:"worst_ms"`
}

// Coverage asks the same questions to each set of stores. It says how much
// there was to choose from. If an offer is the right one is for a person.
func Coverage(ctx context.Context, in CoverageInput, logger *slog.Logger) (CoverageReport, error) {
	mem := &memory{most: in.MaxRequests, kept: map[string]*remembered{}}
	o := in.Options
	o.Fetcher = func(c egress.Config) jsonld.Fetcher {
		if in.Options.Fetcher == nil {
			return remembering{mem, egress.New(c)}
		}
		return remembering{mem, in.Options.Fetcher(c)}
	}
	rep := CoverageReport{At: time.Now().UTC()}
	if in.Replay != nil {
		last, err := mem.load(in.Replay)
		if err != nil {
			return rep, err
		}
		o.Now = func() time.Time { return last }
	}
	for _, set := range in.Sets {
		o.Everyone = set.Everyone
		svc, stores, err := app.NewService(set.Config, logger, o)
		if err != nil {
			return rep, err
		}
		// A list that is there is used again: it is read once a day.
		var wg sync.WaitGroup
		for _, st := range stores {
			if st.Listed() == 0 {
				wg.Go(func() {
					if err := st.Refresh(ctx); err != nil {
						logger.Warn("store list not read", "store", st.Info().ID, "error", err)
					}
				})
			}
		}
		wg.Wait()
		sc := SetCoverage{Name: set.Name, Why: map[federation.Reason]int{}}
		merchants, scores := map[string]bool{}, map[string]*StoreScore{}
		var took, tookAgain []float64
		for _, q := range in.Questions {
			x := askCoverage(ctx, svc, set.Strategy, q, mem, merchants, scores, sc.Why)
			sc.Questions = append(sc.Questions, x)
			sc.Raw, sc.Unique, sc.Confirmed, sc.Requests = sc.Raw+x.Raw, sc.Unique+x.Unique, sc.Confirmed+x.Confirmed, sc.Requests+x.Requests
			sc.Serving, sc.NotAsked, sc.Again = sc.Serving+len(x.Serving), sc.NotAsked+x.NotAsked, sc.Again+x.Again
			if x.Pick != nil {
				sc.Answered++
			}
			if x.Sellers > 1 {
				sc.Compared++
			}
			took, tookAgain = append(took, x.Millis), append(tookAgain, x.AgainMillis)
		}
		sc.Merchants, sc.MedianMilli, sc.WorstMilli, sc.AgainMilli = len(merchants), percentile(took, 0.5), slices.Max(took), percentile(tookAgain, 0.5)
		for _, s := range scores {
			sc.Stores = append(sc.Stores, *s)
		}
		slices.SortFunc(sc.Stores, func(a, b StoreScore) int { return cmp.Compare(a.Store, b.Store) })
		rep.Sets = append(rep.Sets, sc)
	}
	known := 0
	for i := range in.Questions {
		all := map[string]bool{}
		for _, s := range rep.Sets {
			for _, id := range s.Questions[i].Serving {
				all[id] = true
			}
		}
		known += len(all)
	}
	for i := range rep.Sets {
		rep.Sets[i].Known = known
	}
	rep.Requests = mem.real
	if in.Keep != nil {
		if err := mem.save(in.Keep); err != nil {
			return rep, err
		}
	}
	if mem.closed && mem.refused > 0 {
		return rep, fmt.Errorf("%w: %d of them, so the numbers are too low", errNotKept, mem.refused)
	}
	if mem.refused > 0 {
		return rep, fmt.Errorf("bench: %d requests were not made, over the limit of %d: the numbers are too low", mem.refused, in.MaxRequests)
	}
	return rep, ctx.Err()
}

func askCoverage(ctx context.Context, svc *service.Service, strategy string, q Question, mem *memory, merchants map[string]bool, scores map[string]*StoreScore, why map[federation.Reason]int) QuestionCoverage {
	x := QuestionCoverage{Question: q.Text}
	if q.Max != "" {
		x.Question += ", at most " + q.Max
	}
	before, start := mem.count(), time.Now()
	rec, err := svc.RecommendProducts(ctx, service.RecommendInput{Query: q.Text, MaxPrice: q.Max, Alternatives: service.MaxAlternatives, Strategy: strategy})
	x.Millis, x.Requests = float64(time.Since(start).Milliseconds()), mem.count()-before
	if err != nil {
		x.Error = err.Error()
		return x
	}
	// What pages said is kept for some minutes, so this asks for little more. It
	// has what a store could not answer in time or under its limit before.
	before, start = mem.count(), time.Now()
	again := service.SearchInput{Query: q.Text, Limit: service.MaxResults, Strategy: strategy}
	all, err := svc.SearchProducts(ctx, again)
	if err != nil {
		x.Error = err.Error()
		return x
	}
	x.Again, x.AgainMillis = mem.count()-before, float64(time.Since(start).Milliseconds())
	again.MaxPrice = q.Max
	if serves, err := svc.Serves(again); err == nil {
		for _, o := range all.Offers {
			if serves(o) {
				x.Serving = append(x.Serving, o.ID)
			}
		}
	}
	x.NotAsked = len(rec.NotAsked)
	for _, n := range rec.NotAsked {
		why[n.Reason]++
	}
	for _, s := range all.Sources {
		x.Raw += s.Offers
	}
	here := map[string]bool{}
	for _, o := range all.Offers {
		here[o.Merchant.Domain], merchants[o.Merchant.Domain] = true, true
	}
	x.Unique, x.Merchants, x.ToCheck, x.OverBudget, x.Partial = len(all.Offers), len(here), len(rec.ToCheck), rec.OverBudget != nil, rec.Partial
	sellers := map[string]bool{}
	fits := rec.Alternatives
	if rec.Pick != nil {
		fits = append([]service.Choice{*rec.Pick}, fits...)
		x.Pick, x.Store = &rec.Pick.Price, rec.Pick.Offer.Merchant.Domain
		if t := rec.Pick.Offer.Title; t != nil && t.Value != nil {
			x.Title = *t.Value
		}
	}
	for _, c := range fits {
		x.Confirmed += 1 + c.OtherMerchants
		sellers[c.Offer.Merchant.Domain] = true
		x.Sellers = max(x.Sellers, 1+c.OtherMerchants)
	}
	x.Sellers = max(x.Sellers, len(sellers))
	for _, s := range rec.Sources {
		x.Unread += s.Unread
		sc := scores[s.ProviderID]
		if sc == nil {
			sc = &StoreScore{Store: s.ProviderID, Failures: map[federation.Outcome]int{}}
			scores[s.ProviderID] = sc
		}
		sc.Asked++
		sc.Offers += s.Offers
		sc.WorstMilli = max(sc.WorstMilli, float64(s.Duration.Milliseconds()))
		if s.Outcome == federation.OutcomeOK {
			sc.Answered++
		} else {
			sc.Failures[s.Outcome]++
		}
		if s.Offers > 0 {
			sc.WithOffers++
		}
		if rec.Pick != nil && from(rec.Pick.Offer, s.ProviderID) {
			sc.Picks++
		}
	}
	return x
}

// from reports whether a source gave an offer. Stores are named by their domain.
func from(o commerce.Offer, source string) bool {
	return source == "store-"+strings.ReplaceAll(o.Merchant.Domain, ".", "-") ||
		slices.ContainsFunc(o.Evidence, func(e commerce.Evidence) bool { return e.ProviderID == source })
}

// memory answers again what a store already answered, after the time that it
// took, so that sets of stores see the same pages and no store is asked twice.
type memory struct {
	most   int  // requests that stores may get; 0 is no bound
	closed bool // no store may get any

	mu      sync.Mutex
	kept    map[string]*remembered
	asked   int // requests of the gateway, answered from memory or not
	real    int // those that a store got
	refused int
}

type remembered struct {
	once sync.Once
	resp egress.Response
	err  error
	took time.Duration
	hops int
}

func (m *memory) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.asked
}

func (m *memory) ask(ctx context.Context, key string, do func(hop func()) (egress.Response, error)) (egress.Response, error) {
	m.mu.Lock()
	k, was := m.kept[key]
	if !was {
		if m.closed {
			m.refused++
			m.mu.Unlock()
			return egress.Response{}, errNotKept
		}
		if m.most > 0 && m.real >= m.most {
			m.refused++
			m.mu.Unlock()
			return egress.Response{}, errors.New("bench: over the limit of requests")
		}
		k = &remembered{hops: 1}
		m.kept[key] = k
		m.real++
	}
	m.mu.Unlock()
	first := false
	k.once.Do(func() {
		first = true
		start := time.Now()
		k.resp, k.err = do(func() { k.hops++ })
		k.took = time.Since(start)
	})
	m.mu.Lock()
	m.asked += k.hops
	if first {
		m.real += k.hops - 1
		if ctx.Err() != nil { // it was given up, and is no answer of the store
			delete(m.kept, key)
		}
	}
	m.mu.Unlock()
	if !first {
		t := time.NewTimer(k.took)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
			return egress.Response{}, ctx.Err()
		}
	}
	return k.resp, k.err
}

type remembering struct {
	m    *memory
	next jsonld.Fetcher
}

// Get implements jsonld.Fetcher.
func (r remembering) Get(ctx context.Context, raw string, onRedirect egress.RedirectCheck) (egress.Response, error) {
	return r.m.ask(ctx, raw, func(hop func()) (egress.Response, error) {
		return r.next.Get(ctx, raw, func(ctx context.Context, u *url.URL) error {
			if onRedirect != nil {
				if err := onRedirect(ctx, u); err != nil {
					return err
				}
			}
			hop()
			return nil
		})
	})
}

// Post asks a store that answers searches.
func (r remembering) Post(ctx context.Context, raw string, body []byte) (egress.Response, error) {
	p, ok := r.next.(interface {
		Post(context.Context, string, []byte) (egress.Response, error)
	})
	if !ok {
		return egress.Response{}, errors.New("bench: these stores do not answer searches")
	}
	return r.m.ask(ctx, raw+" "+string(body), func(func()) (egress.Response, error) { return p.Post(ctx, raw, body) })
}

func share(n, of int) string {
	if of == 0 {
		return "-"
	}
	return fmt.Sprintf("%.0f%%", 100*float64(n)/float64(of))
}

// Write shows the report as Markdown.
func (r CoverageReport) Write(w io.Writer) error {
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	names := make([]string, len(r.Sets))
	for i, s := range r.Sets {
		names[i] = s.Name
	}
	p("Prices of stores at %s, read once: %d requests. It is a measurement, and not a purchase.\n\n", r.At.Format("2006-01-02 15:04 MST"), r.Requests)
	p("| | %s |\n| --- |%s\n", strings.Join(names, " | "), strings.Repeat(" ---: |", len(names)))
	for _, l := range []struct {
		name string
		of   func(SetCoverage) string
	}{
		{"Questions with a recommendation", func(s SetCoverage) string { return fmt.Sprintf("%d of %d", s.Answered, len(s.Questions)) }},
		{"Questions where 2 or more merchants compete", func(s SetCoverage) string { return fmt.Sprintf("%d of %d", s.Compared, len(s.Questions)) }},
		{"Offers read, raw", func(s SetCoverage) string { return fmt.Sprint(s.Raw) }},
		{"Offers, unique", func(s SetCoverage) string { return fmt.Sprint(s.Unique) }},
		{"Offers that fit, with price and stock confirmed", func(s SetCoverage) string { return fmt.Sprint(s.Confirmed) }},
		{"Of those that any set found, by words, price and stock", func(s SetCoverage) string { return fmt.Sprintf("%d of %d", s.Serving, s.Known) }},
		{"Unique offers that are such", func(s SetCoverage) string { return share(s.Serving, s.Unique) }},
		{"Stores left out, over all questions", func(s SetCoverage) string { return fmt.Sprint(s.NotAsked) }},
		{"Merchants with any offer", func(s SetCoverage) string { return fmt.Sprint(s.Merchants) }},
		{"Requests to stores", func(s SetCoverage) string { return fmt.Sprint(s.Requests) }},
		{"Requests when each is asked again at once", func(s SetCoverage) string { return fmt.Sprint(s.Again) }},
		{"Time of an answer, median and worst", func(s SetCoverage) string { return fmt.Sprintf("%.1f s, %.1f s", s.MedianMilli/1e3, s.WorstMilli/1e3) }},
	} {
		p("| %s |", l.name)
		for _, s := range r.Sets {
			p(" %s |", l.of(s))
		}
		p("\n")
	}
	p("\n| Question |%s\n| --- |%s\n", strings.Repeat(" Unique | Fit | Merchants that fit | Pick | Store |", len(names)), strings.Repeat(" ---: | ---: | ---: | ---: | --- |", len(names)))
	for i := range r.Sets[0].Questions {
		p("| %s |", r.Sets[0].Questions[i].Question)
		for _, s := range r.Sets {
			q := s.Questions[i]
			pick := "none"
			if q.Pick != nil {
				pick = q.Pick.String()
			} else if q.OverBudget {
				pick = "over the limit"
			}
			p(" %d | %d | %d | %s | %s |", q.Unique, q.Confirmed, q.Sellers, pick, q.Store)
		}
		p("\n")
	}
	last := r.Sets[len(r.Sets)-1]
	p("\n| Store, in %q | Answered in full | With offers | Offers | Picks | Slowest |\n| --- | ---: | ---: | ---: | ---: | ---: |\n", last.Name)
	for _, s := range last.Stores {
		p("| %s | %d of %d | %d | %d | %d | %.1f s |\n", s.Store, s.Answered, s.Asked, s.WithOffers, s.Offers, s.Picks, s.WorstMilli/1e3)
	}
	_, err := io.WriteString(w, b.String())
	return err
}
