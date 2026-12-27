package psadmin

import (
	"context"
	"errors"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// textScopes are scopes with one text each, typed in the shape of a token, that holds 3951234567.
func textScopes(n int) []*scope.State {
	out := make([]*scope.State, n)
	for i := range out {
		out[i] = &scope.State{}
		text := "<telefono 395 123 4567>"
		out[i].Apply(scope.Plan{Entries: []scope.NewEntry{{Kind: canon.Text, Number: 1, Key: text, Shown: text}}})
	}
	return out
}

// TestEraseEndsWithTheCall: the end of the call is looked at before each scope.
func TestEraseEndsWithTheCall(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	searched := 0
	sel := scope.Selector{Values: []scope.Value{{Text: "3951234567"}}, Holding: func(k scope.Known) func(string) []string {
		if searched++; searched == 2 {
			cancel()
		}
		return detect.Holding(k)
	}}
	_, _, _, err := plan(ctx, sel, textScopes(5))
	if !errors.Is(err, context.Canceled) || searched != 2 {
		t.Errorf("%d scopes searched, %v", searched, err)
	}
}
