package isolation

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestMembersAPI is T-826: the member operations across tenants and across the managing rule.
func TestMembersAPI(t *testing.T) {
	t.Parallel()
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	d := api.DB
	ta, keyA := api.Tenant(t, "tenant-a")
	tb, keyB := api.Tenant(t, "tenant-b")
	ida, _ := tenant.ParseID(ta.ID)
	idb, _ := tenant.ParseID(tb.ID)

	mine := d.TenantUser(t, ida, "a.managed", []string{"tenant-admin"})
	organizationName := dbText(t, d, `SELECT name FROM pandokos.organization WHERE id = $1::uuid`, d.OrganizationOf(t, ida).String())
	shared := d.SeedOrganizationUser(t, d.OrganizationOf(t, ida), "shared.member") // a member the tenant does not manage
	d.Member(t, ida, shared.ID, []string{"tenant-admin"})
	theirs := d.TenantUser(t, idb, "b.managed", []string{"tenant-admin"})
	outsider := d.PlatformUser(t, "outsider", []string{"platform-admin"}) // no membership anywhere
	adminB := d.TenantUser(t, idb, "b.admin", []string{"tenant-admin"})

	session := func(who dbtest.Person) *apitest.Browser {
		b := api.NewBrowser()
		b.MustSignIn(t, who.Username, who.Password)
		return b
	}
	bOutsider, bAdminB := session(outsider), session(adminB)

	// Every member operation, with tenant B's credential (key or session) on tenant A's path: 404.
	n := 0
	before := api.Snapshot(t, "audit_event", "platform_audit_event", "user_session", "signin_throttle")
	for _, op := range adminapi.Operations {
		if !strings.Contains(op.Path, "/members") {
			continue
		}
		n++
		call := apitest.CallFor(t, op, apitest.Params{Tenant: ta.ID, User: mine.ID})
		for name, do := range map[string]func() *apitest.Response{
			"B's key":     func() *apitest.Response { return api.Do(t, call.Method, call.Path, keyB, call.Body, nil) },
			"B's session": func() *apitest.Response { return bAdminB.Do(t, call.Method, call.Path, call.Body, nil) },
			"a session of a user that is no member of A": func() *apitest.Response { return bOutsider.Do(t, call.Method, call.Path, call.Body, nil) },
		} {
			r := do()
			if r.Status != 404 || !strings.Contains(string(r.Body), `"code":"not_found"`) {
				t.Errorf("%s with %s on tenant A's path: %d %s, want 404 not_found", op.ID, name, r.Status, r.Body)
			}
		}
	}
	if n != 10 {
		t.Errorf("%d member operations, want 10", n)
	}
	if after := api.Snapshot(t, "audit_event", "platform_audit_event", "user_session", "signin_throttle"); after != before {
		t.Error("a request across tenants changed a row")
	}
	// The answer is the one for a tenant that does not exist.
	unknown := api.Do(t, "GET", "/v1/tenants/"+apitest.NoUser+"/members", keyB, nil, nil)
	cross := api.Do(t, "GET", "/v1/tenants/"+ta.ID+"/members", keyB, nil, nil)
	if unknown.Status != 404 || cross.Status != 404 {
		t.Errorf("unknown %d, cross %d", unknown.Status, cross.Status)
	}
	if normalizeBody(unknown) != normalizeBody(cross) {
		t.Errorf("a tenant that exists is told apart from one that does not:\n%s\n%s", unknown.Body, cross.Body)
	}

	// A tenant administrator cannot act on the account of a member the tenant does not manage.
	adminA := d.TenantUser(t, ida, "a.admin", []string{"tenant-admin"})
	bAdminA := session(adminA)
	for _, path := range []string{"/reset-password", "/disable", "/unlock", "/revoke-sessions", "/enable"} {
		body := map[string]any{}
		if path == "/reset-password" {
			body = map[string]any{"reason": "test"} // required since sprint 4.3
		}
		for name, do := range map[string]func() *apitest.Response{
			"A's key": func() *apitest.Response {
				return api.Do(t, "POST", "/v1/tenants/"+ta.ID+"/members/"+shared.ID+path, keyA, body, nil)
			},
			"A's session": func() *apitest.Response {
				return bAdminA.Do(t, "POST", "/v1/tenants/"+ta.ID+"/members/"+shared.ID+path, body, nil)
			},
		} {
			if r := do(); r.Status != 409 || !strings.Contains(string(r.Body), `"code":"invalid_state"`) {
				t.Errorf("%s %s on a member of the organization: %d %s, want 409 invalid_state", name, path, r.Status, r.Body)
			}
		}
	}
	// Nothing changed: the shared user still signs in with its password and is active.
	if r := api.NewBrowser().Do(t, http.MethodPost, "/v1/auth/sign-in", map[string]any{"organization": organizationName, "username": shared.Username, "password": shared.Password}, nil); r.Status != 200 {
		t.Errorf("the member of the organization after the refused operations: %d %s", r.Status, r.Body)
	}
	// A tenant administrator does not see a user of another tenant, however it asks.
	for name, r := range map[string]*apitest.Response{
		"get":     api.Do(t, "GET", "/v1/tenants/"+ta.ID+"/members/"+theirs.ID, keyA, nil, nil),
		"disable": api.Do(t, "POST", "/v1/tenants/"+ta.ID+"/members/"+theirs.ID+"/disable", keyA, map[string]any{}, nil),
		"reset":   api.Do(t, "POST", "/v1/tenants/"+ta.ID+"/members/"+theirs.ID+"/reset-password", keyA, map[string]any{"reason": "test"}, nil),
		"list":    api.Do(t, "GET", "/v1/tenants/"+ta.ID+"/members?username="+theirs.Username, keyA, nil, nil),
	} {
		if name == "list" {
			if r.Status != 200 || strings.Contains(string(r.Body), theirs.ID) {
				t.Errorf("list filtered by the username of B's user: %d %s", r.Status, r.Body)
			}
			continue
		}
		if r.Status != 404 {
			t.Errorf("%s: %d %s, want 404", name, r.Status, r.Body)
		}
	}
	if r := api.NewBrowser().SignIn(t, theirs.Username, theirs.Password); r.Status != 200 {
		t.Errorf("the user of tenant B after A's attempts: %d", r.Status)
	}
	// The platform's list shows neither tenant's users; the member lists show their own.
	var l adminapi.MemberList
	r := api.Do(t, "GET", "/v1/tenants/"+ta.ID+"/members?limit=200", keyA, nil, nil)
	if r.Status != http.StatusOK {
		t.Fatalf("list members: %d %s", r.Status, r.Body)
	}
	r.JSON(t, &l)
	seen, ids := map[string]bool{}, map[string]bool{}
	for _, m := range l.Items {
		seen[m.Username], ids[m.UserID] = true, true
	}
	if !seen["a.managed"] || !ids[shared.ID] || !seen["a.admin"] || seen["b.managed"] || seen["b.admin"] || seen["outsider"] {
		t.Errorf("the members of A: %v", seen)
	}
}

func normalizeBody(r *apitest.Response) string {
	s := string(r.Body)
	for _, id := range []string{r.Header.Get("X-Pandokos-Request-Id")} {
		if id != "" {
			s = strings.ReplaceAll(s, id, "ID")
		}
	}
	return s
}

// TestMembersUsernameOfOrganizationUsers is T-2572: the username of an organization's user is told to the tenants
// that the user is a member of, and to no other, and a tenant's session reads no account of an organization.
func TestMembersUsernameOfOrganizationUsers(t *testing.T) {
	t.Parallel()
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	d := api.DB
	// Two tenants of one organization, and a tenant of another.
	ta, keyA := api.Tenant(t, "tenant-a")
	tb, keyB := api.Tenant(t, "tenant-b")
	tcID, keyC := api.Organization(t, apitest.UniqueName("other"), 5).Tenant(t, "tenant-c")
	ida, _ := tenant.ParseID(ta.ID)
	idb, _ := tenant.ParseID(tb.ID)
	idc, _ := tenant.ParseID(tcID)
	mine, theirs := d.OrganizationOf(t, ida), d.OrganizationOf(t, idc)
	if d.OrganizationOf(t, idb) != mine || theirs == mine {
		t.Fatal("the tenants are not in the organizations the test needs")
	}

	member := d.SeedOrganizationUser(t, mine, "in.a")
	d.Member(t, ida, member.ID, []string{"tenant-admin"})
	noMember := d.SeedOrganizationUser(t, mine, "in.none")
	elsewhere := d.SeedOrganizationUser(t, mine, "in.b")
	d.Member(t, idb, elsewhere.ID, []string{"tenant-admin"})
	// The same names in the other organization.
	namesake := d.SeedOrganizationUser(t, theirs, "in.a")
	d.Member(t, idc, namesake.ID, []string{"tenant-admin"})
	stranger := d.SeedOrganizationUser(t, theirs, "only.there")
	d.Member(t, idc, stranger.ID, []string{"tenant-admin"})

	list := func(tid, key, username string) (ids []string) {
		t.Helper()
		r := api.Do(t, "GET", "/v1/tenants/"+tid+"/members?username="+username, key, nil, nil)
		if r.Status != http.StatusOK {
			t.Fatalf("list the members named %s: %d %s", username, r.Status, r.Body)
		}
		var l adminapi.MemberList
		r.JSON(t, &l)
		for _, m := range l.Items {
			if m.Username != username {
				t.Errorf("the members named %s hold %q", username, m.Username)
			}
			ids = append(ids, m.UserID)
		}
		return ids
	}
	for _, c := range []struct {
		tenant, key, username string
		want                  []string
	}{
		{ta.ID, keyA, "in.a", []string{member.ID}},
		{tcID, keyC, "in.a", []string{namesake.ID}},
		{tb.ID, keyB, "in.a", nil},
		{ta.ID, keyA, noMember.Username, nil},
		{ta.ID, keyA, elsewhere.Username, nil},
		{ta.ID, keyA, stranger.Username, nil},
		{ta.ID, keyA, "unknown.name", nil},
	} {
		if got := list(c.tenant, c.key, c.username); !slices.Equal(got, c.want) {
			t.Errorf("the members of %s named %s are %v, want %v", c.tenant, c.username, got, c.want)
		}
	}
	for _, who := range []dbtest.Person{noMember, elsewhere, stranger, namesake} {
		if r := api.Do(t, "GET", "/v1/tenants/"+ta.ID+"/members/"+who.ID, keyA, nil, nil); r.Status != 404 || strings.Contains(string(r.Body), who.Username) {
			t.Errorf("tenant A reads a user that is no member: %d %s", r.Status, r.Body)
		}
	}
	for name, path := range map[string]string{"with the filter": "?username=in.a", "without": ""} {
		if r := api.Do(t, "GET", "/v1/tenants/"+ta.ID+"/members"+path, keyB, nil, nil); r.Status != 404 {
			t.Errorf("tenant B's key on A's members %s: %d %s", name, r.Status, r.Body)
		}
	}
	all := api.Do(t, "GET", "/v1/tenants/"+ta.ID+"/members?limit=200", keyA, nil, nil)
	for _, name := range []string{noMember.Username, elsewhere.Username, stranger.Username} {
		if strings.Contains(string(all.Body), name) {
			t.Errorf("the members of A name %s: %s", name, all.Body)
		}
	}

	// The role of the administration API, in the session of tenant A: no row, though the member's account is there.
	conn := d.Connect(t, "admin")
	if err := inSession(t, conn, sessions(ida)[0], func(ctx context.Context, tx pgx.Tx) error {
		for _, table := range []string{"organization_local_account", "organization_user"} {
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM pandokos."+table).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("a tenant's session reads %d rows of %s", n, table)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
