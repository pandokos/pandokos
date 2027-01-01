package detect

import (
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// TestSimilarPlaces is T-2788, the third condition: a whole run of letters that no place already found touches.
func TestSimilarPlaces(t *testing.T) {
	state := &scope.State{Options: scope.Options{Restore: canon.Normalized, SimilarWords: true}}
	var p scope.Plan
	for i, w := range []string{"giovanni", "chiara", "marino", "martino"} {
		p.Entries = append(p.Entries, scope.NewEntry{Kind: scope.KindName, Number: i + 1, Key: w, Shown: w})
	}
	state.Apply(p)
	// at gives the place of the first sub of the text.
	at := func(text, sub string) [2]int {
		i := strings.Index(text, sub)
		return [2]int{i, i + len(sub)}
	}
	for name, x := range map[string]struct {
		text  string
		taken []string
		want  []string
	}{
		"words":                   {text: "Giovani e Chiarra, ciao", want: []string{"Giovani", "Chiarra"}},
		"known words":             {text: "Giovanni e Chiara"},
		"two words one slip away": {text: "ciao Marrino"},
		"a taken place":           {text: "Giovani e Chiarra", taken: []string{"Giovani"}, want: []string{"Chiarra"}},
		"inside a taken place":    {text: "via Giovani 3, Chiarra", taken: []string{"via Giovani 3"}, want: []string{"Chiarra"}},
		"a taken part of a word":  {text: "Giovani", taken: []string{"vani"}},
		"beside a digit":          {text: "Giovani2 3Chiarra", want: []string{"Giovani", "Chiarra"}},
		"inside a longer word":    {text: "Giovaniello"},
		"after a percent escape":  {text: "q%3DGiovani&r=%20Chiarra", want: []string{"Giovani", "Chiarra"}},
		"between signs":           {text: "(Giovani)/Chiarra_x", want: []string{"Giovani", "Chiarra"}},
		"before a particle":       {text: "Giovani\uc740", want: []string{"Giovani"}},
		"an accent apart":         {text: "Marino\u0300", want: []string{"Marino\u0300"}},
		"nothing":                 {text: ""},
		"no letters":              {text: "12 - 34 \u0301"},
	} {
		var taken, want [][2]int
		for _, s := range x.taken {
			taken = append(taken, at(x.text, s))
		}
		for _, s := range x.want {
			want = append(want, at(x.text, s))
		}
		if got := similar(x.text, taken, state); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	// Places that hold one another.
	text := "uno Giovani due Chiarra"
	if got := similar(text, [][2]int{{0, len(text)}, at(text, "uno")}, state); got != nil {
		t.Errorf("inside a place that holds another: %v", got)
	}
	state.Options.SimilarWords = false
	if got := similar("Giovani", nil, state); got != nil {
		t.Errorf("similar words off: %v", got)
	}
}
