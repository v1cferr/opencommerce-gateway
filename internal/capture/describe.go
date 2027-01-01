package capture

import (
	"bytes"
	"encoding/json"
	"strings"

	"golang.org/x/net/html"
)

// Page is what a page says about itself for machines. It is a guide to the
// kept page, not a replacement for it.
type Page struct {
	URL         string            `json:"url"`
	SHA256      string            `json:"sha256"`
	Title       string            `json:"title,omitempty"`
	Canonical   string            `json:"canonical,omitempty"`
	Meta        map[string]string `json:"meta,omitempty"` // OpenGraph, description, product:* and others
	JSONLD      []json.RawMessage `json:"json_ld,omitempty"`
	Microdata   map[string]string `json:"microdata,omitempty"` // first value of each itemprop
	BrokenBlock int               `json:"broken_json_ld,omitempty"`
}

// Describe reads the metadata of one kept page.
func Describe(e Entry, body []byte) Page {
	p := Page{URL: e.URL, SHA256: e.SHA256, Meta: map[string]string{}, Microdata: map[string]string{}}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return p
	}
	set := func(m map[string]string, k, v string) {
		if _, ok := m[k]; !ok && k != "" && v != "" {
			m[k] = v
		}
	}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		at := map[string]string{}
		for _, a := range n.Attr {
			at[a.Key] = strings.TrimSpace(a.Val)
		}
		text := func() string {
			var b strings.Builder
			for c := range n.Descendants() {
				if c.Type == html.TextNode {
					b.WriteString(c.Data)
				}
			}
			return strings.TrimSpace(b.String())
		}
		switch n.Data {
		case "title":
			if p.Title == "" {
				p.Title = text()
			}
		case "link":
			if at["rel"] == "canonical" && p.Canonical == "" {
				p.Canonical = at["href"]
			}
		case "meta":
			key := at["property"]
			if key == "" {
				key = at["name"]
			}
			set(p.Meta, key, at["content"])
		case "script":
			if strings.EqualFold(at["type"], "application/ld+json") {
				var out bytes.Buffer
				if json.Compact(&out, []byte(text())) != nil {
					p.BrokenBlock++
					continue
				}
				p.JSONLD = append(p.JSONLD, out.Bytes())
			}
		}
		if prop := at["itemprop"]; prop != "" {
			v := at["content"]
			if v == "" {
				v = at["href"]
			}
			if v == "" {
				v = strings.Join(strings.Fields(text()), " ")
			}
			set(p.Microdata, prop, v[:min(len(v), 2000)])
		}
	}
	return p
}
