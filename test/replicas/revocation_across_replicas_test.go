package replicas

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
)

// inForce polls every 50 ms until replica i answers something else than 200 to a call that used to succeed,
// and returns how long it took from start; it gives up after limit.
func inForce(w *World, i int, t *Tenant, model string, start time.Time, limit time.Duration, want func(Result) bool) (time.Duration, bool) {
	for time.Since(start) < limit {
		if r, err := w.Do(i, t, model); err == nil && want(r) {
			return time.Since(start), true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return time.Since(start), false
}

func notOK(r Result) bool { return r.Status != http.StatusOK }

// TestRevocationAcrossReplicas is T-1185, the exit test for revocation (section 5.17): a key revoked, a
// service account disabled and a tenant suspended through replica 0 are in force on every replica within 2 s
// when notifications arrive (lifetimes of 60 s, so only a notification can explain it), and, when replica 2
// cannot hear, on replica 2 within the lifetime of its caches (3 s) plus 1 s.
func TestRevocationAcrossReplicas(t *testing.T) {
	t.Parallel()
	type change struct {
		name string
		do   func(w *World, tn *Tenant)
	}
	changes := []change{
		{"a key is revoked", func(w *World, tn *Tenant) {
			w.CLI(0, tn.Admin, "key", "revoke", "--tenant", tn.ID, "--reason", "test", tn.KeyID)
		}},
		{"a service account is disabled", func(w *World, tn *Tenant) {
			w.CLI(0, tn.Admin, "service-account", "disable", "--tenant", tn.ID, tn.SA)
		}},
		{"a tenant is suspended", func(w *World, tn *Tenant) {
			w.CLI(0, w.Inst.PlatformKey, "tenant", "suspend", "--reason", "test", tn.ID)
		}},
	}
	for _, regime := range []string{"notifications arrive", "one replica cannot hear"} {
		t.Run(regime, func(t *testing.T) {
			t.Parallel()
			w := New(t)
			life := "60s"
			if regime != "notifications arrive" {
				life = "3s"
			}
			env := []string{"PANDOKOS_CACHE_PRINCIPAL_TTL=" + life, "PANDOKOS_CACHE_CREDENTIAL_TTL=" + life, "PANDOKOS_CACHE_CATALOG_TTL=" + life, "PANDOKOS_CACHE_LIMITS_TTL=" + life}
			w.Boot(env...)
			if regime != "notifications arrive" {
				w.StartDeaf(2, CommonEnv(env...)...) // replica 2 reaches the database through the pooler: it hears nothing
			}
			for i, c := range changes {
				tn := w.AddTenant(fmt.Sprintf("rev-%d-%s", i, regime[:3]))
				for i := range Count { // warm the caches of every replica
					if r := w.MustDo(i, tn, fakeprovider.ModelBasic); r.Status != http.StatusOK {
						t.Fatalf("%s: warm-up call on replica %d: %d %s", c.name, i, r.Status, r.Body)
					}
				}
				start := time.Now()
				c.do(w, tn)
				for i := range Count {
					limit := 2 * time.Second
					if regime != "notifications arrive" && i == 2 {
						limit = 4 * time.Second
					}
					took, ok := inForce(w, i, tn, fakeprovider.ModelBasic, start, limit+3*time.Second, notOK)
					t.Logf("%s, %s: in force on replica %d after %v", regime, c.name, i, took)
					if !ok || took > limit {
						t.Errorf("%s, %s: on replica %d the change took %v (in force: %v), want within %v", regime, c.name, i, took, ok, limit)
					}
				}
			}
		})
	}
}
