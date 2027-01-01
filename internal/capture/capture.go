// Package capture keeps what stores answered, so that a run can be repeated
// later against the same pages without asking the stores again. Captures of
// real stores hold third-party content: they stay on the machine that made
// them and never go to a repository.
package capture

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/v1cferr/opencommerce-gateway/internal/egress"
	"github.com/v1cferr/opencommerce-gateway/internal/provider/jsonld"
)

var (
	// ErrBudget means a live run used up its requests.
	ErrBudget = errors.New("capture: the run has no requests left")
	// ErrNotCaptured means a replay asked for a page that was not captured.
	ErrNotCaptured = errors.New("capture: this address was not captured")
)

// Entry is one answer, a line of the manifest. A later line for the same
// address replaces an earlier one.
type Entry struct {
	URL       string    `json:"url"`
	FinalURL  string    `json:"final_url,omitempty"` // when redirected
	Status    int       `json:"status"`
	FetchedAt time.Time `json:"fetched_at"`
	SHA256    string    `json:"sha256,omitempty"`
	Bytes     int       `json:"bytes"`
	File      string    `json:"file,omitempty"`
}

const manifest = "manifest.jsonl"

// Recorder is a Fetcher that keeps every answer in a folder.
type Recorder struct {
	next jsonld.Fetcher
	dir  string

	mu   *sync.Mutex
	left *int
	used *int
}

// Protect makes dir a folder that git ignores, even inside a repository that
// does not ignore it.
func Protect(dir string) error {
	ignore := filepath.Join(dir, ".gitignore")
	switch b, err := os.ReadFile(ignore); { //nolint:gosec // G304: the operator chooses the folder.
	case err == nil && string(b) == "*\n":
		return nil
	case err == nil:
		return fmt.Errorf("capture: %s belongs to something else: it has a .gitignore of its own", dir)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("capture: %w", err)
	}
	if err := os.WriteFile(ignore, []byte("*\n"), 0o600); err != nil {
		return fmt.Errorf("capture: %w", err)
	}
	return nil
}

// NewRecorder keeps in dir what next answers, for at most budget requests.
func NewRecorder(next jsonld.Fetcher, dir string, budget int) (*Recorder, error) {
	if err := Protect(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "pages"), 0o700); err != nil {
		return nil, fmt.Errorf("capture: %w", err)
	}
	used := 0
	return &Recorder{next: next, dir: dir, mu: &sync.Mutex{}, left: &budget, used: &used}, nil
}

// With is a recorder through another client, with the same folder and budget.
func (r *Recorder) With(next jsonld.Fetcher) *Recorder {
	c := *r
	c.next = next
	return &c
}

// Requests is how many requests were made.
func (r *Recorder) Requests() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return *r.used
}

// take spends one request.
func (r *Recorder) take() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if *r.left <= 0 {
		return ErrBudget
	}
	*r.left--
	*r.used++
	return nil
}

// Get implements jsonld.Fetcher. Each redirect is a request of its own.
func (r *Recorder) Get(ctx context.Context, raw string, onRedirect egress.RedirectCheck) (egress.Response, error) {
	if err := r.take(); err != nil {
		return egress.Response{}, err
	}
	resp, err := r.next.Get(ctx, raw, func(ctx context.Context, to *url.URL) error {
		if onRedirect != nil {
			if err := onRedirect(ctx, to); err != nil {
				return err
			}
		}
		return r.take()
	})
	if err != nil {
		return resp, err
	}
	return resp, r.keep(raw, resp)
}

func (r *Recorder) keep(raw string, resp egress.Response) error {
	e := Entry{URL: raw, Status: resp.StatusCode, FetchedAt: resp.FetchedAt, Bytes: len(resp.Body)}
	if resp.URL != nil && resp.URL.String() != raw {
		e.FinalURL = resp.URL.String()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(resp.Body) > 0 {
		sum := sha256.Sum256(resp.Body)
		e.SHA256 = hex.EncodeToString(sum[:])
		e.File = "pages/" + e.SHA256
		if err := os.WriteFile(filepath.Join(r.dir, e.File), resp.Body, 0o600); err != nil {
			return fmt.Errorf("capture: %w", err)
		}
	}
	line, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("capture: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(r.dir, manifest), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("capture: %w", err)
	}
	_, werr := f.Write(append(line, '\n'))
	return errors.Join(werr, f.Close())
}

// Replayer is a Fetcher that answers from a folder and has no network.
type Replayer struct {
	dir     string
	entries map[string]Entry
	// At, when set, is given as the time of every answer.
	At func() time.Time
	// Body, when set, may replace what an address answers.
	Body func(rawURL string, body []byte) []byte

	mu    sync.Mutex
	asked int
}

// Open reads a folder that a Recorder wrote, or a synthetic one.
func Open(dir string) (*Replayer, error) {
	b, err := os.ReadFile(filepath.Join(dir, manifest)) //nolint:gosec // G304: the operator chooses the folder.
	if err != nil {
		return nil, fmt.Errorf("capture: %w", err)
	}
	r := &Replayer{dir: dir, entries: map[string]Entry{}}
	lines := bufio.NewScanner(bytes.NewReader(b))
	lines.Buffer(nil, 1<<20)
	for n := 1; lines.Scan(); n++ {
		var e Entry
		if err := json.Unmarshal(lines.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("capture: manifest line %d: %w", n, err)
		}
		if e.File != "" && !filepath.IsLocal(e.File) {
			return nil, fmt.Errorf("capture: manifest line %d: file outside the folder", n)
		}
		r.entries[e.URL] = e
	}
	return r, lines.Err()
}

// Read gives the body of an answer. A link to a file outside the folder is an
// error.
func (r *Replayer) Read(e Entry) ([]byte, error) {
	root, err := os.OpenRoot(r.dir)
	if err != nil {
		return nil, fmt.Errorf("capture: %w", err)
	}
	defer func() { _ = root.Close() }()
	b, err := root.ReadFile(e.File)
	if err != nil {
		return nil, fmt.Errorf("capture: %w", err)
	}
	return b, nil
}

// Entries lists the last answer of each address.
func (r *Replayer) Entries() map[string]Entry { return r.entries }

// Time is when the last answer was captured.
func (r *Replayer) Time() time.Time {
	var last time.Time
	for _, e := range r.entries {
		if e.FetchedAt.After(last) {
			last = e.FetchedAt
		}
	}
	return last
}

// Requests is how many answers were given.
func (r *Replayer) Requests() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.asked
}

// Get implements jsonld.Fetcher. A file that no longer has the content it was
// captured with is an error: the run would not be the one it claims to be.
func (r *Replayer) Get(ctx context.Context, raw string, onRedirect egress.RedirectCheck) (egress.Response, error) {
	r.mu.Lock()
	r.asked++
	r.mu.Unlock()
	e, ok := r.entries[raw]
	if !ok {
		return egress.Response{}, fmt.Errorf("%w: %s", ErrNotCaptured, raw)
	}
	final := raw
	if e.FinalURL != "" {
		final = e.FinalURL
	}
	u, err := url.Parse(final)
	if err != nil {
		return egress.Response{}, fmt.Errorf("capture: %w", err)
	}
	if final != raw && onRedirect != nil {
		if err := onRedirect(ctx, u); err != nil {
			return egress.Response{}, err
		}
	}
	resp := egress.Response{URL: u, StatusCode: e.Status, FetchedAt: e.FetchedAt}
	if e.File != "" {
		if resp.Body, err = r.Read(e); err != nil {
			return egress.Response{}, err
		}
		if sum := sha256.Sum256(resp.Body); e.SHA256 != "" && hex.EncodeToString(sum[:]) != e.SHA256 {
			return egress.Response{}, fmt.Errorf("capture: %s changed since it was captured", e.File)
		}
	}
	if r.Body != nil {
		resp.Body = r.Body(raw, resp.Body)
	}
	if r.At != nil {
		resp.FetchedAt = r.At()
	}
	return resp, nil
}
