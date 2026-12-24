package token

import (
	"strings"
	"unicode/utf8"
)

// The reading of a token that arrives in pieces: what Scan reads of a whole text, asked of its beginning.

// At reads the token that s starts with, and gives its length. It is what Scan finds at a '<'.
func At(s string) (Token, int, bool) {
	if s == "" || s[0] != '<' {
		return Token{}, 0, false
	}
	return bracketed(s, 0)
}

// Viable reports whether s, which starts with '<' and is not a token, can become one when more text follows.
func Viable(s string) bool {
	if s == "" || s[0] != '<' || len(s) >= MaxLen {
		return false
	}
	i := spaces(s, 1)
	if i == len(s) {
		return true
	}
	first, i, open := wordStart(s, i)
	if open {
		return true
	}
	if i < 0 {
		return false
	}
	words := 0 // those that another may follow
	switch {
	case reserved[first.Label].kind == "person" && i < len(s) && s[i] == ':':
		if _, i, open = wordStart(s, i+1); open {
			return true
		}
		if i < 0 {
			return false
		}
		words = 1
	case nameWord(first):
		words = 1
	}
	for person := !nameWord(first); words > 0 && words < MaxWords && i < len(s) && s[i] == ' '; words++ {
		w, next, open := wordStart(s, i+1)
		if open {
			return true
		}
		if next < 0 || !person && !nameWord(w) {
			break
		}
		i = next
	}
	return spaces(s, i) == len(s)
}

// wordStart reads LABEL_NUMBER at i. open says that s ends inside what can still be, or grow into, such a word.
// end is where a word that s goes on after ends, -1 when there is no word at i.
func wordStart(s string, i int) (w Word, end int, open bool) {
	j := i
	for j < len(s) && j-i <= maxLabel && capital(s[j]) {
		j++
	}
	switch {
	case j-i > maxLabel:
		return Word{}, -1, false
	case j == len(s):
		return Word{}, -1, true
	case j-i < minLabel || s[j] != '_':
		return Word{}, -1, false
	case j+1 == len(s):
		return Word{}, -1, true
	case s[j+1] < '1' || s[j+1] > '9':
		return Word{}, -1, false
	}
	k := j + 1
	for k < len(s) && digit(s[k]) {
		if k-j > MaxDigits {
			return Word{}, -1, false
		}
		k++
	}
	if k == len(s) {
		return Word{}, -1, true
	}
	return Word{Label: s[i:j]}, k, false
}

// Bare reads the word LABEL_n that text starts with, without brackets, and gives where it ends; 0 when there is none
// or the word goes on. open says that text ends inside what can still be one: with final it has no more to come.
func Bare(text string, final bool) (t Token, end int, open bool) {
	if !final {
		if _, end, open := wordStart(text, 0); open || end >= 0 && !utf8.FullRuneInString(text[end:]) {
			return Token{}, 0, true
		}
	}
	w, end, ok := word(text, 0)
	if !ok || inWordAfter(text, end) {
		return Token{}, 0, false
	}
	return asToken(w), end, false
}

// InWord reports whether what is written after s goes on a word or a number that s ends with.
func InWord(s string) bool { return inWordBefore(s, len(s)) }

// NearStart reports whether s, which starts with '<', starts as a near miss does, or holds nothing else yet.
func NearStart(s string, near func(label string) bool) bool {
	i := spaces(s, 1)
	j := i
	for j < len(s) && letter(s[j]) {
		j++
	}
	k := j
	if k < len(s) && strings.IndexByte(" _:-", s[k]) >= 0 {
		k++
	}
	return i == len(s) || j > i && k < len(s) && digit(s[k]) && near(strings.ToUpper(s[i:j]))
}

// LabelLike reports whether s starts with a reserved label, or with the start of one when nothing follows it.
func LabelLike(s string) bool {
	head, _, whole := strings.Cut(s, "_")
	if whole {
		_, ok := reserved[head]
		return ok
	}
	for label := range reserved {
		if strings.HasPrefix(label, head) {
			return true
		}
	}
	return false
}
