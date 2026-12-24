package jsontext_test

import (
	"runtime"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
)

// allocated is the bytes allocated by decoding source and rewriting every leaf, or in a text every fourth byte of
// the view, for each byte of source. The replacements are made before they are counted.
func allocated(t *testing.T, source string) (decoding, rewriting float64) {
	t.Helper()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	v, err := jsontext.Decode(source, false)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatalf("Decode of %d bytes: %v", len(source), err)
	}
	decoding = float64(after.TotalAlloc-before.TotalAlloc) / float64(len(source))

	var r []jsontext.Replacement
	for _, l := range v.Leaves() {
		if !l.Key {
			r = append(r, jsontext.Replacement{Start: l.Start, End: l.End, With: "<X_1>"})
		}
	}
	if len(v.Leaves()) == 0 && strings.HasPrefix(source, `\`) {
		for i := 0; i < len(v.Text()); i += 4 {
			r = append(r, jsontext.Replacement{Start: i, End: i + 1, With: "x"})
		}
	}
	runtime.ReadMemStats(&before)
	_, err = v.Rewrite(r)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatalf("Rewrite of %d bytes: %v", len(source), err)
	}
	return decoding, float64(after.TotalAlloc-before.TotalAlloc) / float64(len(source))
}

// TestAllocation bounds the memory that hostile texts cost, in bytes allocated for each byte of them, decoding and
// rewriting together, at about twice what they cost when the bounds were set. Allocations do not depend on the load
// of the machine.
func TestAllocation(t *testing.T) {
	const size = 1 << 18
	times := func(part string) string { return strings.Repeat(part, size/len(part)) }
	list := func(element string) string { return "[" + times(element+",") + element + "]" }
	deep := func(open, shut string) string {
		n := size / (len(open) + len(shut))
		return strings.Repeat(open, n) + "1" + strings.Repeat(shut, n)
	}
	for _, c := range []struct {
		name, source string
		bound        float64
	}{
		{"empty strings", list(`""`), 35},
		{"numbers", list(`1`), 60},
		{"keys", "{" + times(`"a":1,`) + `"a":1}`, 90},
		{"empty objects", list(`{}`), 8},
		{"deep arrays", deep(`[`, `]`), 20},
		{"deep objects", deep(`{"a":`, `}`), 100},
		{"one escape in each string", list(`"\n"`), 100},
		{"escaped keys", "{" + times(`"\u0061":1,`) + `"a":1}`, 100},
		{"documents in strings", list(`"[]"`), 80},
		{"documents with a number in strings", list(`"[1]"`), 140},
		{"small documents four deep", list(nest(`[]`, 3)), 120},
		{"a long string of escapes", `["` + times(`\n`) + `"]`, 8},
		{"escapes between letters", `["` + times(`\na`) + `"]`, 50},
		{"escapes in four documents", nest(`["`+times(`\na`)+`"]`, 3), 60},
		{"a text of escapes", times(`\n`), 6},
		{"a text of escapes between letters", times(`\na`), 27},
		{"a text of what is no escape", times(`\q`), 6},
	} {
		decoding, rewriting := allocated(t, c.source)
		t.Logf("%-34s %6.1f + %6.1f", c.name, decoding, rewriting)
		if decoding+rewriting > c.bound {
			t.Errorf("%s: %.0f bytes allocated for each byte of %d, more than %.0f", c.name, decoding+rewriting, len(c.source), c.bound)
		}
	}
}
