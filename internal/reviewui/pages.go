package reviewui

import (
	"fmt"
	"net/http"
	"net/url"
)

// view is what the pages show. Each uses a part of it.
type view struct {
	W     words
	Title string
	Text  string

	// The list and the last page.
	Queries  []row
	Done, Of int
	Others   int    // questions without an answer on the other pages
	Next     string // ID of the first query with something to answer
	Path     string

	// One query.
	Query         Query
	Number, Count int
	Token         string
	Offers        []offer
	Clear         choice
	MissingBetter choice
	Note          note
}

type row struct {
	ID, Request string
	Done, Of    int
}

type offer struct {
	Item
	Link, Shop string // empty when the address is not one to open
	Matches    choice
	WouldBuy   choice
	Note       note
}

// Left is how much there is still to answer.
func (v view) Left() string {
	switch v.Of - v.Done {
	case 0:
		return fmt.Sprintf(v.W.NothingLeft, v.Of)
	case 1:
		return fmt.Sprintf(v.W.LeftOne, v.Of)
	}
	return fmt.Sprintf(v.W.LeftOf, v.Of-v.Done, v.Of)
}

// choice is a question with its radio buttons.
type choice struct {
	W            words
	Counts       bool // it is part of the progress: the others are optional
	Name, Value  string
	Legend, Help string
	Yes, No      string
}

type note struct {
	W            words
	Name, Value  string
	Label, Title string
	Max          int
}

func (s *server) overview(r *http.Request) view {
	now := s.now()
	v := view{W: wordsFor(r), Path: s.path}
	v.Done, v.Of = now.Progress(s.sheet)
	for _, q := range s.sheet.Queries {
		done, of := now.progress(q)
		if done < of && v.Next == "" {
			v.Next = q.ID
		}
		v.Queries = append(v.Queries, row{q.ID, q.Request, done, of})
	}
	return v
}

func (s *server) list(w http.ResponseWriter, r *http.Request) {
	v := s.overview(r)
	v.Title = v.W.ListTitle
	render(w, r, http.StatusOK, "list", v)
}

func (s *server) done(w http.ResponseWriter, r *http.Request) {
	v := s.overview(r)
	v.Title = v.W.DoneTitle
	render(w, r, http.StatusOK, "done", v)
}

func (s *server) show(w http.ResponseWriter, r *http.Request) {
	words := wordsFor(r)
	i := s.find(r)
	if i < 0 {
		problem(w, r, http.StatusNotFound, words.NotFound)
		return
	}
	now, q := s.now(), s.sheet.Queries[i]
	about := now.Queries[q.ID]
	v := view{
		W: words, Title: q.Request, Query: q, Number: i + 1, Count: len(s.sheet.Queries), Token: s.token,
		Clear:         choice{words, true, "clear", about.Clear, words.Clear, words.ClearHelp, words.ClearYes, words.ClearNo},
		MissingBetter: choice{words, false, "missing_better", about.MissingBetter, words.MissingBetter, words.Optional, words.Yes, words.No},
		Note:          note{words, "note", about.Note, words.Note, "", maxNote},
	}
	v.Done, v.Of = now.Progress(s.sheet)
	done, of := now.progress(q)
	v.Others = v.Of - v.Done - (of - done)
	for _, it := range q.Items {
		a := now.Items[it.ID]
		legend := words.Matches
		if it.Need != "" {
			legend = words.MatchesNeed
		}
		link, shop := storeLink(it.URL)
		if it.Title == "" {
			it.Title = words.NoTitle
		}
		v.Offers = append(v.Offers, offer{
			Item: it, Link: link, Shop: shop,
			Matches:  choice{words, true, "matches." + it.ID, a.Matches, legend, "", words.Yes, words.No},
			WouldBuy: choice{words, false, "would_buy." + it.ID, a.WouldBuy, words.WouldBuy, words.Optional, words.Yes, words.No},
			Note:     note{words, "note." + it.ID, a.Note, words.Note, it.Title, maxNote},
		})
	}
	render(w, r, http.StatusOK, "query", v)
}

// storeLink returns the address of an offer and the site it leads to, when it
// is one that a person can safely open. A user name before the site is there
// only to make it look like another.
func storeLink(raw string) (link, site string) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" || u.User != nil {
		return "", ""
	}
	return u.String(), u.Host
}
