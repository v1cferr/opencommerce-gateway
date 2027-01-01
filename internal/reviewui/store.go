package reviewui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// maxNote is how many characters a note can have.
const maxNote = 2000

// was starts the name of a form field that says what the page showed when it
// was opened.
const was = "was."

// check refuses a sheet whose answers could not be told apart.
func (s Sheet) check() error {
	if s.ID == "" || len(s.Queries) == 0 {
		return errors.New("reviewui: the sheet has no ID or no queries")
	}
	queries, items := map[string]bool{}, map[string]bool{}
	for _, q := range s.Queries {
		if q.ID == "" || queries[q.ID] {
			return fmt.Errorf("reviewui: query ID %q is empty or used twice", q.ID)
		}
		queries[q.ID] = true
		for _, it := range q.Items {
			if it.ID == "" || items[it.ID] {
				return fmt.Errorf("reviewui: item ID %q is empty or used twice", it.ID)
			}
			items[it.ID] = true
		}
	}
	return nil
}

// LoadAnswers reads what was answered so far; no file is no answers. Answers
// about another sheet are an error: they may be about other offers.
func LoadAnswers(path string, s Sheet) (Answers, error) {
	a := Answers{Sheet: s.ID, Items: map[string]ItemAnswer{}, Queries: map[string]QueryAnswer{}}
	b, err := os.ReadFile(path) //nolint:gosec // G304: the operator chooses the file.
	if errors.Is(err, fs.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return Answers{}, fmt.Errorf("reviewui: read the answers: %w", err)
	}
	a.Sheet = ""
	if err := json.Unmarshal(b, &a); err != nil {
		return Answers{}, fmt.Errorf("reviewui: read the answers in %s: %w", path, err)
	}
	if a.Sheet != s.ID {
		return Answers{}, fmt.Errorf("reviewui: %s is about the sheet %q, not %q: move it away to start again", path, a.Sheet, s.ID)
	}
	// The file may have null for either.
	if a.Items == nil {
		a.Items = map[string]ItemAnswer{}
	}
	if a.Queries == nil {
		a.Queries = map[string]QueryAnswer{}
	}
	if err := a.check(s); err != nil {
		return Answers{}, fmt.Errorf("%w, in %s", err, path)
	}
	return a, nil
}

func (a Answers) check(s Sheet) error {
	queries, items := map[string]bool{}, map[string]bool{}
	for _, q := range s.Queries {
		queries[q.ID] = true
		for _, it := range q.Items {
			items[it.ID] = true
		}
	}
	for id, it := range a.Items {
		if !items[id] {
			return fmt.Errorf("reviewui: %q is not an item of the sheet", id)
		}
		if err := errors.Join(known(it.Matches), known(it.WouldBuy)); err != nil {
			return err
		}
	}
	for id, q := range a.Queries {
		if !queries[id] {
			return fmt.Errorf("reviewui: %q is not a query of the sheet", id)
		}
		if err := errors.Join(known(q.Clear), known(q.MissingBetter)); err != nil {
			return err
		}
	}
	return nil
}

func known(v string) error {
	switch v {
	case "", Yes, No, Unsure:
		return nil
	}
	return fmt.Errorf("reviewui: %q is not yes, no or unsure", v)
}

// Progress counts the questions that need an answer: if each offer matches,
// and if each request is clear. The others are optional.
func (a Answers) Progress(s Sheet) (done, of int) {
	for _, q := range s.Queries {
		d, o := a.progress(q)
		done, of = done+d, of+o
	}
	return done, of
}

func (a Answers) progress(q Query) (done, of int) {
	for _, it := range q.Items {
		if a.Items[it.ID].Matches != "" {
			done++
		}
	}
	if a.Queries[q.ID].Clear != "" {
		done++
	}
	return done, len(q.Items) + 1
}

// save replaces the file at once: whoever reads it, or a power cut, finds
// the old answers or the new ones, never half of them.
func (a Answers) save(path string) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("reviewui: save the answers: %w", err)
		}
	}()
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(a); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".answers-*") // mode 0600
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // after the rename there is nothing to remove
	_, err = tmp.Write(b.Bytes())
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	d, err := os.Open(dir) //nolint:gosec // G304: the operator chooses the folder.
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// merge returns the answers with what a form of this query changes. A field
// that is as the page showed it was not touched, so a page that was open for
// long does not undo what was answered in another one.
func (a Answers) merge(q Query, form url.Values) (Answers, error) {
	fields := map[string]bool{}
	var bad error
	take := func(name, now string, clean func(string) (string, error)) string {
		fields[name], fields[was+name] = true, true
		if len(form[name]) > 1 || len(form[was+name]) > 1 {
			bad = errors.Join(bad, fmt.Errorf("reviewui: %q was said twice", name))
			return now
		}
		said, err := clean(form.Get(name))
		shown, errShown := clean(form.Get(was + name))
		if err = errors.Join(err, errShown); err != nil {
			bad = errors.Join(bad, err)
			return now
		}
		if said == shown {
			return now
		}
		return said
	}
	choice := func(v string) (string, error) { return v, known(v) }

	out := a
	out.Items, out.Queries = maps.Clone(a.Items), maps.Clone(a.Queries)
	for _, it := range q.Items {
		now := a.Items[it.ID]
		next := ItemAnswer{
			Matches:  take("matches."+it.ID, now.Matches, choice),
			WouldBuy: take("would_buy."+it.ID, now.WouldBuy, choice),
			Note:     take("note."+it.ID, now.Note, cleanNote),
		}
		if out.Items[it.ID] = next; next == (ItemAnswer{}) {
			delete(out.Items, it.ID)
		}
	}
	now := a.Queries[q.ID]
	next := QueryAnswer{
		Clear:         take("clear", now.Clear, choice),
		MissingBetter: take("missing_better", now.MissingBetter, choice),
		Note:          take("note", now.Note, cleanNote),
	}
	if out.Queries[q.ID] = next; next == (QueryAnswer{}) {
		delete(out.Queries, q.ID)
	}
	for name := range form {
		if !fields[name] {
			bad = errors.Join(bad, fmt.Errorf("reviewui: %q is not a field of this query", name))
		}
	}
	if bad != nil {
		return a, bad
	}
	return out, nil
}

// cleanNote undoes what forms do to text: lines end in CRLF.
func cleanNote(v string) (string, error) {
	v = strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(v, "\uFFFD"), "\r\n", "\n"))
	if utf8.RuneCountInString(v) > maxNote {
		return "", fmt.Errorf("reviewui: a note has more than %d characters", maxNote)
	}
	return v, nil
}
