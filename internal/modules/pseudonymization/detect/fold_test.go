package detect

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// foldReference is fold as it was before the short way for ASCII.
func foldReference(how folding, text string) folded {
	if how == asWritten {
		return folded{s: text}
	}
	out := make([]byte, 0, len(text))
	from, to := make([]int32, 0, len(text)), make([]int32, 0, len(text))
	for i := 0; i < len(text); {
		n := 1
		if text[i] >= utf8.RuneSelf || i+1 < len(text) && text[i+1] >= utf8.RuneSelf {
			if n = norm.NFC.NextBoundaryInString(text[i:], true); n <= 0 {
				n = len(text) - i
			}
		}
		part := text[i : i+n]
		switch how {
		case composed:
			part = canon.NFC(part)
		case nameWord:
			part = canon.Plain(part)
		case lowered, addressText, spaced:
			part = canon.Lower(part)
		}
		for _, r := range part {
			switch {
			case how == nameWord && r == '\u2019':
				r = '\''
			case how == nameWord && unicode.IsSpace(r):
				if last := len(out) - 1; last >= 0 && (out[last] == ' ' || out[last] == '\'') {
					continue
				}
				r = ' '
			case how == addressText && (unicode.IsSpace(r) || r == '+' || r == ',' || r == '.' || r == ';'):
				if last := len(out) - 1; last >= 0 && out[last] == ' ' {
					continue
				}
				r = ' '
			case how == spaced && unicode.IsSpace(r):
				if last := len(out) - 1; last >= 0 && out[last] == ' ' {
					continue
				}
				r = ' '
			}
			size := len(out)
			out = utf8.AppendRune(out, r)
			for range len(out) - size {
				from, to = append(from, int32(i)), append(to, int32(i+n)) //nolint:gosec // a text is far under 2 GiB
			}
		}
		i += n
	}
	return folded{s: string(out), from: from, to: to}
}

// sameFold reports the first folding in which text is not written, with its positions, as before.
func sameFold(t *testing.T, text string) {
	t.Helper()
	for how := range foldings {
		if got, want := fold(how, text), foldReference(how, text); !reflect.DeepEqual(got, want) {
			t.Fatalf("folding %d of %+q: %+q %v %v, not %+q %v %v", how, text,
				got.s, got.from, got.to, want.s, want.from, want.to)
		}
	}
}

// foldPieces are what the random texts are made of: ASCII, accented letters, combining marks, full-width digits,
// homoglyphs, percent and escape sequences, and bytes that are no character.
var foldPieces = func() []string {
	out := []string{
		"\u00e8", "\u00c9", "\u00e0", "\u00f2", "\u00df", "\u0130", "\u212a", "\u212b", "\u01c5",
		"\u0301", "\u0300", "\u0327", "\u0338", "\u034f", "\u200d",
		"\uff10", "\uff11", "\uff19", "\uff21", "\uff0b", "\uff05",
		"\u0430", "\u0435", "\u043e", "\u0391", "\u03bf", "\u2019", "\u00a0", "\u2003", "\u3000",
		"\u4e2d", "\uac00", "\u1100", "\u1161", "\U0001f600",
		"%20", "%3D", "%C3%A8", "%", `\n`, `\t`, `\u00e8`, `\"`, `\\`,
		"\x80", "\xc3", "\xff",
	}
	for c := range rune(utf8.RuneSelf) {
		out = append(out, string(c))
	}
	// Spaces, punctuation and letters come more often than the rest of ASCII.
	for range 8 {
		out = append(out, " ", " ", "'", ",", ".", ";", "+", "-", "a", "E", "i", "o", "r", "s", "1", "3")
	}
	return out
}()

// TestFold: a text is written in each folding, positions included, as it was without the short way for ASCII.
func TestFold(t *testing.T) {
	// Every character, alone, between plain ones, and before an accent.
	for r := range rune(0x3000) {
		c := string(r)
		sameFold(t, c)
		sameFold(t, "A "+c+"B")
		sameFold(t, c+"\u0301,")
		sameFold(t, "E"+c)
	}
	random := rand.New(rand.NewPCG(1, 2))
	var b strings.Builder
	for range 100000 {
		b.Reset()
		for range random.IntN(24) {
			b.WriteString(foldPieces[random.IntN(len(foldPieces))])
		}
		sameFold(t, b.String())
	}
}
