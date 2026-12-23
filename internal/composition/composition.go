// Package composition is the one list of the modules of the binary (ADR 0088): the command, the generators
// and the tests that mean "the modules of the product" ask it, so that a module is added in one place.
package composition

import (
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker"
	"github.com/pandokos/pandokos/internal/modules/llmgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization"
)

// Options are the options of every module of the binary.
type Options struct {
	Gateway          llmgateway.Options
	Broker           credentialbroker.Options
	Pseudonymization pseudonymization.Options
}

// Modules returns the modules of the binary, in the order of their names in the ownership map, which is the
// order of their migrations. It is the one place of the product that names a module's New (T-R138).
func Modules(o Options) []module.Module {
	return []module.Module{llmgateway.New(o.Gateway), credentialbroker.New(o.Broker), pseudonymization.New(o.Pseudonymization)}
}

// Declared returns the modules with no options: what a tool or a test reads declarations from.
func Declared() []module.Module { return Modules(Options{}) }
