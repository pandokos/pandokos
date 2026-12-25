//go:build kind

package kind

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/testutil"
)

// siloRelease is the name of the second release of TestChartSiloRelease.
const siloRelease = "pandokos-silo"

// TestChartSiloRelease is the sub-step of T-1337 (sprint 8.3, section 5.13): after the smoke of the pool
// release, a second release made from ci/silo.yaml, with a database, a store prefix and a key-encryption key
// of its own and the pool tenant's ID as its pin, turns ready (helm install --wait, which includes the
// migration hook and the readiness of every pod), says in its log that it is a silo, and refuses a key of
// the pool's tenant, which is the one thing a pinned cell that does not hold the tenant must do. Moving the
// tenant into the cell is the procedure of the organization-move guide and is proven at process level (T-1312);
// the cluster proves what only a cluster shows: that the release of the silo's values file installs next to
// the pool's. It only has to compile here: it runs in CI, on a cluster.
func TestChartSiloRelease(t *testing.T) {
	s := newSite(t)
	s.install(s.values("split", inferenceValues))
	tn := s.smoke([]string{release + "-gateway", release + "-admin", release + "-worker"}, release+"-gateway", release+"-admin", true)

	// A database of its own, on the cluster's PostgreSQL, with the roles of the pool's (they are cluster-wide).
	const database = "pandokos_silo"
	psql := func(db, sql string) {
		s.c.KubectlStdin(sql, "exec", "-i", "-n", s.ns, "deploy/postgres", "--", "psql", "-v", "ON_ERROR_STOP=1", "-U", "postgres", "-d", db)
	}
	psql("postgres", fmt.Sprintf("CREATE DATABASE %s OWNER pandokos_owner;\n", database))
	psql(database, "REVOKE ALL ON DATABASE "+database+" FROM PUBLIC;\n"+
		"GRANT CONNECT ON DATABASE "+database+" TO pandokos_gateway, pandokos_admin, pandokos_worker;\n")

	// The key-encryption key of the cell: its own Secret, never the pool's.
	kek := fixture.ReadTrim(testutil.WriteKEK(t))
	s.canary(kek)
	s.c.secret(s.ns, "pandokos-kek-acme", map[string]string{"kek": kek})

	values := s.values("split", inferenceValues)
	var organization struct{ ID string }
	if err := json.Unmarshal([]byte(s.cli(tn.OrgKey, "organization", "get", "-o", "json")), &organization); err != nil || organization.ID == "" {
		t.Fatalf("the organization of the tenant: %v", err)
	}
	// ci/silo.yaml first: its secret names and addresses are placeholders, which the site's values replace;
	// what is the silo's own comes from the flags below.
	out, err := s.c.Helm("install", siloRelease, s.chart, "-n", s.ns, "-f", s.chart+"/ci/silo.yaml", "-f", values,
		"--set", "config.database.name="+database,
		"--set", "config.limits.store.valkey.key_prefix=silo-acme",
		"--set", "config.tenancy.pinned_organization="+organization.ID,
		"--set", "config.tenancy.cell_name=acme",
		"--set", "kek.local.secret=pandokos-kek-acme",
		"--set", "ingress.inference.enabled=false",
		"--wait", "--timeout", "8m")
	if err != nil {
		t.Fatalf("helm install of the silo release: %v\n%s", err, out)
	}

	logs := s.c.Kubectl("logs", "-n", s.ns, "deploy/"+siloRelease+"-admin", "--tail=-1")
	if !strings.Contains(logs, "cell tier") || !strings.Contains(logs, `"tier":"silo"`) {
		t.Errorf("the silo's admin pod does not say it is a silo")
	}

	// The pool tenant's key is refused by the silo's gateway: the cell holds no such tenant.
	addr := s.forward(s.ns, "svc/"+siloRelease+"-inference", 8080)
	cl := &http.Client{Timeout: 20 * time.Second, Transport: s.ingressTransportTo(addr)}
	req, _ := http.NewRequest(http.MethodPost, "https://"+addr+"/openai/v1/chat/completions",
		strings.NewReader(`{"model":"fake-basic","messages":[{"role":"user","content":"call"}]}`))
	req.Header.Set("Authorization", "Bearer "+tn.Key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := cl.Do(req)
	if err != nil {
		t.Fatalf("a call to the silo: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("the silo answered %d to a key of a tenant it does not hold, want 401", resp.StatusCode)
	}
	s.canaries.Scan(t, "pod logs", s.logs())
}
