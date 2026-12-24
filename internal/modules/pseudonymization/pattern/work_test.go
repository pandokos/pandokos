package pattern_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/pattern"
)

// TestWork is T-1976: the parts of a text that Find judges grow in proportion to its length, on the texts that have
// the most of them.
func TestWork(t *testing.T) {
	const size = 60_000
	for i, unit := range []string{"1 ", "1.", "333 ", "a1 ", "3951234567 ", "395 123 4567 ", "IT00 ", "00 ", "1+", "1/", "a@", "@a.a", "a'a@b.c"} {
		text := func(n int) string { return strings.Repeat(unit, n/len(unit)) }
		half, whole := pattern.Work(text(size/2)), pattern.Work(text(size))
		if whole > 40*size || whole > 2*half+half/10+100 {
			t.Errorf("text %d: %d parts judged for %d characters, %d for half", i, whole, size, half)
		}
	}
}
