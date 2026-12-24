package rules

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// streetWord is a word for a street with what ends it, anywhere in a text.
var streetWord = regexp.MustCompile(`\b` + street + `(?:\W|$)`)

// escapedStreet is a word for a street right after a line break or a tab that the text writes as an escape, however
// many times. The first group is the escape.
var escapedStreet = regexp.MustCompile(`(\\+[nrtbf])` + street)

// broken writes a line break, after spaces and so of the same length, for each escape before a word for a street,
// so that the rules find the street as after a real one.
func broken(s string) string {
	found := escapedStreet.FindAllStringSubmatchIndex(s, -1)
	if found == nil {
		return s
	}
	out := []byte(s)
	for _, m := range found {
		for i := m[2]; i < m[3]; i++ {
			out[i] = ' '
		}
		out[m[3]-1] = '\n'
	}
	return string(out)
}

// What, between two words, ends the name of a street.
const (
	endsStreetName = ",;:/\\()[]{}\"\n\r\t|\u2013\u2014"
	spacedHyphen   = " - "
)

// Names is Find for a caller that replaces names and leaves addresses in clear: the names that Find gives, and the
// words of an address that are a name too, by a person span of the recognizer, by the rules or by the lists. The
// words of a street's own name, from the word for a street to where streetNames ends it, stay part of the address.
func Names(s string, spans []recognizer.Span, lists *names.Lists) []Finding {
	s = broken(s)
	f := run(s, spans, lists)
	person := make([]bool, len(f.marks))
	for _, span := range spans {
		if from, to := f.char(span.Start), f.char(span.End); span.Kind == recognizer.Person && from < to {
			f.over(from, to, func(i int) { person[i] = true })
		}
	}
	starts := make([]bool, len(f.marks))
	for i := range person {
		starts[i] = person[i] && (i == 0 || !person[i-1])
	}
	ofStreet := f.streetNames(starts)
	name := make([]bool, len(f.marks))
	for i := len(f.marks) - 1; i >= 0; i-- {
		low := f.low[i]
		switch {
		case hasDigit(f.word(i)):
		case !f.place[i]:
			// A name outside an address is one, whatever word for a street stands before it.
			name[i] = f.name[i]
		case ofStreet[i]:
		case particles[low]:
			// A particle goes with the name word it stands before, when a capital or the recognizer says so.
			name[i] = i+1 < len(name) && name[i+1] && (f.capitalised(i) || person[i])
		default:
			name[i] = person[i] || f.name[i] || f.lists != nil && len([]rune(low)) >= 2 && f.lists.Known(low)
		}
	}
	var out []Finding
	for i, m := range f.marks {
		if name[i] {
			out = append(out, Finding{f.off[m[0]], f.off[m[1]], Name})
		}
	}
	return out
}

// beforeName are the words after which a full stop or the start of a person ends no name of a street: titles,
// saints, particles and their like. An initial, a word of one letter, is one too.
var beforeName = words("dott dottor dottore dottoressa dr prof professor professore avv avvocato ing ingegnere " +
	"geom geometra arch architetto rag gen generale cap capitano ten tenente col colonnello magg maggiore " +
	"maresciallo sen senatore on onorevole cav comm sig mons monsignor card cardinale don padre madre fra frate suor " +
	"papa beato beata san santa santo sant ss santi re regina principe principessa conte duca giudice presidente " +
	"caduti martiri fratelli flli di de dei del dell dello della delle degli d da dal dalla la lo le li l e " +
	"van von al ai alla")

// streetNames marks each word for a street and the words of the name that follows it. The name ends at a number, at
// punctuation, at a full stop before a space and where a person starts, as starts says; but not right after the
// word for a street, nor after a title or an initial. In doubt a word is no part of it, and may be replaced.
func (f *finder) streetNames(starts []bool) []bool {
	out := make([]bool, len(f.marks))
	for _, m := range streetWord.FindAllStringIndex(f.enc, -1) {
		first := true
		f.over(m[0], len(f.enc), func(i int) {
			switch {
			case f.marks[i][0] < m[0]:
			case f.marks[i][0] < m[1]-1:
				out[i] = true // the word for a street itself
			case first || i > 0 && out[i-1]:
				gap := ""
				if i > 0 {
					gap = f.gap(i - 1)
				}
				if !first && (strings.ContainsAny(gap, endsStreetName) || strings.Contains(gap, spacedHyphen)) {
					return
				}
				if !first && !beforeName[f.low[i-1]] && len([]rune(f.low[i-1])) > 1 &&
					(starts[i] || fullStop(gap)) {
					return
				}
				// A number ends the name, but one of the name itself, as in "via 4 Novembre".
				if hasDigit(f.word(i)) && (!first || len(f.word(i)) > 2 || i+1 >= len(f.marks) ||
					strings.TrimSpace(f.gap(i)) != "" || !startsWithLetter(f.word(i+1))) {
					first = false
					return
				}
				out[i], first = true, false
			}
		})
	}
	return out
}

// fullStop reports whether what stands between two words holds a full stop before a space.
func fullStop(gap string) bool {
	at := strings.IndexByte(gap, '.')
	return at >= 0 && strings.IndexFunc(gap[at+1:], unicode.IsSpace) >= 0
}
