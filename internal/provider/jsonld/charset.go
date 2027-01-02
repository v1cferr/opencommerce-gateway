package jsonld

import (
	"regexp"
	"unicode/utf8"
)

// latin finds a page that says it is in Latin-1, which browsers read as
// Windows-1252. It is at the top of the page, if anywhere.
var latin = regexp.MustCompile(`(?i)<meta\b[^>]*\bcharset\s*=\s*["']?(?:iso-8859-1|windows-1252)\b`)

// high are the characters of Windows-1252 from 0x80 to 0x9F. Those above have
// their own number in Unicode.
var high = [32]rune{
	'€', utf8.RuneError, '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', utf8.RuneError, 'Ž', utf8.RuneError,
	utf8.RuneError, '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', utf8.RuneError, 'ž', 'Ÿ',
}

// inUTF8 returns page in UTF-8, when it says that it is in Latin-1 and is. Many
// that say so are in UTF-8 all the same.
func inUTF8(page []byte) []byte {
	if utf8.Valid(page) || !latin.Match(page[:min(len(page), 4096)]) {
		return page
	}
	out := make([]byte, 0, len(page)+len(page)/16)
	for _, b := range page {
		switch {
		case b < 0x80:
			out = append(out, b)
		case b < 0xA0:
			out = utf8.AppendRune(out, high[b-0x80])
		default:
			out = utf8.AppendRune(out, rune(b))
		}
	}
	return out
}
