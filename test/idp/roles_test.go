//go:build idp

package idp

import (
	"reflect"
	"sort"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
)

// TestKeycloakLimitedRole is T-893: a Keycloak user whose group maps to platform-auditor signs in; getMe reports the
// permissions of the role and nothing else; a write is 403 (UC-08).
func TestKeycloakLimitedRole(t *testing.T) {
	p := startPeople(t, nil)
	who := person(t, "bob")
	kc := newKeycloakAdmin(t)
	if err := kc.setGroup(who.username, groupSecond, true); err != nil {
		t.Fatalf("put %s in %s: %v", who.username, groupSecond, err)
	}
	t.Cleanup(func() { _ = kc.setGroup(who.username, groupSecond, false) })

	b := p.browser()
	if end := p.signIn(t, b, who); end.Status != 303 {
		t.Fatalf("the sign-in ended with %d %q", end.Status, end.Location)
	}
	m := me(t, b)
	if !reflect.DeepEqual(m.Roles, []string{"platform-auditor"}) || len(m.Memberships) != 0 {
		t.Fatalf("roles %v, memberships %+v, want platform-auditor alone", m.Roles, m.Memberships)
	}
	want := append([]string(nil), apitest.Golden(t)["platform-auditor"]...)
	want = append(want, "session:self")
	sort.Strings(want)
	if !reflect.DeepEqual(m.Permissions, want) {
		t.Errorf("the permissions: %v, want exactly those of platform-auditor and the person's own %v", m.Permissions, want)
	}
	if r := b.Do(t, "GET", "/v1/organizations", nil, nil); r.Status != 200 {
		t.Errorf("the auditor reads the organizations: %d %s", r.Status, r.Body)
	}
	r := b.Do(t, "POST", "/v1/organizations", map[string]any{"name": "by-auditor", "max_tenants": 1}, nil)
	if r.Status != 403 || r.Problem() != "forbidden" {
		t.Errorf("an auditor creates an organization: %d %s, want 403 forbidden", r.Status, r.Body)
	}
}
