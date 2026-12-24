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
	src := layer{s: text}
	scalars, objects, ok := parse(text, nil)
	if !ok {
		v.text = unescaped(src, 0, len(text), nil)
		return v, nil
	}
	w := walker{view: &v, strict: strict}
	w.out.s.Grow(len(text))
	v.doc = w.document(src, scalars, objects, 1)
	if w.err != nil {
		return View{}, w.err
	}
	v.text = w.out.layer()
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

// walker walks a document and the documents in its strings. With a view it writes it and records its leaves;
// without, it only finds what a rewriting must keep, and keeps no track of the source.
type walker struct {
	view    *View
	out     builder
	strict  bool
	keys    []string    // the keys of the objects that are open
	objects []int       // where in keys each open object starts
	emit    func(token) // the token method, made once for every document
	walk                // the document being walked
	err     error
}

// walk is how far the walking of one document is.
type walk struct {
	in              layer
	doc             *document
	written, scalar int
	level           int
}

// document walks a document that has so many strings and numbers, and so many objects.
func (w *walker) document(in layer, scalars, objects, level int) *document {
	above := w.walk
	doc := &document{keys: make([]int, 0, objects)}
	w.walk = walk{in: in, doc: doc, level: level}
	if w.view != nil {
		w.view.leaves = slices.Grow(w.view.leaves, scalars)
	}
	if w.emit == nil {
		w.emit = w.token
	}
	parse(in.s, w.emit)
	w.copy(len(in.s))
	w.walk = above
	return doc
}

// copy writes the document up to to, when there is a view.
func (w *walker) copy(to int) {
	if w.view != nil {
		w.out.copy(w.in, w.written, to)
		w.written = to
	}
}

func (w *walker) token(t token) {
	if w.err != nil {
		return
	}
	switch t.kind {
	case objectStart:
		w.objects = append(w.objects, len(w.keys))
		return
	case objectEnd:
		from := w.objects[len(w.objects)-1]
		w.objects = w.objects[:len(w.objects)-1]
		slices.Sort(w.keys[from:])
		w.doc.keys = append(w.doc.keys, len(slices.Compact(w.keys[from:])))
		w.keys = w.keys[:from]
		return
	case number:
		w.copy(t.start)
		w.leaf(w.in, t.start, t.end, Leaf{Number: true, Level: w.level})
		w.written = t.end
	default:
		w.copy(t.start + 1)
		w.str(t)
		w.written = t.end - 1
	}
	w.scalar++
}

// str walks the content of the string t: a document one level down, or a leaf.
func (w *walker) str(t token) {
	content, from, to := w.in, t.start+1, t.end-1
	written := w.in.s[from:to]
	if strings.IndexByte(written, '\\') >= 0 {
		if w.view != nil {
			content = unescaped(w.in, from, to, nil)
		} else {
			content = layer{s: plain(written, false)}
		}
		from, to = 0, len(content.s)
	}
	if t.kind == key {
		name := content.s[from:to]
		// Lone surrogates, which the view keeps as written, are told from the same characters written as text.
		if strings.Contains(written, `\u`) {
			name = plain(written, true)
		}
		w.keys = append(w.keys, name)
	}
	leaf := Leaf{Key: t.kind == key, Level: w.level}
	if scalars, objects, ok := parse(content.s[from:to], nil); ok {
		if w.level < maxLevels {
			if child := w.document(content.sub(from, to), scalars, objects, w.level+1); w.err == nil {
				w.doc.nested = append(w.doc.nested, nested{at: w.scalar, doc: child})
			}
			return
		}
		if w.strict {
			w.err = ErrTooDeep
			return
		}
		leaf.Deep = true
	}
	w.leaf(content, from, to, leaf)
}

func (w *walker) leaf(in layer, from, to int, l Leaf) {
	if w.view == nil {
		return
	}
	l.Start = w.out.len()
	w.out.copy(in, from, to)
	l.End = w.out.len()
	w.view.leaves = append(w.view.leaves, l)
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
	byPlace := func(a, b Replacement) int {
		if a.Start != b.Start {
			return a.Start - b.Start
		}
		return a.End - b.End
	}
	if !slices.IsSortedFunc(r, byPlace) {
		r = slices.Clone(r)
		slices.SortStableFunc(r, byPlace)
	}
	size := len(v.source)
	for _, one := range r {
		size += len(one.With) + len(`""`)
	}
	var out strings.Builder
	out.Grow(size)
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
	if v.doc != nil && !kept(v.doc, shape(result)) {
		return "", ErrNotPreserved
	}
	return result, nil
}

// shape is what a rewriting must keep of text, nil when it is no document.
func shape(text string) *document {
	scalars, objects, ok := parse(text, nil)
	if !ok {
		return nil
	}
	var w walker
	return w.document(layer{s: text}, scalars, objects, 1)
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
		// The quotes of the string are beside its content in the view.
		return v.text.start(l.Start - 1), v.text.end(l.End), r.With, nil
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

// TextError is the error of one of several texts.
type TextError struct {
	Text int // the position of the text
	Err  error
}

func (e *TextError) Error() string { return e.Err.Error() }

// Unwrap gives what was wrong with the text.
func (e *TextError) Unwrap() error { return e.Err }

// RewriteAll puts into each view its replacements. An error is a *TextError.
func RewriteAll(views []View, repl [][]Replacement) ([]string, error) {
	out := make([]string, len(views))
	for i, v := range views {
		t, err := v.Rewrite(repl[i])
		if err != nil {
			return nil, &TextError{Text: i, Err: err}
		}
		out[i] = t
	}
	return out, nil
}
