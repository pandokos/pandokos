package main

import (
	"regexp"
	"strconv"
	"strings"
)

// The shape of a token, as the product reads it (package token of the module): at most 120 bytes, 8 words, 6
// digits, labels of 2 to 16 capital letters, spaces accepted next to the brackets and nowhere else.
const (
	maxLen    = 120
	maxWords  = 8
	maxDigits = 6
	maxLabel  = 16
	minLabel  = 2
)

type word struct {
	label  string
	number int
}

// tok is a token: a person with its words, or one word. A person without words restores nothing.
type tok struct {
	person int
	words  []word
}

func isPerson(label string) bool { return label == "PERSON" || label == "PERSONA" }

// kinds gives the series of a reserved label of either language: the number is the identity, the label is not.
var kinds = map[string]string{
	"NAME": "name", "SURNAME": "name", "NOME": "name", "COGNOME": "name",
	"ADDRESS": "address", "INDIRIZZO": "address", "EMAIL": "email", "PHONE": "phone", "TELEFONO": "phone",
	"TAXCODE": "tax_code", "CODICEFISCALE": "tax_code", "IBAN": "iban", "CARD": "card", "CARTA": "card",
	"VAT": "vat", "PARTITAIVA": "vat", "TEXT": "text", "TESTO": "text",
}

func keyOf(w word) string {
	kind, ok := kinds[w.label]
	if !ok {
		kind = "other:" + w.label
	}
	return kind + "_" + strconv.Itoa(w.number)
}

func capital(c byte) bool { return c >= 'A' && c <= 'Z' }
func digit(c byte) bool   { return c >= '0' && c <= '9' }

func skipSpaces(s string, i int) int {
	for i < len(s) && s[i] == ' ' {
		i++
	}
	return i
}

// readWord reads LABEL_NUMBER at i, as token.word does.
func readWord(s string, i int) (word, int, bool) {
	j := i
	for j < len(s) && j-i <= maxLabel && capital(s[j]) {
		j++
	}
	if j-i < minLabel || j-i > maxLabel || j+1 >= len(s) || s[j] != '_' || s[j+1] < '1' || s[j+1] > '9' {
		return word{}, 0, false
	}
	n, k := 0, j+1
	for ; k < len(s) && digit(s[k]); k++ {
		if k-j > maxDigits {
			return word{}, 0, false
		}
		n = n*10 + int(s[k]-'0')
	}
	return word{label: s[i:j], number: n}, k, true
}

// match reads the token that s starts with, s[0] being '<'. It is the port of token.bracketed.
func match(s string) (tok, int, bool) {
	if len(s) > maxLen {
		s = s[:maxLen]
	}
	i := skipSpaces(s, 1)
	first, i, ok := readWord(s, i)
	if !ok {
		return tok{}, 0, false
	}
	var t tok
	if isPerson(first.label) {
		t.person = first.number
	} else {
		t.words = []word{first}
	}
	if t.person > 0 && i < len(s) && s[i] == ':' {
		w, j, ok := readWord(s, i+1)
		if !ok {
			return tok{}, 0, false
		}
		t.words, i = []word{w}, j
		for len(t.words) < maxWords && i < len(s) && s[i] == ' ' {
			next, end, ok := readWord(s, i+1)
			if !ok {
				break
			}
			t.words, i = append(t.words, next), end
		}
	}
	i = skipSpaces(s, i)
	if i >= len(s) || s[i] != '>' {
		return tok{}, 0, false
	}
	return t, i + 1, true
}

const (
	wordFail = iota
	wordOpen // the text ended inside what can still become a word
	wordDone
)

// wordPrefix reads at i a word or the start of one.
func wordPrefix(s string, i int) (state, end int, label string) {
	j := i
	for j < len(s) && j-i <= maxLabel && capital(s[j]) {
		j++
	}
	if j == len(s) {
		if j-i <= maxLabel {
			return wordOpen, j, ""
		}
		return wordFail, 0, ""
	}
	if j-i < minLabel || j-i > maxLabel || s[j] != '_' {
		return wordFail, 0, ""
	}
	if j+1 == len(s) {
		return wordOpen, j + 1, ""
	}
	if s[j+1] < '1' || s[j+1] > '9' {
		return wordFail, 0, ""
	}
	k := j + 1
	for ; k < len(s) && digit(s[k]); k++ {
		if k-j > maxDigits {
			return wordFail, 0, ""
		}
	}
	if k == len(s) {
		return wordOpen, k, ""
	}
	return wordDone, k, s[i:j]
}

// viable says whether s, which starts with '<' and is no token, can become one when more text follows. It may
// say yes for a text that cannot (then the text is held a little longer), never no for one that can.
func viable(s string) bool {
	if len(s) >= maxLen {
		return false
	}
	i := skipSpaces(s, 1)
	if i == len(s) {
		return true
	}
	state, i, label := wordPrefix(s, i)
	switch state {
	case wordFail:
		return false
	case wordOpen:
		return true
	}
	if isPerson(label) && s[i] == ':' {
		if i+1 == len(s) {
			return true
		}
		state, j, _ := wordPrefix(s, i+1)
		switch state {
		case wordFail:
			return false
		case wordOpen:
			return true
		}
		i = j
		for words := 1; words < maxWords && i < len(s) && s[i] == ' '; words++ {
			if i+1 == len(s) {
				return true
			}
			state, j, _ := wordPrefix(s, i+1)
			if state == wordOpen {
				return true
			}
			if state == wordFail {
				break
			}
			i = j
		}
	}
	return skipSpaces(s, i) == len(s)
}

// The same shape as an expression, written apart from match: the reference of the whole text uses it.
const wordExpr = `[A-Z]{2,16}_[1-9][0-9]{0,5}`

var tokenExpr = regexp.MustCompile(`^< *(?:(PERSONA?_[1-9][0-9]{0,5}):(` + wordExpr + `(?: ` + wordExpr + `){0,7})|(` + wordExpr + `)) *>`)

// matchRef reads the token that s starts with, by the expression.
func matchRef(s string) (tok, int, bool) {
	if len(s) > maxLen {
		s = s[:maxLen]
	}
	m := tokenExpr.FindStringSubmatch(s)
	if m == nil {
		return tok{}, 0, false
	}
	parse := func(w string) word {
		label, n, _ := strings.Cut(w, "_")
		number, _ := strconv.Atoi(n)
		return word{label: label, number: number}
	}
	var t tok
	switch {
	case m[1] != "":
		t.person = parse(m[1]).number
		for _, w := range strings.Split(m[2], " ") {
			t.words = append(t.words, parse(w))
		}
	case isPerson(parse(m[3]).label):
		t.person = parse(m[3]).number
	default:
		t.words = []word{parse(m[3])}
	}
	return t, len(m[0]), true
}

// values are what the tokens of one call stand for, by series and number.
type values map[string]string

// report counts what a restoration did.
type report struct {
	restored, unknown, incomplete int
}

// shown is what is written in place of a token, and whether it is replaced: every word must be known.
func (v values) shown(t tok, r *report) (string, bool) {
	if len(t.words) == 0 {
		r.incomplete++
		return "", false
	}
	parts := make([]string, len(t.words))
	for i, w := range t.words {
		value, ok := v[keyOf(w)]
		if !ok {
			r.unknown++
			return "", false
		}
		parts[i] = value
	}
	r.restored++
	return strings.Join(parts, " "), true
}
