package detect_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// TestEraseInsideTokenShapedInput: an erasure by value takes a text typed in the shape of a token that holds the value,
// however it is written, and leaves one that does not. It says which value it found.
func TestEraseInsideTokenShapedInput(t *testing.T) {
	const phone = "3951234567"
	for _, c := range []struct {
		value, text string
		held        bool
	}{
		{phone, "<TELEFONO:3951234567>", true}, {phone, "<PHONE_+39 395 123 4567>", true}, {phone, "<PHONE3951234567>", true},
		{phone, "<PHONE 395.123.4567>", true}, {phone, "<PHONE_39512345678>", false}, {"Rossi", "<nome 5 Rossi>", true},
		{"rossi", "<NOME_ROSSI>", true}, {"Rossi", `<nome \u0052ossi>`, true}, {"Rossi", "<nome Rossini>", false},
		{"Anna Bianchi", "<name Anna Bianchi>", true}, {"A.Rossi@example.com", "<EMAIL_a.rossi@example.com>", true},
		{"IT60X0542811101000000123456", "<IBAN IT60 X054 2811 1010 0000 0123 456>", true}, {"AB123CD", "<PLATE_AB123CD>", true},
	} {
		s := &scope.State{}
		s.Apply(scope.Plan{Entries: []scope.NewEntry{{Kind: canon.Text, Number: 1, Key: c.text, Shown: c.text}}})
		p, rep, err := s.Erase(scope.Selector{Values: []scope.Value{{Text: c.value}}, Holding: detect.Holding})
		if err != nil || (len(p.Deleted.Entries) == 1) != c.held || (rep.Entries == 1) != c.held || (len(rep.Unmatched) == 0) != c.held {
			t.Errorf("%q in %q: %d deleted, %+v, %v", c.value, c.text, len(p.Deleted.Entries), rep, err)
		}
	}
}

// BenchmarkEraseInside is the most that an erasure reads: a full scope with its 1,000 texts, and 1,000 values.
func BenchmarkEraseInside(b *testing.B) {
	s := &scope.State{}
	var fill scope.Plan
	for i := range 1000 {
		text := "<telefono " + strconv.Itoa(3000000000+i) + strings.Repeat(" x", 45) + ">"
		fill.Entries = append(fill.Entries, scope.NewEntry{Kind: canon.Text, Number: i + 1, Key: text, Shown: text})
	}
	s.Apply(fill)
	sel := scope.Selector{Holding: detect.Holding}
	for i := range 1000 {
		sel.Values = append(sel.Values, scope.Value{Text: strconv.Itoa(4000000000 + i)})
	}
	for b.Loop() {
		if _, _, err := s.Erase(sel); err != nil {
			b.Fatal(err)
		}
	}
}
