package policy_test

// T-1991: an expression that validation accepts is bounded.

import (
	"testing"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
)

// FuzzExpression: an accepted expression compiles to at most 200 instructions, never matches the empty text, has its
// group value in every match, and no match on a text is longer than 64 characters or shorter than 3.
func FuzzExpression(f *testing.F) {
	for _, seed := range [][2]string{
		{"[0-9]{3}", "a 1234567 b"},
		{`(?i)pratica n\. ?(?P<value>[0-9]{4,10})`, "Pratica n. 123456, PRATICA N.7890"},
		{`(a|\pL){32}y`, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaay"},
		{`(?i)k{3,8}`, "KKk\u212a\u212a"},
		{`x(?P<value>.{3,20})?y`, "xy"},
		{`\b[A-Z]{2}[0-9]{6}\b`, "AB123456"},
	} {
		f.Add(seed[0], seed[1])
	}
	f.Fuzz(func(t *testing.T, e, text string) {
		p := valid()
		p.Content.Patterns = []policy.Pattern{{Label: "CASE", Expression: e}}
		if len(policy.Validate(policy.Normalize(p))) != 0 {
			return
		}
		c, err := policy.Compile(&p)
		if err != nil {
			t.Fatalf("a valid expression does not compile: %q", e)
		}
		x := c.Patterns[0]
		if c.Instructions > policy.MaxInstructions || instructions(t, e) != c.Instructions {
			t.Fatalf("%q: %d instructions", e, c.Instructions)
		}
		if x.Re.MatchString("") {
			t.Fatalf("%q matches the empty text", e)
		}
		for _, m := range x.Re.FindAllStringSubmatchIndex(text, -1) {
			if n := utf8.RuneCountInString(text[m[0]:m[1]]); n > policy.MaxMatch || n < policy.MinMatch {
				t.Fatalf("%q: a match of %d characters", e, n)
			}
			if x.Value > 0 && (m[2*x.Value] < 0 || utf8.RuneCountInString(text[m[2*x.Value]:m[2*x.Value+1]]) < policy.MinMatch) {
				t.Fatalf("%q: a match without its group value", e)
			}
		}
	})
}
