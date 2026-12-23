package scope

// Similar words: a new name word that is one slip from a single word of the scope takes its token. The rule is all
// here; the rest of the package calls similarTo and remembers, and empties, the index of the state.

import (
	"slices"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

const (
	minSimilarLetters = 5
	// maxSimilarRunes bounds the words that are indexed, and so the memory of the index. A new word is shorter than
	// this, so that every word one slip from it is in the index.
	maxSimilarRunes = 40
)

// slipIndex finds the words one slip from a word: each is under itself and under each way of leaving one rune out,
// and two words one slip apart share one of these.
type slipIndex struct{ words map[string][]slipWord }

type slipWord struct {
	key    string
	number int
}

func variants(key string, each func(string)) {
	each(key)
	for i := 0; i < len(key); {
		_, size := utf8.DecodeRuneInString(key[i:])
		each(key[:i] + key[i+size:])
		i += size
	}
}

func (x *slipIndex) add(key string, number int) {
	if utf8.RuneCountInString(key) > maxSimilarRunes {
		return
	}
	if x.words == nil {
		x.words = map[string][]slipWord{}
	}
	variants(key, func(v string) { x.words[v] = append(x.words[v], slipWord{key, number}) })
}

// near adds to found the numbers of the words one slip from key, and stops at two.
func (x *slipIndex) near(key string, found []int) []int {
	variants(key, func(v string) {
		for _, w := range x.words[v] {
			if len(found) > 1 {
				return
			}
			if !slices.Contains(found, w.number) && oneSlip(key, w.key) {
				found = append(found, w.number)
			}
		}
	})
	return found
}

// oneSlip reports whether one letter changed, added or missing, or two neighbours exchanged, make b of a.
func oneSlip(a, b string) bool {
	x, y := []rune(a), []rune(b)
	if a == b || len(x)-len(y) > 1 || len(y)-len(x) > 1 {
		return false
	}
	i := 0
	for i < len(x) && i < len(y) && x[i] == y[i] {
		i++
	}
	switch {
	case len(x) > len(y):
		return slices.Equal(x[i+1:], y[i:])
	case len(y) > len(x):
		return slices.Equal(x[i:], y[i+1:])
	case slices.Equal(x[i+1:], y[i+1:]):
		return true
	}
	return i+1 < len(x) && x[i] == y[i+1] && x[i+1] == y[i] && slices.Equal(x[i+2:], y[i+2:])
}

func letters(s string) (n int) {
	for _, r := range s {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return n
}

// similarTo gives the number of the word a new name word is taken for, 0 for none. The new word is in no list, is
// no ordinary word and has five letters or more; exactly one name word of the scope is one slip from it, and that
// one is declared or in the lists and is not itself taken for another.
func (d *draft) similarTo(key string) int {
	o := d.s.Options
	list := listKey(key)
	if !o.SimilarWords || o.Restore == canon.Exact || letters(key) < minSimilarLetters ||
		utf8.RuneCountInString(key) >= maxSimilarRunes || d.s.Lists.Known(list) || d.s.Lists.Common(list) {
		return 0
	}
	if d.s.slips == nil {
		d.s.slips = &slipIndex{}
		for ref, e := range d.s.entries {
			if ref.Kind == canon.Name {
				d.s.slips.add(e.key, ref.Number)
			}
		}
	}
	found := d.slips.near(key, d.s.slips.near(key, nil))
	if len(found) != 1 {
		return 0
	}
	ref := Ref{Kind: canon.Name, Number: found[0]}
	var target string
	declared := false
	if i, ok := d.added[ref]; ok {
		target = d.plan.Entries[i].Key
	} else if e := d.s.entries[ref]; e != nil {
		target, declared = e.key, e.declared > 0
	}
	if d.aliasOf(ref) != 0 || !declared && !d.s.Lists.Known(listKey(target)) {
		return 0
	}
	return found[0]
}
