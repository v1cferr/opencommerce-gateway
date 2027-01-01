// Package reviewui is a small web page, for this machine only, on which a
// person judges whether offers answer a request. It is a blind review: the
// sheet does not say which strategy proposed an offer, so the page cannot.
package reviewui

import "time"

// Sheet is what is judged. It never says which strategy or rank an offer had.
type Sheet struct {
	ID      string  `json:"id"` // changes when the items do
	Queries []Query `json:"queries"`
}

// Query is one request and the offers that were found for it.
type Query struct {
	ID      string   `json:"id"`
	Request string   `json:"request"`         // the person's words, pt-BR
	Rules   []string `json:"rules,omitempty"` // what an offer must have, in words
	Items   []Item   `json:"items"`           // may be empty: nothing was found
}

// Item is an offer. Its text comes from a store and is never trusted.
type Item struct {
	ID     string `json:"id"`             // unique in the sheet
	Need   string `json:"need,omitempty"` // for a shopping list: which thing of the list it would be
	Title  string `json:"title"`
	URL    string `json:"url"`
	Seller string `json:"seller,omitempty"`
	Facts  []Fact `json:"facts,omitempty"` // prices, stock, delivery, size, seen at
}

// Fact is a line about an offer, ready to be read.
type Fact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// The answers to every question. Empty is not answered.
const (
	Yes    = "yes"
	No     = "no"
	Unsure = "unsure"
)

// Answers is what a person said about a sheet.
type Answers struct {
	Sheet   string                 `json:"sheet"` // ID of the sheet they are about
	Items   map[string]ItemAnswer  `json:"items"`
	Queries map[string]QueryAnswer `json:"queries"`
	Updated time.Time              `json:"updated"`
}

// ItemAnswer is about one offer.
type ItemAnswer struct {
	Matches  string `json:"matches"`
	WouldBuy string `json:"would_buy,omitempty"`
	Note     string `json:"note,omitempty"`
}

// QueryAnswer is about one request.
type QueryAnswer struct {
	// Clear: the request can be answered as it was written, or something has
	// to be asked first.
	Clear         string `json:"clear,omitempty"`
	MissingBetter string `json:"missing_better,omitempty"` // the person knows a better option that is not there
	Note          string `json:"note,omitempty"`
}
