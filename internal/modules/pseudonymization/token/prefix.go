package token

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
