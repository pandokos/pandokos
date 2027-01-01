package scope

// Similar words: a name word one slip from a single word of the scope may be that word written wrong. Which words of
// a text are asked about, and what the recognizer then says of them, is decided outside this package.

import (
	"slices"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

const (
	minSimilarLetters = 5
	// maxSimilarRunes bounds the words that are indexed, and so the memory of the index. A word that is looked for is
	// shorter than this, so that every word one slip from it is in the index.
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

// near gives the numbers of the words one slip from key, and stops at two.
func (x *slipIndex) near(key string) (found []int) {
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

// Similar gives the number of the one stored name word that is one slip from word, and whether there is one. There is
// none when the scope has similar words off or keeps its values exact, when word is not of 5 to 39 letters or is
// itself a stored word, and when the one word found is taken for another.
func (s *State) Similar(word string) (number int, ok bool) {
	if !s.Options.SimilarWords || s.Options.Restore == canon.Exact {
		return 0, false
	}
	key := canon.Form(word)
	if letters(key) < minSimilarLetters || utf8.RuneCountInString(key) >= maxSimilarRunes {
		return 0, false
	}
	if _, known := s.index[identity{kind: KindName, key: key}]; known {
		return 0, false
	}
	if s.slips == nil {
		s.slips = &slipIndex{}
		for ref, e := range s.entries {
			if ref.Kind != KindName {
				continue
			}
			// A word taken for another counts as that one; a link to a word the scope no longer has is no link.
			number := ref.Number
			if s.entries[Ref{Kind: KindName, Number: e.aliasOf}] != nil {
				number = e.aliasOf
			}
			s.slips.add(e.key, number)
		}
	}
	found := s.slips.near(key)
	// It is the word itself that is one slip away, not only one taken for it.
	if len(found) != 1 || !oneSlip(key, s.entries[Ref{Kind: KindName, Number: found[0]}].key) {
		return 0, false
	}
	return found[0], true
}
