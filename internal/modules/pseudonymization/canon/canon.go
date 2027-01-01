package canon

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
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

	Place            Kind = "place"
	BankAccount      Kind = "bank_account"
	IdentityDocument Kind = "identity_document"
	IDCode           Kind = "id_code"
	Date             Kind = "date"
	Organization     Kind = "organization"
	Account          Kind = "account"
	Secret           Kind = "secret"
	NetworkAddress   Kind = "network_address"
	URL              Kind = "url"
	Coordinates      Kind = "coordinates"
	Vehicle          Kind = "vehicle"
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
	case TaxCode, IBAN, BankAccount, Card, VAT:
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
	case Place, IdentityDocument, IDCode, Date, Organization, Account, Secret, NetworkAddress, URL, Coordinates, Vehicle:
		return strings.Join(strings.Fields(Lower(written)), " ")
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
	return nationalKey(strings.HasPrefix(strings.TrimLeft(written, "( \t"), "+"), digits)
}

// maxNational is the most digits of an Italian number without its prefix.
const maxNational = 11

// nationalKey is the key of the digits of a phone, written after a + or not.
func nationalKey(plus bool, digits string) string {
	rest := digits
	switch {
	case plus:
	case strings.HasPrefix(digits, "00"):
		rest = digits[2:]
	default:
		return digits
	}
	if national, ok := strings.CutPrefix(rest, "39"); ok && national != "" && len(national) <= maxNational {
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
	// A capital at the start, on each part, and after an apostrophe.
	capital := true
	return strings.Map(func(r rune) rune {
		if capital {
			r = unicode.ToUpper(r)
		}
		capital = r == ' ' || r == '\''
		return r
	}, Key(k, m, written))
}

// Words splits a name into its words, as written, at white space. A part that ends with an apostrophe belongs to
// the word that follows it. A hyphen does not divide.
func Words(name string) []string {
	var words []string
	held := ""
	for _, part := range strings.Fields(name) {
		if held != "" {
			part = held + " " + part
		}
		if strings.HasSuffix(part, "'") || strings.HasSuffix(part, "\u2019") {
			held = part
			continue
		}
		words, held = append(words, part), ""
	}
	if held != "" {
		words = append(words, held)
	}
	return words
}

// Candidate is a part of a text that may be a known value, with its key.
type Candidate struct {
	Start, End int // byte offsets
	Key        string
}

// Candidates cuts a text into the parts that are compared by their key with the keys a scope holds: the longest
// runs of groups of digits or of letters and digits, and every shorter run of whole groups, since a value can
// stand beside another number. Only the kinds found that way have candidates, and only in the normalized mode:
// every other known value is looked for by its own characters.
func Candidates(k Kind, m Mode, text string) []Candidate {
	if m != Normalized {
		return nil
	}
	var out []Candidate
	switch k {
	case Phone:
		phones(text, func(start, end int, plus bool, digits []byte) {
			out = append(out, Candidate{Start: start, End: end, Key: nationalKey(plus, string(digits))})
		})
	case TaxCode, IBAN, BankAccount, Card, VAT:
		groups(text, func(start, end int) {
			out = append(out, Candidate{Start: start, End: end, Key: Key(k, m, text[start:end])})
		})
	}
	return out
}

// Spans gives the parts of a text that Candidates cuts for a kind in the normalized mode, in the same order and
// without their keys.
func Spans(k Kind, text string, yield func(start, end int)) {
	switch k {
	case Phone:
		phones(text, func(start, end int, _ bool, _ []byte) { yield(start, end) })
	case TaxCode, IBAN, BankAccount, Card, VAT:
		groups(text, yield)
	}
}

// MinPhoneDigits is the fewest digits of a phone that is found in a text.
const MinPhoneDigits = 6

const (
	maxPhoneDigits  = 15
	phoneSeparators = " .-/()+"
)

// WrittenAsPhone reports whether a text holds digits, spaces and the signs of a phone and nothing else.
func WrittenAsPhone(text string) bool { return !strings.ContainsFunc(text, noPhone) }

func noPhone(r rune) bool {
	return !unicode.IsDigit(r) && !unicode.IsSpace(r) && !strings.ContainsRune(phoneSeparators, r)
}

// PhoneOf is the phone in a text that holds other words too: what WrittenAsPhone allows, from the first digit, with the
// signs before it, to the last one.
func PhoneOf(text string) string {
	var groups []string
	for _, group := range strings.FieldsFunc(text, func(r rune) bool { return noPhone(r) || unicode.IsSpace(r) }) {
		if strings.ContainsFunc(group, unicode.IsDigit) {
			groups = append(groups, group)
		}
	}
	return strings.Join(groups, " ")
}

// phones are the runs of neighbouring groups of digits that have the digits of a phone, with one separator between
// two groups, or two different ones such as " (", and the + before them. digits hold until yield returns.
func phones(text string, yield func(start, end int, plus bool, digits []byte)) {
	var runs [][2]int
	for i := 0; i < len(text); {
		switch {
		case escapeAt(text, i):
			i += escapeLen
		case digit(text[i]):
			j := i + 1
			for j < len(text) && digit(text[j]) {
				j++
			}
			runs = append(runs, [2]int{i, j})
			i = j
		default:
			i++
		}
	}
	for i, first := range runs {
		start := first[0]
		if Joined(text, start, false) {
			continue
		}
		var digits [maxPhoneDigits]byte
		n := 0
		for j := i; j < len(runs) && (j == i || neighbours(text[runs[j-1][1]:runs[j][0]])); j++ {
			from, end := runs[j][0], runs[j][1]
			if n+end-from > maxPhoneDigits {
				break
			}
			n += copy(digits[n:], text[from:end])
			if n < MinPhoneDigits || Joined(text, end, false) {
				continue
			}
			add := func(at int, plus bool) { yield(at, end, plus, digits[:n]) }
			// A + before the digits can be the prefix, or the space of a query: both readings are tried.
			if start > 0 && text[start-1] == '+' && (start == 1 || !digit(text[start-2])) {
				add(start-1, true)
			}
			// A + written as a percent escape stays in the text, and counts for the key.
			if start >= escapeLen && strings.EqualFold(text[start-escapeLen:start], "%2B") {
				add(start, true)
			}
			add(start, false)
		}
	}
}

// neighbours reports whether what is between two groups of digits keeps them one number.
func neighbours(between string) bool {
	switch len(between) {
	case 1:
		return strings.IndexByte(phoneSeparators, between[0]) >= 0
	case 2:
		return between[0] != between[1] && strings.IndexByte(phoneSeparators, between[0]) >= 0 &&
			strings.IndexByte(phoneSeparators, between[1]) >= 0
	}
	return false
}

// maxIdentifier bounds the runs of neighbouring groups that are tried, in letters and digits: more than the
// longest identifier, so that a long text of groups is not read once for every pair of them.
const maxIdentifier = 40

// groups are the runs of neighbouring groups of letters and digits, parted by single spaces, dots or hyphens, that
// hold a digit: the longest runs, and every shorter one that an identifier could be.
func groups(text string, yield func(start, end int)) {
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
					yield(run[i].start, run[j].end)
				}
			}
		}
		run = run[:0]
	}
	for i := 0; i < len(text); {
		if escapeAt(text, i) {
			i += escapeLen
			continue
		}
		r, size := utf8.DecodeRuneInString(text[i:])
		if !identifierRune(r) {
			i += size
			continue
		}
		g := group{start: i}
		for i < len(text) {
			r, size = utf8.DecodeRuneInString(text[i:])
			if !identifierRune(r) || i > g.start && !Joined(text, i, false) {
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
}

func identifierRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r)
}

// Joined reports whether the characters on the two sides of the byte i of text go on one word or number, so that a
// known value does not end there. Digits go on a number; letters go on a word of their own alphabet, but in the
// writings that set no space between words; a letter of the Latin alphabet and a digit are one code, such as
// "AB12", though never one name. A percent escape before i ends what it stands beside.
func Joined(text string, i int, name bool) bool {
	if i <= 0 || i >= len(text) || i >= escapeLen && escapeAt(text, i-escapeLen) {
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

// escapeLen is the length of a percent escape of a URL, such as "%3D".
const escapeLen = 3

func escapeAt(text string, i int) bool {
	return i+escapeLen <= len(text) && text[i] == '%' && hex(text[i+1]) && hex(text[i+2])
}

func hex(c byte) bool { return digit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }

func digit(c byte) bool { return c >= '0' && c <= '9' }
