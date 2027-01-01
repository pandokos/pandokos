package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestRecognizerCatalogueReachesTheAdministrationAPI: the process gives what the recognizer says it finds to the
// administration API, so a policy that lists kinds can be written and is usable.
func TestRecognizerCatalogueReachesTheAdministrationAPI(t *testing.T) {
	f := newProbedRecognizer(t, true, "2.0")
	d := dbtest.NewMigrated(t)
	d.CompleteUpgrade(t) // a policy of a new installation waits for it
	idp := fakeidp.Start(t, fakeidp.Options{})
	tn := d.SeedTenant(t, "acme")
	sa := d.SeedServiceAccount(t, tn, "token-admin")
	super := d.Super(t)
	const aud = "pandokos-admin-listener"
	if _, err := super.Exec(context.Background(), `INSERT INTO pandokos.role_assignment (tenant_id, service_account_id, role) VALUES ($1::uuid, $2::uuid, 'tenant-admin')`, tn.String(), sa); err != nil {
		t.Fatal(err)
	}
	org := d.OrganizationOf(t, tn)
	var issuer string
	if err := super.QueryRow(context.Background(), `INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience) VALUES ($1::uuid, 'idp', $2, $3) RETURNING id::text`,
		org.String(), idp.Issuer(), aud).Scan(&issuer); err != nil {
		t.Fatal(err)
	}
	d.SeedTenantIdentityMapping(t, org, issuer, tn, sa, "ci")
	env := append(roleEnv(t, d, nil),
		"PANDOKOS_TOKENS_ENABLED=true", "PANDOKOS_TOKENS_ADMIN_LISTENER=true", "PANDOKOS_TOKENS_PRIVATE_HOSTS=localhost",
		"PANDOKOS_UPSTREAM_TLS_CA_FILE="+idp.CAFile(),
		"PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS="+f.URL)
	p := serveRole(t, env, "admin")
	addr := p.listening(t, "admin")["admin"]
	testutil.Eventually(t, 10*time.Second, "the first probe", func() bool { return len(p.logs.Find(t, "recognizer available")) > 0 })

	token := idp.Sign("ES256", idp.Standard("ci", aud, 10*time.Minute))
	send := func(method, path, body string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, "http://"+addr+"/v1/tenants/"+tn.String()+"/pseudonymization"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(out)
	}
	code, body := send(http.MethodGet, "/kinds", "")
	for _, want := range []string{`"recognizer":"available"`, `"digest":"` + probedDigest + `"`, `"languages":["it"]`, `"measured":["it-IT"]`} {
		if code != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("the kinds: %d %s, without %s", code, body, want)
		}
	}
	code, body = send(http.MethodPut, "/policies/standard", `{"default":true,"kinds":["person"]}`)
	if code >= 300 || !strings.Contains(body, `"usable":true`) {
		t.Errorf("a policy that lists a kind: %d %s", code, body)
	}
}
