package rules

import (
	"testing"
	"unicode"
	"unicode/utf8"
)

// TestOffsets is T-1870: the findings are on rune boundaries and are whole words, with emoji, joined emoji,
// combining marks and letters outside the basic plane around and inside the names.
func TestOffsets(t *testing.T) {
	cases := []ruleCase{
		{"Ciao 👨\u200d👩\u200d👧 Maria Rossi 🇮🇹 ok", nil, []want{{"Maria", 24, Name}, {"Rossi", 30, Name}}},
		{"😀Mario😀Bianchi😀", nil, []want{{"Mario", 4, Name}, {"Bianchi", 13, Name}}},
		{"perché José D’Angelo è qui", []hinted{{"José D’Angelo", 0.9}}, []want{{"José", 8, Name}, {"D", 14, Name}, {"Angelo", 18, Name}}},
		{"Jose\u0301 e Mario\u0301 Rossi", []hinted{{"Mario\u0301 Rossi", 0.9}}, []want{{"Mario", 9, Name}, {"Rossi", 17, Name}}},
		{"𝔸 𝕄𝕒𝕣𝕚𝕠 ha detto: Anna Russo", []hinted{{"𝕄𝕒𝕣𝕚𝕠", 0.9}}, []want{{"𝕄𝕒𝕣𝕚𝕠", 5, Name}, {"Anna", 36, Name}, {"Russo", 41, Name}}},
		{"ciao\r\n\tsofia russo\u00a0domani", nil, []want{{"sofia", 7, Name}, {"russo", 13, Name}}},
		{"e\u0300 via Roma 5 😀 già", nil, []want{{"via", 4, Address}, {"Roma", 8, Address}, {"5", 13, Address}}},
		{"Mariaaa e anna", []hinted{{"aria", 0.9}}, []want{{"Mariaaa", 0, Name}, {"anna", 10, Name}}},
	}
	l := tableLists(t)
	checkCases(t, l, cases)
	// A word is a run of letters, digits and _, as the \w+ of the prototype: a combining mark is not part of it.
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' }
	found := 0
	for _, c := range cases {
		for _, f := range Find(c.text, spansOf(t, c), l) {
			found++
			if !utf8.ValidString(c.text[:f.Start]) || !utf8.ValidString(c.text[f.Start:f.End]) || !utf8.ValidString(c.text[f.End:]) {
				t.Errorf("%q: %d to %d cuts a rune", c.text, f.Start, f.End)
				continue
			}
			before, _ := utf8.DecodeLastRuneInString(c.text[:f.Start])
			after, _ := utf8.DecodeRuneInString(c.text[f.End:])
			if f.Start > 0 && word(before) || f.End < len(c.text) && word(after) {
				t.Errorf("%q: %q is not a whole word", c.text, c.text[f.Start:f.End])
			}
			for _, r := range c.text[f.Start:f.End] {
				if !word(r) {
					t.Errorf("%q: the finding %q holds %q", c.text, c.text[f.Start:f.End], r)
				}
			}
		}
	}
	if found < 10 {
		t.Errorf("%d findings: the test would prove nothing", found)
	}
}
