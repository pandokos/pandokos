package canon

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Mode says how a scope keeps the written form of a value.
type Mode uint8

// The two modes.
const (
	Normalized Mode = iota
	Exact
)

// NFC is s in the composed normal form of Unicode.
func NFC(s string) string { return norm.NFC.String(s) }

// Lower is s in NFC and lower case, letter by letter: no rule of a language and no full case folding.
func Lower(s string) string { return strings.ToLower(NFC(s)) }

// Plain is Lower without accents. It serves to find a name word, never as a key.
func Plain(s string) string {
	return NFC(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(Lower(s))))
}

func identifierRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r)
}

// Joined reports whether the characters on the two sides of the byte i of text go on one word or number, so that a
// known value does not end there. Digits go on a number; letters go on a word of their own alphabet, but in the
// writings that set no space between words; a letter of the Latin alphabet and a digit are one code, such as
// "AB12", though never one name. A percent escape before i ends what it stands beside.
func Joined(text string, i int, name bool) bool {
	if i <= 0 || i >= len(text) || i >= EscapeLen && EscapeAt(text, i-EscapeLen) {
		return false
	}
	after, _ := utf8.DecodeRuneInString(text[i:])
	before, size := utf8.DecodeLastRuneInString(text[:i])
	// A mark goes on what it is written over. Nothing is read back past it, so that a run of marks costs no more.
	if unicode.Is(unicode.Mn, after) {
		return identifierRune(before)
	}
	for j := i - size; j > 0 && unicode.Is(unicode.Mn, before); j -= size {
		before, size = utf8.DecodeLastRuneInString(text[:j])
	}
	switch {
	case !identifierRune(before) || !identifierRune(after):
		return false
	case unicode.IsDigit(before) && unicode.IsDigit(after):
		return true
	case unicode.IsDigit(before):
		return !name && unicode.Is(unicode.Latin, after)
	case unicode.IsDigit(after):
		return !name && unicode.Is(unicode.Latin, before)
	}
	a := alphabet(before)
	return a >= 0 && a == alphabet(after)
}

// The writings that set no space between words, or glue a particle to a name.
var unspaced = []*unicode.RangeTable{
	unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Thai, unicode.Lao, unicode.Khmer,
	unicode.Myanmar,
}

var alphabets = []*unicode.RangeTable{unicode.Latin, unicode.Cyrillic, unicode.Greek, unicode.Arabic, unicode.Hebrew}

// alphabet numbers the alphabet of a letter: 0 for any other, -1 for a writing with no spaces.
func alphabet(r rune) int {
	if uint32(r) < utf8.RuneSelf { //nolint:gosec // a negative rune becomes a large number
		return asciiAlphabets[r]
	}
	return alphabetByTables(r)
}

// asciiAlphabets is what alphabetByTables gives for each ASCII character, so that most of a text does not read the
// tables of Unicode.
var asciiAlphabets = func() (t [utf8.RuneSelf]int) {
	for r := range rune(utf8.RuneSelf) {
		t[r] = alphabetByTables(r)
	}
	return t
}()

func alphabetByTables(r rune) int {
	for _, t := range unspaced {
		if unicode.Is(t, r) {
			return -1
		}
	}
	for i, t := range alphabets {
		if unicode.Is(t, r) {
			return i + 1
		}
	}
	return 0
}

// EscapeLen is the length of a percent escape of a URL, such as "%3D".
const EscapeLen = 3

// EscapeAt reports whether a percent escape starts at the byte i of text.
func EscapeAt(text string, i int) bool {
	return i+EscapeLen <= len(text) && text[i] == '%' && hex(text[i+1]) && hex(text[i+2])
}

func hex(c byte) bool { return digit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }

func digit(c byte) bool { return c >= '0' && c <= '9' }
