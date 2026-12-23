package scope_test

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// call is one call of a history and its answer: a line of the traces the model writes, and what the property test
// records of the product. The checker reads nothing else.
type call struct {
	H       int        `json:"h"`
	I       int        `json:"i"`
	Op      string     `json:"op"` // protect, register, remove, erase
	Exact   bool       `json:"exact"`
	Similar bool       `json:"similar"` // the option of the scope at this call
	Text    string     `json:"text"`
	Found   [][3]int   `json:"found"` // golden.jsonl only: start, end and run of what detection takes
	Out     string     `json:"out"`
	Back    string     `json:"back"` // Out restored
	Unknown []string   `json:"unknown"`
	Again   *string    `json:"again"` // the same text protected again, when the result differs
	Given   [][2]int   `json:"given"` // the words this call gave the token of another: its number and the other's
	Probe   []string   `json:"probe"` // a first name and a surname just declared, that this text says
	Caller  string     `json:"caller"`
	Forms   [][]string `json:"forms"`
	Person  int        `json:"person"`
	// Restores is what the tokens of single words restore after the call, only where it changed: "name:3" or
	// "text:1"; null for no longer.
	Restores map[string]*string `json:"restores"`
	// Labels are the numbers whose tokens restore otherwise under NAME than under SURNAME.
	Labels []int `json:"-"`
}

type declaration struct {
	person int
	forms  [][]string
	words  map[string]bool // the tokens, "name:3", of the words of its names when it was made
	active bool
}

// checker holds what the calls and answers of one history say so far.
type checker struct {
	table, ever map[string]string // what each token restores now, and what it restored first
	persons     map[int]bool
	declared    map[string]*declaration
	given       map[int]bool // the words that took the token of another, until declared
	similar     bool         // some word of this history took the token of another
}

// restore puts the values of the table back in a text, as one pass.
func (c *checker) restore(out string) (string, bool) {
	all := true
	back := reToken.ReplaceAllStringFunc(out, func(token string) string {
		m := reToken.FindStringSubmatch(token)
		var values []string
		for _, w := range tokenWords(m[3]) {
			v, ok := c.table[series(w[0])+":"+w[1]]
			if !ok {
				all = false
				return token
			}
			values = append(values, v)
		}
		return strings.Join(values, " ")
	})
	return back, all
}

func key(word string, exact bool) string {
	if exact {
		return word
	}
	return tidy(word)
}

func keys(words []string, exact bool) (out []string) {
	for _, w := range words {
		out = append(out, key(w, exact))
	}
	return out
}

// named is the active people with a declared name that is these words: in this order, two words in either order,
// or, for any, in any order.
func (c *checker) named(words []string, exact, any bool) (out []int) {
	want := keys(words, exact)
	for _, d := range c.declared {
		if d.active && slices.ContainsFunc(d.forms, func(f []string) bool {
			have := keys(f, exact)
			if any {
				return slices.Equal(slices.Sorted(slices.Values(have)), slices.Sorted(slices.Values(want)))
			}
			if slices.Equal(have, want) {
				return true
			}
			slices.Reverse(have)
			return len(have) == 2 && slices.Equal(have, want)
		}) {
			out = append(out, d.person)
		}
	}
	return out
}

// next judges one more call of a history and gives the invariant it breaks, or "". No value is in the answer.
func (c *checker) next(x call) string {
	for k, v := range x.Restores {
		if v == nil {
			delete(c.table, k)
			continue
		}
		if first, ok := c.ever[k]; ok && first != *v {
			return "a number changed its meaning: " + k
		}
		c.ever[k], c.table[k] = *v, *v
	}
	if x.Person != 0 {
		c.persons[x.Person] = true
	}
	for p := range c.persons {
		if _, ok := c.ever[fmt.Sprintf("name:%d", p)]; ok {
			return fmt.Sprintf("a person has the number of a word: %d", p)
		}
	}
	if len(x.Labels) > 0 {
		return "the label changed what a token restores"
	}
	switch x.Op {
	case "register":
		d := &declaration{person: x.Person, forms: x.Forms, words: map[string]bool{}, active: true}
		c.declared[x.Caller] = d
		for k, v := range c.table {
			if strings.HasPrefix(k, "name:") && slices.ContainsFunc(x.Forms, func(f []string) bool { return slices.Contains(keys(f, x.Exact), key(v, x.Exact)) }) {
				d.words[k] = true
			}
		}
		for n := range c.given {
			for _, f := range x.Forms {
				if slices.Contains(keys(f, false), tidy(c.table[fmt.Sprintf("name:%d", n)])) {
					delete(c.given, n)
				}
			}
		}
	case "remove":
		if d := c.declared[x.Caller]; d != nil {
			d.active = false
		}
	case "erase":
		if d := c.declared[x.Caller]; d != nil {
			delete(c.declared, x.Caller)
			gone := maps.Clone(d.words)
			for _, o := range c.declared {
				if o.active {
					for k := range o.words {
						delete(gone, k)
					}
				}
			}
			for k := range gone {
				if _, ok := c.table[k]; ok {
					return "words of an erased person remain: " + k
				}
			}
		}
	case "protect":
		if broken := c.protect(x); broken != "" {
			return broken
		}
	}
	// That an old text still restores needs no check of its own: a number that changes its meaning is broken above.
	return ""
}

func (c *checker) protect(x call) string {
	back, all := c.restore(x.Out)
	switch {
	case !all || len(x.Unknown) > 0:
		return "an issued token does not restore"
	case back != x.Back:
		return "a text does not restore as its tokens do"
	case x.Exact && back != x.Text:
		return "exact is not faithful"
	case x.Again != nil:
		return "the same text twice gives two results"
	case len(x.Given) > 0 && (x.Exact || !x.Similar):
		return "a similar word with the option off"
	}
	for _, typed := range reLike.FindAllString(x.Text, -1) {
		if !strings.Contains(back, typed) {
			return "a token typed by a user came back as a value"
		}
	}
	for _, g := range x.Given {
		c.similar, c.given[g[0]] = true, true
	}
	if !x.Exact && !c.similar && fold(back) != fold(x.Text) {
		return "a word was exchanged"
	}
	tokens := reToken.FindAllStringSubmatch(x.Out, -1)
	asserted := slices.ContainsFunc(tokens, func(m []string) bool { return m[1] != "" })
	if asserted {
		for n := range c.given {
			word := fold(c.table[fmt.Sprintf("name:%d", n)])
			if word != "" && slices.ContainsFunc(rePiece.FindAllString(reLike.ReplaceAllString(x.Text, " "), -1), func(w string) bool { return fold(w) == word }) {
				return "a person asserted through a similar word"
			}
		}
	}
	for _, m := range tokens {
		if m[1] == "" {
			continue
		}
		var words []string
		for _, w := range tokenWords(m[3]) {
			words = append(words, c.table["name:"+w[1]])
		}
		if p := c.named(words, x.Exact, false); len(p) != 1 || fmt.Sprint(p[0]) != m[2] {
			return "a person token that no single declaration gives"
		}
	}
	if x.Probe != nil {
		switch p := c.named(x.Probe, x.Exact, true); {
		case len(p) == 1 && !slices.ContainsFunc(tokens, func(m []string) bool { return m[1] != "" && m[2] == fmt.Sprint(p[0]) }):
			return "a registered person is not recognised"
		case len(p) > 1 && asserted:
			return "two people with one name were told apart"
		}
	}
	return ""
}

func newChecker() *checker {
	return &checker{table: map[string]string{}, ever: map[string]string{}, persons: map[int]bool{}, declared: map[string]*declaration{}, given: map[int]bool{}}
}

// check gives the first broken invariant of a history, or "".
func check(history []call) string {
	c := newChecker()
	for _, x := range history {
		if broken := c.next(x); broken != "" {
			return fmt.Sprintf("call %d (%s): %s", x.I, x.Op, broken)
		}
	}
	return ""
}

// traces reads the histories of a file of the model.
func traces(t *testing.T, file string) (out [][]call) {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", file))
	if err != nil {
		t.Fatalf("%v (the script of the model's traces writes it: see the README of the experiments)", err)
	}
	defer func() { _ = f.Close() }()
	packed, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	scan := bufio.NewScanner(packed)
	scan.Buffer(make([]byte, 1<<20), 1<<20)
	for scan.Scan() {
		var x call
		if err := json.Unmarshal(scan.Bytes(), &x); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if len(out) == 0 || out[len(out)-1][0].H != x.H {
			out = append(out, nil)
		}
		out[len(out)-1] = append(out[len(out)-1], x)
	}
	if err := scan.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestCheckerHasTeeth is T-1915: on the traces the model writes with each of its eight rules off the checker finds
// a broken invariant, and on the traces with every rule on it finds none.
func TestCheckerHasTeeth(t *testing.T) {
	rules := []string{
		"case-folded-for-ordinary-words", "input-tokens-are-literals", "literals-have-a-key", "no-person-through-an-alias",
		"numbers-never-reused", "register-clears-an-alias", "removal-keeps-the-links", "two-words-in-any-order",
	}
	files, err := filepath.Glob(filepath.Join("testdata", "broken-*.jsonl.gz"))
	if err != nil || len(files) != len(rules) {
		t.Fatalf("%d files with a rule off, want %d: %v", len(files), len(rules), err)
	}
	for _, rule := range rules {
		found := map[string]int{}
		histories := traces(t, "broken-"+rule+".jsonl.gz")
		if len(histories) != 200 {
			t.Errorf("%s: %d histories", rule, len(histories))
		}
		for _, h := range histories {
			if broken := check(h); broken != "" {
				_, what, _ := strings.Cut(broken, "): ")
				what, _, _ = strings.Cut(what, ":")
				found[what]++
			}
		}
		if len(found) == 0 {
			t.Errorf("without %s the checker finds nothing", rule)
		}
		t.Logf("without %s: %d broken invariants %v", rule, len(found), slices.Sorted(maps.Keys(found)))
	}
	right := traces(t, "golden.jsonl.gz")
	if len(right) != 300 {
		t.Errorf("golden.jsonl.gz: %d histories", len(right))
	}
	for _, h := range right {
		if broken := check(h); broken != "" {
			t.Errorf("with every rule on, history %d: %s", h[0].H, broken)
			break
		}
	}
}
