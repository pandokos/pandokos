package detect

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// Holding gives a function that finds the known values that a text holds, as the text writes them. It is read as a text
// of a call is: as it stands and with its escapes decoded. A text that has the letters and digits of none of them in a row
// holds none, and is not searched.
func Holding(known scope.Known) func(text string) []string {
	may := filterOf(known)
	var s *search // made for the first text that may hold one
	return func(text string) []string {
		if !may.hold(text) {
			return nil
		}
		if s == nil {
			s = newSearch(known)
		}
		return everyValue(s, text)
	}
}

// everyValue searches a text whole.
func everyValue(s *search, text string) (held []string) {
	read := func(text string) {
		s.read(text, func(_ piece, start, end int) { held = append(held, text[start:end]) })
	}
	if read(text); strings.IndexByte(text, '\\') >= 0 {
		read(jsontext.Reading(text).Text())
	}
	return held
}

// filterStart is how many bytes of the letters of a value it is looked up by.
const filterStart = 4

// filter tells the texts that cannot hold any of some values. Every way in which a value is compared with a text changes
// capitals, accents, spaces and signs alone, and what is compared stands in one row: so the letters and digits of the value,
// without all that, are in one row among those of the text.
type filter struct {
	every  bool                // a value has no letter and no digit: any text may hold it
	short  []string            // the letters of the values with fewer than filterStart bytes of them
	starts map[string][]string // of the others, by their first bytes
}

func filterOf(known scope.Known) filter {
	f := filter{starts: map[string][]string{}}
	seen := map[string]bool{}
	add := func(key string) {
		letters := lettersOf(key)
		switch {
		case seen[letters]:
			return
		case letters == "":
			f.every = true
		case len(letters) < filterStart:
			f.short = append(f.short, letters)
		default:
			f.starts[letters[:filterStart]] = append(f.starts[letters[:filterStart]], letters)
		}
		seen[letters] = true
	}
	for _, v := range known.Values {
		if v.Ref.Kind != canon.Text && v.Key != "" { // those are never looked for
			add(v.Key)
		}
	}
	for _, key := range known.Names {
		add(key)
	}
	return f
}

// iotaBelow is the Greek iota written under a letter: the one accent whose capital is a letter.
const iotaBelow = 'ͅ'

// hold reports whether a text may hold a value. One with escapes may, since it is read twice, and one with an accent that
// can be a letter.
func (f filter) hold(text string) bool {
	if f.every || strings.IndexByte(text, '\\') >= 0 || strings.ContainsRune(norm.NFD.String(text), iotaBelow) {
		return true
	}
	letters := lettersOf(text)
	for _, value := range f.short {
		for from := 0; ; from++ {
			at := strings.Index(letters[from:], value)
			if at < 0 {
				break
			}
			if from += at; apart(text, from, value) {
				return true
			}
		}
	}
	for i := 0; i+filterStart <= len(letters); i++ {
		for _, value := range f.starts[letters[i:i+filterStart]] {
			if strings.HasPrefix(letters[i:], value) && apart(text, i, value) {
				return true
			}
		}
	}
	return false
}

// apart reports whether what stands in a text as the letters of a value, from the i-th letter or digit of the text, can be
// that value and no part of a longer word or number, as canon.Joined tells. It says so of every text that is not plain
// ASCII or holds a %.
func apart(text string, i int, value string) bool {
	start, end, n := 0, 0, 0
	for at := range len(text) {
		c := text[at]
		if c >= utf8.RuneSelf || c == '%' {
			return true
		}
		if class(c) != 0 {
			if n == i {
				start = at
			}
			if n++; n == i+len(value) {
				end = at
			}
		}
	}
	return (start == 0 || class(text[start-1]) != class(text[start])) &&
		(end == len(text)-1 || class(text[end+1]) != class(text[end]))
}

// class is 'a' for a letter of ASCII, '0' for a digit and 0 for any other character.
func class(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return '0'
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		return 'a'
	}
	return 0
}

// lettersOf are the letters and the digits of a text, without accents and capitals. An apostrophe is none, although
// Unicode calls one of them a letter.
func lettersOf(text string) string {
	return strings.Map(func(r rune) rune {
		if r == modifierApostrophe || !unicode.IsLetter(r) && !unicode.IsNumber(r) {
			return -1
		}
		// Some letters have a capital that is that of another one: both are read as the other.
		return unicode.ToLower(unicode.ToUpper(r))
	}, norm.NFD.String(text))
}
