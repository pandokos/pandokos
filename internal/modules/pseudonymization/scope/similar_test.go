package scope_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// wordsOf is a state that stores these name words, numbered from 1, each under its lower case.
func wordsOf(words ...string) *scope.State {
	s := &scope.State{Options: scope.Options{Restore: canon.Normalized, SimilarWords: true}}
	var p scope.Plan
	for i, w := range words {
		p.Entries = append(p.Entries, scope.NewEntry{Kind: scope.KindName, Number: i + 1, Key: canon.Form(w), Shown: w})
	}
	s.Apply(p)
	return s
}

// oneLike checks that Similar gives the word of this number, or none for 0.
func oneLike(t *testing.T, s *scope.State, word string, want int) {
	t.Helper()
	if number, ok := s.Similar(word); number != want || ok != (want != 0) {
		t.Errorf("Similar(%q) = %d %v, want %d", word, number, ok, want)
	}
}

// TestSimilarSlip is T-2788: one letter changed, added or missing, or two neighbours exchanged.
func TestSimilarSlip(t *testing.T) {
	s := wordsOf("Giovanni", "Chiara", "Nicol\u00f2")
	for _, w := range []string{"Giovanno", "Giovannni", "Giovani", "Giovnani", "iovanni", "GIOVANI"} {
		oneLike(t, s, w, 1)
	}
	oneLike(t, s, "Chiarra", 2)
	oneLike(t, s, "Nicol\u00f3", 3)
	oneLike(t, s, "Nicoo\u0300", 3) // written with the accent apart
	// Two slips, a letter exchanged with one that is not its neighbour, and the word itself.
	for _, w := range []string{"Giovno", "Gnovaini", "Giovanni", "giovanni", "Nicolo\u0300"} {
		oneLike(t, s, w, 0)
	}
}

// TestSimilarOne is T-2788: exactly one stored name word is one slip away.
func TestSimilarOne(t *testing.T) {
	s := wordsOf("Marino", "Martino")
	oneLike(t, s, "Maarino", 1)
	oneLike(t, s, "Martin\u00f2", 2)
	oneLike(t, s, "Marrino", 0) // one slip from both
	// A value that is no name word is not a word to be taken for.
	s.Apply(scope.Plan{Entries: []scope.NewEntry{{Kind: scope.KindPlace, Number: 1, Key: "ferrara", Shown: "Ferrara"}}})
	oneLike(t, s, "Ferara", 0)
	oneLike(t, wordsOf(), "Marrino", 0)
	oneLike(t, &scope.State{Options: scope.Options{SimilarWords: true}}, "Marrino", 0)
}

// TestSimilarLength is T-2788: words of 5 to 39 letters.
func TestSimilarLength(t *testing.T) {
	long := strings.Repeat("ab", 20) // 40 letters
	s := wordsOf("Carlo", long)
	oneLike(t, s, "Carlos", 1)
	oneLike(t, s, "Carl", 0)
	oneLike(t, s, "Crlo", 0)
	oneLike(t, s, long[1:], 2) // 39
	oneLike(t, s, long+"a", 0)
	oneLike(t, s, "b"+long[1:], 0)            // 40
	oneLike(t, wordsOf("Ann'as"), "Ann'a", 0) // four letters
}

// TestSimilarScope is T-2788: a scope with similar words on that keeps its values normalized.
func TestSimilarScope(t *testing.T) {
	for _, o := range []scope.Options{
		{Restore: canon.Normalized}, {Restore: canon.Exact, SimilarWords: true}, {Restore: canon.Exact},
	} {
		s := wordsOf("Giovanni")
		s.Options = o
		oneLike(t, s, "Giovani", 0)
	}
}

// TestSimilarLinks is the stored half of T-2789: a word that a link takes for another is known, and no word is taken
// for it; a link that ends gives it back.
func TestSimilarLinks(t *testing.T) {
	s := wordsOf("Giovanni")
	s.Apply(scope.Plan{Entries: []scope.NewEntry{{Kind: scope.KindName, Number: 2, AliasOf: 1, Key: "giovani", Shown: "Giovani"}}})
	oneLike(t, s, "Giovani", 0) // stored
	oneLike(t, s, "Giovan", 0)  // one slip from the linked word alone
	oneLike(t, s, "Giovanno", 1)
	oneLike(t, s, "Giovanii", 1) // one slip from the word and from the linked one, which is the same entry
	s.Apply(scope.Plan{Cleared: []int{2}})
	oneLike(t, s, "Giovan", 2)
	oneLike(t, s, "Giovanii", 0) // two words now
	// A link to a word the scope no longer has is no link.
	s = wordsOf("Giovanni")
	s.Apply(scope.Plan{Entries: []scope.NewEntry{{Kind: scope.KindName, Number: 2, AliasOf: 9, Key: "filippa", Shown: "Filippa"}}})
	oneLike(t, s, "Filipa", 2)
}

// TestSimilarIndex: the words that come and go after the index was asked are seen.
func TestSimilarIndex(t *testing.T) {
	s := wordsOf("Giovanni")
	oneLike(t, s, "Chiarra", 0)
	s.Apply(scope.Plan{Entries: []scope.NewEntry{{Kind: scope.KindName, Number: 2, Key: "chiara", Shown: "Chiara"}}})
	oneLike(t, s, "Chiarra", 2)
	s.Apply(scope.Plan{Deleted: scope.Deleted{Entries: []scope.Ref{{Kind: scope.KindName, Number: 2}}}})
	oneLike(t, s, "Chiarra", 0)
}
