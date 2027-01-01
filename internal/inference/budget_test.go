package inference

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var schema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["ok"],"properties":{"ok":{"type":"boolean"}}}`)

func request() Request {
	return Request{Task: "T", Model: "claude-haiku-5-5", System: "s", Input: "i", Schema: schema, MaxTokens: 1000, Effort: "low"}
}

func answer(context.Context, Request) (Response, error) {
	return Response{Model: "claude-haiku-5-5", Output: json.RawMessage(`{"ok":true}`), Usage: Usage{Input: 1000, Output: 100}}, nil
}

func ledger(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "private", "ledger.jsonl")
	if err := NewLedger(path, Ceiling, Ceiling); err != nil {
		t.Fatal(err)
	}
	return path
}

func guard(t *testing.T, l Limits, next Func) *Guard {
	t.Helper()
	g, err := NewGuard(next, ledger(t), l)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func limits() Limits {
	return Limits{TotalMicroUSD: 1_000_000, DayMicroUSD: 1_000_000, TaskMicroUSD: 1_000_000, CallsPerTask: 100, Concurrent: 4}
}

func TestCostIsExact(t *testing.T) {
	// 1,000,000 tokens of each kind, in dollars from the price list.
	for model, want := range map[string]int64{"claude-opus-5-6": 29_200_000, "claude-sonnet-5-6": 14_600_000, "claude-haiku-5-5": 735_000} {
		if got := prices[model].cost(Usage{1e6, 1e6, 1e6, 1e6}); got != want {
			t.Errorf("%s: %d, want %d", model, got, want)
		}
	}
	if got := prices["claude-haiku-5-5"].cost(Usage{Input: 1}); got != 1 {
		t.Errorf("a fraction was rounded down to %d", got)
	}
}

func TestGuardRecordsWhatWasSpent(t *testing.T) {
	g := guard(t, limits(), answer)
	r, err := g.Complete(context.Background(), request())
	if err != nil || r.CostMicroUSD != 150 { // 1000 × 0.10 + 100 × 0.50, per million
		t.Fatalf("%+v, %v", r, err)
	}
	s, err := g.Spent()
	if err != nil || s.TotalMicroUSD != 150 || s.Calls != 1 || s.Usage != (Usage{Input: 1000, Output: 100}) || s.ByTask["T"] != 150 {
		t.Errorf("%+v, %v", s, err)
	}
	b, _ := os.ReadFile(g.path)
	if i, err := os.Stat(g.path); err != nil || i.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", i, err)
	}
	if !strings.Contains(string(b), `"model":"claude-haiku-5-5"`) || strings.Contains(string(b), `"input":"i"`) || strings.Contains(string(b), "ok") {
		t.Errorf("the ledger has no model, or has what was said: %s", b)
	}
}

// Every limit is checked before the call, with the most that it can cost.
func TestGuardRefusesBeforeSpending(t *testing.T) {
	worst, err := most(request())
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Limits){
		"total": func(l *Limits) { l.TotalMicroUSD = worst - 1 },
		"day":   func(l *Limits) { l.DayMicroUSD = worst - 1 },
		"task":  func(l *Limits) { l.TaskMicroUSD = worst - 1 },
		"calls": func(l *Limits) { l.CallsPerTask = 0 },
	} {
		l := limits()
		change(&l)
		called := false
		g := guard(t, l, func(c context.Context, r Request) (Response, error) { called = true; return answer(c, r) })
		if _, err := g.Complete(context.Background(), request()); !errors.Is(err, ErrBudget) || called {
			t.Errorf("%s: %v, called: %v", name, err, called)
		}
	}
	l := limits()
	l.TotalMicroUSD = worst
	if _, err := guard(t, l, answer).Complete(context.Background(), request()); err != nil {
		t.Errorf("a call that fits was refused: %v", err)
	}
}

func TestNobodyRaisesTheCeiling(t *testing.T) {
	l := limits()
	l.TotalMicroUSD = Ceiling + 1
	if _, err := NewGuard(Func(answer), ledger(t), l); err == nil {
		t.Error("the research budget can be exceeded by configuration")
	}
}

// What may have been charged counts as spent, in full.
func TestFailuresCountUnlessNothingWasSent(t *testing.T) {
	worst, _ := most(request())
	for _, tc := range []struct {
		name string
		err  error
		want int64
	}{{"connection lost", errors.New("reset"), worst}, {"refused by us", ErrNotSent, 0}, {"an answer that does not say what it used", nil, worst}} {
		g := guard(t, limits(), func(context.Context, Request) (Response, error) {
			return Response{Output: json.RawMessage(`{"ok":true}`)}, tc.err
		})
		if _, err := g.Complete(context.Background(), request()); !errors.Is(err, tc.err) {
			t.Errorf("%s: %v", tc.name, err)
		}
		if s, _ := g.Spent(); s.TotalMicroUSD != tc.want {
			t.Errorf("%s: spent %d, want %d", tc.name, s.TotalMicroUSD, tc.want)
		}
	}
	// A bad answer has a known price.
	g := guard(t, limits(), func(c context.Context, r Request) (Response, error) {
		a, _ := answer(c, r)
		a.Output = json.RawMessage(`{"ok":"yes"}`)
		return a, nil
	})
	if _, err := g.Complete(context.Background(), request()); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("an answer of the wrong form was accepted: %v", err)
	}
	if s, _ := g.Spent(); s.TotalMicroUSD != 150 {
		t.Errorf("spent %d", s.TotalMicroUSD)
	}
	// So has one that the provider cut short.
	g = guard(t, limits(), func(c context.Context, r Request) (Response, error) {
		a, _ := answer(c, r)
		return a, ErrNoAnswer
	})
	_, _ = g.Complete(context.Background(), request())
	if s, _ := g.Spent(); s.TotalMicroUSD != 150 {
		t.Errorf("spent %d", s.TotalMicroUSD)
	}
}

// A reservation that a crash left open is money that may be gone.
func TestOpenReservationsCount(t *testing.T) {
	g := guard(t, limits(), answer)
	if _, err := g.reserve("T", "claude-haiku-5-5", 700); err != nil {
		t.Fatal(err)
	}
	again, err := NewGuard(Func(answer), g.path, limits())
	if err != nil {
		t.Fatal(err)
	}
	if s, err := again.Spent(); err != nil || s.TotalMicroUSD != 700 {
		t.Errorf("%+v, %v", s, err)
	}
	// A ledger that cannot be read does not mean that nothing was spent.
	if err := os.WriteFile(g.path, []byte("{\"id\":\"a\",\"micro\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := again.Complete(context.Background(), request()); err == nil {
		t.Error("a broken ledger allowed a call")
	}
}

func TestYesterdayIsNotToday(t *testing.T) {
	worst, _ := most(request())
	l := limits()
	l.DayMicroUSD = worst + 100
	g := guard(t, l, answer)
	day := time.Date(2027, 1, 4, 23, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return day }
	if _, err := g.Complete(context.Background(), request()); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Complete(context.Background(), request()); !errors.Is(err, ErrBudget) {
		t.Errorf("the limit of the day did not hold: %v", err)
	}
	day = day.Add(-48 * time.Hour)
	if _, err := g.Complete(context.Background(), request()); !errors.Is(err, ErrBudget) {
		t.Errorf("setting the clock back gave another day: %v", err)
	}
	day = day.Add(50 * time.Hour)
	if _, err := g.Complete(context.Background(), request()); err != nil {
		t.Errorf("the next day: %v", err)
	}
}

// A ledger that is not there may have been moved or misspelled. Starting it is
// a step of its own.
func TestALostLedgerIsNotAnEmptyOne(t *testing.T) {
	g := guard(t, limits(), func(context.Context, Request) (Response, error) {
		t.Error("called without a ledger")
		return Response{}, nil
	})
	if err := NewLedger(g.path, Ceiling, Ceiling); err == nil {
		t.Error("a ledger in use was started again")
	}
	if err := os.Remove(g.path); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Complete(context.Background(), request()); err == nil {
		t.Error("the ledger is gone, and nobody noticed")
	}
	if _, err := NewGuard(Func(answer), g.path, limits()); err == nil {
		t.Error("a guard was made without a ledger")
	}
}

// Two programs and many calls at once share one budget.
func TestConcurrentCallsShareTheBudget(t *testing.T) {
	worst, _ := most(request())
	l := limits()
	l.TotalMicroUSD, l.Concurrent = 5*worst, 2
	var now, peak, calls atomic.Int64
	next := Func(func(context.Context, Request) (Response, error) {
		peak.Store(max(peak.Load(), now.Add(1)))
		time.Sleep(2 * time.Millisecond)
		now.Add(-1)
		calls.Add(1)
		return Response{}, errors.New("lost") // costs the whole reservation
	})
	path := ledger(t)
	var wg sync.WaitGroup
	for range 2 {
		g, err := NewGuard(next, path, l)
		if err != nil {
			t.Fatal(err)
		}
		for range 10 {
			wg.Go(func() { _, _ = g.Complete(context.Background(), request()) })
		}
	}
	wg.Wait()
	if calls.Load() != 5 || peak.Load() > 4 {
		t.Errorf("%d calls, %d at once", calls.Load(), peak.Load())
	}
}

func TestReplay(t *testing.T) {
	dir := t.TempDir()
	calls := 0
	live := &Replay{Dir: dir, Next: guard(t, limits(), func(c context.Context, r Request) (Response, error) { calls++; return answer(c, r) })}
	first, err := live.Complete(context.Background(), request())
	if err != nil || first.Replayed {
		t.Fatalf("%+v, %v", first, err)
	}
	offline := &Replay{Dir: dir}
	r := request()
	r.Task = "another" // does not change the question
	again, err := offline.Complete(context.Background(), r)
	if err != nil || !again.Replayed || again.CostMicroUSD != 150 || string(again.Output) != string(first.Output) || calls != 1 {
		t.Errorf("%+v, %v, %d calls", again, err, calls)
	}
	for _, change := range []func(*Request){
		func(r *Request) { r.Model = "claude-opus-5-6" }, func(r *Request) { r.System += "." }, func(r *Request) { r.Input += "." },
		func(r *Request) { r.MaxTokens++ }, func(r *Request) { r.Effort = "high" }, func(r *Request) { r.Schema = json.RawMessage(`{"type":"object"}`) },
	} {
		r := request()
		change(&r)
		if _, err := offline.Complete(context.Background(), r); !errors.Is(err, ErrNotRecorded) {
			t.Errorf("%+v got the answer to another question: %v", r, err)
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	b, _ := os.ReadFile(files[0])
	if i, _ := os.Stat(files[0]); len(files) != 1 || i.Mode().Perm() != 0o600 || strings.Contains(string(b), `"input":"i"`) {
		t.Errorf("%v %s", files, b)
	}
	// Failures are not kept.
	bad := &Replay{Dir: dir, Next: Func(func(context.Context, Request) (Response, error) { return Response{}, ErrNoAnswer })}
	r.Input = "new"
	if _, err := bad.Complete(context.Background(), r); !errors.Is(err, ErrNoAnswer) {
		t.Error(err)
	}
	if _, err := offline.Complete(context.Background(), r); !errors.Is(err, ErrNotRecorded) {
		t.Errorf("a failure was kept: %v", err)
	}
}

// What a ledger was started with holds for every program that uses it.
func TestTheLimitsOfTheLedgerHold(t *testing.T) {
	worst, err := most(request())
	if err != nil {
		t.Fatal(err)
	}
	for name, l := range map[string]struct{ total, day int64 }{"total": {worst + 150, worst + 150}, "day": {10 * worst, worst + 150}} {
		path := filepath.Join(t.TempDir(), "ledger.jsonl")
		if err := NewLedger(path, l.total, l.day); err != nil {
			t.Fatal(err)
		}
		made := 0
		for range 3 { // each time another program, with larger limits of its own
			g, err := NewGuard(Func(answer), path, limits())
			if err != nil {
				t.Fatal(err)
			}
			r := request()
			r.Task = name + string(rune('a'+made))
			if _, err := g.Complete(context.Background(), r); err == nil {
				made++
			} else if !errors.Is(err, ErrBudget) || !strings.Contains(err.Error(), name) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if made != 2 { // 150 each, and the last does not fit
			t.Errorf("%s: %d calls were made", name, made)
		}
		if s, err := ReadLedger(path); err != nil || s.TotalLimit != l.total || s.DayLimit != l.day || s.TotalMicroUSD != 300 {
			t.Errorf("%s: %+v, %v", name, s, err)
		}
	}
}

func TestALedgerHasLimits(t *testing.T) {
	dir := t.TempDir()
	for name, l := range map[string]struct{ total, day int64 }{"none": {}, "no day": {total: 1}, "day over total": {1, 2}, "negative": {1, -1}, "over the ceiling": {Ceiling + 1, 1}} {
		if err := NewLedger(filepath.Join(dir, "new"), l.total, l.day); err == nil {
			t.Errorf("%s: a ledger was started", name)
		}
	}
	for name, text := range map[string]string{"empty": "", "no limits": `{"id":"a","micro_usd":1}` + "\n", "half": `{"limit_total_micro_usd":1}` + "\n", "broken": "x\n"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := NewGuard(Func(answer), path, limits()); err == nil {
			t.Errorf("%s: the ledger was used", name)
		}
	}
}
