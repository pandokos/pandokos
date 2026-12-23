package cbadmin_test

// The oversight of connections by the platform and by an organization (sprint 15.4, section 5.5): T-1844 to T-1847
// and T-1864.

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

// overseer is one of the two levels that oversee the connections of a tenant.
type overseer struct {
	level string
	key   string
	// base is the path of the connections of a tenant at the level.
	base func(tid string) string
}

func overseers(w *orgWorld) []overseer {
	return []overseer{
		{"platform", w.api.PlatformKey(), func(tid string) string { return "/v1/tenant-connections/" + tid }},
		{"organization", w.org.AdminKey, func(tid string) string { return w.org.Path("/tenants/" + tid + "/connections") }},
	}
}

func (o overseer) do(t *testing.T, w *orgWorld, method, sub string, body any) *apitest.Response {
	t.Helper()
	return w.api.Do(t, method, o.base(w.tid)+sub, o.key, body, nil)
}

type stoppedJSON struct {
	By     string    `json:"by"`
	Reason string    `json:"reason"`
	At     time.Time `json:"at"`
}

type overseenJSON struct {
	ID                string       `json:"id"`
	Enabled           bool         `json:"enabled"`
	Status            string       `json:"status"`
	Stopped           *stoppedJSON `json:"stopped"`
	Credential        *struct{}    `json:"credential"`
	Grant             *grantJSON   `json:"grant"`
	ServiceRevocation string       `json:"service_revocation"`
}

func (o overseer) change(t *testing.T, w *orgWorld, name, action string) overseenJSON {
	t.Helper()
	r := o.do(t, w, "POST", "/"+name+"/"+action, obj{"reason": "a reason of " + o.level})
	if r.Status != 200 {
		t.Fatalf("%s %ss %s: %d %s", o.level, action, name, r.Status, r.Body)
	}
	var out overseenJSON
	r.JSON(t, &out)
	return out
}

// oversightWorld is a tenant of an organization with a connection of each kind that holds something: a stored value,
// a client secret with a token, and a consent.
func oversightWorld(t *testing.T) *orgWorld {
	t.Helper()
	w := newOrgWorld(t, true)
	w.put(t, "crm-app", appBody())
	w.create(t, body("static"))
	w.write(t, "static", "a-stored-value")
	cc := w.oauth(t, "POST", w.path(), body("machine", obj{"scheme": ccScheme()}), 201)
	w.write(t, "machine", "a-client-value")
	w.obtained(t, cc.ID)
	person := w.connect(t, "person", "crm-app")
	w.consented(t, person.ID, true)
	return w
}

func (w *orgWorld) connectionID(t *testing.T, name string) string {
	t.Helper()
	return w.get(t, name).ID
}

// held counts what the connection holds.
func (w *orgWorld) held(t *testing.T, id string) (credentials, grants, consents, revocations int) {
	t.Helper()
	of := func(table string) int {
		return w.count(t, `SELECT count(*)::int FROM pandokos.`+table+` WHERE connection_id = $1::uuid`, id)
	}
	return of("connection_credential"), of("connection_grant"), of("connection_consent"), of("connection_revocation")
}

func (w *orgWorld) auditOf(t *testing.T, action, id string) (rows []dbtest.AuditRow) {
	t.Helper()
	for _, r := range w.api.DB.AuditRows(t, tenantOf(t, w.tid)) {
		if r.Action == action && r.ResourceID == id {
			rows = append(rows, r)
		}
	}
	return rows
}

func (w *orgWorld) settingsVersion(t *testing.T, id string) int {
	t.Helper()
	return w.count(t, `SELECT settings_version FROM pandokos.connection WHERE id = $1::uuid`, id)
}

// documents are the members of the answers, to compare what two principals read.
func documents(t *testing.T, r *apitest.Response) map[string]any {
	t.Helper()
	if r.Status != 200 {
		t.Fatalf("%d %s", r.Status, r.Body)
	}
	var out map[string]any
	r.JSON(t, &out)
	return out
}

// T-1844: the platform lists and reads what the tenant reads; a disable needs a reason, writes the stop and the
// audit row, is not repeated, keeps the stored grant, and the tenant enables the connection again.
func TestPlatformOversightReadAndDisable(t *testing.T) {
	t.Parallel()
	w := oversightWorld(t)
	p := overseers(w)[0]
	for _, sub := range []string{"", "?limit=2", "/static", "/machine", "/person"} {
		theirs, mine := documents(t, p.do(t, w, "GET", sub, nil)), documents(t, w.do(t, "GET", w.path()+sub, nil))
		if sub == "?limit=2" {
			delete(theirs, "next_cursor")
			delete(mine, "next_cursor")
		}
		if !reflect.DeepEqual(theirs, mine) {
			t.Errorf("%q: the platform reads %v, the tenant %v", sub, theirs, mine)
		}
	}

	id := w.connectionID(t, "person")
	before := w.settingsVersion(t, id)
	for what, b := range map[string]any{"no body": nil, "no reason": obj{}, "an empty reason": obj{"reason": ""},
		"another member": obj{"reason": "r", "secret": "x"}, "a reason too long": obj{"reason": strings.Repeat("x", 501)}} {
		if r := p.do(t, w, "POST", "/person/disable", b); r.Status != 400 {
			t.Errorf("%s: %d %s", what, r.Status, r.Body)
		}
	}
	got := p.change(t, w, "person", "disable")
	if got.Enabled || got.Stopped == nil || got.Stopped.By != "platform" || got.Stopped.Reason != "a reason of platform" || got.Stopped.At.IsZero() || got.Grant == nil {
		t.Errorf("disabled: %+v %+v", got, got.Stopped)
	}
	rows := w.auditOf(t, "connection.disable", id)
	if len(rows) != 1 || rows[0].Reason != "a reason of platform" || rows[0].Detail["by"] != "platform" || rows[0].Detail["name"] != "person" ||
		rows[0].ResourceType != "connection" || rows[0].ActorID == "" || rows[0].ActorName == "" {
		t.Fatalf("the audit rows: %+v", rows)
	}
	if again := p.change(t, w, "person", "disable"); again.Stopped == nil || !again.Stopped.At.Equal(got.Stopped.At) {
		t.Errorf("repeated: %+v", again.Stopped)
	}
	if n := len(w.auditOf(t, "connection.disable", id)); n != 1 {
		t.Errorf("%d audit rows after a repeat", n)
	}
	if _, grants, _, _ := w.held(t, id); grants != 1 || w.settingsVersion(t, id) != before {
		t.Errorf("the disable keeps the grant: %d, version %d was %d", grants, w.settingsVersion(t, id), before)
	}
	var seen overseenJSON
	w.do(t, "GET", w.path("person"), nil).JSON(t, &seen)
	if seen.Stopped == nil || seen.Stopped.By != "platform" || seen.Stopped.Reason != "a reason of platform" {
		t.Errorf("the tenant reads the stop: %+v", seen.Stopped)
	}

	// The tenant enables it again.
	r := w.do(t, "PATCH", w.path("person"), obj{"enabled": true})
	var enabled overseenJSON
	r.JSON(t, &enabled)
	if r.Status != 200 || !enabled.Enabled || enabled.Stopped != nil || strings.Contains(string(r.Body), "stopped") {
		t.Errorf("enabled: %d %s", r.Status, r.Body)
	}
	rows = w.auditOf(t, "connection.update", id)
	if len(rows) != 1 || rows[0].Detail["stop_cleared"] != "platform" {
		t.Errorf("the update's row: %+v", rows)
	}

	// A connection the tenant had disabled itself gains the stop.
	w.patch(t, "static", obj{"enabled": false})
	if got := p.change(t, w, "static", "disable"); got.Stopped == nil || got.Stopped.By != "platform" {
		t.Errorf("a disabled connection: %+v", got)
	}

	for what, path := range map[string]string{
		"an unknown tenant":     "/v1/tenant-connections/01890000-0000-7000-8000-000000000001",
		"an unknown connection": "/v1/tenant-connections/" + w.tid + "/nothing",
	} {
		if r := w.api.Do(t, "GET", path, w.api.PlatformKey(), nil, nil); r.Status != 404 {
			t.Errorf("%s: %d %s", what, r.Status, r.Body)
		}
	}
	if r := p.do(t, w, "POST", "/nothing/disable", obj{"reason": "r"}); r.Status != 404 {
		t.Errorf("disable of an unknown connection: %d", r.Status)
	}
}

// T-1845: a revocation by the type of the connection; a second writes nothing; no consent starts on a stopped one.
func TestOversightRevoke(t *testing.T) {
	t.Parallel()
	w := oversightWorld(t)
	p := overseers(w)[0]
	w.create(t, body("bare"))
	static, machine, person, bare := w.connectionID(t, "static"), w.connectionID(t, "machine"), w.connectionID(t, "person"), w.connectionID(t, "bare")
	if r := w.do(t, "POST", w.path("person", "consent"), nil); r.Status != 200 {
		t.Fatalf("start: %d %s", r.Status, r.Body)
	}
	for _, c := range []struct {
		name, id          string
		credential, grant bool
		serviceRevocation string
		consents, revokes int
	}{
		{"static", static, true, false, "", 0, 0},
		{"machine", machine, true, true, "", 0, 0},
		{"person", person, false, true, "queued", 0, 1},
		{"bare", bare, false, false, "", 0, 0},
	} {
		got := p.change(t, w, c.name, "revoke")
		if got.Enabled || got.Stopped == nil || got.Stopped.By != "platform" || got.Credential != nil || got.Grant != nil || got.ServiceRevocation != c.serviceRevocation {
			t.Errorf("%s: %+v", c.name, got)
		}
		credentials, grants, consents, revocations := w.held(t, c.id)
		if credentials != 0 || grants != 0 || consents != c.consents || revocations != c.revokes {
			t.Errorf("%s holds %d credentials, %d grants, %d consents, %d revocations", c.name, credentials, grants, consents, revocations)
		}
		rows := w.auditOf(t, "connection.revoke", c.id)
		if len(rows) != 1 {
			t.Fatalf("%s: %d audit rows", c.name, len(rows))
		}
		d := rows[0].Detail
		said, _ := d["service_revocation"].(string)
		if d["name"] != c.name || d["by"] != "platform" || d["credential_discarded"] != c.credential || (d["grant_discarded"] == true) != c.grant ||
			said != c.serviceRevocation || rows[0].Reason != "a reason of platform" {
			t.Errorf("%s: the row says %v", c.name, d)
		}
		// A second revocation writes nothing: no audit row, no change of the connection's row, nothing held or queued.
		row := func() (out string) {
			w.api.DB.SuperQueryRow(t, `SELECT to_jsonb(c)::text || ' ' || c.xmin::text FROM pandokos.connection c WHERE id = '`+c.id+`'::uuid`, &out)
			return out
		}
		before, stored := len(w.api.DB.AuditRows(t, tenantOf(t, w.tid))), row()
		p.change(t, w, c.name, "revoke")
		if after := len(w.api.DB.AuditRows(t, tenantOf(t, w.tid))); after != before {
			t.Errorf("%s: a second revoke wrote %d audit rows", c.name, after-before)
		}
		if again := row(); again != stored {
			t.Errorf("%s: a second revoke wrote the connection: %s, was %s", c.name, again, stored)
		}
		if k, g, s, q := w.held(t, c.id); k != 0 || g != 0 || s != consents || q != revocations {
			t.Errorf("%s holds %d, %d, %d, %d after a second revoke", c.name, k, g, s, q)
		}
	}

	// No consent starts on a connection stopped from outside, and nothing is written.
	rows := len(w.api.DB.AuditRows(t, tenantOf(t, w.tid)))
	refused(t, "a consent of a stopped connection", w.do(t, "POST", w.path("person", "consent"), nil), 409, "invalid_state")
	if _, _, consents, _ := w.held(t, person); consents != 0 || len(w.api.DB.AuditRows(t, tenantOf(t, w.tid))) != rows {
		t.Errorf("the refused start wrote %d consents", consents)
	}
}

// T-1846: the four operations of an organization in its tenants; who else is refused; the tenant's row names the
// organization.
func TestOrganizationOversight(t *testing.T) {
	t.Parallel()
	w := oversightWorld(t)
	o := overseers(w)[1]
	id := w.connectionID(t, "static")
	theirs, mine := documents(t, o.do(t, w, "GET", "", nil)), documents(t, w.do(t, "GET", w.path(), nil))
	if !reflect.DeepEqual(theirs, mine) {
		t.Errorf("the organization reads %v, the tenant %v", theirs, mine)
	}
	if !reflect.DeepEqual(documents(t, o.do(t, w, "GET", "/static", nil)), documents(t, w.do(t, "GET", w.path("static"), nil))) {
		t.Error("the organization reads another connection than the tenant")
	}
	if got := o.change(t, w, "static", "disable"); got.Stopped == nil || got.Stopped.By != "organization" || got.Credential == nil {
		t.Errorf("disabled: %+v", got)
	}
	if got := o.change(t, w, "static", "revoke"); got.Stopped == nil || got.Stopped.By != "organization" || got.Credential != nil {
		t.Errorf("revoked: %+v", got)
	}
	var raw string
	w.api.DB.SuperQueryRow(t, `SELECT string_agg(to_jsonb(e)::text, ' ') FROM pandokos.audit_event e WHERE tenant_id = '`+w.tid+`'::uuid AND resource_id = '`+id+`' AND action IN ('connection.disable', 'connection.revoke')`, &raw)
	if strings.Count(raw, w.org.ID) < 2 {
		t.Errorf("the rows do not name the organization: %s", raw)
	}

	other := w.api.Organization(t, apitest.UniqueName("other"), 10)
	foreign, _ := other.Tenant(t, apitest.UniqueName("other"))
	var answers []string
	for _, tid := range []string{foreign, "01890000-0000-7000-8000-000000000001", "nonsense"} {
		r := w.api.Do(t, "GET", o.base(tid), o.key, nil, nil)
		if r.Status != 404 {
			t.Errorf("the tenant %s: %d %s", tid, r.Status, r.Body)
		}
		answers = append(answers, r.Problem())
		if r := w.api.Do(t, "POST", o.base(tid)+"/static/disable", o.key, obj{"reason": "r"}, nil); r.Status != 404 {
			t.Errorf("disable in the tenant %s: %d", tid, r.Status)
		}
	}
	if len(slices.Compact(answers)) != 1 {
		t.Errorf("the refusals differ: %v", answers)
	}
	for who, c := range map[string]struct{ key, path string }{
		"the platform on the organization's routes": {w.api.PlatformKey(), o.base(w.tid)},
		"the organization on the platform's routes": {w.org.AdminKey, "/v1/tenant-connections/" + w.tid},
		"the tenant on the platform's routes":       {w.owner, "/v1/tenant-connections/" + w.tid},
		"the tenant on the organization's routes":   {w.owner, o.base(w.tid)},
	} {
		if r := w.api.Do(t, "GET", c.path, c.key, nil, nil); r.Status != 403 && r.Status != 404 {
			t.Errorf("%s: %d %s", who, r.Status, r.Body)
		}
	}
}

// T-1847: what the oversight is not.
func TestOversightIsNotAdministration(t *testing.T) {
	t.Parallel()
	w := oversightWorld(t)
	w.create(t, body("bare"))
	levels := overseers(w)
	platformKey := func(role string) string {
		t.Helper()
		r := w.api.Do(t, "POST", "/v1/platform-keys", w.api.PlatformKey(), obj{"description": "test", "role": role}, nil)
		var k struct {
			Secret string `json:"secret"`
		}
		if r.Status != 201 {
			t.Fatalf("a platform key of %s: %d %s", role, r.Status, r.Body)
		}
		r.JSON(t, &k)
		return k.Secret
	}
	type principal struct {
		level        int
		key          string
		read, revoke bool
	}
	for who, c := range map[string]principal{
		"platform-admin":       {0, w.api.PlatformKey(), true, true},
		"platform-auditor":     {0, platformKey("platform-auditor"), true, false},
		"organization-admin":   {1, w.org.AdminKey, true, true},
		"organization-auditor": {1, w.org.CallerWith(t, "organization-auditor").Key, true, false},
		"organization-billing": {1, w.org.CallerWith(t, "organization-billing").Key, false, false},
	} {
		level := levels[c.level]
		level.key = c.key
		for _, op := range []struct {
			method, sub string
			allowed     bool
		}{{"GET", "", c.read}, {"GET", "/static", c.read}, {"POST", "/bare/disable", c.revoke}, {"POST", "/bare/revoke", c.revoke}} {
			var b any
			if op.method == "POST" {
				b = obj{"reason": "r"}
			}
			r := level.do(t, w, op.method, op.sub, b)
			switch {
			case op.allowed && r.Status != 200:
				t.Errorf("%s: %s %s: %d %s", who, op.method, op.sub, r.Status, r.Body)
			case !op.allowed && r.Status != 403:
				t.Errorf("%s: %s %s: %d, want 403", who, op.method, op.sub, r.Status)
			}
		}
	}

	// No oversight operation takes a member but the reason.
	for _, o := range levels {
		for _, action := range []string{"disable", "revoke"} {
			for _, member := range []string{"secret", "enabled", "name", "credential", "scheme"} {
				if r := o.do(t, w, "POST", "/static/"+action, obj{"reason": "r", member: "x"}); r.Status != 400 {
					t.Errorf("%s %s takes %s: %d", o.level, action, member, r.Status)
				}
			}
		}
	}
	// The overseers change nothing as the tenant does.
	for _, o := range levels {
		for _, op := range []struct {
			method, path string
			body         any
		}{
			{"POST", w.path(), body("new")}, {"PATCH", w.path("static"), obj{"enabled": true}}, {"DELETE", w.path("static"), nil},
			{"PUT", w.path("static", "credential"), obj{"secret": "x"}}, {"DELETE", w.path("static", "credential"), nil},
			{"POST", w.path("person", "consent"), nil}, {"DELETE", w.path("person", "consent"), nil},
		} {
			if r := w.api.Do(t, op.method, op.path, o.key, op.body, nil); r.Status != 403 && r.Status != 404 {
				t.Errorf("%s: %s %s: %d", o.level, op.method, op.path, r.Status)
			}
		}
	}
	for _, role := range authz.Roles() {
		if role.Scope != authz.ScopeTenant && slices.Contains(role.Permissions, "connection:use") {
			t.Errorf("the role %s holds connection:use", role.Name)
		}
	}
}

// T-1864: the oversight of a tenant that is not active.
func TestOversightOfATenantThatIsNotActive(t *testing.T) {
	t.Parallel()
	for i, level := range []string{"platform", "organization"} {
		t.Run(level, func(t *testing.T) {
			t.Parallel()
			w := oversightWorld(t)
			o := overseers(w)[i]
			person, bare := w.connectionID(t, "person"), w.connect(t, "bare", "crm-app").ID
			if r := w.do(t, "POST", w.path("person", "consent"), nil); r.Status != 200 {
				t.Fatalf("start: %d %s", r.Status, r.Body)
			}
			w.api.DB.SuperExecReplica(t, "suspend", `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid`, w.tid)
			documents(t, o.do(t, w, "GET", "", nil))
			documents(t, o.do(t, w, "GET", "/person", nil))
			if got := o.change(t, w, "static", "disable"); got.Stopped == nil || got.Stopped.By != level {
				t.Errorf("disabled: %+v", got)
			}
			if got := o.change(t, w, "static", "revoke"); got.Credential != nil || got.ServiceRevocation != "" {
				t.Errorf("revoked: %+v", got)
			}
			for _, c := range []struct{ name, id, want string }{{"person", person, "not_sent"}, {"bare", bare, "nothing_to_revoke"}} {
				got := o.change(t, w, c.name, "revoke")
				_, grants, consents, revocations := w.held(t, c.id)
				if got.ServiceRevocation != c.want || got.Grant != nil || grants != 0 || consents != 0 || revocations != 0 {
					t.Errorf("%s: %+v; %d grants, %d consents, %d revocations", c.name, got, grants, consents, revocations)
				}
				rows := w.auditOf(t, "connection.revoke", c.id)
				if len(rows) != 1 || rows[0].Detail["service_revocation"] != c.want {
					t.Errorf("%s: the rows %+v", c.name, rows)
				}
			}
		})
	}

	t.Run("deleting and deleted", func(t *testing.T) {
		t.Parallel()
		w := oversightWorld(t)
		tid := tenantOf(t, w.tid)
		w.api.DB.RequestDeletion(t, tid, time.Now().Add(-time.Minute))
		w.api.DB.AgeDeletion(t, tid)
		w.api.DB.StepDeletion(t, tid, 100)
		var state string
		w.api.DB.SuperQueryRow(t, `SELECT state FROM pandokos.tenant WHERE id = '`+w.tid+`'::uuid`, &state)
		if state != "deleting" {
			t.Fatalf("the tenant is %s", state)
		}
		snapshot := func() (string, int) {
			var out string
			w.api.DB.SuperQueryRow(t, `SELECT coalesce(string_agg(name || enabled::text, ',' ORDER BY name), '') FROM pandokos.connection WHERE tenant_id = '`+w.tid+`'::uuid`, &out)
			return out, len(w.api.DB.AuditRows(t, tid))
		}
		rows, audit := snapshot()
		for _, o := range overseers(w) {
			documents(t, o.do(t, w, "GET", "", nil))
			for _, action := range []string{"disable", "revoke"} {
				r := o.do(t, w, "POST", "/person/"+action, obj{"reason": "r"})
				refused(t, o.level+" "+action+" while deleting", r, 409, "invalid_state")
				if got := fields(r); !slices.Equal(got, []string{"tenant"}) {
					t.Errorf("%s %s: the fields %v", o.level, action, got)
				}
			}
		}
		if r2, a2 := snapshot(); r2 != rows || a2 != audit {
			t.Errorf("a refusal wrote: %s %d, was %s %d", r2, a2, rows, audit)
		}
		w.api.DB.CompleteDeletion(t, tid)
		for _, o := range overseers(w) {
			for _, c := range []struct{ method, sub string }{{"GET", ""}, {"POST", "/person/disable"}, {"POST", "/person/revoke"}} {
				var b any
				if c.method == "POST" {
					b = obj{"reason": "r"}
				}
				if r := o.do(t, w, c.method, c.sub, b); r.Status != 404 {
					t.Errorf("%s: %s %s of a deleted tenant: %d %s", o.level, c.method, c.sub, r.Status, r.Body)
				}
			}
		}
	})
}
