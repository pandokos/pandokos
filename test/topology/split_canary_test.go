package topology

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestSplitCanary is T-1251 (VLT-14): no secret of the installation in any output of any process or in any
// answer of a health listener, and the load queue P:lq and the index of tenants P:pt hold identifiers only.
func TestSplitCanary(t *testing.T) {
	t.Parallel()
	path, token := tokenFile(t, "canary")
	env := []string{tokenEnv(path)}
	w := New(t)
	w.Inst.Canaries.Add(token)
	adm := w.Start("admin", env...)
	w.Catalogue()
	wk := w.Start("worker", env...)
	gw := w.Start("gateway", env...)
	tn, other := w.AddTenant("canary"), w.AddTenant("canary-other")
	w.SetLimit(tn, "requests_per_day", 50)
	w.SetLimit(other, "requests_per_day", 50)
	for range 5 {
		if r := mustDo(t, gw, tn, fakeprovider.ModelBasic); r.Status != http.StatusOK {
			t.Fatalf("status %d: %s", r.Status, r.Body)
		}
	}

	t.Run("the health listeners answer without a secret", func(t *testing.T) {
		for name, p := range map[string]string{"gateway": gw.Health, "admin": adm.Health, "worker": wk.Health} {
			for _, path := range []string{"/healthz", "/readyz", "/metrics", "/nothing"} {
				for _, bearer := range []string{"", token, "wrong"} {
					r := mustGet(t, "http://"+p+path, bearer)
					w.Inst.Canaries.Scan(t, name+" health "+path, []byte(r.Body), []byte(r.Header.Get("Www-Authenticate")))
				}
			}
		}
	})

	t.Run("the index of tenants holds identifiers only", func(t *testing.T) {
		var found bool
		for k, v := range w.Valkey.Keys(t) {
			if !strings.HasSuffix(k, ":pt") {
				continue
			}
			found = true
			w.Inst.Canaries.Scan(t, "P:pt", []byte(v))
			for _, f := range strings.Fields(v) {
				m := strings.Trim(f, `"[]{},`)
				if strings.Contains(m, tn.Name) || strings.Contains(m, tn.Key) {
					t.Errorf("P:pt holds a name or a key: %s", f)
				}
			}
		}
		if !found {
			t.Error("the store has no index of tenants P:pt after loads through the worker")
		}
	})

	t.Run("the load queue holds identifiers only", func(t *testing.T) {
		// A worker that crashed is a live member for 15 s: the gateway pushes a request that nobody pops.
		w.Kill(wk)
		go func() { _, _ = do(gw, other, fakeprovider.ModelBasic) }()
		testutil.Eventually(t, 10*time.Second, "a request in the load queue", func() bool {
			for k, v := range w.Valkey.Keys(t) {
				if strings.HasSuffix(k, ":lq") && v != "" {
					w.Inst.Canaries.Scan(t, "P:lq", []byte(v))
					if strings.Contains(v, other.Name) || strings.Contains(v, other.Key) || strings.Contains(v, other.Credential) {
						t.Errorf("the load queue holds a name, a key or a credential: %.200s", v)
					}
					if !strings.Contains(v, other.ID) {
						t.Errorf("the load queue does not hold the tenant's identifier: %.200s", v)
					}
					return true
				}
			}
			return false
		})
	})
}
