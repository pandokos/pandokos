package cbadmin_test

// Which connections of an organization's tenants use one of its applications (sprint 15.4, section 5.6): T-1848.

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/apitest"
)

type applicationConnection struct {
	TenantID   string `json:"tenant_id"`
	Connection string `json:"connection"`
	Enabled    bool   `json:"enabled"`
	Consented  bool   `json:"consented"`
}

func (w *orgWorld) usedBy(t *testing.T, app string, limit int) (all []applicationConnection) {
	t.Helper()
	cursor := ""
	for range 20 {
		path := "/oauth-applications/" + app + "/connections?limit=" + string(rune('0'+limit))
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		r := w.org.Do(t, "GET", path, nil, nil)
		if r.Status != 200 {
			t.Fatalf("%s: %d %s", path, r.Status, r.Body)
		}
		var page struct {
			Items      []applicationConnection `json:"items"`
			NextCursor string                  `json:"next_cursor"`
		}
		r.JSON(t, &page)
		if len(page.Items) > limit {
			t.Fatalf("a page of %d", len(page.Items))
		}
		all = append(all, page.Items...)
		if cursor = page.NextCursor; cursor == "" {
			return all
		}
	}
	t.Fatal("the pages do not end")
	return nil
}

func TestApplicationConnections(t *testing.T) {
	t.Parallel()
	w := newOrgWorld(t, true)
	w.put(t, "crm-app", appBody())
	w.put(t, "mail-app", appBody())
	second, secondKey := w.org.Tenant(t, apitest.UniqueName("apps"))
	other := &orgWorld{world: &world{api: w.api, tid: second, owner: secondKey}, org: w.org}
	consented := w.connect(t, "crm", "crm-app")
	w.consented(t, consented.ID, true)
	stale := w.connect(t, "stale", "crm-app")
	w.consented(t, stale.ID, true)
	w.exec(t, `UPDATE pandokos.connection_grant SET application_version = application_version + 1 WHERE connection_id = $1::uuid`, stale.ID)
	// F-44: a token with no expiry and no refresh token is a consent that works; one that expired is not.
	endless := w.connect(t, "endless", "crm-app")
	w.consented(t, endless.ID, false)
	w.exec(t, `UPDATE pandokos.connection_grant SET access_expires_at = NULL WHERE connection_id = $1::uuid`, endless.ID)
	ended := w.connect(t, "ended", "crm-app")
	w.consented(t, ended.ID, false)
	w.exec(t, `UPDATE pandokos.connection_grant SET access_expires_at = now() - interval '1 second' WHERE connection_id = $1::uuid`, ended.ID)
	for name, status := range map[string]string{"endless": "ready", "ended": "consent_required"} {
		var view connectionJSON
		if w.do(t, "GET", w.path(name), nil).JSON(t, &view); view.Status != status {
			t.Errorf("the tenant reads %s as %q, want %q", name, view.Status, status)
		}
	}
	w.connect(t, "bare", "crm-app")
	w.connect(t, "mail", "mail-app")
	w.create(t, body("static"))
	other.connect(t, "crm", "crm-app")
	w.patch(t, "bare", obj{"enabled": false})

	// An application of another organization with the same name and a connection of it.
	foreignOrg := w.api.Organization(t, apitest.UniqueName("foreign"), 10)
	foreignTenant, foreignKey := foreignOrg.Tenant(t, apitest.UniqueName("foreign"))
	foreign := &orgWorld{world: &world{api: w.api, tid: foreignTenant, owner: foreignKey}, org: foreignOrg}
	foreign.put(t, "crm-app", appBody())
	foreign.put(t, "theirs", appBody())
	foreign.connect(t, "crm", "crm-app")

	want := []applicationConnection{
		{w.tid, "bare", false, false}, {w.tid, "crm", true, true}, {w.tid, "stale", true, false},
		{w.tid, "endless", true, true}, {w.tid, "ended", true, false}, {second, "crm", true, false},
	}
	slices.SortStableFunc(want, func(a, b applicationConnection) int { return strings.Compare(a.TenantID, b.TenantID) })
	for _, limit := range []int{1, 2, 9} {
		got := w.usedBy(t, "crm-app", limit)
		same := len(got) == len(want)
		for _, g := range got {
			same = same && slices.Contains(want, g)
		}
		if !same || !slices.IsSortedFunc(got, func(a, b applicationConnection) int { return strings.Compare(a.TenantID, b.TenantID) }) {
			t.Errorf("limit %d: %+v, want %+v", limit, got, want)
		}
	}
	for _, app := range []string{"theirs", "nothing"} {
		if r := w.org.Do(t, "GET", "/oauth-applications/"+app+"/connections", nil, nil); r.Status != 404 {
			t.Errorf("%s: %d %s", app, r.Status, r.Body)
		}
	}
	for who, key := range map[string]string{"the tenant": w.owner, "the platform": w.api.PlatformKey(), "another organization": foreignOrg.AdminKey} {
		if r := w.api.Do(t, "GET", w.org.Path("/oauth-applications/crm-app/connections"), key, nil, nil); r.Status != 403 && r.Status != 404 {
			t.Errorf("%s: %d", who, r.Status)
		}
	}

	// The function itself, as the administration calls it.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db := w.api.DB.Open(t, store.RoleAdmin)
	org, err := organization.ParseID(w.org.ID)
	if err != nil {
		t.Fatal(err)
	}
	var app, theirs string
	w.api.DB.SuperQueryRow(t, `SELECT id::text FROM pandokos.organization_oauth_application WHERE organization_id = '`+w.org.ID+`'::uuid AND name = 'crm-app'`, &app)
	w.api.DB.SuperQueryRow(t, `SELECT id::text FROM pandokos.organization_oauth_application WHERE organization_id = '`+foreignOrg.ID+`'::uuid AND name = 'crm-app'`, &theirs)
	const call = `SELECT count(*)::int, current_setting('app.tenant_id', true) FROM pandokos.organization_oauth_application_connections($1::uuid, NULL, NULL, 100)`
	read := func(tx store.Tx, ctx context.Context, id string) (n int, tenantSetting string, err error) {
		var s *string
		if err = tx.QueryRow(ctx, call, id).Scan(&n, &s); s != nil {
			tenantSetting = *s
		}
		return n, tenantSetting, err
	}
	for what, c := range map[string]struct {
		id   string
		want int
	}{"the organization's": {app, 6}, "a foreign one": {theirs, 0}} {
		if err := db.WithOrganization(ctx, org, func(ctx context.Context, tx store.Tx) error {
			n, setting, err := read(tx, ctx, c.id)
			if err == nil && (n != c.want || setting != "") {
				t.Errorf("%s application: %d rows, app.tenant_id %q after", what, n, setting)
			}
			return err
		}); err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	if err := db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		n, setting, err := read(tx, ctx, app)
		if err == nil && (n != 0 || setting != "") {
			t.Errorf("in a session with no organization: %d rows, app.tenant_id %q", n, setting)
		}
		return err
	}); err != nil {
		t.Error(err)
	}
	if err := db.WithTenant(ctx, tenantOf(t, w.tid), func(ctx context.Context, tx store.Tx) error {
		n, setting, err := read(tx, ctx, app)
		if err == nil && (n != 0 || setting != w.tid) {
			t.Errorf("in a tenant's session: %d rows, app.tenant_id %q", n, setting)
		}
		return err
	}); err != nil {
		t.Error(err)
	}
}
