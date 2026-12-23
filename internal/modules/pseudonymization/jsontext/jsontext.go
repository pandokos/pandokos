package jsontext

import (
	"errors"
	"slices"
	"sort"
	"strings"
)

// The errors of a view.
var (
	ErrTooDeep      = errors.New("jsontext: a document is too deep")
	ErrNotPreserved = errors.New("jsontext: the document would not stay as it is")
)

// maxLevels is how many documents, each in a string of the one above, are decoded.
const maxLevels = 4

// Leaf is a leaf of a document, as offsets in the view.
type Leaf struct {
	Start, End int
	Key        bool // a key of an object
	Number     bool // a number: replaced whole or not at all, and then written as a string
	Level      int  // 1: a leaf of the document; 2 and up: of a document in a string
	Deep       bool // a string at the last level that holds a document, not decoded further
}

// View is the decoded text of a source: for each of its bytes it knows where in the source the byte came from.
type View struct {
	source string
	text   layer
	leaves []Leaf
	quotes [][2]int  // for each leaf that is a string, where in the source it starts and ends, quotes included
	doc    *document // nil for a text that is no document
}

// document is what a rewriting must keep of a document.
type document struct {
	keys   []int    // the distinct keys of each object, in the order the objects end
	nested []nested // the documents in its strings, in order
}

type nested struct {
	at  int // which of the strings and numbers of the document above holds it
	doc *document
}

// Decode decodes a text. A text that, trimmed, is an object or an array is a document, and so is such a string
// inside one, to four levels. With strict a document found deeper is ErrTooDeep; without, the string that holds
// it stays one leaf, marked Deep. In a text that is no document the escapes of JSON are decoded once.
func Decode(text string, strict bool) (View, error) {
	v := View{source: text}
	src := sourceLayer(text)
	tokens, ok := parse(text)
	if !ok {
		v.text = unescaped(src, 0, len(text), false)
		return v, nil
	}
	d := decoder{view: &v, strict: strict}
	doc, err := d.document(src, tokens, 1)
	if err != nil {
		return View{}, err
	}
	v.doc, v.text = doc, d.out.layer()
	return v, nil
}

// Text is the decoded text.
func (v View) Text() string { return v.text.s }

// Leaves are the leaves of a document, in order; a text that is no document has none. The caller does not change
// them.
func (v View) Leaves() []Leaf { return v.leaves }

// Clip cuts a span at the edges of the leaves it touches: what lies between two leaves is left out, and a number
// that is touched is taken whole. In a text that is no document the span stays as it is.
func (v View) Clip(start, end int) [][2]int {
	if start >= end {
		return nil
	}
	if v.doc == nil {
		return [][2]int{{start, end}}
	}
	var out [][2]int
	first := sort.Search(len(v.leaves), func(i int) bool { return v.leaves[i].End > start })
	for _, l := range v.leaves[first:] {
		if l.Start >= end {
			break
		}
		from, to := max(start, l.Start), min(end, l.End)
		if l.Number {
			from, to = l.Start, l.End
		}
		if from < to {
			out = append(out, [2]int{from, to})
		}
	}
	return out
}

// decoder walks a document and the documents in its strings, and writes the view.
type decoder struct {
	view   *View
	out    builder
	strict bool
}

// document writes one document, whose tokens are given, and records its leaves.
func (d *decoder) document(in layer, tokens []token, level int) (*document, error) {
	doc := &document{}
	var objects []map[string]struct{}
	written, scalar := 0, 0
	for _, t := range tokens {
		switch t.kind {
		case objectStart:
			objects = append(objects, map[string]struct{}{})
			continue
		case objectEnd:
			doc.keys = append(doc.keys, len(objects[len(objects)-1]))
			objects = objects[:len(objects)-1]
			continue
		case number:
			d.out.copy(in, written, t.start)
			d.leaf(in, t.start, t.end, Leaf{Number: true, Level: level}, [2]int{})
			written = t.end
		default:
			d.out.copy(in, written, t.start+1)
			if t.kind == key {
				objects[len(objects)-1][keyName(in, t)] = struct{}{}
			}
			child, err := d.str(in, t, Leaf{Key: t.kind == key, Level: level})
			if err != nil {
				return nil, err
			}
			if child != nil {
				doc.nested = append(doc.nested, nested{at: scalar, doc: child})
			}
			written = t.end - 1
		}
		scalar++
	}
	d.out.copy(in, written, len(in.s))
	return doc, nil
}

// keyName is what tells a key from the others of its object. Lone surrogates, which the view keeps as written,
// are told from the same characters written as text.
func keyName(in layer, t token) string {
	written := in.s[t.start+1 : t.end-1]
	if strings.IndexByte(written, '\\') < 0 {
		return written
	}
	exact := unescaped(sourceLayer(written), 0, len(written), true)
	return exact.s
}

// str writes the content of the string t: a document one level down, which it returns, or a leaf.
func (d *decoder) str(in layer, t token, leaf Leaf) (*document, error) {
	content, from, to := in, t.start+1, t.end-1
	if strings.IndexByte(in.s[from:to], '\\') >= 0 {
		content = unescaped(in, from, to, false)
		from, to = 0, len(content.s)
	}
	if tokens, ok := parse(content.s[from:to]); ok {
		if leaf.Level < maxLevels {
			var b builder
			b.copy(content, from, to)
			return d.document(b.layer(), tokens, leaf.Level+1)
		}
		if d.strict {
			return nil, ErrTooDeep
		}
		leaf.Deep = true
	}
	d.leaf(content, from, to, leaf, [2]int{in.start(t.start), in.end(t.end - 1)})
	return nil, nil
}

func (d *decoder) leaf(in layer, from, to int, l Leaf, quotes [2]int) {
	l.Start = d.out.len()
	d.out.copy(in, from, to)
	l.End = d.out.len()
	d.view.leaves = append(d.view.leaves, l)
	d.view.quotes = append(d.view.quotes, quotes)
}

// Replacement replaces a part of a view. In a document the part is inside one leaf.
type Replacement struct {
	Start, End int
	With       string
	AsNumber   bool // a number to be written bare, when the part is the whole content of a string that is a value
}

// Rewrite writes the source with the replacements: With is escaped once for each level of the leaf it goes into,
// and everything outside the replaced parts stays byte for byte. It returns ErrNotPreserved when a document would
// not be valid any more or an object would not have as many distinct keys, and for replacements that overlap,
// cross the edges of a leaf or take a part of a number.
func (v View) Rewrite(r []Replacement) (string, error) {
	if len(r) == 0 {
		return v.source, nil
	}
	r = slices.Clone(r)
	slices.SortStableFunc(r, func(a, b Replacement) int {
		if a.Start != b.Start {
			return a.Start - b.Start
		}
		return a.End - b.End
	})
	var out strings.Builder
	written := 0
	for _, one := range r {
		from, to, with, err := v.edit(one)
		if err != nil || from < written {
			return "", ErrNotPreserved
		}
		out.WriteString(v.source[written:from])
		out.WriteString(with)
		written = to
	}
	out.WriteString(v.source[written:])
	result := out.String()
	if v.doc != nil {
		after, err := Decode(result, false)
		if err != nil || !kept(v.doc, after.doc) {
			return "", ErrNotPreserved
		}
	}
	return result, nil
}

// edit is the change of the source that one replacement makes.
func (v View) edit(r Replacement) (from, to int, with string, err error) {
	if r.Start < 0 || r.End < r.Start || r.End > len(v.text.s) {
		return 0, 0, "", ErrNotPreserved
	}
	if r.Start < r.End {
		from, to = v.text.start(r.Start), v.text.end(r.End-1)
	} else {
		from = len(v.source)
		if r.Start < len(v.text.s) {
			from = v.text.start(r.Start)
		}
		to = from
	}
	if v.doc == nil {
		return from, to, r.With, nil
	}
	i := sort.Search(len(v.leaves), func(i int) bool { return v.leaves[i].Start > r.Start }) - 1
	if i < 0 || r.End > v.leaves[i].End {
		return 0, 0, "", ErrNotPreserved
	}
	l := v.leaves[i]
	whole := r.Start == l.Start && r.End == l.End
	bare := r.AsNumber && whole && !l.Key && isNumber(r.With)
	switch {
	case l.Number && !whole:
		return 0, 0, "", ErrNotPreserved
	case l.Number && bare:
		return from, to, r.With, nil
	case l.Number:
		return from, to, escaped(`"`+escaped(r.With, 1)+`"`, l.Level-1), nil
	case bare:
		return v.quotes[i][0], v.quotes[i][1], r.With, nil
	}
	return from, to, escaped(r.With, l.Level), nil
}

// kept says whether every document that was there is still one, with as many distinct keys in each object.
func kept(before, after *document) bool {
	if after == nil || !slices.Equal(before.keys, after.keys) {
		return false
	}
	rest := after.nested
	for _, n := range before.nested {
		for len(rest) > 0 && rest[0].at < n.at {
			rest = rest[1:]
		}
		if len(rest) == 0 || rest[0].at != n.at || !kept(n.doc, rest[0].doc) {
			return false
		}
	}
	return true
}
