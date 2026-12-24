package jsontext

// A backslash in a text that is no document, or in a string of one once decoded, may start an escape or be what it
// looks like. These are the two readings, and the way from the bytes of one to those of the other.

import (
	"cmp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Reading reads s with its escapes decoded once, whatever it holds: it is not looked at as a document.
func Reading(s string) View { return View{source: s, text: unescaped(layer{s: s}, 0, len(s), nil)} }

// Literal reads s as it is written.
func Literal(s string) View { return View{source: s, text: layer{s: s}} }

// LetterEscapes are the places of s, in order, of the backslash of each escape \b, \f, \n, \r and \t that stands
// directly before a letter: decoded, such an escape takes what may be the first letter of a word.
func LetterEscapes(s string) (out []int) {
	escapes(s, false, func(i, n int, _ string) {
		if n != 2 || strings.IndexByte("bfnrt", s[i+1]) < 0 {
			return
		}
		if r, _ := utf8.DecodeRuneInString(s[i+n:]); unicode.IsLetter(r) {
			out = append(out, i)
		}
	})
	return out
}

// Source is the text as it arrived.
func (v View) Source() string { return v.source }

// Plain reports whether the text is no document.
func (v View) Plain() bool { return v.doc == nil }

// Place gives where in the source the bytes of the view from start to end came from; start is less than end.
func (v View) Place(start, end int) (from, to int) { return v.text.start(start), v.text.end(end - 1) }

// Cover gives the bytes of the view that came from the bytes of the source from from to to, with those of an escape
// that is touched.
func (v View) Cover(from, to int) (start, end int) {
	start = sort.Search(len(v.text.s), func(i int) bool { return v.text.end(i) > from })
	end = sort.Search(len(v.text.s), func(i int) bool { return v.text.start(i) >= to })
	return start, end
}

// Keeping is the view of a text that is no document with the escapes that touch one of these spans of the source
// left as written, so that each span can be replaced as it stands. A document is given back as it is.
func (v View) Keeping(spans [][2]int) View {
	if v.doc != nil || len(spans) == 0 {
		return v
	}
	sorted := slices.Clone(spans)
	slices.SortFunc(sorted, func(a, b [2]int) int { return cmp.Compare(a[0], b[0]) })
	apart := sorted[:1]
	for _, s := range sorted[1:] {
		if last := &apart[len(apart)-1]; s[0] <= last[1] {
			last[1] = max(last[1], s[1])
			continue
		}
		apart = append(apart, s)
	}
	v.text = unescaped(layer{s: v.source}, 0, len(v.source), apart)
	return v
}
