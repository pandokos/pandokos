package replicas

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
)

// TestCacheInvalidationAcrossReplicas is T-1186: section 5.17 for a credential, the catalogue and a limit
// rule: a provider credential disabled, a model withdrawn from the tenant and a limit rule lowered through
// replica 0 are in force on every replica within 2 s when notifications arrive, and within 3 s of cache plus 1 s
// on a replica that cannot hear.
func TestCacheInvalidationAcrossReplicas(t *testing.T) {
	t.Parallel()
	type change struct {
		name  string
		setup func(w *World, tn *Tenant) func()
		model string
		want  func(Result) bool
	}
	changes := []change{
		{"a credential is disabled", func(w *World, tn *Tenant) func() {
			return func() { w.CLI(0, tn.Admin, "credential", "disable", "--tenant", tn.ID, tn.CredentialID) }
		}, fakeprovider.ModelBasic, notOK},
		{"the catalogue changes: the model is withdrawn from the tenant", func(w *World, tn *Tenant) func() {
			return func() { w.CLI(0, tn.Admin, "model-restriction", "set", "--tenant", tn.ID, "--none") }
		}, fakeprovider.ModelBasic, notOK},
		{"a limit rule is lowered", func(w *World, tn *Tenant) func() {
			rule := w.SetLimit(tn, "requests_per_minute", 1000)
			return func() { w.CLI(0, tn.Admin, "limit", "update", "--tenant", tn.ID, "--limit", "1", rule) }
		}, fakeprovider.ModelBasic, func(r Result) bool { return r.Status == http.StatusTooManyRequests }},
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
			for n, c := range changes {
				tn := w.AddTenant(fmt.Sprintf("cache-%d-%s", n, regime[:3]))
				apply := c.setup(w, tn)
				for i := range Count {
					if r := w.MustDo(i, tn, c.model); r.Status != http.StatusOK {
						t.Fatalf("%s: warm-up on replica %d: %d %s", c.name, i, r.Status, r.Body)
					}
					if n == 2 {
						time.Sleep(time.Second) // the one request of a minute of the rule below is spent in the warm-up
					}
				}
				start := time.Now()
				apply()
				for i := range Count {
					limit := 2 * time.Second
					if regime != "notifications arrive" && i == 2 {
						limit = 4 * time.Second
					}
					took, ok := inForce(w, i, tn, c.model, start, limit+3*time.Second, c.want)
					t.Logf("%s, %s: in force on replica %d after %v", regime, c.name, i, took)
					if !ok || took > limit {
						t.Errorf("%s, %s: replica %d took %v (in force: %v), want within %v", regime, c.name, i, took, ok, limit)
					}
				}
			}
		})
	}
}
