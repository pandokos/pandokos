package pattern

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The words that announce a number, in lower case.
var (
	phoneWords = []string{"tel", "cell", "telefono", "cellulare", "fax", "numero", "whatsapp", "chiamare al"}
	vatWords   = []string{"p.iva", "partita iva", "p. iva", "vat", "c.f."}
)

// The most characters of space or punctuation between a word and the number it announces, such as the quotes and
// the colon of a member of a document, and the most bytes of text before them that are read to find the word.
const (
	mostBetween = 5
	longestWord = 16
)

func phoneAnnounced(before string) bool { return announced(before, phoneWords) }
func vatAnnounced(before string) bool   { return announced(before, vatWords) }

// announced reports whether before ends with one of the words, then at most five characters of space, punctuation or
// symbols: quotes, a colon, an equals sign.
func announced(before string, words []string) bool {
	for range mostBetween + 1 {
		r, size := utf8.DecodeLastRuneInString(before)
		// Every word ends with a letter or a full stop.
		if (unicode.IsLetter(r) || r == '.') && endsWithWord(before, words) {
			return true
		}
		if size == 0 || !unicode.IsSpace(r) && !unicode.IsPunct(r) && !unicode.IsSymbol(r) {
			return false
		}
		before = before[:len(before)-size]
	}
	return false
}

// endsWithWord reports whether text ends with one of the words, in any case, with no letter or digit just before.
func endsWithWord(text string, words []string) bool {
	return slices.ContainsFunc(words, func(word string) bool {
		at := len(text) - len(word)
		if at < 0 || !strings.EqualFold(text[at:], word) {
			return false
		}
		r, size := utf8.DecodeLastRuneInString(text[max(0, at-longestWord):at])
		return size == 0 || !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}
