package reviewui

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// maxBody fits the longest notes on some hundred offers.
	maxBody = 4 << 20
	// stopTimeout is more than the 5 s after which the standard library
	// closes a connection that a browser opened and never used.
	stopTimeout = 8 * time.Second

	policy = "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; " +
		"form-action 'self'; base-uri 'none'; frame-ancestors 'none'"
)

//go:embed web
var web embed.FS

var pages = template.Must(template.ParseFS(web, "web/*.html"))

type server struct {
	sheet Sheet
	path  string
	port  string
	token string // what a form of this process carries

	mu      sync.Mutex
	answers Answers // as in the file; its maps are replaced, never changed
}

// Serve shows the sheet on l until ctx ends, and keeps the answers in a
// file. It starts from what the file has, and closes l in any case. The
// folder of the file must exist, and only one review can use it at a time.
func Serve(ctx context.Context, l net.Listener, s Sheet, answersPath string) error {
	defer func() { _ = l.Close() }()
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok || !addr.IP.IsLoopback() {
		return fmt.Errorf("reviewui: %s is not a loopback address: the page is for this machine only", l.Addr())
	}
	if err := s.check(); err != nil {
		return err
	}
	unlock, err := lock(filepath.Dir(answersPath))
	if err != nil {
		return err
	}
	defer unlock()
	answers, err := LoadAnswers(answersPath, s)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           newHandler(&server{sheet: s, path: answersPath, port: strconv.Itoa(addr.Port), token: rand.Text(), answers: answers}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(l) }()
	select {
	case err := <-failed:
		return fmt.Errorf("reviewui: serve: %w", err)
	case <-ctx.Done():
	}
	// An answer that is being saved is saved before this ends.
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
	defer cancel()
	if err := srv.Shutdown(stop); err != nil {
		return fmt.Errorf("reviewui: stop: %w", errors.Join(err, srv.Close()))
	}
	return nil
}

// lock keeps a second process from replacing the answers of the first.
func lock(dir string) (unlock func(), err error) {
	d, err := os.Open(dir) //nolint:gosec // G304: the operator chooses the folder.
	if err != nil {
		return nil, fmt.Errorf("reviewui: open the folder of the answers: %w", err)
	}
	if err := syscall.Flock(int(d.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil { //nolint:gosec // G115: a file descriptor fits.
		_ = d.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("reviewui: another review is open on %s", dir)
		}
		return nil, fmt.Errorf("reviewui: lock %s: %w", dir, err)
	}
	return func() { _ = d.Close() }, nil
}

func newHandler(s *server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.list)
	mux.HandleFunc("GET /q", s.show)
	mux.HandleFunc("POST /q", s.answer)
	mux.HandleFunc("GET /done", s.done)
	for _, name := range []string{"style.css", "script.js"} {
		mux.HandleFunc("GET /assets/"+name, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFileFS(w, r, web, "web/"+name)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", policy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		// In DNS rebinding another site's name leads to this machine, and
		// Host still has that name.
		if !s.ownHost(r.Host) {
			http.Error(w, "unknown Host: open the address that the terminal shows", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *server) ownHost(hostport string) bool {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil { // browsers leave out port 80
		host, port = strings.Trim(hostport, "[]"), "80"
	}
	if port != s.port {
		return false
	}
	ip, err := netip.ParseAddr(host)
	return strings.EqualFold(host, "localhost") || err == nil && ip.IsLoopback()
}

// ownForm tells the page's own forms from those of other sites. The page
// sends no referrer, and then browsers also say "null" for its Origin, so
// that is fine when Sec-Fetch-Site vouches for it. Clients that are not
// browsers send neither; they still need the token.
func ownForm(r *http.Request) bool {
	site, origin := r.Header.Get("Sec-Fetch-Site"), r.Header.Get("Origin")
	if site != "" && site != "same-origin" {
		return false
	}
	return origin == "" || origin == "null" && site != "" || strings.EqualFold(origin, "http://"+r.Host)
}

func (s *server) now() Answers {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.answers
}

// change saves what a form changes. What cannot be saved is not shown later
// as if it were.
func (s *server) change(q Query, form url.Values) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := s.answers.merge(q, form)
	if err != nil {
		return refused{err}
	}
	next.Updated = time.Now().UTC().Truncate(time.Second)
	if err := next.save(s.path); err != nil {
		return err
	}
	s.answers = next
	return nil
}

// refused is a form that the page does not make.
type refused struct{ error }

// find returns the place of the query that the address names, or -1.
func (s *server) find(r *http.Request) int {
	id := r.URL.Query().Get("id")
	for i, q := range s.sheet.Queries {
		if q.ID == id {
			return i
		}
	}
	return -1
}

func (s *server) answer(w http.ResponseWriter, r *http.Request) {
	words := wordsFor(r)
	if !ownForm(r) {
		problem(w, r, http.StatusForbidden, words.OldPage)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if err := r.ParseForm(); err != nil {
		status := http.StatusBadRequest
		if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		problem(w, r, status, words.BadForm)
		return
	}
	form := r.PostForm
	token, step := form["csrf"], form["go"]
	form.Del("csrf")
	form.Del("go")
	if len(token) != 1 || subtle.ConstantTimeCompare([]byte(token[0]), []byte(s.token)) != 1 {
		problem(w, r, http.StatusForbidden, words.OldPage)
		return
	}
	i := s.find(r)
	if i < 0 {
		problem(w, r, http.StatusNotFound, words.NotFound)
		return
	}
	var to string
	switch strings.Join(step, " ") {
	case "stay":
	case "list":
		to = "/"
	case "prev":
		to = "/"
		if i > 0 {
			to = address(s.sheet.Queries[i-1])
		}
	case "next":
		to = "/done"
		if i+1 < len(s.sheet.Queries) {
			to = address(s.sheet.Queries[i+1])
		}
	default:
		problem(w, r, http.StatusBadRequest, words.BadForm)
		return
	}
	if err := s.change(s.sheet.Queries[i], form); err != nil {
		if errors.As(err, &refused{}) {
			problem(w, r, http.StatusBadRequest, words.BadForm)
			return
		}
		slog.ErrorContext(r.Context(), "an answer was not saved", "error", err)
		problem(w, r, http.StatusInternalServerError, words.NotSaved)
		return
	}
	if to == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func address(q Query) string { return "/q?id=" + url.QueryEscape(q.ID) }

func problem(w http.ResponseWriter, r *http.Request, status int, text string) {
	words := wordsFor(r)
	render(w, r, status, "problem", view{W: words, Title: words.Problem, Text: text})
}

// render writes a page only when all of it could be made.
func render(w http.ResponseWriter, r *http.Request, status int, name string, v any) {
	var b bytes.Buffer
	if err := pages.ExecuteTemplate(&b, name, v); err != nil {
		slog.ErrorContext(r.Context(), "a page could not be made", "page", name, "error", err)
		http.Error(w, "the page could not be made", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = b.WriteTo(w)
}
