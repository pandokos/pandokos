package families

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/test/wire"
)

// Leaves gives every leaf of a JSON text by its path ("messages.0.content"). A string that holds a JSON object or
// array is walked into, under the same path.
func Leaves(t testing.TB, body []byte) map[string]string {
	t.Helper()
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("a body is not JSON (%d bytes)", len(body))
	}
	out := map[string]string{}
	var walk func(path string, v any)
	walk = func(path string, v any) {
		join := func(k string) string { return strings.TrimPrefix(path+"."+k, ".") }
		switch x := v.(type) {
		case map[string]any:
			for k, m := range x {
				walk(join(k), m)
			}
		case []any:
			for i, m := range x {
				walk(join(strconv.Itoa(i)), m)
			}
		case string:
			var doc any
			if wire.IsDocument(x) && json.Unmarshal([]byte(x), &doc) == nil {
				walk(path, doc)
				return
			}
			out[path] = x
		default:
			b, _ := json.Marshal(x)
			out[path] = string(b)
		}
	}
	walk("", v)
	return out
}

// Marked gives for each text of a request a replacement that is told from every value of the body: a mark, or
// for a JSON object or array the same document with a mark for each of its string values.
func Marked(texts []family.Text) []string {
	out, n := make([]string, len(texts)), 0
	mark := func(string) string { n++; return fmt.Sprintf("<MARK_%d>", n) }
	for i, x := range texts {
		if wire.IsDocument(x.Value) {
			out[i] = string(wire.MapStrings([]byte(x.Value), mark))
		} else {
			out[i] = mark(x.Value)
		}
	}
	return out
}

// Classify rewrites every text of a request and compares the two bodies leaf by leaf. protected and kept are the
// paths, written by hand, of the leaves that must change and of those that must not: together they are every leaf
// of the body. Everything that is not a protected string stays byte for byte.
func Classify(t testing.TB, body []byte, req family.Request, protected, kept string) {
	t.Helper()
	got, err := req.Texts()
	if err != nil {
		t.Fatalf("Texts: %v", err)
	}
	after, err := req.WithTexts(Marked(got.Texts))
	if err != nil {
		t.Fatalf("WithTexts: %v", err)
	}
	before, now := Leaves(t, body), Leaves(t, after)
	want := map[string]bool{}
	for _, p := range strings.Fields(protected) {
		want[p] = true
	}
	for _, p := range strings.Fields(kept) {
		if want[p] {
			t.Fatalf("the path %s is in both lists", p)
		}
		want[p] = false
	}
	paths := make([]string, 0, len(before))
	for p := range before {
		paths = append(paths, p)
	}
	for p := range want {
		if _, ok := before[p]; !ok {
			t.Errorf("the list names %s, which the body does not have", p)
		}
	}
	sort.Strings(paths)
	for _, p := range paths {
		must, listed := want[p]
		switch changed := before[p] != now[p]; {
		case !listed:
			t.Errorf("the leaf %s is in no list", p)
		case must && !changed:
			t.Errorf("%s was not protected (%d bytes leave in clear)", p, len(before[p]))
		case !must && changed:
			t.Errorf("%s is structure and was changed", p)
		}
	}
	if len(now) != len(before) {
		t.Errorf("%d leaves after, %d before", len(now), len(before))
	}
	a, x := wire.Segments(body)
	b, y := wire.Segments(after)
	if len(a) != len(b) {
		t.Fatalf("%d strings after, %d before", len(y), len(x))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Errorf("the bytes between the strings changed before string %d", i)
		}
	}
}

// NoLeak says that none of the planted values can leave a request in clear: the body is refused when it is read,
// or a part of it counts as unreadable, or no planted value is in the protected body.
func NoLeak(t testing.TB, a family.Adapter, op family.Operation, body []byte, planted ...string) {
	t.Helper()
	req, err := a.ParseRequest(op, body, nil)
	if err != nil {
		return
	}
	got, err := req.Texts()
	if err != nil || got.Unreadable > 0 {
		return
	}
	after, err := req.WithTexts(Marked(got.Texts))
	if err != nil {
		return
	}
	var decoded strings.Builder
	_, strs := wire.Segments(after)
	for _, raw := range strs {
		var s string
		_ = json.Unmarshal([]byte(raw), &s)
		decoded.WriteString(s + "\n")
	}
	for i, p := range planted {
		if strings.Contains(decoded.String(), p) || strings.Contains(string(after), p) {
			t.Errorf("planted value %d leaves in clear", i)
		}
	}
}

// Operation gives the operation of a family by name.
func Operation(t testing.TB, a family.Adapter, name string) family.Operation {
	t.Helper()
	for _, op := range a.Operations() {
		if op.Name == name {
			return op
		}
	}
	t.Fatalf("no operation %s", name)
	return family.Operation{}
}

// Parse reads a request that must be valid.
func Parse(t testing.TB, a family.Adapter, operation, body string) family.Request {
	t.Helper()
	req, err := a.ParseRequest(Operation(t, a, operation), []byte(body), nil)
	if err != nil {
		t.Fatalf("the body of the test is refused: %v", err)
	}
	return req
}
