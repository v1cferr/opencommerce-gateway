package resolve

import (
	"errors"
	"strings"
	"unicode"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// Bounds of a part number worth searching for. Shorter ones, such as "V3",
// are model names that many products share.
const (
	minPartNumber = 5
	maxPartNumber = 40
	maxSuffix     = 6 // of a code glued to its end
)

// partNumber is s in capitals without separators. ok is false when it is not
// specific enough to identify a product.
func partNumber(s string) (string, bool) {
	n := strings.Map(func(r rune) rune {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return unicode.ToUpper(r)
		}
		return -1
	}, s)
	return n, len(n) >= minPartNumber && len(n) <= maxPartNumber && strings.ContainsAny(n, "0123456789")
}

// PartNumber is the one spelling of a part number, in capitals without
// separators, or s when it is not one.
func PartNumber(s string) string {
	if n, ok := partNumber(s); ok && validPartNumber(s) == nil {
		return n
	}
	return s
}

func validPartNumber(s string) error {
	if _, ok := partNumber(s); !ok || len(s) > 100 || strings.ContainsFunc(s, unicode.IsControl) {
		return errors.New("mpn: a part number has 5 to 40 letters and digits, at least one of them a digit")
	}
	return nil
}

// StatesPartNumber reports whether text has the part number want at the start
// of a word. Shops write it with or without separators, and with a suffix for
// the region or the packaging: "AB01-0464" is in "AB010464-R3M1" and in
// "AB010464R3M1", but not in "AB01-04641". Neither is it in "AB010464F":
// letters alone, without a separator, are how makers name another model.
func StatesPartNumber(text, want string) bool {
	want, ok := partNumber(want)
	if !ok {
		return false
	}
	rs := []rune(strings.ToUpper(text))
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	for start := range rs {
		if !word(rs[start]) || start > 0 && word(rs[start-1]) {
			continue
		}
		i, n := start, 0
		for i < len(rs) && n < len(want) {
			switch {
			case rs[i] == rune(want[n]):
				n++
			case !strings.ContainsRune("-_./ ", rs[i]):
				n = len(want) + 1 // another word
			}
			i++
		}
		if n == len(want) && suffix(rs[i:]) {
			return true
		}
	}
	return false
}

// suffix reports whether rs, which follows a part number, leaves it the same
// one: it begins with a separator, or it is a short code of letters and digits.
func suffix(rs []rune) bool {
	if len(rs) == 0 || unicode.IsDigit(rs[0]) {
		return len(rs) == 0
	}
	digit := false
	for i, r := range rs {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			return i == 0 || digit
		case i == maxSuffix:
			return false
		case unicode.IsDigit(r):
			digit = true
		}
	}
	return digit
}

// checkPartNumber compares want with what the offer states, first the part
// number field and then the title. A different number is no proof of another
// product: shops also put their own codes in that field.
func checkPartNumber(o commerce.Offer, want string) (Verdict, string) {
	for _, f := range []*commerce.Field[string]{o.MPN, o.Title} {
		if f != nil && f.Value != nil && (f.Status == commerce.StatusVerified || f.Status == commerce.StatusCorroborated) && StatesPartNumber(*f.Value, want) {
			return Match, ""
		}
	}
	if o.MPN != nil && o.MPN.Value != nil {
		return Unverified, "the source states another part number"
	}
	return Unverified, "part number not stated by any source"
}
