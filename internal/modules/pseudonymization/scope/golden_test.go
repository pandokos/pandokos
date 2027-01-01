package scope_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// regenerate says how the traces are written again: only on purpose.
const regenerate = "the traces of the model are written by vault_golden.py: see the README of the experiments"

var closed = strings.NewReplacer("' ", "'", "\u2019 ", "\u2019")

// same compares two restored texts. The model writes a name with capitals and with no space after an apostrophe; the
// scope restores it as it was written.
func same(a, b string) bool { return strings.EqualFold(closed.Replace(a), closed.Replace(b)) }

// closeUp takes out of a call of the model the space after an apostrophe.
func closeUp(x *call) {
	at := func(i int) int { return len(closed.Replace(x.Text[:i])) }
	for i, f := range x.Found {
		x.Found[i][0], x.Found[i][1] = at(f[0]), at(f[1])
	}
	x.Text = closed.Replace(x.Text)
}

// english translates the tokens the model writes with the Italian labels. The model guesses the role of a word, which
// the scope takes from what it is told: only that a token is one of a name word, and its number, count.
func english(out string) string {
	return reToken.ReplaceAllStringFunc(out, func(token string) string {
		m := reToken.FindStringSubmatch(token)
		var words []string
		for _, w := range tokenWords(m[3]) {
			label := map[string]string{"NOME": "WORD", "NAME": "WORD", "COGNOME": "WORD", "SURNAME": "WORD", "TESTO": "TEXT", "TEXT": "TEXT"}[w[0]]
			words = append(words, label+"_"+w[1])
		}
		person := ""
		if m[1] != "" {
			person = "PERSON_" + m[2] + ":"
		}
		return "<" + person + strings.Join(words, " ") + ">"
	})
}

// TestGoldenTraces is T-1916: on the 300 histories the model wrote, the same calls give the same tokens, and they
// restore the same.
func TestGoldenTraces(t *testing.T) {
	histories := traces(t, "golden.jsonl.gz")
	if len(histories) != 300 {
		t.Fatalf("%d histories in golden.jsonl.gz: %s", len(histories), regenerate)
	}
	compared := 0
	for _, h := range histories {
		// The model takes a new word for one a slip away, which the scope no longer does: those histories are not its
		// rules any more.
		if slices.ContainsFunc(h, func(x call) bool { return len(x.Given) > 0 }) {
			continue
		}
		compared++
		b := newBox(t, scope.Options{})
		if h[0].Exact {
			b.s.Options.Restore = canon.Exact
		}
		// Where the model held the word with a space after its apostrophe as the word without it, the scope is given the
		// word without: the scope holds the two apart.
		joined := !slices.ContainsFunc(h, func(x call) bool {
			for _, v := range x.Restores {
				if v != nil && closed.Replace(*v) != *v {
					return true
				}
			}
			return false
		})
		table := map[string]string{}
		words, texts := 0, 0
		for _, x := range h {
			where := fmt.Sprintf("history %d, call %d (%s)", x.H, x.I, x.Op)
			if joined {
				closeUp(&x)
			}
			for k, v := range x.Restores {
				kind, n, _ := strings.Cut(k, ":")
				number, err := strconv.Atoi(n)
				if err != nil {
					t.Fatalf("%s: %v", where, err)
				}
				if kind == "name" {
					words = max(words, number)
				} else {
					texts = max(texts, number)
				}
				if v == nil {
					delete(table, k)
				} else {
					table[k] = *v
				}
			}
			b.s.Options.SimilarWords = x.Similar
			switch x.Op {
			case "protect":
				var spots []spot
				for _, f := range x.Found {
					s := spot{start: f[0], end: f[1], kind: "name", run: f[2]}
					if f[2] == 0 {
						s.kind = "text"
					}
					spots = append(spots, s)
				}
				a := b.protect(input{text: x.Text, spots: spots})
				if a.err != nil {
					t.Fatalf("%s: %v", where, a.err)
				}
				var given [][2]int
				for _, e := range a.plan.Entries {
					if e.AliasOf != 0 {
						given = append(given, [2]int{e.Number, e.AliasOf})
					}
				}
				if !slices.Equal(given, x.Given) {
					t.Fatalf("%s: similar words %v, the model's %v: %s", where, given, x.Given, regenerate)
				}
				if got, want := english(a.out[0]), english(x.Out); got != want {
					t.Fatalf("%s: tokens %v, the model's %v: %s", where, reToken.FindAllString(got, -1), reToken.FindAllString(want, -1), regenerate)
				}
				if back, _ := b.restore(a.out[0]); !same(back, x.Back) {
					t.Fatalf("%s: the text restores otherwise than the model's: %s", where, regenerate)
				}
			case "register":
				p := scope.Person{ID: x.Caller}
				long := slices.ContainsFunc(x.Forms, func(f []string) bool { return len(f) > 2 })
				for _, f := range x.Forms {
					// A surname of two words is one word of the model: it is declared as a part that is kept whole.
					if len(f) == 1 && strings.Contains(f[0], " ") {
						p.Names = append(p.Names, scope.Name{Given: f[0]})
						continue
					}
					p.Names = append(p.Names, named(f))
				}
				var rep scope.RegisterReport
				var err error
				if long {
					rep, err = b.declareWords(x.Caller, x.Forms)
				} else {
					rep, err = b.register(p)
				}
				if err != nil || len(rep.People) != 1 || rep.People[0].Number != x.Person {
					t.Fatalf("%s: %v, or not person %d: %s", where, err, x.Person, regenerate)
				}
			case "remove":
				b.remove(x.Caller)
			case "erase":
				b.erase(scope.Selector{People: []string{x.Caller}})
			}
			for series, list := range map[string][2]any{"name": {"<NAME_%d>", words}, "text": {"<TEXT_%d>", texts}} {
				for n := 1; n <= list[1].(int); n++ {
					token := fmt.Sprintf(list[0].(string), n)
					want, ok := table[fmt.Sprintf("%s:%d", series, n)]
					if !ok {
						want = token
					}
					if got, _ := b.restore(token); !same(got, want) {
						t.Fatalf("%s: %s restores otherwise than in the model: %s", where, token, regenerate)
					}
				}
			}
		}
	}
	if compared < 200 {
		t.Fatalf("%d histories compared", compared)
	}
}
