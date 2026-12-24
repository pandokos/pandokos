package scope_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

func TestPlanChanges(t *testing.T) {
	if (scope.Plan{Used: []scope.Ref{{Number: 1}}}).Changes() {
		t.Error("the day of use alone is no change")
	}
	if !(scope.Plan{Entries: []scope.NewEntry{{Number: 1}}}).Changes() {
		t.Error("a new entry is a change")
	}
}

func TestKnownLabels(t *testing.T) {
	k := scope.Known{Values: []scope.KnownValue{{Ref: scope.Ref{Kind: canon.Other, Label: "CLIENT"}},
		{Ref: scope.Ref{Kind: canon.Email}}}}
	if !slices.Equal(k.Labels(), []string{"CLIENT"}) {
		t.Error(k.Labels())
	}
}
