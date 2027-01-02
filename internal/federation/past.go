package federation

import (
	"slices"
	"sync"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// What a source did not have is believed for forgetAfter, as a list of products
// is, and maxNothing of them are kept. They live in memory only.
const (
	forgetAfter = 24 * time.Hour
	maxNothing  = 200
)

// past is what the searches of one source taught about it. It has the words that
// people asked for, and nothing of what the source answered.
type past struct {
	now func() time.Time

	mu     sync.Mutex
	misses []miss
	misled time.Time // the list that left out what the source sells
	asked  int
	served int // searches with an offer that serves
}

// miss is a search that found no title with these words.
type miss struct {
	words []string
	at    time.Time
}

func within(words, of []string) bool {
	return !slices.ContainsFunc(words, func(w string) bool { return !slices.Contains(of, w) })
}

// learn takes in how a search went, when its answer was whole.
func (p *past) learn(a answer, aim *provider.Aim) {
	if aim == nil || len(aim.Words) == 0 || a.report.Outcome != OutcomeOK || a.report.Rejected > 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked++
	if slices.ContainsFunc(a.offers, aim.Serves) {
		p.served++
	}
	has := slices.ContainsFunc(a.offers, aim.Has)
	p.misses = slices.DeleteFunc(p.misses, func(m miss) bool {
		// What was found has the words of m too. What was not says so again.
		return p.old(m) || has && within(m.words, aim.Words) || !has && within(aim.Words, m.words)
	})
	if !has {
		if len(p.misses) == maxNothing {
			p.misses = p.misses[1:]
		}
		p.misses = append(p.misses, miss{slices.Clone(aim.Words), p.now()})
	}
}

func (p *past) old(m miss) bool { return p.now().Sub(m.at) >= forgetAfter }

// nothing reports whether the source had nothing for these words, or for some of
// them, and when.
func (p *past) nothing(words []string) (at time.Time, had bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range p.misses {
		if !p.old(m) && within(m.words, words) && m.at.After(at) {
			at, had = m.at, true
		}
	}
	return at, had
}

// rate is how often the source had something that serves. One that was not asked
// yet is in the middle.
func (p *past) rate() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return float64(p.served+1) / float64(p.asked+2)
}

// wrong reports whether the list of that time left out what its source sells.
func (p *past) wrong(list time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.misled.IsZero() && p.misled.Equal(list)
}

func (p *past) distrust(list time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.misled = list
}
