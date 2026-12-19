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
	leases  map[int64]time.Time
	alerts  []Alert
	keys    map[string]bool
	nextID  int64
}

// NewMemoryStore returns an empty store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{watches: map[int64]*Watch{}, leases: map[int64]time.Time{}, keys: map[string]bool{}}
}

func (m *MemoryStore) CreateWatch(_ context.Context, w Watch) (Watch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.watches {
		if x.Active && x.Kind == w.Kind && x.Target == w.Target {
			return *x, nil
		}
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
		out = append(out, *w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *MemoryStore) CountActiveWatches(ctx context.Context) (int, error) {
	ws, _ := m.ListWatches(ctx)
	n := 0
	for _, w := range ws {
		if w.Active {
			n++
		}
	}
	return n, nil
}

func (m *MemoryStore) DeactivateWatch(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.watches[id]
	if !ok || !w.Active {
		return ErrNotFound
	}
	w.Active = false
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
	// Due order, ties by id, as the Postgres store.
	sort.Slice(ids, func(i, j int) bool {
		a, b := m.watches[ids[i]], m.watches[ids[j]]
		if !a.NextRunAt.Equal(b.NextRunAt) {
			return a.NextRunAt.Before(b.NextRunAt)
		}
		return a.ID < b.ID
	})
	for _, id := range ids {
		w := m.watches[id]
		if len(out) == n || !w.Active || w.NextRunAt.After(now) || m.leases[id].After(now) {
			continue
		}
		m.leases[id] = now.Add(lease)
		out = append(out, *w)
	}
	return out, nil
}

func (m *MemoryStore) Complete(_ context.Context, w Watch, alerts []Alert) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	stored := m.watches[w.ID]
	w.Active = stored.Active
	*stored = w
	delete(m.leases, w.ID)
	for _, a := range alerts {
		if m.keys[a.DedupKey] {
			continue
		}
		m.keys[a.DedupKey] = true
		a.ID = int64(len(m.alerts) + 1)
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
