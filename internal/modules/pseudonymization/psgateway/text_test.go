package psgateway

import (
	"encoding/json"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

var issuedHere = map[scope.Ref]scope.Shown{
	{Kind: canon.Name, Number: 1}:                   {Text: "Ada"},
	{Kind: canon.Name, Number: 2}:                   {Text: `O"Brien \ Co`},
	{Kind: canon.Other, Label: "CLIENT", Number: 1}: {Text: "two\nlines"},
	{Kind: canon.Phone, Number: 1}:                  {Text: "3954476191", AsNumber: true},
}

// direct is what the direct API gives for a whole text.
func direct(t *testing.T, text string) (string, bool) {
	t.Helper()
	view, err := jsontext.Decode(text, false)
	if err != nil {
		t.Fatal(err)
	}
	repl, _ := scope.Restore([]jsontext.View{view}, issuedHere, func(string) bool { return true })
	out, err := view.Rewrite(repl[0])
	return out, err == nil
}

func saidAll() *Session {
	s := newSession(issuedHere)
	s.texts = []string{"NAME_1 NAME_2 CLIENT_1 PHONE_1"}
	return s
}

func inPieces(t *testing.T, x *Text, text string, random *rand.Rand) string {
	t.Helper()
	var out strings.Builder
	for len(text) > 0 {
		n := min(1+random.IntN(1+random.IntN(12)), len(text))
		got, err := x.Feed(text[:n])
		if err != nil {
			t.Fatal(err)
		}
		out.WriteString(got)
		text = text[n:]
	}
	return out.String() + x.End()
}

// TestAsTheDirectAPI: random texts of prose and of documents, cut anywhere, give what a whole text gives. The direct API
// takes no token without its brackets, so the request is one that holds each of them.
func TestAsTheDirectAPI(t *testing.T) {
	parts := []string{"<NAME_1>", "<NAME_2>", "<CLIENT_1>", "<PHONE_1>", "<NAME_9>", "<PERSON_1:NAME_1 NAME_2>", "<PERSON_1>",
		`\u003cNAME_1\u003e`, `\u003CNAME\u005f2>`, `<\u004eAME_1>`, `\\u003cNAME_1>`, `\uD800`, `\ud83d\ude00`, `\u12`, `\`, `\n`, `\"`,
		"<", "<<", "< NAME_1 >", "<NAME_", "N", "1", ">", " ", "é", "{", "}", "[", "]", `"`, ":", ",", "-", "0", ".5", "e+", "true", "nul"}
	documents := []string{`{"a":"%s","b":["%s",12,-0.5e+3,true,null]}`, ` [ "%s" , {"%s":{}} ] `, `{"a":"<PHONE_1>","b":"{\"c\":\"%s\"}","%s":1}`,
		`{"a":"%s"} then %s`, `{"a":%s}`, `["%s",%s]`}
	random := rand.New(rand.NewPCG(5, 6))
	text := func() string {
		var b strings.Builder
		for range random.IntN(12) {
			b.WriteString(parts[random.IntN(len(parts))])
		}
		return b.String()
	}
	for i := range 60_000 {
		in := text()
		if i%2 == 1 {
			in = documents[random.IntN(len(documents))]
			for strings.Contains(in, "%s") {
				piece := text()
				if random.IntN(4) > 0 {
					raw, _ := json.Marshal(piece)
					piece = string(raw[1 : len(raw)-1])
				}
				in = strings.Replace(in, "%s", piece, 1)
			}
		}
		want, kept := direct(t, in)
		if !kept {
			continue
		}
		if got := inPieces(t, saidAll().NewText(false), in, random); got != want {
			t.Fatalf("text %d %q: %q, the direct API gives %q", i, in, got, want)
		}
	}
}

// TestPrefixOfADocument: no prefix of a document is ruled out, and what is ruled out is never one again.
func TestPrefixOfADocument(t *testing.T) {
	for _, doc := range []string{`{"a":-12.5E-3,"b":[true,false,null,0,"x\u00e9\n\""],"c":{}}` + " \u00a0\n", `[[],[{}],"<NAME_1>"]`} {
		var p jsonPrefix
		for i := range len(doc) {
			from := i
			if doc[i]&0xc0 == 0x80 {
				continue
			}
			to := i + 1
			for to < len(doc) && doc[to]&0xc0 == 0x80 {
				to++
			}
			if !p.take(doc[from:to]) {
				t.Fatalf("%q is ruled out at byte %d", doc, i)
			}
		}
	}
	for _, not := range []string{"[1]x", `{"a" 1`, `{1`, "[01", "[1.]", "[tru ", "{]", "[1,]", `{"a":1,}`, "[\"\n", `["\x`, `["\u12g`, "[link](u)", "[- "} {
		var p jsonPrefix
		if p.take(not) {
			t.Errorf("%q is not ruled out", not)
		}
	}
}

// TestCounts: a token counts once, and an echo not at all.
func TestCounts(t *testing.T) {
	s := newSession(issuedHere)
	for range 4 {
		x := s.NewText(false)
		if _, err := x.Feed(`{"a":"<NAME_1> CLIENT_1 <NAME_7> <PERSON_3>"}`); err != nil {
			t.Fatal(err)
		}
		x.End()
	}
	echo := s.NewText(true)
	got, _ := echo.Feed("<NAME_2> <NAME_8> ")
	if got != `O"Brien \ Co <NAME_8> ` {
		t.Errorf("an echo is restored: %q", got)
	}
	r := s.Report()
	if r.Restored != 1 || r.Bare != 1 || r.Unknown != 1 || r.Incomplete != 1 || len(r.NotRestored) != 2 || s.held != 0 {
		t.Errorf("%+v, %d held", r, s.held)
	}
}

// TestOverTheBound: a text over the bound gives nothing more, and frees what it held.
func TestOverTheBound(t *testing.T) {
	s := newSession(issuedHere)
	x := s.NewText(false)
	if _, err := x.Feed(`{"a":"<NAME_1>`); err != nil {
		t.Fatal(err)
	}
	if _, err := x.Feed(strings.Repeat("a", maxHeld)); err == nil {
		t.Fatal("held over the bound")
	}
	if out, err := x.Feed("b"); err == nil || out != "" || x.End() != "" || s.held != 0 {
		t.Error("something is written after the bound")
	}
}

func deltas(b *testing.B, document bool, piece, first string) {
	s := newSession(issuedHere)
	x := s.NewText(false)
	_, _ = x.Feed(first)
	b.ReportAllocs()
	n := 0
	for b.Loop() {
		if _, err := x.Feed(piece); err != nil {
			b.Fatal(err)
		}
		if n++; document && n*len(piece) > 1<<19 {
			b.StopTimer()
			x.End()
			x = s.NewText(false)
			_, _ = x.Feed(first)
			n = 0
			b.StartTimer()
		}
	}
}

func BenchmarkProseDelta(b *testing.B)    { deltas(b, false, " some words of an", "Dear ") }
func BenchmarkTokenDelta(b *testing.B)    { deltas(b, false, " to <NAME_1> now", "Dear ") }
func BenchmarkCutDelta(b *testing.B)      { deltas(b, false, "ME_1> and <NA", "Dear <NA") }
func BenchmarkDocumentDelta(b *testing.B) { deltas(b, true, `"some words",`, `{"a":[`) }

// The work of a text grows with its length and not faster, whatever it holds.
func BenchmarkOneByteAtATime(b *testing.B) {
	text := strings.Repeat("<    <NAME_1><<NAME_", 1000)
	for b.Loop() {
		x := newSession(issuedHere).NewText(false)
		for i := range len(text) {
			_, _ = x.Feed(text[i : i+1])
		}
		x.End()
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*len(text)), "ns/byte")
}

// TestWholeOverTheBound: what is there whole is not held, so it may be larger than what may be held.
func TestWholeOverTheBound(t *testing.T) {
	s := newSession(issuedHere)
	long := strings.Repeat("a", maxHeld)
	got := s.NewText(false).Whole(` {"a":"<NAME_1>","b":"` + long + `"}`)
	if len(got) <= maxHeld || strings.Contains(got, "NAME_1") || s.Report().Restored != 1 || s.held != 0 {
		t.Errorf("%d bytes, %d held", len(got), s.held)
	}
}
