package signin

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
)

// TestGroupRulesWithRoles is T-882: a rule of a provider that names a built-in tenant role and one that names a
// custom role give them at sign-in; an inactive or missing custom role is skipped with a line that names no tenant,
// role or group.
func TestGroupRulesWithRoles(t *testing.T) {
	t.Parallel()
	idp := dbtest.FakeOrganizationIDP(t, people)
	w := NewWorld(t, Config{}, idp)
	org := w.Organization(t)
	acme, key := org.Tenant(t, "acme")
	for _, name := range []string{"team-lead", "sleeping"} {
		if r := w.API.Do(t, "POST", "/v1/tenants/"+acme+"/roles", key, map[string]any{"name": name, "permissions": []string{"member:read"}}, nil); r.Status != 201 {
			t.Fatalf("creating the custom role %s: %d %s", name, r.Status, r.Body)
		}
	}
	if r := w.API.Do(t, "POST", "/v1/tenants/"+acme+"/roles/sleeping/deactivate", key, map[string]any{"reason": "kept for later"}, nil); r.Status != 200 {
		t.Fatalf("deactivate: %d %s", r.Status, r.Body)
	}
	mappings := []string{
		"tenant:acme:usage-viewer=alpha-admins", "tenant:acme:team-lead=alpha-admins", "tenant:acme:gone-role=alpha-admins",
		"tenant:acme:sleeping=alpha-admins",
	}
	w.Seed(t, org, idp, dbtest.WithAutoProvision(), dbtest.WithGroupRules(mappings...))

	if b, hops := w.SignIn(t, org.Name, idp, "ada"); !SignedIn(b, hops) {
		t.Fatalf("sign-in ends %+v", Last(hops))
	}
	list := federated(t, org)
	if len(list) != 1 {
		t.Fatalf("%d federated users", len(list))
	}
	if got := tenantRoles(t, w, acme, list[0]["id"].(string)); got != "team-lead:idp,usage-viewer:idp" {
		t.Errorf("the roles given in acme: %q, want team-lead:idp,usage-viewer:idp (a built-in role and an active custom role; not the inactive one, not the missing one)", got)
	}

	// The two rules that were skipped left one line each, with the position of the rule and no name.
	var positions []float64
	for _, line := range strings.Split(strings.TrimSpace(w.API.Logs.String()), "\n") {
		if !strings.Contains(line, "group rule skipped") {
			continue
		}
		for _, name := range []string{"acme", "gone-role", "sleeping", "team-lead", "usage-viewer", "alpha-admins"} {
			if strings.Contains(line, name) {
				t.Errorf("the line of a skipped rule names %q: %s", name, line)
			}
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatal(err)
		}
		n, ok := rec["rule"].(float64)
		if !ok {
			t.Errorf("the line of a skipped rule does not carry the position of the rule: %s", line)
		}
		positions = append(positions, n)
	}
	if len(positions) != 2 || positions[0]+positions[1] != 7 {
		t.Errorf("rules skipped at positions %v, want 3 (the missing role) and 4 (the inactive one)", positions)
	}
}

// TestGroupRulesResolveInTheTransaction is part of T-882: the custom roles that group rules give are read in the
// transaction that assigns them, FOR SHARE, so that a role deleted meanwhile is not assigned, and all of them are
// found, whatever the number of roles of the tenant.
func TestGroupRulesResolveInTheTransaction(t *testing.T) {
	t.Parallel()
	idp := dbtest.FakeOrganizationIDP(t, map[string]fakeidp.Claims{"ada": people["ada"]})
	w := NewWorld(t, Config{}, idp)
	org := w.Organization(t)
	acme, _ := org.Tenant(t, "acme")
	tid := mustTenant(t, acme)
	d := w.DB
	// One more than a page: zzz-last sorts after the first hundred roles.
	d.CustomRole(t, tid, "aa-raced", "member:read")
	for i := 0; i < 100; i++ {
		d.CustomRole(t, tid, fmt.Sprintf("m-%03d", i), "member:read")
	}
	d.CustomRole(t, tid, "zzz-last", "member:read")
	w.Seed(t, org, idp, dbtest.WithAutoProvision(), dbtest.WithGroupRules("tenant:acme:aa-raced=alpha-admins", "tenant:acme:zzz-last=alpha-admins"))

	// A deletion of aa-raced holds the row while the sign-in runs, and commits once the sign-in
	// waits for it (or has finished).
	c := t.Context()
	tx, err := d.Super(t).Begin(c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(c) }()
	if _, err := tx.Exec(c, "SELECT 1 FROM pandokos.tenant_role WHERE tenant_id = $1::uuid AND name = 'aa-raced' FOR UPDATE", acme); err != nil {
		t.Fatal(err)
	}
	done := make(chan apitest.Hop, 1)
	go func() {
		_, hops := w.SignIn(t, org.Name, idp, "ada")
		done <- Last(hops)
	}()
	var end apitest.Hop
	finished := false
	for deadline := time.Now().Add(15 * time.Second); !finished && time.Now().Before(deadline); {
		var waiting int
		if err := tx.QueryRow(c, "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		select {
		case end = <-done:
			finished = true
		case <-time.After(50 * time.Millisecond):
		}
	}
	if _, err := tx.Exec(c, "DELETE FROM pandokos.tenant_role WHERE tenant_id = $1::uuid AND name = 'aa-raced'", acme); err != nil {
		t.Errorf("the role could not be deleted: the sign-in assigned it while its deletion held the row: %v", err)
	}
	if err := tx.Commit(c); err != nil {
		t.Errorf("commit of the deletion: %v", err)
	}
	if !finished {
		select {
		case end = <-done:
		case <-time.After(15 * time.Second):
			t.Fatal("the sign-in did not finish after the deletion")
		}
	}
	if end.Location != "/console" {
		t.Fatalf("the sign-in ends with %d %q", end.Status, end.Location)
	}
	list := federated(t, org)
	if len(list) != 1 {
		t.Fatalf("%d federated users", len(list))
	}
	if got := tenantRoles(t, w, acme, list[0]["id"].(string)); got != "zzz-last:idp" {
		t.Errorf("the roles given in acme: %q, want zzz-last:idp (the role beyond the first page; not the deleted one)", got)
	}
}
