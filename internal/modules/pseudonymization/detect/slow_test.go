package detect_test

// The cost of the slowest policy that validation accepts on the largest call (sprint.md §11): T-2011. The bound of
// its instructions is asserted on every run; the time is asserted only with PANDOKOS_TEST_BUDGET=enforce.

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
)

// slowest is the slowest policy that validation accepts.
func slowest(t *testing.T) *policy.Compiled {
	t.Helper()
	// Each of two slow shapes at the largest size that is accepted alone: at most 200 instructions each.
	largest := func(shape func(int) string) string {
		accepted := func(n int) bool {
			p := policy.Policy{Name: "main", Kinds: []canon.Kind{}, Content: policy.Content{Patterns: []policy.Pattern{{Label: "CASE", Expression: shape(n)}}}}
			return len(policy.Validate(policy.Normalize(p))) == 0
		}
		n := 1
		for n < 1000 && accepted(n+1) {
			n++
		}
		return shape(n)
	}
	values := make([]string, 2000)
	for i := range values {
		values[i] = fmt.Sprintf("term %d", i)
	}
	r := ruled(t, sixKinds, custom(
		"CASE", largest(func(n int) string { return fmt.Sprintf(`(a|\pL){%d}=`, n) }),
		"FILE", largest(func(n int) string { return fmt.Sprintf(`(\pL|\pN){%d}=`, n) }),
	), terms("PROJECT", values...))
	if r.Instructions > policy.MaxPolicyInstructions || r.Instructions < 300 {
		t.Fatalf("%d instructions: want the largest policy, at most %d", r.Instructions, policy.MaxPolicyInstructions)
	}
	return r
}

func TestSlowestPolicy(t *testing.T) {
	r := slowest(t)
	p := &detect.Pipeline{}
	// The most characters of a call with one reading, and the most that are accepted with three.
	for _, text := range []string{strings.Repeat("a", 60000),
		strings.Repeat("a", detect.MaxWork/r.Instructions/3-10) + `\\n`} {
		vs := views(t, text)
		start := time.Now()
		_, err := p.Scan(vs, r)
		took := time.Since(start)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("Scan of %d characters under %d instructions and 2,000 terms: %s", len(text), r.Instructions, took)
		if os.Getenv("PANDOKOS_TEST_BUDGET") == "enforce" && took > 500*time.Millisecond {
			t.Errorf("Scan took %s, over 500ms", took)
		}
	}
}
