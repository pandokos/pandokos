package psgateway

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// fuzzSession is a call that issued some tokens, whose request says one word without brackets.
func fuzzSession() *Session {
	issued := map[scope.Ref]scope.Shown{}
	give := func(label string, n int, value string, number bool) {
		issued[scope.RefOf(token.Word{Label: label, Number: n})] = scope.Shown{Text: value, AsNumber: number}
	}
	give("NAME", 1, "Zq1zQ", false)
	give("NAME", 2, "O\"Zq2zQ\\\n", false)
	give("SURNAME", 1, "Zq3zQ é 北斗", false)
	give("EMAIL", 1, "zq4@example.org", false)
	give("PHONE", 1, "9900112233", true)
	give("CLIENT", 1, "Zq5zQ <NAME_1>", false)
	s := newSession(issued)
	s.texts = []string{"the field NAME_2 of the form"}
	return s
}

// feedCut feeds the text cut where cuts say, the sizes taken in turn, and checks after each piece that what is held
// back stays in its bound: a token and its escapes in prose, the whole in a document.
func feedCut(t *testing.T, s *Session, echo bool, text string, cuts []byte) string {
	t.Helper()
	x := s.NewText(echo)
	var out strings.Builder
	feed := func(piece string) {
		written, err := x.Feed(piece)
		if err != nil {
			t.Fatalf("Feed of %d bytes: %v", len(piece), err)
		}
		out.WriteString(written)
		switch x.state {
		case inProse:
			// Each character of a token may be written as an escape of six bytes, and one escape may follow it.
			if len(x.held) > 6*token.MaxLen+6 || len(x.miss) > token.MaxLen || s.held != 0 {
				t.Fatalf("held in prose: %d bytes, %d of a near miss, %d of documents", len(x.held), len(x.miss), s.held)
			}
		case inDocument:
			if s.held != len(x.held) {
				t.Fatalf("a document of %d bytes is counted as %d", len(x.held), s.held)
			}
		}
	}
	rest := text
	for i := 0; len(cuts) > 0 && rest != "" && i < len(text)+len(cuts); i++ {
		n := min(int(cuts[i%len(cuts)]%32), len(rest))
		feed(rest[:n])
		rest = rest[n:]
	}
	feed(rest)
	out.WriteString(x.End())
	if s.held != 0 {
		t.Fatalf("%d bytes of documents are counted after the end", s.held)
	}
	return out.String()
}

// unissued are written forms that name a token the session did not issue.
var unissued = []string{"<NAME_999>", "NAME_999", "<PERSON_1:NAME_1 NAME_999>", `\u003cNAME_999\u003e`}

// FuzzRestoreInPieces holds, for any text and any places where it is cut, also inside a character: Feed in pieces and
// then End write the bytes that Whole writes, and count the same; a token the call did not issue is never replaced;
// and what is held back stays in its bound.
func FuzzRestoreInPieces(f *testing.F) {
	for _, text := range []string{
		"", " \n", "Zanzibar", "a <NAME_1> b <NAME_2><SURNAME_1> 3 < 4 <NAME <", "< NAME_1 > <name_1> <NAME_01> <NAME_1",
		"<PERSON_1:NAME_1 SURNAME_1> <PERSON_1:NAME_1 NAME_999> <PERSON_7> NAME_1 xNAME_1 NAME_1x NAME_2 EMAIL_1.",
		`esc \u003cNAME_1\u003e \u003c\u004eAME_1> \u003cNAME_1` + `\n <NAME_1\u003e \\u003cNAME_1> \u00`,
		`NAME_1\u0041 NAME_1\u00e9 NAME_1\nx NAME_1\`,
		`{"a":"<NAME_1>","b":["<NAME_2>","PHONE_1",<PHONE_1>],"n":"<PHONE_1>"}`,
		`{"a":"<PHONE_1>","b":"{\"c\":\"<NAME_2> \u003cSURNAME_1\u003e\"}"}`,
		` {"a":"<NAME_1>"} and then <NAME_1>`, `[<CLIENT_1>]`, `{"a":"<NAME_1>`,
		"é<NAME_1>é 北斗<SURNAME_1>北斗 NAME_1é éNAME_1 \U0001F600<NAME_1\U0001F600>",
		"<NAM E_1> <NAME-1> <NAME 1> <Name_1:x> <" + strings.Repeat(" ", 130) + "NAME_1>",
		"<" + strings.Repeat(" ", token.MaxLen-len("<NAME_1>")) + "NAME_1>",
		strings.Repeat("word <NAME_1> CLIENT_1 ", 400),
		strings.Repeat("A", 3000) + "_1 " + strings.Repeat("<", 3000) + strings.Repeat(`\`, 999),
		`{"a":"` + strings.Repeat("<NAME_2> ", 500) + `"}`,
	} {
		f.Add(text, []byte{1}, false)
		f.Add(text, []byte{3, 0, 7}, false)
		f.Add(text, []byte{31, 2}, true)
	}
	f.Fuzz(func(t *testing.T, text string, cuts []byte, echo bool) {
		// The pieces of a stream are decoded JSON strings, so what they make together is valid UTF-8.
		if len(text) > 1<<15 || len(cuts) > 256 || !utf8.ValidString(text) {
			return
		}
		one, many := fuzzSession(), fuzzSession()
		want := one.NewText(echo).Whole(text)
		got := feedCut(t, many, echo, text, cuts)
		if got != want {
			i := 0
			for i < len(got) && i < len(want) && got[i] == want[i] {
				i++
			}
			t.Fatalf("in pieces %d bytes are written, whole %d; they differ at byte %d", len(got), len(want), i)
		}
		a, b := one.Report(), many.Report()
		if a.Restored != b.Restored || a.Bare != b.Bare || a.Unknown != b.Unknown || a.Incomplete != b.Incomplete ||
			!slices.Equal(a.NotRestored, b.NotRestored) || !slices.Equal(one.written, many.written) {
			t.Fatalf("the counts differ: whole %d %d %d %d, in pieces %d %d %d %d",
				a.Restored, a.Bare, a.Unknown, a.Incomplete, b.Restored, b.Bare, b.Unknown, b.Incomplete)
		}
		for _, u := range unissued {
			if strings.Count(got, u) < strings.Count(text, u) {
				t.Fatalf("a token that was not issued, of the form %q, was replaced", u)
			}
		}
		if feedCut(t, newSession(nil), echo, text, cuts) != text {
			t.Fatal("a call that issued no token changed a text")
		}
	})
}

// FuzzCutAndJoin holds, for a text of any length and any spans of its parts: the parts cover the text, begin and end
// on character boundaries and share more than the longest name; the joined spans lie inside the text, on character
// boundaries, in order and apart, and begin and end where a span of a part did; and a span that its part holds is
// inside a joined one, so that only a span that a part beside it has seen whole may be left out.
func FuzzCutAndJoin(f *testing.F) {
	marks := []byte{1, 0, 200, 1, 190, 30, 0, 5, 10, 3, 0, 0, 0, 0, 249, 1, 199, 201, 3, 0, 0, 0, 1, 1}
	for _, unit := range []string{"", "a", "word ", "é", "北斗\u3000", "\U0001F600 ", "a\n\t", strings.Repeat("x", 500) + " ",
		strings.Repeat(" ", 700) + "Zzyzx"} {
		f.Add(unit, uint16(1), marks)
		f.Add(unit, uint16(3001), marks)
		f.Add(unit, uint16(20000), []byte{1, 200, 249, 1, 1, 249, 1, 100, 100, 2, 255, 255})
	}
	f.Fuzz(func(t *testing.T, unit string, times uint16, marks []byte) {
		if unit == "" || len(unit) > 2000 || len(marks) > 900 || !utf8.ValidString(unit) {
			return
		}
		text := strings.Repeat(unit, min(int(times), 4*recognizerTextChars/len(unit)))
		if text == "" {
			return
		}
		boundary := func(i int) bool { return i == len(text) || utf8.RuneStart(text[i]) }
		parts := cut(text)
		for i, p := range parts {
			if p.start < 0 || p.end <= p.start || p.end > len(text) || !boundary(p.start) || !boundary(p.end) ||
				utf8.RuneCountInString(text[p.start:p.end]) > batchChars {
				t.Fatalf("part %d of %d is from %d to %d of %d bytes", i, len(parts), p.start, p.end, len(text))
			}
			if i > 0 && (p.start <= parts[i-1].start || p.start > parts[i-1].end ||
				utf8.RuneCountInString(text[p.start:parts[i-1].end]) <= cutOverlap) {
				t.Fatalf("part %d starts at %d, the one before is from %d to %d", i, p.start, parts[i-1].start, parts[i-1].end)
			}
		}
		if parts[0].start != 0 || parts[len(parts)-1].end != len(text) {
			t.Fatal("the parts do not cover the text")
		}

		// The findings of each part are sorted and apart, on the boundaries of its characters, as the client gives them.
		spans := make([]recognizer.Result, len(parts))
		next := 0
		for i, p := range parts {
			var places []int // the byte of the part at which each character starts, and its end
			for n := range text[p.start:p.end] {
				places = append(places, n)
			}
			places = append(places, p.end-p.start)
			chars := len(places) - 1
			for at := 0; next+2 < len(marks); next += 3 {
				mode, a, b := marks[next]&3, int(marks[next+1]), int(marks[next+2])
				if mode == 3 {
					next += 3
					break
				}
				switch mode {
				case 0:
					at += a
				case 1: // near the end of the part, where the next one begins
					at = max(at, chars-2*cutOverlap-10+2*a)
				case 2:
					at += 16 * a
				}
				end := min(at+1+b%250, chars)
				if at >= end {
					continue
				}
				spans[i].Findings = append(spans[i].Findings,
					recognizer.Finding{Start: places[at], End: places[end], Kind: "place"})
				at = end
			}
		}

		out := join(text, parts, nil, spans).Findings
		end := 0
		for _, s := range out {
			if s.Start < end || s.End <= s.Start || s.End > len(text) || !boundary(s.Start) || !boundary(s.End) {
				t.Fatalf("a joined span from %d to %d after %d, of %d bytes", s.Start, s.End, end, len(text))
			}
			end = s.End
		}
		starts, ends := map[int]bool{}, map[int]bool{}
		for i, p := range parts {
			for _, s := range spans[i].Findings {
				from, to := p.start+s.Start, p.start+s.End
				starts[from], ends[to] = true, true
				covered := slices.ContainsFunc(out, func(o recognizer.Finding) bool { return o.Start <= from && to <= o.End })
				seen := len(parts) > 1 && !holds(text, parts, i, from, to) &&
					(i > 0 && holds(text, parts, i-1, from, to) || i < len(parts)-1 && holds(text, parts, i+1, from, to))
				if !covered && !seen {
					t.Fatalf("the span from %d to %d of part %d of %d is lost", from, to, i, len(parts))
				}
			}
		}
		for _, s := range out {
			if !starts[s.Start] || !ends[s.End] {
				t.Fatalf("a joined span from %d to %d begins or ends where no part has one", s.Start, s.End)
			}
		}
	})
}
