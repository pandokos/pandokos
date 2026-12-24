package token_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// FuzzScan is T-1906: the scan never panics, and its spans are sorted, inside the text and not overlapping. A token
// put after any text is still found.
func FuzzScan(f *testing.F) {
	for _, s := range []string{
		"", "<", ">", "<<>>", "<NAME_1>", "< NAME_5 >", "<PERSON_3:NAME_1 SURNAME_2>", "<PERSON_3: NAME_1>",
		"<name 5>", "<h1>ciao</h1>", "<name@example.com>", "a < b > c", "<NAME_1><NAME_2>", "<<NAME_1>>",
		"<PERSON_3:NAME_1 ", "NAME_5", "<NAME_" + strings.Repeat("9", 200) + ">", "<" + strings.Repeat(" ", 200),
		"<NOME_5 COGNOME_6>", "< NAME_1 SURNAME_2 >", "<NOME_5 TELEFONO_2>", "<NAME_1 SURNAME_2 ",
		"è\x00<TEXT_1>\xff", "\\u003cNAME_1\\u003e",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		for _, spans := range [][]token.Span{token.Scan(text, near), token.ScanBare(text, near)} {
			at := 0
			for i, s := range spans {
				if s.Start < at || s.End <= s.Start || s.End > len(text) {
					t.Fatalf("span %d is %d to %d in a text of %d bytes", i, s.Start, s.End, len(text))
				}
				at = s.End
			}
		}
		for i, s := range token.Scan(text, near) {
			part := text[s.Start:s.End]
			if part[0] != '<' || part[len(part)-1] != '>' {
				t.Fatalf("span %d is not in brackets", i)
			}
			if !s.Near && len(part) > token.MaxLen {
				t.Fatalf("span %d is a token of %d bytes", i, len(part))
			}
		}
		longer := text + "<NAME_1>"
		spans := token.Scan(longer, near)
		if len(spans) == 0 {
			t.Fatal("a token at the end is not found")
		}
		if last := spans[len(spans)-1]; last.Start != len(text) || last.End != len(longer) || last.Near {
			t.Fatalf("a token at the end of %d bytes: last span %d to %d", len(text), last.Start, last.End)
		}
	})
}
