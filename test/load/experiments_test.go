//go:build load

package load_test

import (
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
)

// experiments are the experiments of "make load", in the order they run. A new one is a line here, a function that
// takes the experiment, and a row in test/load/README.md.
var experiments = []struct {
	name string
	run  func(*testing.T, *experiment)
}{
	{"harness", harness},
	{"added-latency", addedLatency},
	{"limits", limitsCost},
	{"streams", manyStreams},
	{"organization", organizationLevel},
	{"brokered-call", brokeredCall},
	{"protected-call", protectedCall},
	{"many-tenants", manyTenants},
	{"three-instances", threeInstances},
	{"far-key-service", farKeyService},
	{"cold-start", coldStart},
	{"certificate-binding", certificateBinding},
	{"counter-load", counterLoad},
}

var reportsMu sync.Mutex

// TestLoad runs the experiments that X names (all without it). It asserts no time: a figure is read from the tables.
func TestLoad(t *testing.T) {
	var known, chosen []string
	for _, e := range experiments {
		known = append(known, e.name)
	}
	for name := range strings.SplitSeq(os.Getenv("X"), ",") {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		if !slices.Contains(known, name) {
			t.Fatalf("no experiment %q: there are %s", name, strings.Join(known, ", "))
		}
		chosen = append(chosen, name)
	}
	s := newSuite(t)
	for _, e := range experiments {
		if len(chosen) > 0 && !slices.Contains(chosen, e.name) {
			continue
		}
		t.Run(e.name, func(t *testing.T) {
			x := &experiment{suite: s, name: e.name}
			defer x.summarize(t)
			e.run(t, x)
		})
	}
	t.Logf("reports in %s", s.out)
}
