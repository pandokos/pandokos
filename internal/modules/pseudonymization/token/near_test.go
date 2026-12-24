package token_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

func TestNearOf(t *testing.T) {
	near := token.NearOf([]string{"CLIENT"})
	if !near("CLIENT") || !near("NAME") || near("WIDGET") || token.NearOf(nil)("CLIENT") {
		t.Error("the labels that make a near miss are the reserved ones and those given")
	}
}
