package service

import "slices"

// CategoryFit says how well a page's address fits as the category of what a
// query asks for, from the words of its path and those of its last part: the
// more words of the query, and the fewer others, the better. 0 is not at all.
func CategoryFit(query, path, last string) int {
	ts, _, _ := terms(query)
	in, end := singular(words(path)), singular(words(last))
	// A query starts with the kind of thing, or the brand.
	if len(ts) == 0 || position(in, singular(ts[:1])[0]) < 0 {
		return 0
	}
	fit, ends := 0, false
	for _, t := range singular(ts) {
		if position(in, t) >= 0 {
			fit += 2
		}
		if i := position(end, t); i >= 0 {
			ends = true
			n := 1
			if end[i] != t {
				n = 2 // one word of the query, two of the address
			}
			end = slices.Delete(slices.Clone(end), i, i+n)
		}
	}
	others := 0
	for _, w := range end {
		switch {
		case accessories[w] || spares[w] || usedWords[w] || w == "acessorio":
			return 0
		case fillers[w], w == "html", !hasLetter(w):
		default:
			others++
		}
	}
	if !ends || others > 1 {
		return 0
	}
	return fit - others
}

// singular drops what words() leaves of a plural: "celulares" is "celulare".
func singular(ws []string) []string {
	out := slices.Clone(ws)
	for i, w := range out {
		if n := len(w); n > 4 && w[n-1] == 'e' && (w[n-2] == 'r' || w[n-2] == 'l') {
			out[i] = w[:n-1]
		}
	}
	return out
}

func hasLetter(s string) bool {
	return slices.ContainsFunc([]rune(s), func(r rune) bool { return r < '0' || r > '9' })
}
