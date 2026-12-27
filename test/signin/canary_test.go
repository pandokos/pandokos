package signin

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestSigninCanary is T-1627: a client secret that is planted is in no response, problem, audit detail, log line, metric,
// notification or row of a table in the clear. The documents of the CLI (declarative export) are searched by T-1637, and
// the move bundle, where the secret is sealed, by the tests of the move.
func TestSigninCanary(t *testing.T) {
	t.Parallel()
	idp := dbtest.FakeOrganizationIDP(t, people)
	w := NewWorld(t, Config{}, idp)
	org := w.Organization(t)
	canary := idp.ClientSecret() // made when the provider started: no value is written down
	if len(canary) < 16 {
		t.Fatalf("the secret of the fake provider is too short to be a canary: %q", canary)
	}
	w.API.Track(canary)

	type output struct{ name, text string }
	var outs []output
	record := func(name string, r *apitest.Response) *apitest.Response {
		var h strings.Builder
		for k, v := range r.Header {
			fmt.Fprintf(&h, "%s: %s\n", k, strings.Join(v, ","))
		}
		outs = append(outs, output{name, h.String() + string(r.Body)})
		return r
	}
	body := func(extra map[string]any) map[string]any {
		b := map[string]any{"issuer": idp.Issuer(), "client_id": idp.ClientID(), "client_secret": canary, "group_rules": rules, "auto_provision": true}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}

	// The registration: accepted, and refused for each kind of reason with the secret in the body.
	record("put", w.Put(t, org, body(nil)))
	record("put again", w.Put(t, org, body(map[string]any{"client_secret": nil, "display_name": "again"})))
	for name, extra := range map[string]map[string]any{
		"bad issuer": {"issuer": "http://" + canary}, "bad rule": {"group_rules": []string{"platform:platform-admin=" + canary}},
		"bad algorithm": {"algorithms": []string{canary}}, "unknown member": {"unknown_" + canary: 1}, "bad client": {"client_id": ""},
	} {
		if r := record("refused: "+name, w.Put(t, org, body(extra))); r.Status != 400 {
			t.Errorf("%s: %d, want 400", name, r.Status)
		}
	}
	record("get", org.Admin.Do(t, "GET", Path(org), nil, nil))
	record("put by the auditor", org.CallerWith(t, "organization-auditor").Do(t, "PUT", Path(org), body(nil), nil))
	record("put in another organization", w.Organization(t).Admin.Do(t, "PUT", Path(org), body(nil), nil))
	record("methods", w.API.NewBrowser().Do(t, "GET", "/v1/auth/methods?organization="+org.Name, nil, nil))

	// The sign-in, accepted and refused, with the log at debug.
	br, hops := w.SignIn(t, org.Name, idp, "ada")
	if !SignedIn(br, hops) {
		t.Fatalf("sign-in: %+v", Last(hops))
	}
	for i, h := range hops {
		outs = append(outs, output{fmt.Sprintf("hop %d", i), h.URL + h.Location + fmt.Sprint(h.Header) + string(h.Body)})
	}
	record("me", br.Do(t, "GET", "/v1/me", nil, nil))
	record("users", org.Do(t, "GET", "/users", nil, nil))
	_, hops = w.SignIn(t, org.Name, idp, "carl")
	for i, h := range hops {
		outs = append(outs, output{fmt.Sprintf("refused hop %d", i), h.URL + h.Location + fmt.Sprint(h.Header) + string(h.Body)})
	}
	record("organization audit", org.Do(t, "GET", "/audit/events", nil, nil))
	record("organization audit export", org.Do(t, "GET", "/audit/export", nil, nil))
	// The tables are also searched now, while the row of the provider holds the secret: the delete below removes it.
	if n := w.DB.Count(t, "SELECT count(*) FROM pandokos.organization_signin_provider"); n == 0 {
		t.Fatal("no row holds a provider")
	}
	if apitest.StoredInClear(w.API.Snapshot(t), []byte(canary)) {
		t.Error("a table holds the client secret while the provider exists")
	}
	record("delete", org.Admin.Do(t, "DELETE", Path(org), nil, nil))
	record("get after delete", org.Admin.Do(t, "GET", Path(org), nil, nil))

	logs := w.API.Logs.String()
	rows := w.DB.AllAuditText(t)
	stats := fmt.Sprintf("%+v", w.API.AdminStats(t))
	tables := w.API.Snapshot(t) // every row of every table: the sealed secret is bytes, the plain one is nowhere
	for _, o := range outs {
		if strings.Contains(o.text, canary) {
			t.Errorf("the output %q holds the client secret", o.name)
		}
	}
	for what, text := range map[string]string{"the log": logs, "an audit row": rows, "a counter": stats, "a table (notifications included)": tables} {
		if strings.Contains(text, canary) {
			t.Errorf("%s holds the client secret", what)
		}
	}
	if len(outs) < 10 {
		t.Errorf("only %d outputs were searched", len(outs))
	}
}
