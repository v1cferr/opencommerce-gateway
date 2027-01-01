package monitor

import (
	"context"
	"sort"
	"sync"
	"time"
)

// MemoryStore is an in-memory Store with the Postgres store's lease and
// dedup semantics, for tests and database-free experiments.
type MemoryStore struct {
	mu      sync.Mutex
	watches map[int64]*Watch
	alerts  []Alert
	keys    map[string]bool
	nextID  int64
}

// NewMemoryStore returns an empty store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{watches: map[int64]*Watch{}, keys: map[string]bool{}}
}

func (m *MemoryStore) CreateWatch(_ context.Context, w Watch, limit int) (Watch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	active := 0
	for _, x := range m.watches {
		if x.Active && SameTarget(*x, w) {
			if w.TargetPrice != nil && (x.TargetPrice == nil || *x.TargetPrice != *w.TargetPrice) {
				x.TargetPrice, x.Last.TargetMet, x.Last.ItemTargetMet = w.TargetPrice, false, false
				x.NextRunAt, x.LeaseUntil = w.NextRunAt, nil
			}
			return *x, nil
		}
		if x.Active {
			active++
		}
	}
	if limit > 0 && active >= limit {
		return Watch{}, ErrLimit
	}
	m.nextID++
	w.ID, w.Active = m.nextID, true
	m.watches[w.ID] = &w
	return w, nil
}

func (m *MemoryStore) ListWatches(context.Context) ([]Watch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Watch
	for _, w := range m.watches {
		if w.Active {
			out = append(out, *w)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *MemoryStore) DeactivateWatch(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.watches[id]
	if !ok || !w.Active {
		return ErrNotFound
	}
	w.Active, w.LeaseUntil = false, nil
	return nil
}

func (m *MemoryStore) Claim(_ context.Context, now time.Time, lease time.Duration, n int) ([]Watch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Watch
	ids := make([]int64, 0, len(m.watches))
	for id := range m.watches {
		ids = append(ids, id)
	}
	// Checked longest ago first, ties by id, as the Postgres store.
	sort.Slice(ids, func(i, j int) bool {
		a, b := m.watches[ids[i]], m.watches[ids[j]]
		switch {
		case a.LastRunAt == nil && b.LastRunAt == nil:
			return a.ID < b.ID
		case a.LastRunAt == nil || b.LastRunAt == nil:
			return a.LastRunAt == nil
		case !a.LastRunAt.Equal(*b.LastRunAt):
			return a.LastRunAt.Before(*b.LastRunAt)
		}
		return a.ID < b.ID
	})
	for _, id := range ids {
		w := m.watches[id]
		if len(out) == n || !w.Active || w.NextRunAt.After(now) || w.LeaseUntil != nil && !w.LeaseUntil.Before(now) {
			continue
		}
		until := now.Add(lease)
		w.LeaseUntil = &until
		out = append(out, *w)
	}
	return out, nil
}

func (m *MemoryStore) Complete(_ context.Context, w Watch, alerts []Alert) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	stored, ok := m.watches[w.ID]
	if !ok || w.LeaseUntil == nil || stored.LeaseUntil == nil || !stored.LeaseUntil.Equal(*w.LeaseUntil) {
		return ErrLeaseLost
	}
	w.LeaseUntil = nil
	*stored = w
	for _, a := range alerts {
		if m.keys[a.DedupKey] {
			continue
		}
		m.keys[a.DedupKey] = true
		a.ID, a.PriceBasis = int64(len(m.alerts)+1), w.PriceBasis
		m.alerts = append(m.alerts, a)
	}
	return nil
}

func (m *MemoryStore) ListAlerts(_ context.Context, after int64, limit int) ([]Alert, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Alert
	for _, a := range m.alerts {
		if a.ID > after && len(out) < limit {
			out = append(out, a)
		}
	}
	return out, nil
}

// Alerts returns every stored alert.
func (m *MemoryStore) Alerts() []Alert {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Alert(nil), m.alerts...)
}
