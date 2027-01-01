package token

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Word is one word of a token: its label and its number.
type Word struct {
	Label  string
	Number int
}

// Token is a token. Person 0 is a plain token of one word, or name words that stand together without their person,
// a form that is read and never written; a person with no words is the token of a person alone, which has the shape
// of a token and restores nothing.
type Token struct {
	Person int
	Words  []Word
	// Language is that of the word written for a person; a scan does not set it, and empty is English.
	Language Language
}

// Span is a token or a near miss in a text, as byte offsets. A near miss has an empty Token.
type Span struct {
	Start, End int
	Token      Token
	Near       bool
}

// The limits of a token.
const (
	MaxWords  = 8
	MaxDigits = 6
	MaxLen    = 120
)

const (
	minLabel, maxLabel = 2, 16
	maxNearTail        = 100 // characters of a near miss between its first digit and the closing bracket
)

// Language is that of the labels written in tokens; empty is English. Reading takes the labels of every language.
type Language string

// The languages of the reserved labels that are named in the code.
const (
	English Language = "en"
	Italian Language = "it"
)

// languages are the columns of the table of labels.
var languages = [...]Language{English, Italian, "fr", "de", "es"}

// table holds the label written for each kind, in the order of languages. A name word is a given name, or one whose
// role is not known, or a family name.
var table = []struct {
	kind   string
	family bool
	labels [len(languages)]string
}{
	{"person", false, [...]string{"PERSON", "PERSONA", "PERSONNE", "PERSON", "PERSONA"}},
	{"name", false, [...]string{"NAME", "NOME", "PRENOM", "VORNAME", "NOMBRE"}},
	{"name", true, [...]string{"SURNAME", "COGNOME", "NOM", "NACHNAME", "APELLIDO"}},
	{"address", false, [...]string{"ADDRESS", "INDIRIZZO", "ADRESSE", "ADRESSE", "DIRECCION"}},
	{"place", false, [...]string{"PLACE", "LUOGO", "LIEU", "ORT", "LUGAR"}},
	{"email", false, [...]string{"EMAIL", "EMAIL", "EMAIL", "EMAIL", "EMAIL"}},
	{"phone", false, [...]string{"PHONE", "TELEFONO", "TELEPHONE", "TELEFON", "TELEFONO"}},
	{"card", false, [...]string{"CARD", "CARTA", "CARTE", "KARTE", "TARJETA"}},
	{"bank_account", false, [...]string{"BANKACCOUNT", "CONTO", "COMPTE", "KONTO", "CUENTA"}},
	{"tax_code", false, [...]string{"TAXCODE", "CODICEFISCALE", "NUMEROFISCAL", "STEUERNUMMER", "NUMEROFISCAL"}},
	{"vat", false, [...]string{"VAT", "PARTITAIVA", "TVA", "USTID", "IVA"}},
	{"identity_document", false, [...]string{"DOCUMENT", "DOCUMENTO", "DOCUMENT", "AUSWEIS", "DOCUMENTO"}},
	{"id_code", false, [...]string{"IDCODE", "CODICE", "CODE", "KENNZAHL", "CODIGO"}},
	{"date", false, [...]string{"DATE", "DATA", "DATE", "DATUM", "FECHA"}},
	{"organization", false, [...]string{"ORGANIZATION", "ORGANIZZAZIONE", "ORGANISATION", "ORGANISATION", "ORGANIZACION"}}, //nolint:misspell // words of other languages
	{"account", false, [...]string{"ACCOUNT", "UTENZA", "IDENTIFIANT", "KENNUNG", "USUARIO"}},
	{"secret", false, [...]string{"SECRET", "SEGRETO", "SECRET", "GEHEIMNIS", "SECRETO"}},
	{"network_address", false, [...]string{"NETADDRESS", "INDIRIZZORETE", "ADRESSERESEAU", "NETZADRESSE", "DIRECCIONRED"}},
	{"url", false, [...]string{"URL", "URL", "URL", "URL", "URL"}},
	{"coordinates", false, [...]string{"COORDINATES", "COORDINATE", "COORDONNEES", "KOORDINATEN", "COORDENADAS"}},
	{"vehicle", false, [...]string{"VEHICLE", "VEICOLO", "VEHICULE", "FAHRZEUG", "VEHICULO"}}, //nolint:misspell // words of other languages
	// Kinds of stored values that no finding creates; a language without a word of its own writes the English one.
	{"iban", false, [...]string{"IBAN", "IBAN", "IBAN", "IBAN", "IBAN"}},
	{"text", false, [...]string{"TEXT", "TESTO", "TEXT", "TEXT", "TEXT"}},
}

// reserved are the labels of every language, with their kinds: no value of the kind "other" may have one.
var reserved = func() map[string]string {
	out := map[string]string{}
	for _, row := range table {
		for _, label := range row.labels {
			out[label] = row.kind
		}
	}
	return out
}()

// Languages are those that have labels of their own.
func Languages() []Language { return slices.Clone(languages[:]) }

// Kinds are the kinds of a stored value, sorted. A person is none: its name words are stored. "other" has no reserved
// label.
func Kinds() []string {
	out := []string{"other"}
	for _, row := range table {
		if row.kind != "person" {
			out = append(out, row.kind)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Reserved gives the kind of a reserved label; the label of a person has the kind "person".
func Reserved(label string) (kind string, ok bool) {
	kind, ok = reserved[label]
	return kind, ok
}

// NearOf says which labels make a near miss of a token: the reserved ones and those given.
func NearOf(labels []string) func(string) bool {
	own := map[string]bool{}
	for _, l := range labels {
		own[l] = true
	}
	return func(label string) bool {
		_, reserved := Reserved(label)
		return reserved || own[label]
	}
}

// Label is the label written for a kind in a language; family says that a name word is a surname. A language without
// a column writes English. A kind "other" has the label of its value, so none here.
func Label(kind string, family bool, l Language) string {
	column := max(slices.Index(languages[:], l), 0)
	for _, row := range table {
		if row.kind == kind && row.family == (family && kind == "name") {
			return row.labels[column]
		}
	}
	return ""
}

// Person is the word written for a person in a language.
func Person(l Language) string { return Label("person", false, l) }

// String writes the token.
func (t Token) String() string {
	var b strings.Builder
	b.WriteByte('<')
	if t.Person > 0 {
		b.WriteString(Person(t.Language))
		b.WriteByte('_')
		b.WriteString(strconv.Itoa(t.Person))
		if len(t.Words) > 0 {
			b.WriteByte(':')
		}
	}
	for i, w := range t.Words {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(w.Label)
		b.WriteByte('_')
		b.WriteString(strconv.Itoa(w.Number))
	}
	b.WriteByte('>')
	return b.String()
}

// Scan finds what has the shape of a token, whatever its label, and the near misses, in order and not overlapping.
// near says whether a label, in capitals, is one that makes a near miss: a reserved one or a label of the scope's
// other values.
func Scan(text string, near func(label string) bool) []Span {
	var spans []Span
	for at := 0; ; {
		i := strings.IndexByte(text[at:], '<')
		if i < 0 {
			return spans
		}
		start := at + i
		if t, end, ok := bracketed(text, start); ok {
			spans = append(spans, Span{Start: start, End: end, Token: t})
			at = end
		} else if end, ok := nearMiss(text, start, near); ok {
			spans = append(spans, Span{Start: start, End: end, Near: true})
			at = end
		} else {
			at = start + 1
		}
	}
}

// ScanBare finds LABEL_n without brackets, for a label that near accepts. What Scan finds is not looked into, and a
// label inside a longer word does not count.
func ScanBare(text string, near func(label string) bool) []Span {
	var spans []Span
	taken := Scan(text, near)
	for at := 0; at < len(text); {
		if !capital(text[at]) || inWordBefore(text, at) {
			at++
			continue
		}
		for len(taken) > 0 && taken[0].End <= at {
			taken = taken[1:]
		}
		if len(taken) > 0 && at >= taken[0].Start {
			at = taken[0].End
			continue
		}
		w, end, ok := word(text, at)
		if !ok || inWordAfter(text, end) || !near(w.Label) {
			at++
			continue
		}
		spans = append(spans, Span{Start: at, End: end, Token: asToken(w)})
		at = end
	}
	return spans
}

// bracketed reads a token that starts with the bracket at start, and gives where it ends.
func bracketed(text string, start int) (Token, int, bool) {
	// Nothing past the longest token is read.
	s := text[:min(len(text), start+MaxLen)]
	i := spaces(s, start+1)
	first, i, ok := word(s, i)
	if !ok {
		return Token{}, 0, false
	}
	t := asToken(first)
	if t.Person > 0 && i < len(s) && s[i] == ':' {
		var w Word
		if w, i, ok = word(s, i+1); !ok {
			return Token{}, 0, false
		}
		t.Words = []Word{w}
	}
	// Behind a person any word goes on. Without one only name words stand together, which models write when they
	// leave the person out.
	named := t.Person == 0 && nameWord(first)
	for (named || t.Person > 0 && len(t.Words) > 0) && len(t.Words) < MaxWords && i < len(s) && s[i] == ' ' {
		next, end, ok := word(s, i+1)
		if !ok || named && !nameWord(next) {
			break
		}
		t.Words, i = append(t.Words, next), end
	}
	i = spaces(s, i)
	if i >= len(s) || s[i] != '>' {
		return Token{}, 0, false
	}
	return t, i + 1, true
}

// asToken is the token of a word that stands first: the word itself, or the person it numbers.
func asToken(w Word) Token {
	if reserved[w.Label] == "person" {
		return Token{Person: w.Number}
	}
	return Token{Words: []Word{w}}
}

// nameWord reports whether a word is a first name or a surname, in any language.
func nameWord(w Word) bool { return reserved[w.Label] == "name" }

// word reads LABEL_NUMBER at i.
func word(s string, i int) (Word, int, bool) {
	j := i
	for j < len(s) && j-i <= maxLabel && capital(s[j]) {
		j++
	}
	if j-i < minLabel || j-i > maxLabel || j+1 >= len(s) || s[j] != '_' || s[j+1] < '1' || s[j+1] > '9' {
		return Word{}, 0, false
	}
	n, k := 0, j+1
	for ; k < len(s) && digit(s[k]); k++ {
		if k-j > MaxDigits {
			return Word{}, 0, false
		}
		n = n*10 + int(s[k]-'0')
	}
	return Word{Label: s[i:j], Number: n}, k, true
}

// nearMiss reads what a person could take for a token and is none: a known label in any case, at most one
// separator, a digit and a short rest without angle brackets.
func nearMiss(text string, start int, near func(label string) bool) (int, bool) {
	i := spaces(text, start+1)
	j := i
	for j < len(text) && letter(text[j]) {
		j++
	}
	if j == i {
		return 0, false
	}
	k := j
	if k < len(text) && strings.IndexByte(" _:-", text[k]) >= 0 {
		k++
	}
	if k >= len(text) || !digit(text[k]) || !near(strings.ToUpper(text[i:j])) {
		return 0, false
	}
	k++
	for n := 0; k < len(text) && n <= maxNearTail; n++ {
		switch text[k] {
		case '>':
			return k + 1, true
		case '<':
			return 0, false
		}
		_, size := utf8.DecodeRuneInString(text[k:])
		k += size
	}
	return 0, false
}

func spaces(s string, i int) int {
	for i < len(s) && s[i] == ' ' {
		i++
	}
	return i
}

func capital(c byte) bool { return c >= 'A' && c <= 'Z' }
func letter(c byte) bool  { return capital(c) || c >= 'a' && c <= 'z' }
func digit(c byte) bool   { return c >= '0' && c <= '9' }

// inWordBefore and inWordAfter report whether the characters around a position continue a word or a number.
func inWordBefore(s string, i int) bool {
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return i > 0 && wordRune(r)
}

func inWordAfter(s string, i int) bool {
	r, _ := utf8.DecodeRuneInString(s[i:])
	return i < len(s) && wordRune(r)
}

func wordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r)
}
