package inference

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
)

// Ceiling is the budget of the whole research, US$ 300. Raising it is a
// decision for the source code, not for a setting.
const Ceiling int64 = 300_000_000

// Limits bound what is spent, next to those of the ledger. Zero allows
// nothing.
type Limits struct {
	TotalMicroUSD int64 // over the life of the ledger
	DayMicroUSD   int64 // UTC days
	TaskMicroUSD  int64
	CallsPerTask  int // steps
	Concurrent    int // calls at a time
}

// Guard lets a call through when the most it can cost fits in every limit. It
// writes that down before the call, and what it did cost after it.
type Guard struct {
	next   Completer
	talker Talker
	path   string
	limits Limits
	slots  chan struct{}
	now    func() time.Time
}

// header is the first line of a ledger: the limits it was started with. They
// hold for every program that uses it, whatever that program is told.
type header struct {
	Total *int64 `json:"limit_total_micro_usd"`
	Day   *int64 `json:"limit_day_micro_usd"`
}

// NewLedger starts a ledger at zero, with the most to spend from it in total
// and in one day. It never replaces one.
func NewLedger(path string, total, day int64) error {
	if total <= 0 || total > Ceiling || day <= 0 || day > total {
		return fmt.Errorf("inference: a ledger has a total limit of up to US$ %d, and a day limit within it", Ceiling/1_000_000)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("inference: ledger: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: the operator chooses the path.
	if err != nil {
		return fmt.Errorf("inference: ledger: %w", err)
	}
	return errors.Join(put(f, header{&total, &day}), f.Close())
}

// NewGuard keeps its ledger in path, which NewLedger has made. Programs that
// share the path share the budget.
func NewGuard(next Completer, path string, l Limits) (*Guard, error) {
	if l.TotalMicroUSD > Ceiling {
		return nil, fmt.Errorf("inference: the total limit is over the ceiling of US$ %d", Ceiling/1_000_000)
	}
	if l.Concurrent < 1 {
		return nil, errors.New("inference: no calls at a time are allowed")
	}
	g := &Guard{next: next, path: path, limits: l, slots: make(chan struct{}, l.Concurrent), now: time.Now}
	s, err := ReadLedger(path)
	if err != nil {
		return nil, err
	}
	g.limits.TotalMicroUSD = min(l.TotalMicroUSD, s.TotalLimit)
	g.limits.DayMicroUSD = min(l.DayMicroUSD, s.DayLimit)
	return g, nil
}

// ReadLedger says what was spent, and out of how much.
func ReadLedger(path string) (Spent, error) {
	if _, err := os.Stat(path); err != nil {
		return Spent{}, fmt.Errorf("inference: without the ledger, what was spent is not known: %w", err)
	}
	return (&Guard{path: path, now: time.Now}).Spent()
}

// entry is a line of the ledger. The last one with an id holds.
type entry struct {
	ID       string    `json:"id"`
	At       time.Time `json:"at"`
	Task     string    `json:"task"`
	Model    string    `json:"model"`
	MicroUSD int64     `json:"micro_usd"`
	Usage    Usage     `json:"usage"`
	// State is "reserved", "settled", or "unknown" when the call may have been
	// charged and nobody said how much.
	State string `json:"state"`
}

// Spent is what the ledger adds up to. Open reservations count in full.
type Spent struct {
	TotalMicroUSD int64            `json:"total_micro_usd"`
	DayMicroUSD   int64            `json:"day_micro_usd"`
	TotalLimit    int64            `json:"total_limit_micro_usd"` // of the ledger
	DayLimit      int64            `json:"day_limit_micro_usd"`
	Calls         int              `json:"calls"`
	Usage         Usage            `json:"usage"`
	ByTask        map[string]int64 `json:"by_task"`
	callsByTask   map[string]int
}

// Complete implements Completer.
func (g *Guard) Complete(ctx context.Context, r Request) (Response, error) {
	if g.next == nil {
		return Response{}, fmt.Errorf("%w: this budget is for conversations, not for questions", ErrNotSent)
	}
	schema, err := compile(r.Schema)
	if err != nil {
		return Response{}, err
	}
	worst, err := most(r)
	if err != nil {
		return Response{}, err
	}
	var res Response
	cost, err := g.spend(ctx, r.Task, r.Model, worst, func() (Usage, error) {
		var err error
		res, err = g.next.Complete(ctx, r)
		return res.Usage, err
	})
	res.CostMicroUSD = cost
	if err != nil {
		return res, err
	}
	var v any
	if err := json.Unmarshal(res.Output, &v); err != nil {
		return res, fmt.Errorf("%w: %w", ErrNoAnswer, err)
	}
	if err := schema.Validate(v); err != nil {
		return res, fmt.Errorf("%w: %w", ErrNoAnswer, err)
	}
	return res, nil
}

// spend makes a call whose worst price fits in every limit, and writes down
// what it did cost.
func (g *Guard) spend(ctx context.Context, task, model string, worst int64, call func() (Usage, error)) (cost int64, err error) {
	select {
	case g.slots <- struct{}{}:
		defer func() { <-g.slots }()
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	e, err := g.reserve(task, model, worst)
	if err != nil {
		return 0, err
	}
	used, err := call()
	switch {
	case errors.Is(err, ErrNotSent):
		e.State, e.MicroUSD = "settled", 0
	case used == (Usage{}):
		e.State = "unknown"
	default:
		e.State, e.Usage, e.MicroUSD = "settled", used, prices[model].cost(used)
	}
	if werr := g.write(e); werr != nil {
		// The reservation stays, so the budget is still safe.
		return e.MicroUSD, errors.Join(err, werr)
	}
	return e.MicroUSD, err
}

func compile(raw json.RawMessage) (*jsonschema.Resolved, error) {
	var s jsonschema.Schema
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("%w: schema: %w", ErrNotSent, err)
	}
	res, err := s.Resolve(nil)
	if err != nil {
		return nil, fmt.Errorf("%w: schema: %w", ErrNotSent, err)
	}
	return res, nil
}

func (g *Guard) reserve(task, model string, worst int64) (entry, error) {
	e := entry{ID: rand.Text(), At: g.now().UTC(), Task: task, Model: model, MicroUSD: worst, State: "reserved"}
	return e, g.locked(func(f *os.File) error {
		s, err := g.sum(f)
		if err != nil {
			return err
		}
		for _, l := range []struct {
			name        string
			used, limit int64
		}{
			{"total", s.TotalMicroUSD, g.limits.TotalMicroUSD}, {"day", s.DayMicroUSD, g.limits.DayMicroUSD}, {"task", s.ByTask[task], g.limits.TaskMicroUSD},
		} {
			if worst > l.limit-l.used {
				return fmt.Errorf("%w: it can cost US$ %.6f, and US$ %.6f of the %s limit is left", ErrBudget, usd(worst), usd(max(l.limit-l.used, 0)), l.name)
			}
		}
		if s.callsByTask[task] >= g.limits.CallsPerTask {
			return fmt.Errorf("%w: the task has made its %d calls", ErrBudget, g.limits.CallsPerTask)
		}
		return put(f, e)
	})
}

func (g *Guard) write(e entry) error {
	return g.locked(func(f *os.File) error { return put(f, e) })
}

// Spent reads the ledger.
func (g *Guard) Spent() (s Spent, err error) {
	err = g.locked(func(f *os.File) error { s, err = g.sum(f); return err })
	return s, err
}

func usd(micro int64) float64 { return float64(micro) / 1e6 }

// locked runs f with the ledger, alone among the programs that use it.
func (g *Guard) locked(f func(*os.File) error) (err error) {
	file, err := os.OpenFile(g.path, os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("inference: ledger: %w", err)
	}
	defer func() { err = errors.Join(err, file.Close()) }() // and unlocks
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX) //nolint:gosec // G115: a file descriptor fits.
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EINTR) {
			return fmt.Errorf("inference: ledger: %w", err)
		}
	}
	return f(file)
}

func put(f *os.File, line any) error {
	b, err := json.Marshal(line)
	if err != nil {
		return fmt.Errorf("inference: ledger: %w", err)
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		return fmt.Errorf("inference: ledger: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("inference: ledger: %w", err)
	}
	return nil
}

func (g *Guard) sum(f *os.File) (Spent, error) {
	s := Spent{ByTask: map[string]int64{}, callsByTask: map[string]int{}}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return s, fmt.Errorf("inference: ledger: %w", err)
	}
	last := map[string]entry{}
	sc := bufio.NewScanner(f)
	var h header
	if sc.Scan() {
		if err := json.Unmarshal(sc.Bytes(), &h); err != nil {
			h = header{}
		}
	}
	if h.Total == nil || h.Day == nil {
		return s, fmt.Errorf("inference: the ledger %s does not say how much may be spent", g.path)
	}
	s.TotalLimit, s.DayLimit = min(*h.Total, Ceiling), *h.Day
	for sc.Scan() {
		var e entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil || e.ID == "" || e.MicroUSD < 0 {
			return s, fmt.Errorf("inference: the ledger %s cannot be read, so what was spent is not known", g.path)
		}
		last[e.ID] = e
	}
	if err := sc.Err(); err != nil {
		return s, fmt.Errorf("inference: ledger: %w", err)
	}
	// What is dated later than today counts too: the clock was set back.
	today := g.now().UTC().Truncate(24 * time.Hour)
	for _, e := range last {
		s.TotalMicroUSD += e.MicroUSD
		if !e.At.Before(today) {
			s.DayMicroUSD += e.MicroUSD
		}
		s.Calls++
		s.ByTask[e.Task] += e.MicroUSD
		s.callsByTask[e.Task]++
		s.Usage.add(e.Usage)
	}
	return s, nil
}
