package sitemap

import (
	"bufio"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/provider"
)

// Many stores list only what is for sale. The page of what is sold out is still
// there, with its link, and nothing leads to it. So the addresses that leave a
// list are kept apart, each with the last day that it was on it. They are only
// addresses: the page says what it is worth now, as for any other.
const (
	// keepPast is for how many days.
	keepPast = 180
	// maxPast bounds how many, the latest first.
	maxPast = 200_000
)

func (s *Store) past() string { return filepath.Join(s.cfg.Dir, s.cfg.Host+".past") }

var seed = maphash.MakeSeed()

func pageHash(address string) uint64 { return maphash.String(seed, samePage(address)) }

// eachLine calls f with the lines of a file, until it returns false.
func eachLine(name string, f func(line string) bool) error {
	r, err := os.Open(name) //nolint:gosec // G304: a file of cfg.Dir
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	lines := bufio.NewScanner(r)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		if !f(lines.Text()) {
			return nil
		}
	}
	return lines.Err()
}

// keep writes the past listings again, for a new list that takes the place of
// the one in use.
func (s *Store) keep(newList string) error {
	i, err := os.Stat(s.index())
	if errors.Is(err, os.ErrNotExist) {
		return nil // the first list
	}
	if err != nil {
		return err
	}
	there := map[uint64]struct{}{}
	if err := eachLine(newList, func(l string) bool { there[pageHash(l)] = struct{}{}; return true }); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.cfg.Dir, ".past-*") // mode 0600
	if err != nil {
		return err
	}
	defer func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }()
	w, n := bufio.NewWriter(tmp), 0
	write := func(day, address string) bool {
		h := pageHash(address)
		if _, ok := there[h]; !ok && !isSearch(address) {
			there[h] = struct{}{}                          // once
			_, _ = io.WriteString(w, day+" "+address+"\n") // Flush has the error
			n++
		}
		return n < maxPast
	}
	last := i.ModTime().UTC().Format(time.DateOnly)
	if err := eachLine(s.index(), func(l string) bool { return write(last, l) }); err != nil {
		return err
	}
	oldest := s.cfg.Now().UTC().AddDate(0, 0, -keepPast).Format(time.DateOnly)
	if err := eachLine(s.past(), func(l string) bool {
		day, address, ok := strings.Cut(l, " ")
		return !ok || day <= oldest || write(day, address)
	}); err != nil {
		return err
	}
	if err := errors.Join(w.Flush(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.past())
}

// forget removes all that is kept of the store.
func (s *Store) forget() error {
	var errs []error
	for _, name := range []string{s.index(), s.past()} {
		if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// earlier are the pages that fit q and are not on the list: those that left it,
// and those that the gateway read before.
func (s *Store) earlier(q provider.SearchQuery, must []string, judge func(address, title string) (candidate, bool)) ([]candidate, error) {
	var out []candidate
	add := func(address, title string) {
		if c, ok := judge(address, title); ok {
			c.past = true
			out = append(out, c)
		}
	}
	for _, k := range q.Known {
		if address, ok := s.own(k.URL); ok {
			add(address, k.Title)
		}
	}
	err := eachLine(s.past(), func(l string) bool {
		if _, address, ok := strings.Cut(l, " "); ok && hasAll(address, must) {
			add(address, words(address))
		}
		return true
	})
	if err != nil {
		return nil, fmt.Errorf("sitemap: %w", err)
	}
	return out, nil
}

// Coverage says what the lists have. Counting them again is for when they
// change.
func (s *Store) Coverage() provider.Coverage {
	c := provider.Coverage{ForSaleOnly: s.cfg.ForSaleOnly}
	i, err := os.Stat(s.index())
	if err != nil {
		return c
	}
	at := i.ModTime().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.counted.at.Equal(at) {
		s.counted.at, s.counted.listed, s.counted.past = at, countLines(s.index()), countLines(s.past())
	}
	c.Listed, c.Past, c.ListedAt = s.counted.listed, s.counted.past, &at
	return c
}

func countLines(name string) (n int) {
	_ = eachLine(name, func(string) bool { n++; return true })
	return n
}
