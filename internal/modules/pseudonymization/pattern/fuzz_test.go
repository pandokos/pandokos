package pattern_test

import (
	"testing"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/pattern"
)

// FuzzFind is T-1978: Find never panics, and what it gives is sorted, inside the part asked, on the boundaries of
// characters, not overlapping, at most 318 bytes long and of a kind asked for.
func FuzzFind(f *testing.F) {
	for _, s := range []string{
		"", "a@example.com b@example.org", "tel. +39 (395) 123 4567 / 3951234567",
		"IT18 X999 9900 0000 0000 0000 123", "RSS MRA 80A01 A000C e %2B393951234567", "p.iva IT23456780016",
		"4111 1111 1111 1111 il 03/06/2022 alle 08.30.00 per 8.832.297 \u20ac", "395\u00a0123\r\n4567\tIT18\u202fX999", "347 123 4567 348 765 4321 +39 349 111 2222 \u20ac 12 euro", "a@x.example.b@y.example d'angelo'@example.com1 *a@example.com-2024 a!@b.c@d.ef", "@@@.@ \xff 1\u03011 \u00e8@\u00e8.it",
	} {
		f.Add(s, uint16(0), uint16(len(s)), uint8(pattern.All))
	}
	f.Fuzz(func(t *testing.T, text string, from, to uint16, set uint8) {
		start, end := min(int(from), len(text)), min(int(to), len(text))
		start, end = min(start, end), max(start, end)
		for start > 0 && start < len(text) && !utf8.RuneStart(text[start]) {
			start--
		}
		for end < len(text) && !utf8.RuneStart(text[end]) {
			end++
		}
		kinds := pattern.Kinds(set) & pattern.All
		last := start
		for _, m := range pattern.Find(text, start, end, kinds) {
			if m.Start < last || m.End <= m.Start || m.End > end || m.End-m.Start > 318 {
				t.Fatalf("a match of %d to %d in the part %d to %d after %d", m.Start, m.End, start, end, last)
			}
			if utf8.ValidString(text) && (!utf8.RuneStart(text[m.Start]) || m.End < len(text) && !utf8.RuneStart(text[m.End])) {
				t.Fatalf("a match of %d to %d cuts a character", m.Start, m.End)
			}
			if !kinds.Has(m.Kind) || pattern.Of(m.Kind) == 0 && m.Kind != canon.Text {
				t.Fatalf("a match of the kind %s was not asked for", m.Kind)
			}
			last = m.End
		}
	})
}
