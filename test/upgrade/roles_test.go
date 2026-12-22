//go:build upgrade

package upgrade

import (
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/instance"
)

// TestPreviousReleaseAndConnectionUser is T-1693: the previous release on the new schema. A service account that
// holds inference and connection-user calls a model as before; the administration lists both names and refuses a
// custom role named connection-user with 400 on name.
func TestPreviousReleaseAndConnectionUser(t *testing.T) {
	t.Parallel()
	cross := schemaCrossing(t)
	if cross.None() || !cross.Rolls(func(id string) int { return compatibleFrom(t, id) }) {
		t.Skipf("the upgrade crosses %s: there is no rolling window", cross)
	}
	w := newWorld(t)
	c := w.tenants["c"]
	code, out, errs := instance.Build(t).Run(t, w.env, "migrate", "--rolling-only")
	if code != 0 {
		t.Fatalf("migrate --rolling-only: exit %d\n%s%s", code, out, errs)
	}
	// The previous release cannot assign the role: the row is written as a process of this release writes it.
	if _, err := w.db.Super(t).Exec(testCtx(), `INSERT INTO pandokos.role_assignment (tenant_id, service_account_id, role) VALUES ($1::uuid, $2::uuid, 'connection-user')`, c.ID, c.SA); err != nil {
		t.Fatal(err)
	}
	// A new key: the previous release has not cached its principal.
	keyFile := filepath.Join(t.TempDir(), "both.key")
	w.cli(c.Admin, "key", "create", "--tenant", c.ID, "--service-account", c.SA, "--key-out", keyFile)
	key := readFile(t, keyFile)
	w.inst.Canaries.Add(key)
	if status, _ := w.proc.Call(t, key, fakeprovider.ModelBasic); status != http.StatusOK {
		t.Errorf("a call of an account with both roles on the previous release: %d", status)
	}

	do := func(method, path, body string) (int, string) {
		req, err := http.NewRequest(method, "http://"+w.proc.Admin+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header = http.Header{"Authorization": {"Bearer " + readFileTrim(t, c.Admin)}, "Content-Type": {"application/json"}}
		resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	status, body := do("GET", "/v1/tenants/"+c.ID+"/service-accounts/"+c.SA, "")
	if status != http.StatusOK || !strings.Contains(body, `"inference"`) || !strings.Contains(body, `"connection-user"`) {
		t.Errorf("the account as the previous release lists it: %d %s", status, body)
	}
	status, body = do("POST", "/v1/tenants/"+c.ID+"/roles", `{"name":"connection-user","permissions":["model:invoke"]}`)
	if status != http.StatusBadRequest || !strings.Contains(body, `"field":"name"`) {
		t.Errorf("a custom role connection-user on the previous release: %d %s, want 400 on name", status, body)
	}
}
