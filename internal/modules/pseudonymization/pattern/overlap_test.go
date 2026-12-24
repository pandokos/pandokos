package pattern_test

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"unicode"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/pattern"
)

// TestChanceNumbers is T-1976: the digits of a date with those of the number beside it are no VAT number and no card.
func TestChanceNumbers(t *testing.T) {
	for i, r := range []struct {
		text string
		want []string
	}{
		{"2021-12-10 347 1234567", []string{"phone:347 1234567"}},
		{"2023-05-10 347 123 4567", []string{"phone:347 123 4567"}},
		{"2021-07-20 080 5931359", []string{"phone:080 5931359"}},
	} {
		if got := found(r.text, pattern.All); !reflect.DeepEqual(got, r.want) {
			t.Errorf("row %d: %d values found, want %d; %v", i, len(got), len(r.want), spansOfAll(r.text))
		}
	}
	// The same VAT number is one when nothing of it is a date.
	table(t, canon.VAT, []writing{{"10/05/2023 23456780016", "23456780016"}, {"23456780016 10.30", "23456780016"}})
}

// TestReplacedWhole is T-1976: a value glued to an address leaves nothing of itself in clear.
func TestReplacedWhole(t *testing.T) {
	const address = "mario@example.com"
	for i, text := range []string{
		"IT18 X999 9900 0000 0000 0000 123'" + address,
		"IT18 X999 9900 0000 0000 0000 123." + address,
		"IT18 X999 9900 0000 0000 0000 123-" + address,
		"RSS MRA 80A01 A000C'x@example.it",
		"347 1234567'" + address,
		"(080) 5931359*" + address,
	} {
		covered := coveredBy(text)
		for at, c := range text {
			if (unicode.IsLetter(c) || unicode.IsDigit(c)) && !covered[at] {
				t.Errorf("row %d: a character is left in clear at %d; %v", i, at, spansOfAll(text))
				break
			}
		}
	}
}

func coveredBy(text string) []bool {
	covered := make([]bool, len(text))
	for _, m := range pattern.Find(text, 0, len(text), pattern.All) {
		for i := m.Start; i < m.End; i++ {
			covered[i] = true
		}
	}
	return covered
}

func spansOfAll(text string) [][2]int {
	var out [][2]int
	for _, m := range pattern.Find(text, 0, len(text), pattern.All) {
		out = append(out, [2]int{m.Start, m.End})
	}
	return out
}

// neighbours draws a text of values and of what has their digits, side by side.
func neighbours(r *rand.Rand) string {
	digits := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte('0' + r.IntN(10))
		}
		return string(b)
	}
	kinds := []func() string{
		func() string { return "20" + digits(2) + "-0" + string(rune('1'+r.IntN(9))) + "-1" + digits(1) },
		func() string { return "1" + digits(1) + "/0" + string(rune('1'+r.IntN(9))) + "/20" + digits(2) },
		func() string { return "1" + digits(1) + ":3" + digits(1) },
		func() string { return "347 " + digits(3) + " " + digits(4) },
		func() string { return "3" + digits(9) },
		func() string { return "080 " + digits(7) },
		func() string { return "(02) " + digits(7) },
		func() string { return "+39 " + digits(3) + " " + digits(7) },
		func() string { return "23456780016" },
		func() string { return "IT23456780016" },
		func() string { return "4111 1111 1111 1111" },
		func() string { return "IT18 X999 9900 0000 0000 0000 123" },
		func() string { return "RSS MRA 80A01 A000C" },
		func() string { return "a" + digits(3) + "@example.com" },
		func() string { return digits(1 + r.IntN(5)) },
		func() string { return []string{"tel", "p.iva", "euro", "n.", "ord"}[r.IntN(5)] },
	}
	separators := []string{" ", " ", " ", "-", ".", "/", ", ", "", "\n", " +", "'", "*", "_", "#", "(", ") "}
	var b strings.Builder
	for i := range 2 + r.IntN(5) {
		if i > 0 {
			b.WriteString(separators[r.IntN(len(separators))])
		}
		b.WriteString(kinds[r.IntN(len(kinds))]())
	}
	return b.String()
}

// TestNothingLostToAnOverlap is T-1976: every letter and digit of what a kind takes and then loses to another is
// replaced all the same.
func TestNothingLostToAnOverlap(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // the texts of a test
	failures := 0
	for n := range 200_000 {
		text := neighbours(r)
		covered := coveredBy(text)
		for _, c := range pattern.Candidates(text) {
			at := strings.IndexFunc(text[c.Start:c.End], func(x rune) bool { return unicode.IsLetter(x) || unicode.IsDigit(x) })
			for i, x := range text[c.Start:c.End] {
				if at >= 0 && (unicode.IsLetter(x) || unicode.IsDigit(x)) && !covered[c.Start+i] {
					if failures++; failures < 4 {
						t.Errorf("text %d: a character of a %s is left in clear", n, c.Kind)
					}
					at = -1
				}
			}
		}
	}
	if failures > 0 {
		t.Errorf("%d matches with characters left in clear", failures)
	}
}
