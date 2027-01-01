package live

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The labels of the tokens, in English and in Italian. They are written here again on purpose: the judge must not
// read tokens with the code that writes them.
const (
	personLabels = `PERSONA|PERSON|COGNOME|SURNAME|NOME|NAME`
	otherLabels  = `TELEFONO|EMAIL|INDIRIZZO|PHONE|ADDRESS|TAXCODE|CODICEFISCALE|IBAN|CONTO|BANKACCOUNT|CARD|CARTA|VAT|PARTITAIVA|TEXT|TESTO`
)

// left finds what looks like a token, or a piece of one, in a text where every token should have been restored.
var left = regexp.MustCompile(strings.Join([]string{
	// A label of a person with its number, in any case, with or without "_" and brackets.
	`(?i:` + personLabels + `)_?\d+`,
	`(?:` + personLabels + `) \d+`,
	// Another label with its number, without brackets or with them.
	`(?i:` + otherLabels + `)_\d+`,
	// An opening bracket before an Italian label, before a word in capitals, or before a short label and a number.
	`</?(?i:PERSONA|COGNOME|NOME|TELEFONO|EMAIL|INDIRIZZO)`,
	`<\s*/?\s*[A-Z]{3,}`,
	`<\s*[A-Z]{2,16}[_ ]?\d`,
}, "|"))

// written undoes the other ways a bracket or the end of a line can be written in a text.
var written = strings.NewReplacer("&lt;", "<", "&gt;", ">", `\u003c`, "<", `\u003C`, "<", `\u003e`, ">", `\u003E`, ">",
	`\n`, " ", `\r`, " ", `\t`, " ")

// Reply is what came back for one answer of a case.
type Reply struct {
	// Texts is the text the caller received.
	Texts []string
	// Arguments is the arguments of each call of a tool, as received.
	Arguments []string
	// NotRestored is the number of tokens the product reports it did not restore.
	NotRestored int
	// Refused says that the product refused the call.
	Refused bool
	// Cut says that an answer of the model was stopped before its end.
	Cut bool
}

// Verdict is the judgement of one answer.
type Verdict struct {
	// Altered is true when the product reports a token it did not restore, when the judge finds one, or when the
	// product refused.
	Altered, Refused bool
	NotRestored      int
	// Empty is true for an answer cut with no text and no arguments: there is nothing to judge.
	Empty bool
	// Found is what the judge found, not what the product reports.
	Found []string
}

// Judge judges one answer.
func Judge(r Reply) Verdict {
	v := Verdict{Refused: r.Refused, NotRestored: r.NotRestored}
	find := func(s string) { v.Found = append(v.Found, tokens(s)...) }
	for _, text := range r.Texts {
		find(text)
	}
	for _, arguments := range r.Arguments {
		var decoded any
		if json.Unmarshal([]byte(arguments), &decoded) != nil {
			find(arguments)
			continue
		}
		walk(decoded, find)
	}
	v.Altered = r.Refused || r.NotRestored > 0 || len(v.Found) > 0
	v.Empty = r.Cut && !v.Altered && !v.Refused && blank(r.Texts) && blank(r.Arguments)
	return v
}

// blank says that no string holds anything to judge.
func blank(list []string) bool {
	return !slices.ContainsFunc(list, func(s string) bool { return strings.TrimSpace(s) != "" })
}

// tokens gives what a text holds of tokens. A label that starts inside a longer word, as in "username1", is none.
func tokens(s string) []string {
	s = written.Replace(s)
	var out []string
	for _, at := range left.FindAllStringIndex(s, -1) {
		before, _ := utf8.DecodeLastRuneInString(s[:at[0]])
		if s[at[0]] != '<' && (unicode.IsLetter(before) || unicode.IsDigit(before)) {
			continue
		}
		out = append(out, s[at[0]:at[1]])
	}
	return out
}

// walk gives every string of a decoded JSON document, keys included.
func walk(v any, f func(string)) {
	switch v := v.(type) {
	case string:
		f(v)
	case []any:
		for _, e := range v {
			walk(e, f)
		}
	case map[string]any:
		for k, e := range v {
			f(k)
			walk(e, f)
		}
	}
}
