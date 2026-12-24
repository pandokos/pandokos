package detect_test

import (
	"maps"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// declared is a scope where the people and values of these tests were registered.
func declared(t *testing.T, mode canon.Mode) *vault {
	t.Helper()
	v := newVault()
	v.state.Options.Restore = mode
	plan, _, err := v.state.Register([]scope.Person{{
		ID: "one", Names: []scope.Name{{Text: "Nicola Ferrari"}}, Emails: []string{"nicola.ferrari@example.com"},
		Others: []scope.Value{{Label: "USER", Text: "nferrari"}, {Label: "BADGE", Text: "n-4471"}},
	}, {ID: "two", Names: []scope.Name{{Text: "Roberto Tedesco"}}}})
	if err != nil {
		t.Fatal(err)
	}
	v.apply(plan)
	return v
}

// protect runs detection and protection over one text and gives the protected text.
func protect(t *testing.T, v *vault, text string) (string, map[scope.Ref]scope.Shown) {
	t.Helper()
	p := &detect.Pipeline{Lists: names.Load()}
	vs := views(t, text)
	found, vs, _ := p.Find(vs, detect.Spans{}, p.Scan(vs, policy.Baseline()), v.state.Known(), near)
	repl, plan, _, err := v.state.Protect([]scope.Text{{View: vs[0]}}, found)
	if err != nil {
		t.Fatal(err)
	}
	out, err := vs[0].Rewrite(repl[0])
	if err != nil {
		t.Fatal(err)
	}
	shown := maps.Clone(v.shown)
	for _, e := range plan.Entries {
		shown[scope.Ref{Kind: e.Kind, Label: e.Label, Number: e.Number}] = scope.Shown{Text: e.Shown, AsNumber: e.AsNumber}
	}
	return out, shown
}

func restore(t *testing.T, text string, shown map[scope.Ref]scope.Shown) string {
	t.Helper()
	view, err := jsontext.Decode(text, false)
	if err != nil {
		t.Fatal(err)
	}
	repl, _ := scope.Restore([]jsontext.View{view}, shown, near)
	out, err := view.Rewrite(repl[0])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestBothReadings: a backslash before a letter may be an escape or what it looks like, so a declared value is
// looked for in both readings, and what either finds is replaced, whole.
func TestBothReadings(t *testing.T) {
	for i, c := range []struct {
		text  string
		clear []string // nothing of these may be left
		kept  []string // what stays of the text
	}{
		{`utente corp\nicola, cartella c:\users\roberto\Tedesco, \\srv\ferrari`,
			[]string{"icola", "oberto", "edesco", "errari"}, []string{`utente corp\<`, `c:\users\<`, `\\srv\<`}},
		{`login AD\nferrari badge\n-4471 ok`, []string{"ferrari", "4471"}, []string{`login AD\<USER_`, ` badge\<BADGE_`, ` ok`}},
		{"from:\\nicola.ferrari@example.com", []string{"icola", "errari", "example"}, []string{`from:\<EMAIL_`}},
		// The reading with the escapes decoded still finds what the text as written does not.
		{`riga\nNicola`, []string{"icola"}, []string{`riga\n<`}},
		// An escape that was escaped again.
		{`log={\"m\":\"riga\\nNicola\"}`, []string{"icola"}, []string{`riga\\n<`}},
		// A string of a document whose content again holds escapes.
		{`{"m":"riga\\nNicola","u":"corp\\nicola"}`, []string{"icola"}, []string{`riga\\n<`, `corp\\<`}},
		{`{"m":"from:\\nicola.ferrari@example.com"}`, []string{"icola", "errari"}, []string{`from:\\<EMAIL_`}},
		// Both readings on one place: all of both is replaced.
		{`\nicola\/nferrari \"nicola\" \u004eicola`, []string{"icola", "errari"}, nil},
	} {
		v := declared(t, canon.Normalized)
		out, shown := protect(t, v, c.text)
		for _, s := range c.clear {
			if strings.Contains(out, s) {
				t.Errorf("case %d: a declared value is left in clear: %s", i, out)
			}
		}
		for _, s := range c.kept {
			if !strings.Contains(out, s) {
				t.Errorf("case %d: %q is not in %s", i, s, out)
			}
		}
		// A name is restored as its entry has it, so the round trip is exact where the text writes it that way.
		back := restore(t, out, shown)
		if !strings.EqualFold(back, c.text) && !strings.Contains(c.text, `\u`) {
			t.Errorf("case %d: restored %q", i, back)
		}
	}
}

// TestBothReadingsInAnyText: texts of declared values, backslashes and letters. Every declared value that stands on
// the boundaries of words in either reading is replaced, and restoring gives the text.
func TestBothReadingsInAnyText(t *testing.T) {
	values := []string{"Nicola", "Ferrari", "Roberto", "nicola.ferrari@example.com", "nferrari", "n-4471"}
	pieces := append([]string{`\`, `\\`, `\n`, `\r`, `\t`, `\b`, `\f`, `\/`, `\"`, `\u`, `\u00e9`, "n", "r", "t",
		"u", "a", "x", "4", " ", " ", ".", "-", ":", "@"}, values...)
	v := declared(t, canon.Exact)
	p := &detect.Pipeline{Lists: names.Load()}
	r := rand.New(rand.NewPCG(16, 2))
	for i := range 20000 {
		var b strings.Builder
		for range 1 + r.IntN(8) {
			b.WriteString(pieces[r.IntN(len(pieces))])
		}
		text := b.String()
		vs := views(t, text)
		found, vs, _ := p.Find(vs, detect.Spans{}, p.Scan(vs, policy.Baseline()), v.state.Known(), near)
		covered := make([]bool, len(text))
		for _, f := range found[0] {
			from, to := vs[0].Place(f.Start, f.End)
			for at := from; at < to; at++ {
				covered[at] = true
			}
		}
		decoded := jsontext.Reading(text)
		for _, reading := range []jsontext.View{jsontext.Literal(text), decoded} {
			s := reading.Text()
			for _, value := range values {
				for at := 0; ; at++ {
					j := strings.Index(s[at:], value)
					if j < 0 {
						break
					}
					at += j
					if canon.Joined(s, at, false) || canon.Joined(s, at+len(value), false) {
						continue
					}
					from, to := reading.Place(at, at+len(value))
					for k := from; k < to; k++ {
						if !covered[k] && strings.ContainsRune("aceilmnoprstx@47Ff1NR", rune(text[k])) && k > from {
							t.Fatalf("text %d %q: the value %q at %d is not replaced", i, text, value, from)
						}
					}
				}
			}
		}
		out, shown := protect(t, v, text)
		if back := restore(t, out, shown); back != text {
			t.Fatalf("text %d %q: protected %q restores as %q", i, text, out, back)
		}
	}
}

// TestBackslashesCost: the second reading keeps the cost in proportion to the length.
func TestBackslashesCost(t *testing.T) {
	v := declared(t, canon.Normalized)
	text := strings.Repeat(`c:\nicola\roberto\x \\srv\ferrari `, 1700) // 60,000 characters, 8,500 backslashes
	start := time.Now()
	out, _ := protect(t, v, text)
	if took := time.Since(start); took > 20*time.Second {
		t.Fatalf("took %v", took)
	}
	if strings.Contains(out, "errari") {
		t.Error("a declared value is left in clear")
	}
}
