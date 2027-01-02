package bench

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/egress"
)

// errNotKept is for what a replay asks for and the run did not.
var errNotKept = errors.New("bench: this answer was not kept")

// kept is one answer of a store, as a line of a file. It has pages of stores,
// so the file never leaves the machine.
type kept struct {
	Key    string        `json:"key"`
	URL    string        `json:"url,omitempty"`
	Status int           `json:"status,omitempty"`
	Body   []byte        `json:"body,omitempty"`
	At     time.Time     `json:"at"`
	Error  string        `json:"error,omitempty"`
	Took   time.Duration `json:"took_ns"`
	Hops   int           `json:"hops"`
}

// save writes every answer that there is.
func (m *memory) save(w io.Writer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	z := gzip.NewWriter(w)
	lines := json.NewEncoder(z)
	for key, r := range m.kept {
		k := kept{Key: key, Status: r.resp.StatusCode, Body: r.resp.Body, At: r.resp.FetchedAt, Took: r.took, Hops: r.hops}
		if r.resp.URL != nil {
			k.URL = r.resp.URL.String()
		}
		if r.err != nil {
			k.Error = r.err.Error()
		}
		if err := lines.Encode(k); err != nil {
			return fmt.Errorf("bench: %w", err)
		}
	}
	return z.Close()
}

// load fills m with what save wrote, and closes it to anything else. last is
// when the last answer came.
func (m *memory) load(r io.Reader) (last time.Time, err error) {
	z, err := gzip.NewReader(r)
	if err != nil {
		return last, fmt.Errorf("bench: %w", err)
	}
	m.closed = true
	for lines := json.NewDecoder(z); ; {
		var k kept
		if err := lines.Decode(&k); errors.Is(err, io.EOF) {
			return last, nil
		} else if err != nil {
			return last, fmt.Errorf("bench: %w", err)
		}
		a := &remembered{resp: egress.Response{StatusCode: k.Status, Body: k.Body, FetchedAt: k.At}, took: k.Took, hops: k.Hops}
		if k.Error != "" {
			a.err = errors.New(k.Error)
		}
		if k.URL != "" {
			if a.resp.URL, err = url.Parse(k.URL); err != nil {
				return last, fmt.Errorf("bench: %w", err)
			}
		}
		a.once.Do(func() {})
		m.kept[k.Key] = a
		if k.At.After(last) {
			last = k.At
		}
	}
}
