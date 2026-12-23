package rules

import (
	"regexp"
	"strings"
)

// The expressions of the prototype, for the one-byte copy of a text (see text.go).

// fold writes an expression that ignores case, as Python does: each letter of expr that is no part of an escape
// stands for both cases and for the characters that Python takes for it, in a class and outside one. expr holds no
// range of letters.
func fold(expr string) string {
	var b strings.Builder
	class := false
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		switch {
		case c == '\\':
			b.WriteString(expr[i : i+2])
			i++
		case c >= 'a' && c <= 'z':
			if !class {
				b.WriteByte('[')
			}
			b.WriteByte(c)
			b.WriteByte(c - 'a' + 'A')
			switch c {
			case 'i':
				b.WriteByte(codeDottedI)
			case 's':
				b.WriteByte(codeLongS)
			case 'k':
				b.WriteByte(codeKelvin)
			}
			if !class {
				b.WriteByte(']')
			}
		default:
			class = c == '[' || class && c != ']'
			b.WriteByte(c)
		}
	}
	return b.String()
}

const (
	anyLetter  = `a-zA-Z456` // [a-z] when case is ignored
	degree     = `\x02`
	apostrophe = `\x03`
	dash       = `\x04`
	letter     = `[A-Za-z1-6]`  // [^\W\d_]
	noDigit    = `[A-Za-z_1-6]` // [^\W\d]
)

var (
	street = `(?:` + fold(`via|v\.|viale|v\.?le|corso|c\.?so|piazza|p\.?z?za|piazzale|p\.?le|piazzetta|largo|l\.go|vico|vicolo|`+
		`v\.lo|strada|str\.|contrada|c\.?da|`) + fold(`localit`) + `[aA2]|` +
		fold(`loc\.|frazione|fraz\.|lungomare|lungarno|lungotevere|traversa|salita|borgo|calle|rione|galleria`) + `)`
	// "n.", "numero" and the like before a civic number, then the number with its letter or "bis".
	numberWord = fold(`n(?:r|um|umero)?`) + `\s*[.` + degree + `1]?\s*` + degree + `?\s*`
	digitsOn   = `0{1,4}(?:\s*/\s*\w{1,3})?(?:\s*(?:` + fold(`bis|ter`) + `|[b-df-hj-np-zB-DF-HJ-NP-Z56])\b)?`
	number     = `(?:` + numberWord + `)?` + digitsOn
	tail       = `(?:\s*,?\s*(?:(?:` + fold(`scala|sc\.?|interno|int\.?|piano|p\.|palazzina|pal\.?|edificio|lotto`) + `)\s*` +
		`(?:` + fold(`n\.?`) + `\s*)?(?:0{1,3}|[` + anyLetter + `])\b|0{1,2}` + degree + `?\s*` + fold(`piano`) + `))*`
	town = `(?:\s*[,\-` + dash + `]?\s*0{5}\s+` + letter + `[\w']+(?:\s+[A-Z][a-z][\w']*)*)?` +
		`(?:\s*\(\s*[` + anyLetter + `]{2}\s*\))?`

	// A street, up to six words and a number.
	numbered = regexp.MustCompile(`\b` + street + `\s*` + betweenStreetAndNumber() + digitsOn + tail + town)

	// A street and capitalised words, without a number.
	named = regexp.MustCompile(`\b` + street + `\s*(?:(?:` + fold(`d(?:i|ei|el|ella|elle|egli|ello)|dell'|sant'|i|la|le|lo|san|santa`) +
		`)\s*)*(?:[A-Z][\w'` + apostrophe + `.]*\s*)+`)
	// What may follow an address: number, staircase, floor, postcode, town.
	after        = regexp.MustCompile(`^(?:\s*,?\s*(?:` + fold(`km`) + `\s*)?` + number + tail + town + `|` + tail + town + `)`)
	startsStreet = regexp.MustCompile(`^\s*` + street + `(?:\W|$)`)

	// Titles and labels after which a name comes.
	title = `(?:` + fold(`sig\.?(?:ra|na)?|signor[ae]?|signorina|dott\.?(?:ssa)?|dottor(?:e|essa)?|dr\.?(?:ssa)?|prof\.?(?:ssa)?|`+
		`professor(?:e|essa)?|avv\.?|avvocato|ing\.?|ingegner[e]?|geom\.?|geometra|arch\.?|architetto|rag\.?|cognome|nome|`+
		`nominativo|a\s+nome(?:\s+di)?|per\s+conto\s+di|intestat[aoie](?:rio)?(?:\s+a)?|mi\s+chiamo|mi\s+chiama`) + //nolint:misspell // Italian words
		`)\s*:?\s+`
	titles  = regexp.MustCompile(`\b` + title)
	atTitle = regexp.MustCompile(`^` + title)

	// Surnames with an apostrophe.
	apostrophes = regexp.MustCompile(`\b(` + fold(`d|dell|dall|degl|dagl`) + `)['` + apostrophe + `](\w{3,})`)
)

// betweenStreetAndNumber is what stands after a word for a street and before the digits of its number: from one
// to six words, then "km", a comma and "n.", each optional. A word is what starts with no digit, or one or two
// digits followed by a word ("via 4 Novembre"). The prototype looks ahead for that word, which an expression of
// Go cannot do, so the choices are written out: digits are followed by a word, which counts for one more, or by
// "km" or "n.", with which the number begins.
func betweenStreetAndNumber() string {
	const (
		one    = noDigit + `[\w'` + apostrophe + `.]*\s*`
		digits = `0{1,2}\s+`
	)
	km := fold(`km`) + `\s*`
	end := `(?:` + km + `)?,?\s*(?:` + numberWord + `)?`
	endAfterDigits := digits + `(?:` + km + `,?\s*(?:` + numberWord + `)?|` + numberWord + `)`
	// left[k] is what may follow when k more words are allowed; the end is preferred to one more word.
	var left [6]string
	left[0] = end
	left[1] = `(?:` + end + `|` + one + left[0] + `|` + endAfterDigits + `)`
	for k := 2; k < len(left); k++ {
		left[k] = `(?:` + end + `|` + one + left[k-1] + `|` + endAfterDigits + `|` + digits + one + left[k-2] + `)`
	}
	return `(?:` + one + left[5] + `|` + endAfterDigits + `|` + digits + one + left[4] + `)`
}
