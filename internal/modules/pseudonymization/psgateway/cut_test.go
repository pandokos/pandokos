package psgateway

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// whole reports whether one part holds text[from:to] with something that is not a space before and after it,
// unless the text itself starts or ends there.
func whole(text string, parts []textPart, from, to int) bool {
	for _, p := range parts {
		s := text[p.start:p.end]
		if from < p.start || to > p.end {
			continue
		}
		if (p.start == 0 || strings.TrimSpace(s[:from-p.start]) != "") && (p.end == len(text) || strings.TrimSpace(s[to-p.start:]) != "") {
			return true
		}
	}
	return false
}

func TestCut(t *testing.T) {
	for name, text := range map[string]string{
		"words":                  strings.Repeat("parola breve ", 4000),
		"multi-byte words":       strings.Repeat("città però 𝔘𝔫 ", 4000),
		"no space":               strings.Repeat("漢字仮名", 9000),
		"one space at the start": " " + strings.Repeat("é", 45000),
		"only spaces":            strings.Repeat(" ", 45000),
		"invalid bytes":          strings.Repeat("\xff\xfe ", 9000),
		"long words":             strings.Repeat(strings.Repeat("a", 700)+" ", 50),
	} {
		parts := cut(text)
		if len(parts) < 2 || parts[0].start != 0 || parts[len(parts)-1].end != len(text) {
			t.Fatalf("%s: %d parts that do not cover the text", name, len(parts))
		}
		for i, p := range parts {
			if n := utf8.RuneCountInString(text[p.start:p.end]); n > batchChars || n == 0 {
				t.Errorf("%s: part %d has %d characters", name, i, n)
			}
			if utf8.ValidString(text) && !utf8.ValidString(text[p.start:p.end]) {
				t.Errorf("%s: part %d cuts a character", name, i)
			}
			if i > 0 && (p.start <= parts[i-1].start || p.start >= parts[i-1].end) {
				t.Errorf("%s: part %d does not overlap the one before", name, i)
			}
		}
		// Every run of cutOverlap characters is whole in one part, so no name is lost.
		var starts []int
		for i := range text {
			starts = append(starts, i)
		}
		starts = append(starts, len(text))
		if strings.TrimSpace(text) == "" {
			continue
		}
		for i := 0; i+cutOverlap < len(starts); i += 7 {
			from, to := starts[i], starts[i+cutOverlap]
			if name == "only spaces" || name == "one space at the start" && from == 0 {
				continue
			}
			if !whole(text, parts, from, to) {
				t.Fatalf("%s: the run at byte %d is whole in no part", name, from)
			}
		}
	}
	if p := cut("short"); len(p) != 1 || p[0] != (textPart{0, 5}) {
		t.Error("a short text is cut")
	}
	if p := cut(strings.Repeat("é", batchChars)); len(p) != 1 {
		t.Error("a text of the size of a batch is cut")
	}
}

// Parts begin at a word where the text has spaces.
func TestCutAtWhiteSpace(t *testing.T) {
	text := strings.Repeat("alfa beta gamma ", 3000)
	for _, p := range cut(text)[1:] {
		if text[p.start-1] != ' ' {
			t.Errorf("a part begins inside a word at %d", p.start)
		}
	}
}

// A long text that grows at its end is cut as before, so what is remembered of it still serves.
func TestCutIsStable(t *testing.T) {
	text := strings.Repeat("alfa beta gamma ", 3000)
	before, after := cut(text), cut(text+strings.Repeat("delta ", 2000))
	for i := range len(before) - 1 {
		if before[i] != after[i] {
			t.Errorf("part %d moved", i)
		}
	}
}

// The size of a batch: a batch of this many characters is answered in a few seconds on the cores that were measured.
func TestSizes(t *testing.T) {
	if batchChars != 3_000 || cutOverlap != 200 {
		t.Error(batchChars, cutOverlap)
	}
}
