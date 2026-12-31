//go:build ignore

// The rule of similar words of the product, asked from outside: go run equal.go < cases.jsonl > answers.jsonl
//
// A case is {"scope": [words], "word": word, "lists": bool}. The words of the scope are declared, each as the name of one
// person; the new word is given to Protect as a name word that was found. The answer is the word it is taken for, or "".
// With lists false the two lists are empty, so only the guards that need no language are left.
package main

import (
	"bufio"
	"encoding/json"
	"os"
	"strconv"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	empty, err := names.Parse(nil, nil, nil, nil)
	must(err)
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 1<<20)
	out := json.NewEncoder(os.Stdout)
	for in.Scan() {
		var c struct {
			Scope []string
			Word  string
			Lists bool
		}
		must(json.Unmarshal(in.Bytes(), &c))
		s := &scope.State{Options: scope.Options{SimilarWords: true}, Lists: empty}
		if c.Lists {
			s.Lists = names.Load()
		}
		var people []scope.Person
		for i, w := range c.Scope {
			people = append(people, scope.Person{ID: strconv.Itoa(i), Names: []scope.Name{{Text: w}}})
		}
		word := map[int]string{}
		for len(people) > 0 { // a call takes a limited number of people
			n := min(len(people), 50)
			plan, _, err := s.Register(people[:n])
			must(err)
			for _, e := range plan.Entries {
				word[e.Number] = e.Key
			}
			s.Apply(plan)
			people = people[n:]
		}
		view, err := jsontext.Decode(c.Word, true)
		must(err)
		_, plan, _, err := s.Protect([]scope.Text{{View: view}},
			[][]scope.Found{{{End: len(c.Word), Kind: canon.Name, Written: c.Word, NameRun: 1}}})
		must(err)
		taken := ""
		for _, e := range plan.Entries {
			taken = word[e.AliasOf]
		}
		must(out.Encode(taken))
	}
	must(in.Err())
}
