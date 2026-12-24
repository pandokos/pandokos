package detect

// What the allow list leaves in clear (sprint 16.3 design §6.11). It is applied to what the stages found, before
// the bytes are given out: a value that it leaves takes none, so that a value that only overlaps it is replaced
// whole.

import (
	"cmp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// occurrences are the places of a view where an allow value stands.
type occurrences [][2]int

// index sorts the occurrences and makes each end the furthest of those that start no later, which is all that
// inside needs.
func (o occurrences) index() {
	slices.SortFunc(o, func(a, b [2]int) int { return cmp.Compare(a[0], b[0]) })
	for i := 1; i < len(o); i++ {
		o[i][1] = max(o[i][1], o[i-1][1])
	}
}

// inside reports whether the part from start to end lies wholly inside one occurrence.
func (o occurrences) inside(start, end int) bool {
	after := sort.Search(len(o), func(i int) bool { return o[i][0] > start })
	return after > 0 && o[after-1][1] >= end
}

// allowKeys are the keys by which a value of one of the six structured kinds is left, in every writing.
func allowKeys(values []string) map[canon.Kind]map[string]bool {
	if len(values) == 0 {
		return nil
	}
	out := map[canon.Kind]map[string]bool{}
	for _, kind := range []canon.Kind{canon.Email, canon.Phone, canon.TaxCode, canon.IBAN, canon.Card, canon.VAT} {
		out[kind] = map[string]bool{}
		for _, v := range values {
			if key, ok := structuredKey(kind, v); ok {
				out[kind][key] = true
			}
		}
	}
	return out
}

// structuredKey is the key of a written value of a kind. The key of a phone keeps the digits alone, so what holds
// letters, or digits of another script, has none: they would be left with it.
func structuredKey(kind canon.Kind, written string) (string, bool) {
	other := func(r rune) bool { return unicode.IsLetter(r) || r > unicode.MaxASCII && unicode.IsDigit(r) }
	if kind == canon.Phone && strings.ContainsFunc(written, other) {
		return "", false
	}
	key := canon.Key(kind, canon.Normalized, written)
	return key, key != ""
}

// nameWords are the pieces of the lists that are name words, in the order of the text.
func nameWords(lists [][]piece) (words []piece) {
	for _, list := range lists {
		for _, p := range list {
			if p.kind == canon.Name {
				words = append(words, p)
			}
		}
	}
	slices.SortFunc(words, func(a, b piece) int { return cmp.Compare(a.start, b.start) })
	return words
}

// permit takes out of the lists the values that the allow list leaves, and gives them, each with the pieces that
// found it: the words of a run of name words one space apart are one value, left only when the whole run is inside
// an occurrence. words are the name words that every stage found, those inside a longer finding too: they count for
// the runs. A part of a value is never left. A name, an address and a labelled value are left by their place alone.
func (f *finding) permit(lists [][]piece, words []piece, allowed occurrences,
	keys map[canon.Kind]map[string]bool) []value {
	var out []value
	left := map[[2]int]bool{} // the name words whose run is left
	for i := 0; i < len(words); {
		j, end := i+1, words[i].end
		for j < len(words) && (words[j].start <= end || f.text[end:words[j].start] == " ") {
			end = max(end, words[j].end)
			j++
		}
		if run := words[i:j]; allowed.inside(run[0].start, end) {
			out = append(out, value{start: run[0].start, end: end, pieces: run})
			for _, p := range run {
				left[[2]int{p.start, p.end}] = true
			}
		}
		i = j
	}
	for n, list := range lists {
		lists[n] = slices.DeleteFunc(list, func(p piece) bool {
			switch {
			case p.part:
				return false
			case p.kind == canon.Name:
				return left[[2]int{p.start, p.end}]
			case !allowed.inside(p.start, p.end):
				key, ok := structuredKey(p.kind, f.text[p.start:p.end])
				if !ok || !keys[p.kind][key] {
					return false
				}
			}
			out = append(out, value{start: p.start, end: p.end, pieces: []piece{p}})
			return true
		})
	}
	return out
}

// value is a value that the allow list leaves.
type value struct {
	start, end int
	pieces     []piece
}

// count says how many values were left in clear, those that overlap as one. A value of which another finding took a
// byte was not left.
func (f *finding) count(values []value) (n int) {
	slices.SortFunc(values, func(a, b value) int { return cmp.Compare(a.start, b.start) })
	free := func(v value) bool {
		return !slices.ContainsFunc(v.pieces, func(p piece) bool { return slices.Contains(f.taken[p.start:p.end], true) })
	}
	end, counted := 0, false
	for _, v := range values {
		if v.start >= end {
			counted = false
		}
		end = max(end, v.end)
		if !counted && free(v) {
			n, counted = n+1, true
		}
	}
	return n
}
