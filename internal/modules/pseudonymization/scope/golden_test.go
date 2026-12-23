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

// english translates the tokens the model writes with the Italian labels. The label of a word the lists know as one
// of the two is compared; that of any other word is the model's stand-in for the rule of roles, so only the number
// of such a token counts (the rule is tested by its own package).
func english(out string, value func(seriesNumber string) string) string {
	return reToken.ReplaceAllStringFunc(out, func(token string) string {
		m := reToken.FindStringSubmatch(token)
		var words []string
		for _, w := range tokenWords(m[3]) {
			label := map[string]string{"NOME": "NAME", "NAME": "NAME", "COGNOME": "SURNAME", "SURNAME": "SURNAME", "TESTO": "TEXT", "TEXT": "TEXT"}[w[0]]
			if label == "NAME" || label == "SURNAME" {
				// As written, but for the capitals: a space after an apostrophe, kept by an exact scope, is not judged.
				v := strings.ToLower(value("name:" + w[1]))
				if !slices.Contains(listedFirst, v) && !slices.Contains(listedLast, v) && v != "d'angelo" {
					label = "WORD"
				}
			}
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
	l := modelLists(t)
	histories := traces(t, "golden.jsonl.gz")
	if len(histories) != 300 {
		t.Fatalf("%d histories in golden.jsonl.gz: %s", len(histories), regenerate)
	}
	for _, h := range histories {
		b := newBox(t, l, scope.Options{})
		if h[0].Exact {
			b.s.Options.Restore = canon.Exact
		}
		table := map[string]string{}
		words, texts := 0, 0
		for _, x := range h {
			where := fmt.Sprintf("history %d, call %d (%s)", x.H, x.I, x.Op)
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
			value := func(k string) string { return table[k] }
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
				if got, want := english(a.out[0], value), english(x.Out, value); got != want {
					t.Fatalf("%s: tokens %v, the model's %v: %s", where, reToken.FindAllString(got, -1), reToken.FindAllString(want, -1), regenerate)
				}
				if back, _ := b.restore(a.out[0]); back != x.Back {
					t.Fatalf("%s: the text restores otherwise than the model's: %s", where, regenerate)
				}
			case "register":
				p := scope.Person{ID: x.Caller}
				for _, f := range x.Forms {
					p.Names = append(p.Names, scope.Name{Text: strings.Join(f, " ")})
				}
				rep, err := b.register(p)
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
					if got, _ := b.restore(token); got != want {
						t.Fatalf("%s: %s restores otherwise than in the model: %s", where, token, regenerate)
					}
				}
			}
		}
	}
}
