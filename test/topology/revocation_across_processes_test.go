package topology

import (
	"net/http"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
)

// TestRevocationAcrossProcesses is T-1248: a key revoked through the admin process is refused by both gateways
// within the bound of ADR 0030 (the cache lifetimes; 3 s here, plus 1 s), whether or not a notification
// arrives.
func TestRevocationAcrossProcesses(t *testing.T) {
	t.Parallel()
	env := []string{"PANDOKOS_CACHE_PRINCIPAL_TTL=3s", "PANDOKOS_CACHE_CREDENTIAL_TTL=3s", "PANDOKOS_CACHE_CATALOG_TTL=3s", "PANDOKOS_CACHE_LIMITS_TTL=3s"}
	w := New(t)
	w.Start("admin", env...)
	w.Catalogue()
	w.Start("worker", env...)
	w.Start("gateway", env...)
	w.Start("gateway", env...)
	gws := w.Gateways()
	tn := w.AddTenant("revoked")
	for i, g := range gws {
		if r := mustDo(t, g, tn, fakeprovider.ModelBasic); r.Status != http.StatusOK {
			t.Fatalf("warm-up call on gateway %d: %d %s", i, r.Status, r.Body)
		}
	}
	start := time.Now()
	w.CLI(tn.Admin, "key", "revoke", "--tenant", tn.ID, "--reason", "test", tn.KeyID)
	for i, g := range gws {
		var took time.Duration
		for {
			r, err := do(g, tn, fakeprovider.ModelBasic)
			if err == nil && r.Status != http.StatusOK {
				took = time.Since(start)
				break
			}
			if time.Since(start) > 10*time.Second {
				t.Fatalf("gateway %d still admits a revoked key after 10 s", i)
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Logf("revoked on gateway %d after %v", i, took)
		if took > 4*time.Second {
			t.Errorf("gateway %d refused the revoked key after %v, want within 4 s", i, took)
		}
	}
}
