package detect

import (
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// similar gives the words of a text that may be a known name word written wrong: the runs of letters, each with its
// marks, that end where a known name does, that touch no place already taken and that the state finds one word for.
// taken are sorted by where they start; the places given are sorted and do not overlap.
func similar(text string, taken [][2]int, state *scope.State) (out [][2]int) {
	next := 0 // the first taken place that does not end before the run
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		start := i
		i += size
		if !unicode.IsLetter(r) {
			continue
		}
		for i < len(text) {
			r, size = utf8.DecodeRuneInString(text[i:])
			if !unicode.IsLetter(r) && !unicode.Is(unicode.Mn, r) || !canon.Joined(text, i, true) {
				break
			}
			i += size
		}
		for next < len(taken) && taken[next][1] <= start {
			next++
		}
		if next < len(taken) && taken[next][0] < i || canon.Joined(text, start, true) || canon.Joined(text, i, true) {
			continue
		}
		if _, ok := state.Similar(text[start:i]); ok {
			out = append(out, [2]int{start, i})
		}
	}
	return out
}
