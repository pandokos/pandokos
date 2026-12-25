package families

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/test/wire"
)

var canaryExpr = regexp.MustCompile(`Zzcanary[0-9]*`)

// pair is one member of an object, or with an empty key one element of an array.
type pair struct {
	key   string
	value *tree
}

// tree is a JSON value that keeps the order of its members and lets them repeat. document marks a value that was
// written as a string holding an object or an array.
type tree struct {
	kind     byte // '{', '[', or 0 for a scalar
	pairs    []pair
	scalar   any
	document bool
}

func readTree(text string) *tree {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var read func() *tree
	read = func() *tree {
		tok, err := dec.Token()
		if err != nil {
			return nil
		}
		switch v := tok.(type) {
		case json.Delim:
			t := &tree{kind: byte(v)}
			for dec.More() {
				var p pair
				if v == '{' {
					key, _ := dec.Token()
					p.key, _ = key.(string)
				}
				p.value = read()
				t.pairs = append(t.pairs, p)
			}
			_, _ = dec.Token()
			return t
		case string:
			if wire.IsDocument(v) {
				d := readTree(v)
				d.document = true
				return d
			}
		}
		return &tree{scalar: tok}
	}
	out := read()
	if _, err := dec.Token(); err != io.EOF {
		return nil
	}
	return out
}

func (t *tree) write(b *bytes.Buffer) {
	if t.document {
		var inner bytes.Buffer
		c := *t
		c.document = false
		c.write(&inner)
		b.WriteString(wire.Quote(inner.String()))
		return
	}
	switch t.kind {
	case 0:
		if s, ok := t.scalar.(string); ok {
			b.WriteString(wire.Quote(s))
			return
		}
		raw, _ := json.Marshal(t.scalar)
		b.Write(raw)
	default:
		b.WriteByte(t.kind)
		for i, p := range t.pairs {
			if i > 0 {
				b.WriteByte(',')
			}
			if t.kind == '{' {
				b.WriteString(wire.Quote(p.key) + ":")
			}
			p.value.write(b)
		}
		b.WriteByte(t.kind + 2) // the closing bracket follows the opening one by two
	}
}

func (t *tree) clone() *tree {
	c := *t
	c.pairs = slices.Clone(t.pairs)
	for i := range c.pairs {
		c.pairs[i].value = c.pairs[i].value.clone()
	}
	return &c
}

func (t *tree) all(out []*tree) []*tree {
	out = append(out, t)
	for _, p := range t.pairs {
		out = p.value.all(out)
	}
	return out
}

func leaf(v any) *tree { return &tree{scalar: v} }

func object(key string, v *tree) *tree { return &tree{kind: '{', pairs: []pair{{key, v}}} }

func list(v ...*tree) *tree {
	t := &tree{kind: '['}
	for _, x := range v {
		t.pairs = append(t.pairs, pair{value: x})
	}
	return t
}

// replacements are what a value can be turned into.
var replacements = []func(canary string) *tree{
	func(c string) *tree { return leaf(c) },
	func(c string) *tree { return object("note", leaf(c)) },
	func(c string) *tree { return object(c, leaf("x")) },
	func(c string) *tree { return list(leaf(c)) },
	func(c string) *tree { return list(list(leaf(c))) },
	func(c string) *tree { return list(object("text", leaf(c))) },
	func(c string) *tree { return object("type", leaf(c)) },
	func(c string) *tree { d := object("note", leaf(c)); d.document = true; return d },
}

// additions change the members of an object.
var additions = []func(t *tree, i int, canary string){
	func(t *tree, _ int, c string) { t.pairs = append(t.pairs, pair{c, leaf(c)}) },
	func(t *tree, _ int, c string) { t.pairs = append(t.pairs, pair{"note", leaf(c)}) },
	func(t *tree, i int, c string) { t.pairs = append(t.pairs, pair{t.pairs[i].key, leaf(c)}) },
	func(t *tree, i int, c string) { t.pairs = slices.Insert(t.pairs, 0, pair{t.pairs[i].key, leaf(c)}) },
	func(t *tree, i int, c string) {
		t.pairs = append(t.pairs, pair{strings.ToUpper(t.pairs[i].key), leaf(c)})
	},
	func(t *tree, i int, c string) { t.pairs[i].key = c },
}

// Structure says, written by hand, where a canary may stay in clear. Leaves are the paths of single values.
// Definitions are paths below which everything is a definition. Keys are the paths of objects whose keys, or
// those of the objects below them, are chosen by the caller and are structure; so are the keys of every JSON
// document written in a string.
type Structure struct {
	Leaves, Definitions, Keys string
}

func below(path, prefixes string) bool {
	for _, p := range strings.Fields(prefixes) {
		if path == p || strings.HasPrefix(path, p+".") {
			return true
		}
	}
	return false
}

// Random puts canaries at every leaf and key of body, one at a time and then several together with values of
// other types, protects what is read with a protection that replaces canaries, and fails when a canary stays
// outside the structure, the searched reasoning and the refusals.
func Random(t *testing.T, a family.Adapter, operation, body string, s Structure) {
	t.Helper()
	base := readTree(body)
	if base == nil {
		t.Fatal("the body of the test is not JSON")
	}
	op := Operation(t, a, operation)
	leaves := strings.Fields(s.Leaves)
	checked, failures := 0, map[string]bool{}
	number := 0
	canary := func() string { number++; return "Zzcanary" + strconv.Itoa(number) }

	try := func(changed *tree) {
		var b bytes.Buffer
		changed.write(&b)
		req, err := a.ParseRequest(op, b.Bytes(), nil)
		if err != nil {
			return
		}
		got, err := req.Texts()
		if err != nil || got.Unreadable > 0 {
			return
		}
		protected := make([]string, len(got.Texts))
		for i, x := range got.Texts {
			protected[i] = replaceCanaries(x.Value)
		}
		after, err := req.WithTexts(protected)
		if err != nil {
			t.Fatalf("WithTexts: %v", err)
		}
		out := readTree(string(after))
		if out == nil {
			t.Fatalf("the protected body is not JSON (%d bytes)", len(after))
		}
		checked++
		searched := strings.Join(got.Searched, "\n") + "\n"
		for _, x := range got.Identifiers {
			searched += x.Value + "\n"
		}
		var walk func(path string, n *tree, inDocument bool)
		walk = func(path string, n *tree, inDocument bool) {
			// A string that stands where structure does is kept, whatever it holds.
			if n.document && slices.Contains(leaves, path) {
				return
			}
			if x, ok := n.scalar.(string); ok {
				for _, c := range canaryExpr.FindAllString(x, -1) {
					if slices.Contains(leaves, path) || below(path, s.Definitions) || strings.Contains(searched, c) {
						continue
					}
					failures["value at "+path] = true
				}
			}
			for i, p := range n.pairs {
				key := p.key
				if n.kind == '[' {
					key = strconv.Itoa(i)
				}
				if canaryExpr.MatchString(p.key) && !inDocument && !below(path, s.Definitions) && !below(path, s.Keys) {
					failures["key below "+path] = true
				}
				walk(strings.TrimPrefix(path+"."+key, "."), p.value, inDocument || p.value.document)
			}
		}
		walk("", out, false)
	}

	mutate := func(n *tree, choose func(int) int) {
		if n.kind == '{' && len(n.pairs) > 0 && choose(2) == 0 {
			additions[choose(len(additions))](n, choose(len(n.pairs)), canary())
			return
		}
		document := n.document
		*n = *replacements[choose(len(replacements))](canary())
		n.document = n.document || document && n.kind != 0
	}

	// Every change of every value and object, one at a time.
	for at, n := range base.all(nil) {
		for _, r := range replacements {
			c := base.clone()
			target := c.all(nil)[at]
			document := target.document
			*target = *r(canary())
			target.document = target.document || document && target.kind != 0
			try(c)
		}
		if n.kind != '{' {
			continue
		}
		for _, add := range additions {
			for i := range n.pairs {
				c := base.clone()
				add(c.all(nil)[at], i, canary())
				try(c)
			}
		}
	}
	// A canary at every string at once.
	every := base.clone()
	for _, n := range every.all(nil) {
		if _, ok := n.scalar.(string); ok {
			n.scalar = canary()
		}
	}
	try(every)
	// Several changes together.
	random := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // The bodies of a test are the same at every run.
	for range 4000 {
		c := base.clone()
		for range 1 + random.IntN(6) {
			nodes := c.all(nil)
			mutate(nodes[1+random.IntN(len(nodes)-1)], random.IntN)
		}
		try(c)
	}

	if checked < 200 {
		t.Errorf("only %d bodies were protected: the test sees too little", checked)
	}
	for _, f := range slices.Sorted(maps.Keys(failures)) {
		t.Errorf("a canary stays in clear: %s", f)
	}
}

// replaceCanaries takes the canaries out of a text; in a document, out of its values and not out of its keys.
func replaceCanaries(text string) string {
	if wire.IsDocument(text) {
		return string(wire.MapStrings([]byte(text), replaceCanaries))
	}
	return canaryExpr.ReplaceAllString(text, "<NAME_1>")
}
