package token_test

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// startsToken reports whether text starts with a token.
func startsToken(text string) (int, bool) {
	s := token.Scan(text, near)
	if len(s) == 0 || s[0].Start != 0 || s[0].Near {
		return 0, false
	}
	return s[0].End, true
}

// TestViable is T-2016: what can still become a token is never said not to.
func TestViable(t *testing.T) {
	check := func(text string) {
		t.Helper()
		end, ok := startsToken(text)
		if !ok {
			return
		}
		for i := 1; i < end; i++ {
			if !token.Viable(text[:i]) {
				t.Fatalf("a prefix of %d bytes of a token of %d is said not to be one", i, end)
			}
		}
	}
	for _, text := range []string{"<NAME_1>", "<SURNAME_999999>", "< NAME_5 >", "<   NAME_5>", "<NAME_5   >", "<BADGE_3>",
		"<ABCDEFGHIJKLMNOP_1>", "<PERSON_3>", "<PERSON_3:NAME_1 SURNAME_2>", "<PERSONA_4:NOME_1 COGNOME_2>",
		"<PERSON_7:" + strings.TrimSpace(strings.Repeat("NAME_1 ", 8)) + ">", "<" + strings.Repeat(" ", 112) + "NAME_5>",
		"<NOME_5 COGNOME_6>", "< NAME_1 SURNAME_2  >", "<NOME_5 SURNAME_6 NAME_7>",
		"<" + strings.TrimSpace(strings.Repeat("NAME_1 ", 8)) + ">"} {
		if _, ok := startsToken(text); !ok {
			t.Fatalf("%q is no token", text)
		}
		check(text)
	}
	parts := []string{"<", " ", "  ", "PERSON", "PERSONA", "NAME", "SURNAME", "BADGE", "N", "_", "1", "0", "9999999", ":", ">", "a", "é", "\n"}
	random := rand.New(rand.NewPCG(3, 4))
	shape := []string{"<", " ", "PERSON", "_", "1", ":", "NAME", "_", "2", " ", "SURNAME", "_", "3", " ", ">"}
	joined := []string{"<", " ", "NOME", "_", "1", " ", "COGNOME", "_", "2", " ", "SURNAME", "_", "3", " ", ">"}
	for range 2_000_000 {
		var b strings.Builder
		if random.IntN(2) == 0 {
			b.WriteByte('<')
			for range random.IntN(12) {
				b.WriteString(parts[random.IntN(len(parts))])
			}
		} else {
			chosen := shape
			if random.IntN(2) == 0 {
				chosen = joined
			}
			for _, p := range chosen { // near the shape of a token: parts dropped, doubled or changed
				switch random.IntN(12) {
				case 0:
				case 1:
					b.WriteString(p + p)
				case 2:
					b.WriteString(parts[random.IntN(len(parts))])
				default:
					b.WriteString(p)
				}
			}
		}
		if s := b.String(); strings.HasPrefix(s, "<") {
			check(s)
		}
	}
	for _, not := range []string{"<a", "<1", "<<", "<NAME_0", "<NAME__", "<NAME_1x", "<" + strings.Repeat(" ", 120),
		"<PHONE_1 N", "<NAME_1 PHONE_2 ", "<NAME_1  S", "<" + strings.Repeat("NAME_1 ", 8) + "N"} {
		if token.Viable(not) {
			t.Errorf("%q can never be a token and is held", not)
		}
	}
}
