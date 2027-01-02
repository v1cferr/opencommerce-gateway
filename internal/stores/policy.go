package stores

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
)

// Verdict is what may be done with a host, before anything is asked of it.
type Verdict string

const (
	Allowed   Verdict = "allowed"
	Stop      Verdict = "stop"
	AskPerson Verdict = "ask a person"
)

// refusal is a host, or a path, that said no. Most are not stores to turn on,
// so they are not in the catalog.
type refusal struct {
	// Hosts with a dot are domains, with their subdomains. One without a dot is
	// a name: NAME.com.br, NAME.com, and its files at the platforms. "*" is any
	// host, for a path.
	Hosts []string `json:"hosts"`
	// Paths are beginnings of paths, in lower case. Empty is all of them.
	Paths []string `json:"paths,omitempty"`
	Day   string   `json:"day"`
	// Again is the day from which a person may decide to look again: an answer
	// such as 429 is of its day. Empty is for a rule, which stays until somebody
	// changes it here.
	Again string `json:"again,omitempty"`
	Why   string `json:"why"`
	// Written is the document that says more.
	Written string `json:"written"`
}

type refusals struct {
	// Platforms are the domains where each store has a host of its own, under
	// its name.
	Platforms []string  `json:"platforms"`
	Refusals  []refusal `json:"refusals"`
}

//go:embed refusals.json
var refusalsFile []byte

func parseRefusals(b []byte) (refusals, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	var r refusals
	if err := d.Decode(&r); err != nil {
		return r, fmt.Errorf("stores: refusals: %w", err)
	}
	var errs []error
	isHost := func(s string) bool { return s != "" && s == strings.ToLower(s) && !strings.ContainsAny(s, "/:* ") }
	for _, p := range r.Platforms {
		if !isHost(p) {
			errs = append(errs, fmt.Errorf("stores: refusals: platform %q is not a domain", p))
		}
	}
	for _, x := range r.Refusals {
		bad := func(what string) { errs = append(errs, fmt.Errorf("stores: refusals: %v: %s", x.Hosts, what)) }
		if len(x.Hosts) == 0 || x.Why == "" || x.Written == "" {
			bad("needs hosts, why and where it is written")
		}
		for _, h := range x.Hosts {
			if !isHost(h) && (h != "*" || len(x.Paths) == 0) {
				bad("a host is a domain, a name, or * with paths")
			}
		}
		for _, p := range x.Paths {
			if !strings.HasPrefix(p, "/") || strings.ToLower(p) != p {
				bad("a path starts with / and is in lower case")
			}
		}
		if _, err := time.Parse(time.DateOnly, x.Day); err != nil {
			bad("day is a day, such as 2027-01-01")
		}
		if _, err := time.Parse(time.DateOnly, x.Again); x.Again != "" && err != nil {
			bad("again is a day, such as 2027-02-01")
		}
	}
	return r, errors.Join(errs...)
}

// Known says what the repository knows of an address, and asks nobody. An empty
// verdict means nothing is known of it. Allowed is not the last word: robots.txt
// has to be read after it.
//
// .claude/hooks/store-policy.py does the same for the tools of agents. The
// cases in testdata/policy hold for both.
func Known(u *url.URL, now time.Time) (Verdict, string, error) {
	all, err := Catalog()
	if err != nil {
		return "", "", err
	}
	r, err := parseRefusals(refusalsFile)
	if err != nil {
		return "", "", err
	}
	v, why := known(all, r, u, now)
	return v, why, nil
}

func known(all []Store, r refusals, u *url.URL, now time.Time) (Verdict, string) {
	host, at := strings.TrimSuffix(strings.ToLower(u.Hostname()), "."), strings.ToLower(path.Clean("/"+u.Path)+"/")
	past := ""
	for _, x := range r.Refusals {
		if len(x.Paths) > 0 && !slices.ContainsFunc(x.Paths, func(p string) bool { return strings.HasPrefix(at, p) }) ||
			!slices.ContainsFunc(x.Hosts, func(h string) bool { return r.covers(h, host) }) {
			continue
		}
		why := fmt.Sprintf("%s That was on %s: %s.", x.Why, x.Day, x.Written)
		if x.Again == "" || now.Format(time.DateOnly) < x.Again {
			if x.Again != "" {
				why += " A person may decide to look again from " + x.Again + "."
			}
			return Stop, why
		}
		past = why + " A person decides if it is looked at again."
	}
	i := slices.IndexFunc(all, func(s Store) bool {
		return within(host, s.Domain()) || r.at(s.ID, host) || r.at(strings.ReplaceAll(s.ID, "-", ""), host)
	})
	if i < 0 {
		if past != "" {
			return AskPerson, past
		}
		return "", ""
	}
	s := all[i]
	why := strings.TrimSpace(s.Why + " " + s.Note)
	switch {
	case s.Status == Blocked || s.Terms == Forbidden || s.Advice == No:
		return Stop, fmt.Sprintf("%s The catalog, on %s.", why, s.Checked)
	case past != "":
		return AskPerson, past
	case s.Advice == Activate || s.Advice == Limits || s.Advice == "" && s.Terms == Silent:
		said := "no terms were found"
		if s.TermsURL != "" {
			said = fmt.Sprintf("its terms were read, and are %s: %s", s.Terms, s.TermsURL)
		}
		review := "Nobody reviewed if it may be turned on."
		if s.Advice != "" {
			review = strings.TrimSpace(fmt.Sprintf("A review advises: %s. %s", s.Advice, s.Why))
		}
		return Allowed, fmt.Sprintf("On %s %s. %s", s.Checked, said, review)
	}
	return AskPerson, fmt.Sprintf("Its terms are %s, and nobody said that it may be read. %s The catalog, on %s.", s.Terms, why, s.Checked)
}

// covers says if host is of the entry h of a refusal.
func (r refusals) covers(h, host string) bool {
	if h == "*" {
		return true
	}
	if strings.Contains(h, ".") {
		return within(host, strings.TrimPrefix(h, "www."))
	}
	return within(host, h+".com.br") || within(host, h+".com") || r.at(h, host)
}

// at says if host is that of the account name at a platform. VTEX puts the
// workspace before it, as in test--name.
func (r refusals) at(name, host string) bool {
	return slices.ContainsFunc(r.Platforms, func(p string) bool {
		sub, ok := strings.CutSuffix(host, "."+p)
		sub = sub[strings.LastIndex(sub, ".")+1:]
		if i := strings.LastIndex(sub, "--"); i >= 0 {
			sub = sub[i+2:]
		}
		return ok && sub == name
	})
}

func within(host, domain string) bool { return host == domain || strings.HasSuffix(host, "."+domain) }
