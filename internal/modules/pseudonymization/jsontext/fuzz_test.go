package jsontext_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
)

// replaceAll replaces every leaf that is a value, or every leaf, of the view.
func replaceAll(v jsontext.View, keys bool, with func(n int, l jsontext.Leaf) string) []jsontext.Replacement {
	var out []jsontext.Replacement
	leaves := slices.Clone(v.Leaves())
	slices.SortFunc(leaves, func(a, b jsontext.Leaf) int { return a.Start - b.Start })
	at := 0
	for n, l := range leaves {
		if l.Deep || l.Start < at || l.Key && !keys {
			continue
		}
		out = append(out, jsontext.Replacement{Start: l.Start, End: l.End, With: with(n, l)})
		at = l.End
	}
	return out
}

// FuzzDocument is T-1913: a valid document stays valid, at every level, when any leaf is replaced, and after
// values with quotes and new lines are restored. Any text comes back as it is when nothing is replaced.
func FuzzDocument(f *testing.F) {
	for _, s := range []string{
		`{}`, `[]`, `{"a":"Mario"}`, `{"Mario":{"age":4}}`, `[1,-2.5e+3,"",true,null]`, `{"a":1,"a":2}`,
		`{"p":"{\"n\":\"Mario\",\"t\":3331234567}"}`, nest(`["Mario"]`, 3), nest(`["Mario"]`, 5), `{"a":"\ud800"}`,
		`{"a":"\u003cNAME_1\u003e"}`, "  [\"a\\nb\"]  ", `Ciao\nMario`, `{"a":`, "\xff\xfe{", `"`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		// The text as the value of a member: always a document with two leaves at its first level.
		wrapped := `{"k":` + quoted(text) + `}`
		v, err := jsontext.Decode(wrapped, false)
		if err != nil {
			t.Fatalf("a wrapped text of %d bytes: %v", len(text), err)
		}
		if !slices.ContainsFunc(v.Leaves(), func(l jsontext.Leaf) bool { return l.Key && l.Level == 1 && v.Text()[l.Start:l.End] == "k" }) {
			t.Fatal("the key of a wrapped text is not a leaf")
		}
		// A text is read as a document exactly when json.Valid accepts it, seen here as the element of an array.
		member := "[0," + text + "]"
		probe, err := jsontext.Decode(member, false)
		if err != nil {
			t.Fatalf("Decode of %d bytes: %v", len(member), err)
		}
		if got, want := len(probe.Leaves()) > 0, json.Valid([]byte(member)); got != want {
			t.Fatalf("%d bytes read as a document: %v, want %v", len(member), got, want)
		}
		for _, source := range []string{text, wrapped} {
			v, err := jsontext.Decode(source, true)
			if errors.Is(err, jsontext.ErrTooDeep) {
				continue
			}
			if err != nil {
				t.Fatalf("Decode of %d bytes: %v", len(source), err)
			}
			if same, err := v.Rewrite(nil); err != nil || same != source {
				t.Fatalf("with no replacement %d bytes change: %v", len(source), err)
			}
			if !json.Valid([]byte(source)) || !strings.ContainsAny(strings.TrimSpace(source)[:1], "{[") {
				continue
			}
			out, err := v.Rewrite(replaceAll(v, true, func(n int, _ jsontext.Leaf) string { return fmt.Sprintf("<X_%d>", n+1) }))
			if errors.Is(err, jsontext.ErrNotPreserved) {
				continue // the document already had such a token
			}
			if err != nil || !json.Valid([]byte(out)) {
				t.Fatalf("after the change of %d bytes: %v", len(source), err)
			}
			back, err := jsontext.Decode(out, false)
			if err != nil {
				t.Fatalf("Decode of the changed document: %v", err)
			}
			restored, err := back.Rewrite(replaceAll(back, false, func(_ int, _ jsontext.Leaf) string { return "a\"b\\\nc" }))
			if err != nil && !errors.Is(err, jsontext.ErrNotPreserved) {
				t.Fatalf("restoring: %v", err)
			}
			if err == nil && !json.Valid([]byte(restored)) {
				t.Fatalf("after restoring, %d bytes are not a document", len(restored))
			}
		}
	})
}
