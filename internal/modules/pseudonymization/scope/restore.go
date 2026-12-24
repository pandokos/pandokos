package scope

import (
	"strings"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// refOf is what a word of a token names, whatever scope holds it.
func refOf(w token.Word) Ref {
	if kind, ok := token.Reserved(w.Label); ok {
		return Ref{Kind: canon.Kind(kind), Number: w.Number}
	}
	return Ref{Kind: canon.Other, Label: w.Label, Number: w.Number}
}

// refsOfToken reads a text that is one token with words, and gives what they name.
func refsOfToken(written string) ([]Ref, bool) {
	spans := token.Scan(written, func(string) bool { return false })
	if len(spans) != 1 || spans[0].Start != 0 || spans[0].End != len(written) || len(spans[0].Token.Words) == 0 {
		return nil, false
	}
	var refs []Ref
	for _, w := range spans[0].Token.Words {
		refs = append(refs, refOf(w))
	}
	return refs, true
}

// scan calls each with the tokens and near misses of a view. In a document they are looked for leaf by leaf; deep
// says that the leaf holds a document that was not decoded.
func scan(v jsontext.View, near func(string) bool, each func(s token.Span, written string, deep bool)) {
	text := v.Text()
	region := func(start, end int, deep bool) {
		part := text[start:end]
		if deep {
			// A token there may still be written with the escapes of the documents it is inside. It is only
			// listed, never replaced, so its place in the view is not needed.
			part = jsontext.Unescape(part)
		}
		for _, s := range token.Scan(part, near) {
			written := part[s.Start:s.End]
			s.Start, s.End = start+s.Start, start+s.End
			each(s, written, deep)
		}
	}
	leaves := v.Leaves()
	if len(leaves) == 0 {
		region(0, len(text), false)
		return
	}
	for _, l := range leaves {
		region(l.Start, l.End, l.Deep)
	}
}

// lists collects the tokens of a report: each once in its list, a bounded number of them.
type lists map[[2]string]bool

func (l lists) add(name string, list *[]string, written string) {
	if key := [2]string{name, written}; !l[key] && len(*list) < maxListed {
		l[key] = true
		*list = append(*list, written)
	}
}

// Refs gives what the tokens of the views name.
func Refs(views []jsontext.View, near func(string) bool) (refs []Ref, rep RestoreReport) {
	seen := map[Ref]bool{}
	listed := lists{}
	for _, v := range views {
		scan(v, near, func(s token.Span, written string, deep bool) {
			switch {
			case deep:
				if !s.Near {
					listed.add("nested", &rep.Nested, written)
				}
			case s.Near:
				listed.add("near", &rep.Near, written)
			case len(s.Token.Words) == 0:
				listed.add("incomplete", &rep.Incomplete, written)
			default:
				for _, w := range s.Token.Words {
					if ref := refOf(w); !seen[ref] {
						seen[ref] = true
						refs = append(refs, ref)
					}
				}
			}
		})
	}
	return refs, rep
}

// Restore gives the replacements that put the values back. A token with a word that is not shown stays as written.
func Restore(views []jsontext.View, shown map[Ref]Shown, near func(string) bool) (repl [][]jsontext.Replacement, rep RestoreReport) {
	_, rep = Refs(views, near)
	listed := lists{}
	repl = make([][]jsontext.Replacement, len(views))
	for i, v := range views {
		scan(v, near, func(s token.Span, written string, deep bool) {
			if deep || s.Near || len(s.Token.Words) == 0 {
				return
			}
			values := make([]string, len(s.Token.Words))
			asNumber := false
			for j, w := range s.Token.Words {
				value, ok := shown[refOf(w)]
				if !ok {
					listed.add("unknown", &rep.Unknown, written)
					return
				}
				values[j], asNumber = value.Text, value.AsNumber && s.Token.Person == 0 && len(s.Token.Words) == 1
			}
			rep.Restored++
			repl[i] = append(repl[i], jsontext.Replacement{Start: s.Start, End: s.End, With: strings.Join(values, " "), AsNumber: asNumber})
		})
	}
	return repl, rep
}

// RefOf is what a word of a token names, whatever scope holds it.
func RefOf(w token.Word) Ref { return refOf(w) }
