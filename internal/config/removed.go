package config

import (
	"strings"

	"go.yaml.in/yaml/v3"
)

// removedKeys are keys of earlier versions. A file or an environment that sets one is refused with this text.
var removedKeys = map[string]string{
	"tenancy.pinned_tenant": "removed in v1.0.0: set tenancy.pinned_organization to the organization of the tenant",
}

// RemovedTenancy holds what the tenancy section no longer has. It is not a key: it is decoded so that a file that
// still sets it is refused by name.
type RemovedTenancy struct {
	PinnedTenant yaml.Node `yaml:"pinned_tenant"`
}

// removedProblems returns one problem for each removed key that the file or the environment sets. Whatever the
// value, an empty one too: a cell that was pinned must not start unpinned.
func removedProblems(c *Config, environ []string) []Problem {
	inFile := map[string]bool{"tenancy.pinned_tenant": !c.Tenancy.PinnedTenant.IsZero()}
	var ps []Problem
	for key, message := range removedKeys {
		set := inFile[key]
		variable := envPrefix + strings.ToUpper(strings.ReplaceAll(key, ".", "_"))
		for _, e := range environ {
			name, _, ok := strings.Cut(e, "=")
			set = set || (ok && name == variable)
		}
		if set {
			ps = append(ps, Problem{Key: key, Message: message})
		}
	}
	return ps
}
