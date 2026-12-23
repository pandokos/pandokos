package scope_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// The texts of the histories. Some hold tokens typed by a user, in the labels of either language.
var say = []string{
	"sono {0} {1}", "Arriva {0}", "chiami {1} {0} domani", "quanto costa? chiede {0}", "{0} e {0} {1}",
	"una maglia rosa per {0}", "Enrcio De Luca", "dice Rossin", "Betta ha la tosse", "mi dia <NAME_1>",
	"<PERSON_1:NAME_1 SURNAME_2> <TEXT_1>", "<PERSONA_1:NOME_1 COGNOME_2> <TESTO_1>", "D' Angelo e de luca",
	"<Nome>{0} {1}</Nome>", "x \x001\x00 {0}", "Rosa Maria Costa", "Maria Rosa Costa", "mi dia <name 1> e <TEXT_2>",
}

func said(template string, p [2]string) string {
	return strings.NewReplacer("{0}", p[0], "{1}", p[1]).Replace(template)
}

// product records the calls made to the product and its answers, as the checker reads them.
type product struct {
	box     *box
	history []call
	known   map[string]string // what the single tokens restored after the last call
	words   int               // the highest number seen in the series of the words
	texts   int               // and in that of the token-shaped texts
}

// record probes what every token restores now and adds the call to the history.
func (p *product) record(x call) {
	var probe []string
	for n := 1; n <= p.words; n++ {
		probe = append(probe, fmt.Sprintf("<NAME_%d>", n), fmt.Sprintf("<SURNAME_%d>", n))
	}
	for n := 1; n <= p.texts; n++ {
		probe = append(probe, fmt.Sprintf("<TEXT_%d>", n))
	}
	var parts, unknown []string
	if len(probe) > 0 {
		back, rep := p.box.restore(strings.Join(probe, "\x1f"))
		parts, unknown = strings.Split(back, "\x1f"), rep.Unknown
	}
	if len(parts) != len(probe) {
		p.box.t.Fatalf("history %d, call %d: %d tokens restore as %d parts", x.H, len(p.history), len(probe), len(parts))
	}
	now := map[string]string{}
	at := func(i int) (string, bool) { return parts[i], !slices.Contains(unknown, probe[i]) }
	for n := 1; n <= p.words; n++ {
		name, ok := at(2 * (n - 1))
		surname, okToo := at(2*(n-1) + 1)
		if name != surname && (ok || okToo) || ok != okToo {
			x.Labels = append(x.Labels, n)
		}
		if ok {
			now[fmt.Sprintf("name:%d", n)] = name
		}
	}
	for n := 1; n <= p.texts; n++ {
		if v, ok := at(2*p.words + n - 1); ok {
			now[fmt.Sprintf("text:%d", n)] = v
		}
	}
	x.Restores = map[string]*string{}
	for k, v := range now {
		if old, ok := p.known[k]; !ok || old != v {
			x.Restores[k] = &v
		}
	}
	for k := range p.known {
		if _, ok := now[k]; !ok {
			x.Restores[k] = nil
		}
	}
	p.known = now
	x.I, x.Exact, x.Similar = len(p.history), p.box.s.Options.Restore == canon.Exact, p.box.s.Options.SimilarWords
	p.history = append(p.history, x)
}

// numbers takes note of the numbers a change used.
func (p *product) numbers(plan scope.Plan) {
	for _, e := range plan.Entries {
		switch e.Kind {
		case "name":
			p.words = max(p.words, e.Number)
		case "text":
			p.texts = max(p.texts, e.Number)
		}
	}
}

func (p *product) protect(h int, text string, probe []string) {
	x := call{H: h, Op: "protect", Text: text, Probe: probe}
	a := p.box.protect(input{text: text, spots: p.box.detect(text)})
	if a.err != nil {
		p.box.t.Fatalf("history %d, call %d: protect of %d bytes: %v", h, len(p.history), len(text), a.err)
	}
	p.numbers(a.plan)
	x.Out = a.out[0]
	for _, e := range a.plan.Entries {
		if e.AliasOf != 0 {
			x.Given = append(x.Given, [2]int{e.Number, e.AliasOf})
		}
	}
	back, rep := p.box.restore(x.Out)
	x.Back, x.Unknown = back, rep.Unknown
	again := p.box.protect(input{text: text, spots: p.box.detect(text)})
	if again.err != nil || again.out[0] != x.Out {
		x.Again = new(string)
		if again.err == nil {
			*x.Again = again.out[0]
		}
	}
	p.numbers(again.plan)
	p.record(x)
}

// stats counts what the histories met, so that they cannot pass by doing nothing.
type stats struct{ people, similar, erased, typed atomic.Int64 }

// attack runs one random history of 25 calls, as vault_model.py does.
func attack(t *testing.T, seed int, count *stats) []call {
	r := rand.New(rand.NewPCG(uint64(seed), 16))
	o := scope.Options{}
	if r.Float64() < .3 {
		o.Restore = canon.Exact
	}
	exact := o.Restore == canon.Exact
	o.SimilarWords = !exact && r.Float64() < .5
	p := &product{box: newBox(t, modelLists(t), o), known: map[string]string{}}
	for range 25 {
		if !exact && r.Float64() < .1 {
			p.box.s.Options.SimilarWords = !p.box.s.Options.SimilarWords // the option may change in the life of a scope
		}
		switch do := r.Float64(); {
		case do < .62:
			text := said(say[r.IntN(len(say))], people[r.IntN(len(people))])
			if !strings.Contains(text, "<") && r.IntN(3) == 0 {
				text = strings.ToLower(text)
			}
			if reLike.MatchString(text) {
				count.typed.Add(1)
			}
			p.protect(seed, text, nil)
		case do < .85:
			caller := string("ABC"[r.IntN(3)])
			who := people[r.IntN(len(people))]
			forms := [][]string{{who[0], who[1]}}
			switch who[0] {
			case "Elisabetta":
				forms = append(forms, []string{"Betta"})
			case "Rosa":
				forms = [][]string{{"Rosa", "Maria", "Costa"}, {"Rosa", "Costa"}}
			}
			person := scope.Person{ID: caller}
			for _, f := range forms {
				person.Names = append(person.Names, scope.Name{Text: strings.Join(f, " ")})
			}
			plan, rep, err := p.box.s.Register([]scope.Person{person})
			if err != nil || len(rep.People) != 1 || rep.People[0].Number < 1 {
				t.Fatalf("history %d, call %d: register: %v, %d people", seed, len(p.history), err, len(rep.People))
			}
			p.box.apply(plan)
			p.numbers(plan)
			p.record(call{H: seed, Op: "register", Caller: caller, Forms: forms, Person: rep.People[0].Number})
			probe := []string{who[0], who[1]}
			p.protect(seed, "ecco "+who[0]+" "+who[1], probe)
			p.protect(seed, "ecco "+who[1]+" "+who[0], probe)
			if !exact {
				p.protect(seed, strings.ToLower("ecco "+who[0]+" "+who[1]), probe)
			}
		case do < .93:
			caller := string("ABC"[r.IntN(3)])
			p.box.remove(caller)
			p.record(call{H: seed, Op: "remove", Caller: caller})
		default:
			caller := string("ABC"[r.IntN(3)])
			if r.Float64() < .3 {
				p.box.remove(caller)
				p.record(call{H: seed, Op: "remove", Caller: caller})
			}
			count.erased.Add(int64(p.box.erase(scope.Selector{People: []string{caller}}).People))
			p.record(call{H: seed, Op: "erase", Caller: caller})
		}
	}
	for _, x := range p.history {
		count.similar.Add(int64(len(x.Given)))
		if strings.Contains(x.Out, "<PERSON_") {
			count.people.Add(1)
		}
	}
	return p.history
}

// TestInvariants is T-1914: the invariants of the model on 4,000 seeded histories of 25 calls.
func TestInvariants(t *testing.T) {
	const histories, parts = 4000, 16
	count := &stats{}
	t.Run("histories", func(t *testing.T) {
		for part := range parts {
			t.Run(strconv.Itoa(part), func(t *testing.T) {
				t.Parallel()
				for seed := part; seed < histories; seed += parts {
					if broken := check(attack(t, seed, count)); broken != "" {
						t.Fatalf("history %d, %s", seed, broken)
					}
				}
			})
		}
	})
	if t.Failed() {
		return
	}
	for what, n := range map[string]int64{
		"texts with a person": count.people.Load(), "similar words": count.similar.Load(),
		"people erased": count.erased.Load(), "typed tokens": count.typed.Load(),
	} {
		if n < 100 {
			t.Errorf("only %d %s in %d histories", n, what, histories)
		}
	}
}

// TestOrderOfCalls is T-1917: with similar words off, the order of the calls does not change which words share a
// token.
func TestOrderOfCalls(t *testing.T) {
	l := modelLists(t)
	for seed := range 1000 {
		r := rand.New(rand.NewPCG(uint64(seed), 17))
		var texts []string
		for range 8 {
			texts = append(texts, said(say[r.IntN(9)], people[r.IntN(len(people))]))
		}
		var first string
		for order := range 3 {
			perm := r.Perm(len(texts))
			b := newBox(t, l, scope.Options{})
			outs := make([]string, len(texts))
			for _, i := range perm {
				outs[i] = b.say(texts[i])
			}
			// The grouping: the numbers of the tokens, renamed in the order in which the texts, as listed, show them.
			renamed := map[string]int{}
			var grouping []string
			for i, out := range outs {
				tokens := reToken.FindAllStringSubmatch(out, -1)
				if len(tokens) == 0 {
					t.Fatalf("shuffle %d: text %d has no token", seed, i)
				}
				for _, m := range tokens {
					for _, w := range tokenWords(m[3]) {
						if _, ok := renamed[w[1]]; !ok {
							renamed[w[1]] = len(renamed)
						}
						grouping = append(grouping, fmt.Sprintf("%d:%d", i, renamed[w[1]]))
					}
				}
			}
			if got := strings.Join(grouping, " "); order == 0 {
				first = got
			} else if !slices.Equal(strings.Fields(got), strings.Fields(first)) {
				t.Fatalf("shuffle %d: another order of the calls groups the words otherwise", seed)
			}
		}
	}
}
