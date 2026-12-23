package rules

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The expressions of the prototype are written for Python, whose \w, \b, \d and \s know all of Unicode, while
// those of Go's regexp know ASCII alone. They are therefore matched against a copy of the text that has one byte
// for each character, chosen so that the ASCII classes of Go say of the byte what Python says of the character.
// ASCII letters, punctuation and "_" stand for themselves; a decimal digit of any script is '0'; the other
// characters of \w take the digits 1 to 6, which the expressions never mean as digits.
const (
	codeOrdinal    = '1'    // º, a letter that is also written for the degree sign
	codeAGrave     = '2'    // à and À
	codeOtherWord  = '3'    // every other letter and number
	codeDottedI    = '4'    // İ and ı, which match "i" when case is ignored
	codeLongS      = '5'    // ſ, which matches "s" when case is ignored
	codeKelvin     = '6'    // the Kelvin sign, which matches "k" when case is ignored
	codeDegree     = '\x02' // °
	codeApostrophe = '\x03' // ’
	codeDash       = '\x04' // –
	codeOther      = '\x07' // any other character
)

// space is what Python's \s and str.isspace call white space: that of Go, and the four ASCII separators.
func space(r rune) bool { return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f }

func encode(r rune) byte {
	switch {
	case space(r):
		return ' '
	case r == '°':
		return codeDegree
	case r == '’':
		return codeApostrophe
	case r == '–':
		return codeDash
	case r == 'º':
		return codeOrdinal
	case r == 'à' || r == 'À':
		return codeAGrave
	case r == 'İ' || r == 'ı':
		return codeDottedI
	case r == 'ſ':
		return codeLongS
	case r == '\u212a':
		return codeKelvin
	case r < 0x80:
		if r >= '0' && r <= '9' {
			return '0'
		}
		if r < 0x20 || r == 0x7f {
			return codeOther
		}
		return byte(r)
	case unicode.IsDigit(r):
		return '0'
	case isLetter(r) || unicode.IsNumber(r):
		return codeOtherWord
	}
	return codeOther
}

// isLetter is Python's str.isalpha. The prototype's Python knows Unicode 15.1, with the ideographs of its extension I.
// Go 1.27.5, which .go-version names, knows Unicode 17.0 and takes them for letters by itself; the range is written
// here so that the answer does not depend on the Go that builds. Characters that Unicode added after 15.1 may be
// letters here and not in the prototype: they are then part of a word, and can only be covered more.
func isLetter(r rune) bool { return unicode.IsLetter(r) || r >= 0x2ebf0 && r <= 0x2ee5d }

func wordByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// upper, lower and cased are the Unicode properties behind Python's str.isupper, islower and istitle, which count
// more characters than the categories Lu and Ll: Ⓐ is upper case, ª is lower case.
func upper(r rune) bool { return unicode.IsUpper(r) || unicode.Is(unicode.Other_Uppercase, r) }
func lower(r rune) bool { return unicode.IsLower(r) || unicode.Is(unicode.Other_Lowercase, r) }
func cased(r rune) bool { return upper(r) || lower(r) || unicode.IsTitle(r) }

// isUpper is Python's str.isupper: a cased character, and none in lower or title case.
func isUpper(s string) bool {
	found := false
	for _, r := range s {
		if lower(r) || unicode.IsTitle(r) {
			return false
		}
		found = found || upper(r)
	}
	return found
}

// isTitle is Python's str.istitle: capitals only after a character without case, lower case only after a cased one.
func isTitle(s string) bool {
	found, after := false, false
	for _, r := range s {
		switch {
		case upper(r) || unicode.IsTitle(r):
			if after {
				return false
			}
			found, after = true, true
		case lower(r):
			if !after {
				return false
			}
			found = true
		default:
			after = false
		}
	}
	return found
}

// toLower is Python's str.lower of a word, which differs from strings.ToLower in two characters: İ becomes two
// characters, and a Σ that ends a word becomes ς.
func toLower(s string) string {
	if !strings.ContainsAny(s, "İΣ") {
		return strings.ToLower(s)
	}
	runes := []rune(s)
	// ends[i] says that a cased letter does not follow position i; the modifier letters in between do not count.
	ends := make([]bool, len(runes))
	next := false
	for i := len(runes) - 1; i >= 0; i-- {
		ends[i] = !next
		if !unicode.Is(unicode.Lm, runes[i]) {
			next = cased(runes[i])
		}
	}
	var b strings.Builder
	before := false
	for i, r := range runes {
		switch {
		case r == 'İ':
			b.WriteString("i\u0307")
		case r == 'Σ' && before && ends[i]:
			b.WriteRune('ς')
		default:
			b.WriteRune(unicode.ToLower(r))
		}
		if !unicode.Is(unicode.Lm, r) {
			before = cased(r)
		}
	}
	return b.String()
}

// digits are the characters that Python's str.isdigit counts and that are no decimal digit: superscripts, circled
// digits and the like.
var digits = &unicode.RangeTable{
	R16: []unicode.Range16{
		{0x00b2, 0x00b3, 1}, {0x00b9, 0x00b9, 1}, {0x1369, 0x1371, 1}, {0x19da, 0x19da, 1}, {0x2070, 0x2070, 1},
		{0x2074, 0x2079, 1}, {0x2080, 0x2089, 1}, {0x2460, 0x2468, 1}, {0x2474, 0x247c, 1}, {0x2488, 0x2490, 1},
		{0x24ea, 0x24ea, 1}, {0x24f5, 0x24fd, 1}, {0x24ff, 0x24ff, 1}, {0x2776, 0x277e, 1}, {0x2780, 0x2788, 1},
		{0x278a, 0x2792, 1},
	},
	R32: []unicode.Range32{
		{0x10a40, 0x10a43, 1}, {0x10e60, 0x10e68, 1}, {0x11052, 0x1105a, 1}, {0x1f100, 0x1f10a, 1},
	},
	LatinOffset: 2,
}

func hasDigit(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.IsDigit(r) || unicode.Is(digits, r) })
}

// text is a text seen as characters and words. Positions in it count characters; off turns them into bytes.
type text struct {
	s     string
	enc   string   // one byte for each character
	off   []int    // the byte at which each character starts, then the length of s
	marks [][2]int // the first character of each word and the one after its last
}

func read(s string) *text {
	t := &text{s: s, off: make([]int, 0, len(s)+1)}
	enc := make([]byte, 0, len(s))
	for i, r := range s {
		t.off = append(t.off, i)
		enc = append(enc, encode(r))
	}
	t.off = append(t.off, len(s))
	t.enc = string(enc)
	for i := 0; i < len(enc); {
		if !wordByte(enc[i]) {
			i++
			continue
		}
		j := i + 1
		for j < len(enc) && wordByte(enc[j]) {
			j++
		}
		t.marks = append(t.marks, [2]int{i, j})
		i = j
	}
	return t
}

// slice is the part of the text from one character to before another.
func (t *text) slice(from, to int) string { return t.s[t.off[from]:t.off[to]] }

// char is the position of the first character that starts at a byte or after it.
func (t *text) char(b int) int { return min(sort.SearchInts(t.off, b), len(t.enc)) }

// over calls f for each word that has a character between from and to.
func (t *text) over(from, to int, f func(i int)) {
	i := sort.Search(len(t.marks), func(i int) bool { return t.marks[i][1] > from })
	for ; i < len(t.marks) && t.marks[i][0] < to; i++ {
		f(i)
	}
}

func startsWithLetter(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return isLetter(r)
}
