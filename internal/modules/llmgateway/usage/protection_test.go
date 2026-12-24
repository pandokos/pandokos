package usage_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
)

// TestProtectionValues holds the only guard of the column usage_record.protection, which has no CHECK in the
// database: a record with a value outside the list is not valid, and the writer of the ledger writes no invalid record.
func TestProtectionValues(t *testing.T) {
	t.Parallel()
	listed := []string{"", "none", "protected", "exempt_account", "exempt_model", "refused"}
	for _, v := range append(listed, "exempt", "Protected", "none ", "refused\x00", "sometimes") {
		r := usage.Record{Protection: v}
		if got, want := !slices.Contains(r.Failed(), "protection"), slices.Contains(listed, v); got != want {
			t.Errorf("%q: valid %t, want %t", v, got, want)
		}
	}
}
