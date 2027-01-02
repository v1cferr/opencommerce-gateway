package federation

import (
	"math"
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

// past is what the searches of one source taught about it. It has the questions
// that people asked, and nothing of what the source answered.
type past struct {
	now func() time.Time

	mu     sync.Mutex
	misses []miss
	misled time.Time // the list that left out what the source sells
	asked  int
	served int // searches with an offer that serves
}

// miss is a question that the source had nothing for, in an answer of up to
// limit offers, or any number when it did not fill what it was asked for. It says nothing of any other question: with one word more, or
// less, the search of a store may find other things.
type miss struct {
	question string
	limit    int
	at       time.Time
}

// learn takes in how a search went, when its answer was whole.
func (p *past) learn(a answer, q provider.SearchQuery) {
	if q.Aim == nil || a.report.Outcome != OutcomeOK || a.report.Rejected > 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked++
	serves := slices.ContainsFunc(a.offers, q.Aim.Serves)
	if serves {
		p.served++
	}
	if q.Aim.Question == "" {
		return
	}
	has := serves || slices.ContainsFunc(a.offers, q.Aim.Has)
	p.misses = slices.DeleteFunc(p.misses, func(m miss) bool {
		return p.old(m) || m.question == q.Aim.Question && (has || m.limit <= q.Limit || len(a.offers) < q.Limit)
	})
	if !has {
		if len(p.misses) == maxNothing {
			p.misses = p.misses[1:]
		}
		limit := q.Limit
		if len(a.offers) < limit { // that was all it has
			limit = math.MaxInt
		}
		p.misses = append(p.misses, miss{q.Aim.Question, limit, p.now()})
	}
}

func (p *past) old(m miss) bool { return p.now().Sub(m.at) >= forgetAfter }

// nothing reports whether the source had nothing for this very question, and
// when. An answer of fewer offers than limit does not say so.
func (p *past) nothing(question string, limit int) (at time.Time, had bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range p.misses {
		if question != "" && m.question == question && m.limit >= limit && !p.old(m) && m.at.After(at) {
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
