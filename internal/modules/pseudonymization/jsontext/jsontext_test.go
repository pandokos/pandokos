package jsontext_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
)

func decode(t *testing.T, text string, strict bool) jsontext.View {
	t.Helper()
	v, err := jsontext.Decode(text, strict)
	if err != nil {
		t.Fatalf("Decode of %d bytes: %v", len(text), err)
	}
	return v
}

// at is a replacement of the n-th place (from 0) of sub in the view.
func at(t *testing.T, v jsontext.View, sub string, n int, with string) jsontext.Replacement {
	t.Helper()
	s, from := v.Text(), 0
	for {
		i := strings.Index(s[from:], sub)
		if i < 0 {
			t.Fatalf("the view of %d bytes has no place %d of a part of %d bytes", len(s), n, len(sub))
		}
		if n == 0 {
			return jsontext.Replacement{Start: from + i, End: from + i + len(sub), With: with}
		}
		n--
		from += i + len(sub)
	}
}

func rewrite(t *testing.T, v jsontext.View, r ...jsontext.Replacement) string {
	t.Helper()
	slices.SortFunc(r, func(a, b jsontext.Replacement) int { return a.Start - b.Start })
	out, err := v.Rewrite(r)
	if err != nil {
		t.Fatalf("Rewrite: %v", err)
	}
	return out
}

func value(t *testing.T, doc string) any {
	t.Helper()
	d := json.NewDecoder(strings.NewReader(doc))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		t.Fatalf("not a document (%d bytes): %v", len(doc), err)
	}
	return v
}

// quoted is s as a JSON string, with the brackets left as they are.
func quoted(s string) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(s); err != nil {
		panic(err)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// TestEscapes is T-1911: each escape is decoded in the view, and a replacement changes exactly the characters of
// the source that the replaced part came from.
func TestEscapes(t *testing.T) {
	for i, c := range []struct {
		source, view, sub, out string
	}{
		{`Ciao\nMario`, "Ciao\nMario", "Mario", `Ciao\n<X_1>`},
		{`Mario\nciao`, "Mario\nciao", "Mario", `<X_1>\nciao`},
		{`Nicol\u00f2 arriva`, "Nicol\u00f2 arriva", "Nicol\u00f2", `<X_1> arriva`},
		{`Nicol\u00F2`, "Nicol\u00f2", "Nicol\u00f2", `<X_1>`},
		{`\u00c8 Mario`, "\u00c8 Mario", "Mario", `\u00c8 <X_1>`},
		{`\ud83d\ude00 Mario \ud83d\ude00`, "\U0001F600 Mario \U0001F600", "Mario", `\ud83d\ude00 <X_1> \ud83d\ude00`},
		{`a\tMario\tb`, "a\tMario\tb", "Mario", `a\t<X_1>\tb`},
		{`\"Mario\" ok`, `"Mario" ok`, "Mario", `\"<X_1>\" ok`},
		{`c:\\Mario`, `c:\Mario`, "Mario", `c:\\<X_1>`},
		{`a\/Mario`, "a/Mario", "Mario", `a\/<X_1>`},
		{`a\\nMario`, `a\nMario`, "nMario", `a\\<X_1>`}, // one level only: a backslash and an n
		{`\u003cNAME_1\u003e!`, "<NAME_1>!", "<NAME_1>", `<X_1>!`},
		{`Nicol\u00f2 D\u0027Angelo qui`, "Nicol\u00f2 D'Angelo qui", "Nicol\u00f2 D'Angelo", `<X_1> qui`},
		{`è \u00e8 è Mario`, "è è è Mario", "Mario", `è \u00e8 è <X_1>`},
	} {
		v := decode(t, c.source, true)
		if v.Text() != c.view {
			t.Errorf("case %d: the view has %d bytes, want %d", i, len(v.Text()), len(c.view))
			continue
		}
		if len(v.Leaves()) != 0 {
			t.Errorf("case %d: a text that is no document has leaves", i)
		}
		if got := rewrite(t, v, at(t, v, c.sub, 0, "<X_1>")); got != c.out {
			t.Errorf("case %d: got %d bytes, want %d, or other bytes", i, len(got), len(c.out))
		}
		if got := rewrite(t, v); got != c.source {
			t.Errorf("case %d: with no replacement the source changes", i)
		}
	}

	// Two replacements beside an escape, and in a text that is no document a value is written as it is.
	v := decode(t, `Mario\nRossi`, true)
	if got := rewrite(t, v, at(t, v, "Mario", 0, "<X_1>"), at(t, v, "Rossi", 0, "<X_2>")); got != `<X_1>\n<X_2>` {
		t.Errorf("two replacements beside an escape: %d bytes, or other bytes", len(got))
	}
	v = decode(t, `say <X_1> \u003cX_2\u003e`, false)
	if got := rewrite(t, v, at(t, v, "<X_1>", 0, "a\"b\\c"), at(t, v, "<X_2>", 0, "d\ne")); got != "say a\"b\\c d\ne" {
		t.Errorf("values in a plain text: %d bytes", len(got))
	}

	// What is no escape stays as it is, whatever the view makes of it.
	for i, source := range []string{`c:\xampp Mario`, `\u12 Mario`, `\ud83d Mario`, `Mario \`, `\udc00\ud800 Mario`, `\q\ Mario`} {
		v := decode(t, source, true)
		if got := rewrite(t, v); got != source {
			t.Errorf("case %d: with no replacement the source changes", i)
		}
		if got, want := rewrite(t, v, at(t, v, "Mario", 0, "<X_1>")), strings.Replace(source, "Mario", "<X_1>", 1); got != want {
			t.Errorf("case %d: got %d bytes, want %d, or other bytes", i, len(got), len(want))
		}
	}

	// Inside a document every escape of JSON is decoded.
	source := `{"k":"a\r\b\f\n\t\"\\\/\u00e9 Mario \ud83d\ude00"}`
	v = decode(t, source, true)
	if want := "{\"k\":\"a\r\b\f\n\t\"\\/\u00e9 Mario \U0001F600\"}"; v.Text() != want {
		t.Errorf("the view of a document has %d bytes, want %d", len(v.Text()), len(want))
	}
	got := rewrite(t, v, at(t, v, "Mario", 0, "X"))
	if got != strings.Replace(source, "Mario", "X", 1) {
		t.Errorf("a replacement between escapes of a document: %d bytes, or other bytes", len(got))
	}
}

type leaf struct {
	text        string
	key, number bool
	level       int
}

func leaves(v jsontext.View) (out []leaf) {
	all := slices.Clone(v.Leaves())
	slices.SortFunc(all, func(a, b jsontext.Leaf) int { return a.Start - b.Start })
	for _, l := range all {
		out = append(out, leaf{v.Text()[l.Start:l.End], l.Key, l.Number, l.Level})
	}
	return out
}

// TestLeaves is T-1912: the leaves of a valid document, and only of one.
func TestLeaves(t *testing.T) {
	v := decode(t, `{"name":"Mario","age":-4.5e2,"ok":true,"no":false,"n":null,"list":["Rossi",{"x":""}]}`, true)
	want := []leaf{
		{"name", true, false, 1}, {"Mario", false, false, 1}, {"age", true, false, 1}, {"-4.5e2", false, true, 1},
		{"ok", true, false, 1}, {"no", true, false, 1}, {"n", true, false, 1}, {"list", true, false, 1},
		{"Rossi", false, false, 1}, {"x", true, false, 1}, {"", false, false, 1},
	}
	if got := leaves(v); !reflect.DeepEqual(got, want) {
		t.Errorf("leaves: %d, want %d, or others", len(got), len(want))
	}
	if n := len(decode(t, " \n{\"a\": 1}\n ", true).Leaves()); n != 2 {
		t.Errorf("a document with space around it: %d leaves", n)
	}
	if n := len(decode(t, `[3331234567]`, true).Leaves()); n != 1 {
		t.Errorf("an array of one number: %d leaves", n)
	}
	for i, text := range []string{
		`Risultato: {"a":"Mario"}`, `{"a":"Mario"} ok`, `{"a":"Mario"`, `{"a":'Mario'}`, `"Mario"`, `42`, `true`,
		"```json\n{\"a\":1}\n```", `{"a":1}{"b":2}`, ``,
	} {
		if n := len(decode(t, text, true).Leaves()); n != 0 {
			t.Errorf("case %d: %d leaves in a text that is no document", i, n)
		}
	}
}

// TestOnlyLeaves is T-1912: only leaves change, a number becomes a string and comes back a number, every other
// byte is the same, and a span over two strings is cut.
func TestOnlyLeaves(t *testing.T) {
	source := "{ \"full_name\" : \"Mario Rossi\",\n\t\"phone\":3331234567, \"tags\":[ \"a\\u00e8\" ] }"
	v := decode(t, source, true)
	got := rewrite(t, v, at(t, v, "Mario Rossi", 0, "<X_1>"), at(t, v, "3331234567", 0, "<PHONE_1>"))
	head, mid, tail := "{ \"full_name\" : \"", "\",\n\t\"phone\":\"", "\", \"tags\":[ \"a\\u00e8\" ] }"
	if !strings.HasPrefix(got, head) || !strings.HasSuffix(got, tail) || !strings.Contains(got, mid) {
		t.Errorf("bytes outside the changed leaves differ: %d bytes", len(got))
	}
	want := map[string]any{"full_name": "<X_1>", "phone": "<PHONE_1>", "tags": []any{"a\u00e8"}}
	if !reflect.DeepEqual(value(t, got), want) {
		t.Error("the values of the changed document")
	}

	// Back: the token that is the whole of a string is written as the number.
	v = decode(t, got, false)
	name, phone := at(t, v, "<X_1>", 0, "Mario Rossi"), at(t, v, "<PHONE_1>", 0, "3331234567")
	phone.AsNumber = true
	if back := rewrite(t, v, name, phone); back != source {
		t.Errorf("the document does not come back byte for byte: %d bytes, want %d", len(back), len(source))
	}
	// A token that is part of a string stays text.
	v = decode(t, `{"note":"tel <PHONE_1>"}`, false)
	phone = at(t, v, "<PHONE_1>", 0, "3331234567")
	phone.AsNumber = true
	if back := rewrite(t, v, phone); back != `{"note":"tel 3331234567"}` {
		t.Errorf("a number inside a string: %d bytes, or other bytes", len(back))
	}
	// A value with quotes, backslashes and new lines is escaped.
	v = decode(t, `{"a":"<X_1>","<X_2>":1}`, false)
	hard := "l\"a \\ b\nc\td\u0001"
	back := rewrite(t, v, at(t, v, "<X_1>", 0, hard), at(t, v, "<X_2>", 0, hard))
	if !reflect.DeepEqual(value(t, back), map[string]any{"a": hard, hard: json.Number("1")}) {
		t.Error("a value with characters that must be escaped")
	}

	// A span is cut at the edges of the leaves it touches.
	for i, c := range []struct {
		source, from, to string
		want             []string
	}{
		{`["Mario","Rossi"]`, "Mario", "Rossi", []string{"Mario", "Rossi"}},
		{`["Mario","Rossi"]`, "rio", "Ros", []string{"rio", "Ros"}},
		{`{"a":"Mario","b":"Rossi"}`, "Mario", "Rossi", []string{"Mario", "b", "Rossi"}},
		{`{"a":"Mario"}`, "ari", "ari", []string{"ari"}},
		{`{"a":"Mario"}`, `"Mario"`, `"Mario"`, []string{"Mario"}},
		{`{"a":"Mario"}`, `":"`, `":"`, nil},
		{`["Mario","Rossi"]`, `","`, `","`, nil},
	} {
		v := decode(t, c.source, true)
		start := strings.Index(v.Text(), c.from)
		j := strings.Index(v.Text(), c.to)
		if start < 0 || j < 0 {
			t.Errorf("case %d: the view has no such part", i)
			continue
		}
		var got []string
		for _, p := range v.Clip(start, j+len(c.to)) {
			got = append(got, v.Text()[p[0]:p[1]])
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("case %d: %d pieces, want %d, or others", i, len(got), len(c.want))
		}
	}
}

// TestKeyCount is T-1912: each object keeps as many distinct keys as it had, also one that arrives with a key
// twice.
func TestKeyCount(t *testing.T) {
	for i, c := range []struct {
		source string
		with   [][2]string // each place of the first, in order, becomes the second
		ok     bool
	}{
		{`{"Mario":1,"Luca":2}`, [][2]string{{"Mario", "<X_1>"}, {"Luca", "<X_1>"}}, false},
		{`{"<X_1>":1,"<X_2>":2}`, [][2]string{{"<X_1>", "Mario"}, {"<X_2>", "Mario"}}, false},
		{`{"Mario":1,"<X_1>":2}`, [][2]string{{"Mario", "<X_1>"}}, false},
		{`{"a":{"b":[{"Mario":1,"Luca":2}]}}`, [][2]string{{"Mario", "<X_1>"}, {"Luca", "<X_1>"}}, false},
		{`{"d":"{\"Mario\":1,\"Luca\":2}"}`, [][2]string{{"Mario", "<X_1>"}, {"Luca", "<X_1>"}}, false},
		{`{"Mario":1,"Luca":2}`, [][2]string{{"Mario", "<X_1>"}, {"Luca", "<X_2>"}}, true},
		{`[{"Mario":1},{"Luca":2}]`, [][2]string{{"Mario", "<X_1>"}, {"Luca", "<X_1>"}}, true},
		{`{"a":"Mario","a":"Luca"}`, [][2]string{{"Mario", "<X_1>"}, {"Luca", "<X_2>"}}, true},
		{`{"Mario":1,"Mario":2}`, [][2]string{{"Mario", "<X_1>"}, {"Mario", "<X_1>"}}, true},
		{`{"Mario":1,"Mario":2}`, [][2]string{{"Mario", "<X_1>"}}, false},
	} {
		v := decode(t, c.source, true)
		var r []jsontext.Replacement
		seen := map[string]int{}
		for _, w := range c.with {
			r = append(r, at(t, v, w[0], seen[w[0]], w[1]))
			seen[w[0]]++
		}
		slices.SortFunc(r, func(a, b jsontext.Replacement) int { return a.Start - b.Start })
		out, err := v.Rewrite(r)
		switch {
		case c.ok && (err != nil || !json.Valid([]byte(out)) || !strings.Contains(out, "X_1")):
			t.Errorf("case %d: %v, %d bytes", i, err, len(out))
		case !c.ok && !errors.Is(err, jsontext.ErrNotPreserved):
			t.Errorf("case %d: %v, want ErrNotPreserved", i, err)
		}
	}
}

// nest wraps doc in n documents, each holding the one inside as a string.
func nest(doc string, n int) string {
	for range n {
		doc = `{"p":` + quoted(doc) + `}`
	}
	return doc
}

// unnest reads n documents and gives the innermost one.
func unnest(t *testing.T, doc string, n int) string {
	t.Helper()
	for range n {
		m, ok := value(t, doc).(map[string]any)
		s, isString := m["p"].(string)
		if !ok || !isString {
			t.Fatalf("a level of the document is gone")
		}
		doc = s
	}
	return doc
}

// TestNested is T-1912: documents inside strings, to four levels, each valid and escaped once for each level above.
func TestNested(t *testing.T) {
	const inner = `{"Mario":"Luca","phone":3331234567}`
	for levels := 1; levels <= 4; levels++ {
		source := nest(inner, levels-1)
		v := decode(t, source, true)
		found := 0
		for _, l := range v.Leaves() {
			switch v.Text()[l.Start:l.End] {
			case "Mario", "Luca", "3331234567":
				found++
				if l.Level != levels || l.Deep {
					t.Errorf("%d levels: a leaf of level %d", levels, l.Level)
				}
			}
		}
		if found != 3 {
			t.Errorf("%d levels: %d of the 3 innermost leaves", levels, found)
			continue
		}
		hard := "a\"b\\c\nd"
		out := rewrite(t, v, at(t, v, "Mario", 0, "<X_1>"), at(t, v, "Luca", 0, hard), at(t, v, "3331234567", 0, "<PHONE_1>"))
		want := map[string]any{"<X_1>": hard, "phone": "<PHONE_1>"}
		if !reflect.DeepEqual(value(t, unnest(t, out, levels-1)), want) {
			t.Errorf("%d levels: the innermost document", levels)
		}
		// And back to the same bytes.
		v = decode(t, out, false)
		phone := at(t, v, "<PHONE_1>", 0, "3331234567")
		phone.AsNumber = true
		tokenAt := at(t, v, "<X_1>", 0, "Mario")
		var luca jsontext.Replacement
		for _, l := range v.Leaves() {
			if v.Text()[l.Start:l.End] == hard {
				luca = jsontext.Replacement{Start: l.Start, End: l.End, With: "Luca"}
			}
		}
		if back := rewrite(t, v, tokenAt, luca, phone); back != source {
			t.Errorf("%d levels: does not come back byte for byte", levels)
		}
	}
	if n := len(decode(t, `{"p":"  [\"Mario\"]  "}`, true).Leaves()); n < 2 {
		t.Errorf("a document with space around it in a string: %d leaves", n)
	} else if got := leaves(decode(t, `{"p":"  [\"Mario\"]  "}`, true)); !slices.Contains(got, leaf{"Mario", false, false, 2}) {
		t.Error("the leaf of a document with space around it in a string")
	}

	// The fifth level: protecting refuses it, restoring leaves the string that holds it and marks it.
	source := nest(inner, 4)
	if _, err := jsontext.Decode(source, true); !errors.Is(err, jsontext.ErrTooDeep) {
		t.Errorf("five levels, strict: %v", err)
	}
	v := decode(t, source, false)
	deep := 0
	for _, l := range v.Leaves() {
		if l.Level > 4 {
			t.Errorf("a leaf of level %d", l.Level)
		}
		if l.Deep {
			deep++
			if l.Level != 4 || v.Text()[l.Start:l.End] != inner {
				t.Errorf("the deep leaf has level %d and %d bytes", l.Level, l.End-l.Start)
			}
		}
	}
	if deep != 1 {
		t.Errorf("%d deep leaves", deep)
	}
	if got := rewrite(t, v); got != source {
		t.Error("five levels with no replacement change")
	}
	// Depth of brackets is not depth of documents.
	plain := strings.Repeat(`{"a":`, 20) + `"Mario"` + strings.Repeat(`}`, 20)
	if _, err := jsontext.Decode(plain, true); err != nil || len(decode(t, plain, true).Leaves()) != 21 {
		t.Errorf("twenty objects inside each other: %v", err)
	}
}

var (
	firstNames = []string{"Beatrice", "Davide", "Elena", "Lorenzo", "Noemi", "Sara", "Mohamed", "Wei", "Amina", "Rosa"}
	lastNames  = []string{"Barbieri", "Colombo", "De Luca", "La Rocca", "Gatti", "Shevchenko", "Ben Salah", "Villa"}
	notes      = []string{"%s ha telefonato,\nrichiamare dopo le 15", `la mamma %s chiede un "referto"`, "accompagnato da %s", "parlare solo con %s\t(urgente)"}
)

// invented is one document in the shapes of structured.py of the experiments, and the texts in it that are
// personal.
func invented(r *rand.Rand) (string, []string) {
	var personal []string
	person := func() (string, string) {
		return firstNames[r.IntN(len(firstNames))], lastNames[r.IntN(len(lastNames))]
	}
	name := func() string {
		f, l := person()
		personal = append(personal, f+" "+l)
		return f + " " + l
	}
	phone := func() string { return fmt.Sprintf("+39 333 %07d", r.IntN(10_000_000)) }
	note := func() string { return fmt.Sprintf(notes[r.IntN(len(notes))], name()) }
	var data any
	switch r.IntN(6) {
	case 0:
		p, a := phone(), fmt.Sprintf("via Mazzini %d", 1+r.IntN(180))
		personal = append(personal, p, a)
		data = map[string]any{"id": fmt.Sprintf("c%08x", r.Uint32()), "full_name": name(), "phone": p, "status": "active", "address": a, "notes": note()}
	case 1:
		data = map[string]any{"type": "consulenza", "slots": []any{map[string]any{"start": "2026-12-03 09:00", "available": r.IntN(2) == 0}}}
	case 2:
		var list []any
		for range 3 {
			list = append(list, map[string]any{"appointment_id": r.IntN(9999), "customer": name(), "duration_minutes": 30, "note": note()})
		}
		data = map[string]any{"appointments": list, "next_cursor": nil, "timezone": "Europe/Rome"}
	case 3:
		f, l := person()
		personal = append(personal, f, l)
		data = map[string]any{"contact": map[string]any{"first_name": f, "last_name": l, "city": "Bari"}, "error": nil, "retry": false}
	case 4:
		children := map[string]any{}
		for _, i := range r.Perm(len(firstNames))[:3] {
			personal = append(personal, firstNames[i])
			children[firstNames[i]] = map[string]any{"age": 1 + r.IntN(14), "notes": note()}
		}
		data = map[string]any{"parent": name(), "children": children}
	default:
		data = []any{map[string]any{"role": "customer", "text": "Buongiorno, sono " + name()}, map[string]any{"role": "assistant", "text": "Come posso aiutarla?"}}
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if r.IntN(3) == 0 {
		e.SetIndent("", "  ")
	}
	if err := e.Encode(data); err != nil {
		panic(err)
	}
	return strings.TrimSuffix(b.String(), "\n"), personal
}

// TestInvented is T-1912: 400 invented documents: the personal texts are replaced in their leaves, the document
// stays valid and holds none of them, every byte outside the leaves stays, and putting them back gives the source.
func TestInvented(t *testing.T) {
	r := rand.New(rand.NewPCG(16, 2))
	replaced := 0
	for i := range 400 {
		source, personal := invented(r)
		slices.SortFunc(personal, func(a, b string) int { return len(b) - len(a) })
		v := decode(t, source, true)
		var there []jsontext.Replacement
		var values []string
		for _, l := range v.Leaves() {
			text := v.Text()[l.Start:l.End]
			from := 0
			for from < len(text) {
				best, end := -1, 0
				for _, p := range personal {
					if j := strings.Index(text[from:], p); j >= 0 && (best < 0 || j < best) {
						best, end = j, j+len(p)
					}
				}
				if best < 0 {
					break
				}
				values = append(values, text[from+best:from+end])
				there = append(there, jsontext.Replacement{Start: l.Start + from + best, End: l.Start + from + end, With: fmt.Sprintf("<X_%d>", len(values))})
				from += end
			}
		}
		slices.SortFunc(there, func(a, b jsontext.Replacement) int { return a.Start - b.Start })
		out := rewrite(t, v, there...)
		if !json.Valid([]byte(out)) {
			t.Fatalf("document %d: not valid after the change", i)
		}
		for _, p := range personal {
			if strings.Contains(out, p) {
				t.Fatalf("document %d: a personal text is left", i)
			}
		}
		replaced += len(there)
		back := decode(t, out, false)
		var here []jsontext.Replacement
		for n, value := range values {
			here = append(here, at(t, back, fmt.Sprintf("<X_%d>", n+1), 0, value))
		}
		slices.SortFunc(here, func(a, b jsontext.Replacement) int { return a.Start - b.Start })
		if got := rewrite(t, back, here...); got != source {
			t.Fatalf("document %d: does not come back byte for byte", i)
		}
	}
	if replaced < 400 {
		t.Errorf("only %d texts replaced in 400 documents", replaced)
	}
}

// TestEscapesOfAnyText is T-1911: \r, \b and \f are decoded in a text that is no document too.
func TestEscapesOfAnyText(t *testing.T) {
	v := decode(t, `a\rMario\bb\fc`, true)
	if v.Text() != "a\rMario\bb\fc" {
		t.Fatalf("the view has %d bytes", len(v.Text()))
	}
	if got := rewrite(t, v, at(t, v, "Mario", 0, "<X_1>")); got != `a\r<X_1>\bb\fc` {
		t.Errorf("got %d bytes, or other bytes", len(got))
	}
}

// TestNumbersAndStringsOfDocuments is T-1912: a number touched in part is taken whole, brackets are written as
// they are, a lone surrogate stays as written, and a string that holds a document is no leaf.
func TestNumbersAndStringsOfDocuments(t *testing.T) {
	v := decode(t, `{"a":3331234567,"b":"x"}`, true)
	start := strings.Index(v.Text(), "3331234567")
	got := v.Clip(start+3, start+5)
	if len(got) != 1 || got[0] != [2]int{start, start + 10} {
		t.Errorf("a number touched in part: %d pieces, or others", len(got))
	}
	part := jsontext.Replacement{Start: start, End: start + 3, With: "<X_1>"}
	if _, err := v.Rewrite([]jsontext.Replacement{part}); !errors.Is(err, jsontext.ErrNotPreserved) {
		t.Errorf("a part of a number: %v, want ErrNotPreserved", err)
	}
	if out := rewrite(t, v, at(t, v, "3331234567", 0, "<PHONE_1>")); out != `{"a":"<PHONE_1>","b":"x"}` {
		t.Errorf("brackets: %d bytes, or other bytes", len(out))
	}

	source := `{"\ud800":"Mario \udc00","\\ud800":1}`
	v = decode(t, source, true)
	if out := rewrite(t, v, at(t, v, "Mario", 0, "<X_1>")); out != strings.Replace(source, "Mario", "<X_1>", 1) {
		t.Errorf("lone surrogates: %d bytes, or other bytes", len(out))
	}

	if got, want := leaves(decode(t, `{"p":"[\"Mario\"]"}`, true)), []leaf{{"p", true, false, 1}, {"Mario", false, false, 2}}; !reflect.DeepEqual(got, want) {
		t.Errorf("a string that holds a document: %d leaves, or others", len(got))
	}
}

// TestAnyDepthOfBrackets is T-1912: a document is read and rewritten however deep its brackets are, also past the
// depth json.Valid stops at, so that it is never taken for a plain text.
func TestAnyDepthOfBrackets(t *testing.T) {
	const depth = 100_000
	source := strings.Repeat(`[{"a":`, depth) + `"Mario"` + strings.Repeat(`}]`, depth)
	v := decode(t, source, true)
	if n := len(v.Leaves()); n != depth+1 {
		t.Fatalf("%d leaves", n)
	}
	out := rewrite(t, v, at(t, v, "Mario", 0, `a"b`))
	if out != strings.Replace(source, "Mario", `a\"b`, 1) {
		t.Errorf("the innermost leaf: %d bytes, or other bytes", len(out))
	}
}
