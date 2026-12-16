package apitest

import (
	"os"
	"testing"
)

// StrictEnv13_3 names the variable that, when set, makes NeedGovernance run the test instead of skipping it, so that the tests of a part
// of sprint 13.3 that has not landed can be seen to fail.
const StrictEnv13_3 = "PANDOKOS_STRICT_13_3"

// NeedGovernance skips the test while one of the operations is not in the document of this build, naming the part of
// sprint 13.3 that adds it; PANDOKOS_STRICT_13_3=1 runs it before.
func NeedGovernance(tb testing.TB, part string, operationIDs ...string) {
	tb.Helper()
	if os.Getenv(StrictEnv13_3) != "" {
		return
	}
	for _, id := range operationIDs {
		if !Has(id) {
			tb.Skipf("13.3 part %s: the operation %s is not in the document yet", part, id)
		}
	}
}

// GoneGovernance fails the test unless the operation has been removed from the document, as sprint 13.3 removes it; it skips
// before the part that removes it, unless PANDOKOS_STRICT_13_3 is set.
func GoneGovernance(tb testing.TB, part, operationID string) {
	tb.Helper()
	if !Has(operationID) {
		return
	}
	if os.Getenv(StrictEnv13_3) != "" {
		tb.Fatalf("the operation %s is still in the document", operationID)
	}
	tb.Skipf("13.3 part %s: the operation %s is not removed yet", part, operationID)
}
