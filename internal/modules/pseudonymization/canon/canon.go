package canon

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
)

// Kind is the kind of a value.
type Kind string

// The kinds.
const (
	Name    Kind = "name"
	Phone   Kind = "phone"
	Email   Kind = "email"
	TaxCode Kind = "tax_code"
	IBAN    Kind = "iban"
	Card    Kind = "card"
	VAT     Kind = "vat"
	Address Kind = "address"
	Other   Kind = "other"
	Text    Kind = "text"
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

// Key is the key of identity of a written value: two written forms with one key are one value.
func Key(k Kind, m Mode, written string) string {
	if m == Exact {
		if k == Name {
			return NFC(written)
		}
		return written
	}
	switch k {
	case Name:
		s := strings.ReplaceAll(Lower(written), "\u2019", "'")
		return strings.ReplaceAll(strings.Join(strings.Fields(s), " "), "' ", "'")
	case Phone:
		return phoneKey(written)
	case Email:
		return strings.TrimSpace(Lower(written))
	case TaxCode, IBAN, Card, VAT:
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) || r == '.' || r == '-' {
				return -1
			}
			return r
		}, strings.ToUpper(NFC(written)))
	case Address:
		return strings.Join(strings.FieldsFunc(Lower(written), func(r rune) bool {
			return unicode.IsSpace(r) || r == ',' || r == '.' || r == ';'
		}), " ")
	}
	return written
}

// phoneKey keeps the digits. The Italian prefix, written with 00 or +, is dropped when what is left is a national
// number.
func phoneKey(written string) string {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, written)
	start := strings.TrimLeft(written, "( \t")
	rest := digits
	switch {
	case strings.HasPrefix(start, "+"):
	case strings.HasPrefix(digits, "00"):
		rest = digits[2:]
	default:
		return digits
	}
	if national, ok := strings.CutPrefix(rest, "39"); ok && national != "" && len(national) <= 10 {
		return national
	}
	return digits
}

// Shown is the text to restore, fixed when the value is first stored.
func Shown(k Kind, m Mode, written string) string {
	if m == Exact || k == Text {
		return written
	}
	if k != Name {
		return strings.Join(strings.Fields(written), " ")
	}
	// A capital at the start, on each word of a particle and its word, and after an apostrophe.
	capital := true
	return strings.Map(func(r rune) rune {
		if capital {
			r = unicode.ToUpper(r)
		}
		capital = r == ' ' || r == '\''
		return r
	}, Key(k, m, written))
}

// Words splits a name into its words, as written. A particle, or a part that ends with an apostrophe, belongs to
// the word that follows it; particles in a row join it together, and at the end they join the word before. A
// hyphen does not divide.
func Words(name string) []string {
	var words, held []string
	for _, part := range strings.Fields(name) {
		held = append(held, part)
		if names.Particle(Lower(part)) || strings.HasSuffix(part, "'") || strings.HasSuffix(part, "\u2019") {
			continue
		}
		words, held = append(words, strings.Join(held, " ")), nil
	}
	if len(held) > 0 {
		if len(words) > 0 {
			held = append([]string{words[len(words)-1]}, held...)
			words = words[:len(words)-1]
		}
		words = append(words, strings.Join(held, " "))
	}
	return words
}

// Candidate is a part of a text that may be a known value, with its key.
type Candidate struct {
	Start, End int // byte offsets
	Key        string
}

// Candidates cuts a text into the parts that are compared by their key with the keys a scope holds. Only the kinds
// found that way have candidates, and only in the normalized mode: every other known value is looked for by its
// own characters.
func Candidates(k Kind, m Mode, text string) []Candidate {
	if m != Normalized {
		return nil
	}
	var spans [][2]int
	switch k {
	case Phone:
		spans = phones(text)
	case Email:
		spans = emails(text)
	case TaxCode, IBAN, Card, VAT:
		spans = groups(text)
	}
	var out []Candidate
	for _, s := range spans {
		out = append(out, Candidate{Start: s[0], End: s[1], Key: Key(k, m, text[s[0]:s[1]])})
	}
	return out
}

const (
	minPhoneDigits, maxPhoneDigits = 6, 15
	phoneSeparators                = " .-/()"
)

// phones are the longest runs of digits with one separator between them, or two different ones such as " (", and
// an optional + before them.
func phones(text string) (out [][2]int) {
	for i := 0; i < len(text); {
		if !digit(text[i]) && (text[i] != '+' || i+1 >= len(text) || !digit(text[i+1])) {
			i++
			continue
		}
		start, end, digits := i, i, 0
		if text[i] == '+' {
			end++
		}
		for end < len(text) {
			if digit(text[end]) {
				end++
				digits++
				continue
			}
			next := end
			for next < len(text) && next-end < 2 && strings.IndexByte(phoneSeparators, text[next]) >= 0 &&
				(next == end || text[next] != text[end]) {
				next++
			}
			if next == end || next >= len(text) || !digit(text[next]) {
				break
			}
			end = next
		}
		if digits >= minPhoneDigits && digits <= maxPhoneDigits && !inWordBefore(text, start) && !inWordAfter(text, end) {
			out = append(out, [2]int{start, end})
		}
		i = end
	}
	return out
}

// emails are the runs without spaces around one @, without the punctuation around them.
func emails(text string) (out [][2]int) {
	for at := 0; at < len(text); {
		start := strings.IndexFunc(text[at:], func(r rune) bool { return !unicode.IsSpace(r) })
		if start < 0 {
			break
		}
		start += at
		end := strings.IndexFunc(text[start:], unicode.IsSpace)
		if end < 0 {
			end = len(text) - start
		}
		end += start
		at = end
		run := text[start:end]
		run = strings.TrimLeftFunc(run, func(r rune) bool {
			return r == '<' || r == '"' || r == '\'' || unicode.In(r, unicode.Ps, unicode.Pi)
		})
		start = end - len(run)
		run = strings.TrimRightFunc(run, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) })
		if i := strings.IndexByte(run, '@'); i > 0 && i < len(run)-1 && strings.Count(run, "@") == 1 {
			out = append(out, [2]int{start, start + len(run)})
		}
	}
	return out
}

// maxIdentifier bounds the runs of neighbouring groups that are tried, in letters and digits: more than the
// longest identifier, so that a long text of groups is not read once for every pair of them.
const maxIdentifier = 40

// groups are the runs of neighbouring groups of letters and digits, parted by single spaces, dots or hyphens, that
// hold a digit: the longest runs, and every shorter one that an identifier could be.
func groups(text string) (out [][2]int) {
	type group struct {
		start, end, length int
		digit              bool
	}
	var run []group
	flush := func() {
		for i := range run {
			length, digits := 0, false
			for j := i; j < len(run); j++ {
				length += run[j].length
				digits = digits || run[j].digit
				longest := i == 0 && j == len(run)-1
				if length > maxIdentifier && !longest {
					if i != 0 {
						break
					}
					continue
				}
				if digits {
					out = append(out, [2]int{run[i].start, run[j].end})
				}
			}
		}
		run = run[:0]
	}
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if !identifierRune(r) {
			i += size
			continue
		}
		g := group{start: i}
		for i < len(text) {
			r, size = utf8.DecodeRuneInString(text[i:])
			if !identifierRune(r) {
				break
			}
			g.length++
			g.digit = g.digit || unicode.IsDigit(r)
			i += size
		}
		g.end = i
		if n := len(run); n > 0 {
			between := text[run[n-1].end:g.start]
			if between != " " && between != "." && between != "-" {
				flush()
			}
		}
		run = append(run, g)
	}
	flush()
	return out
}

func identifierRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r)
}

func inWordBefore(s string, i int) bool {
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return i > 0 && identifierRune(r)
}

func inWordAfter(s string, i int) bool {
	r, _ := utf8.DecodeRuneInString(s[i:])
	return i < len(s) && identifierRune(r)
}

func digit(c byte) bool { return c >= '0' && c <= '9' }
