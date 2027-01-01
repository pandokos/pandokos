// Package score counts what the findings of a recognizer do on the generated texts of the measures
// (experiments/pseudonymization/kinds): by kind, the values replaced, the values replaced under the right label and the
// harmless words marked. Positions count code points.
package score

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Entity is a personal value of a text.
type Entity struct {
	Start    int      `json:"start"`
	End      int      `json:"end"`
	Label    string   `json:"label"`
	Also     []string `json:"also"`     // other kinds the same value really is
	Optional bool     `json:"optional"` // counted neither way
	Value    string   `json:"value"`
	Tags     []string `json:"tags"`
	Parts    []Part   `json:"parts"`
}

// Part is a part of a value: of a person, a given name or a family name.
type Part struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Part  string `json:"part"`
}

// A word of a name, and one that is an initial.
var (
	word    = regexp.MustCompile(`[^\s,]+`)
	initial = regexp.MustCompile(`^\p{L}\.?(?:-?\p{L}\.)*$`)
)

// Words divides the parts of a name of the truth as the recognizer divides a name: one part for each word, in the role
// of the part it is in. A particle, or a word ending in an apostrophe, goes with the word that follows, and with the
// one before when none follows. An initial is in no part.
func Words(text []rune, parts []Part, particles []string) []Part {
	var out []Part
	for _, p := range parts {
		value := string(text[p.Start:p.End])
		first, held := len(out), -1
		for _, at := range word.FindAllStringIndex(value, -1) {
			start := p.Start + len([]rune(value[:at[0]]))
			end := p.Start + len([]rune(value[:at[1]]))
			w := strings.ReplaceAll(strings.ToLower(value[at[0]:at[1]]), "’", "'")
			particle := slices.Contains(particles, w) || strings.HasSuffix(w, "'")
			if !particle && initial.MatchString(w) {
				continue
			}
			if held < 0 {
				held = start
			}
			if !particle {
				out, held = append(out, Part{Start: held, End: end, Part: p.Part}), -1
			}
		}
		if held >= 0 {
			end := p.Start + len([]rune(strings.TrimRight(value, " ,")))
			if len(out) > first {
				out[len(out)-1].End = end
			} else {
				out = append(out, Part{Start: held, End: end, Part: p.Part})
			}
		}
	}
	return out
}

// Row is one text of the measures.
type Row struct {
	ID       string   `json:"id"`
	Lang     string   `json:"lang"`
	Country  string   `json:"country"`
	Text     string   `json:"text"`
	Entities []Entity `json:"entities"`
}

// Finding is a finding of the contract.
type Finding struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Kind  string `json:"kind"`
}

// IDCode is the kind of any code of a person or a firm. Its values are the tax codes and the VAT numbers, with which
// it is measured, and a national code under its label has the right one.
const IDCode = "id_code"

var national = []string{"tax_code", "vat", "identity_document"}

// Line reads a line of the generated texts and refuses an entity that does not lie in its text.
func Line(line []byte) (Row, error) {
	var r Row
	if err := json.Unmarshal(bytes.TrimSpace(line), &r); err != nil {
		return r, err
	}
	n := len([]rune(r.Text))
	for _, e := range r.Entities {
		if e.Start < 0 || e.Start >= e.End || e.End > n || e.Label == "" {
			return r, fmt.Errorf("%s: an entity outside its text or without a label", r.ID)
		}
	}
	return r, nil
}

// Kind is what was counted of one kind.
type Kind struct {
	Values   int // values of the kind
	Replaced int // every letter and digit lies in findings
	Right    int // and those findings have its kind, one it also is, or id_code for a national code
	Harmless int // harmless words that lie in a finding of the kind
}

// Table is what was counted of a set of texts.
type Table struct {
	Words int // words outside every value
	Kinds map[string]*Kind
}

// New is an empty table.
func New() *Table { return &Table{Kinds: map[string]*Kind{}} }

// Of is the counts of a kind, zero when nothing of it was seen.
func (t *Table) Of(kind string) Kind {
	if k := t.Kinds[kind]; k != nil {
		return *k
	}
	return Kind{}
}

func (t *Table) kind(name string) *Kind {
	k := t.Kinds[name]
	if k == nil {
		k = &Kind{}
		t.Kinds[name] = k
	}
	return k
}

// kindOf is the kind of a label of the texts: a date of birth is a date.
func kindOf(label string) string {
	if label == "birth_date" {
		return "date"
	}
	return label
}

func alnum(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

// Add counts the findings of one text.
func (t *Table) Add(row Row, findings []Finding) {
	text := []rune(row.Text)
	// The kinds of the findings on each character.
	on := make([][]string, len(text))
	for _, f := range findings {
		for i := max(f.Start, 0); i < min(f.End, len(text)); i++ {
			on[i] = append(on[i], f.Kind)
		}
	}
	valued := make([]bool, len(text))
	for _, e := range row.Entities {
		for i := e.Start; i < e.End; i++ {
			valued[i] = true
		}
		if e.Optional {
			continue
		}
		kind := kindOf(e.Label)
		accepted := []string{kind}
		for _, a := range e.Also {
			accepted = append(accepted, kindOf(a))
		}
		if slices.Contains(national, kind) {
			accepted = append(accepted, IDCode)
		}
		replaced, right := true, true
		for i := e.Start; i < e.End; i++ {
			if !alnum(text[i]) {
				continue
			}
			replaced = replaced && len(on[i]) > 0
			right = right && slices.ContainsFunc(on[i], func(k string) bool { return slices.Contains(accepted, k) })
		}
		rows := []string{kind}
		if kind == "tax_code" || kind == "vat" {
			rows = append(rows, IDCode)
		}
		for _, name := range rows {
			k := t.kind(name)
			k.Values++
			if replaced {
				k.Replaced++
			}
			if right {
				k.Right++
			}
		}
	}
	// A word is a run of letters and digits; it is harmless when no character of it is in a value.
	for i := 0; i < len(text); {
		if !alnum(text[i]) {
			i++
			continue
		}
		j, value := i, false
		var kinds []string
		for ; j < len(text) && alnum(text[j]); j++ {
			value = value || valued[j]
			kinds = append(kinds, on[j]...)
		}
		i = j
		if value {
			continue
		}
		t.Words++
		slices.Sort(kinds)
		for _, k := range slices.Compact(kinds) {
			t.kind(k).Harmless++
		}
	}
}

// The bar of the gate, in 100: values replaced at least, harmless words marked at most.
const (
	MinReplaced = 90
	MaxHarmless = 3
)

// Passes says whether a kind meets the bar in this table. A kind without values does not.
func (t *Table) Passes(kind string) bool {
	k := t.Of(kind)
	return k.Values > 0 && 100*k.Replaced >= MinReplaced*k.Values && 100*k.Harmless <= MaxHarmless*t.Words
}

// Percent is n in 100 of total; zero of nothing.
func Percent(n, total int) float64 {
	if total == 0 {
		return 0
	}
	return 100 * float64(n) / float64(total)
}
