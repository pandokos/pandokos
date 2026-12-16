package migrations_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

type loggedEvent struct {
	Type, Subject string
	Tenant        string
	Data          map[string]any
}

// organizationEvents is the log of an organization in the order it was recorded, read as the owner.
func (w *world) organizationEvents(org string, typePrefix string) []loggedEvent {
	w.t.Helper()
	var out []loggedEvent
	w.d.WithSuper(w.t, func(c context.Context, conn *dbtest.SuperConn) {
		rows, err := conn.Query(c, `SELECT type, subject, COALESCE(tenant_id::text, ''), data::text FROM pandokos.organization_outbox_event
			WHERE organization_id = $1::uuid AND type LIKE $2 ORDER BY recorded_at, id`, org, typePrefix+"%")
		if err != nil {
			w.t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var e loggedEvent
			var data string
			if err := rows.Scan(&e.Type, &e.Subject, &e.Tenant, &data); err != nil {
				w.t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(data), &e.Data); err != nil {
				w.t.Fatal(err)
			}
			out = append(out, e)
		}
	})
	return out
}

func (w *world) tenantEventTypes(tn tenant.ID) []string {
	w.t.Helper()
	var out []string
	w.d.WithSuper(w.t, func(c context.Context, conn *dbtest.SuperConn) {
		rows, err := conn.Query(c, `SELECT type FROM pandokos.outbox_event WHERE tenant_id = $1::uuid ORDER BY seq`, tn.String())
		if err != nil {
			w.t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				w.t.Fatal(err)
			}
			out = append(out, s)
		}
	})
	return out
}

// T-1544 is limit_event: a ceiling of level organization writes the tenant's event and the organization's, the latter
// without the subject; the other levels write the tenant's only.
func TestLimitEventOfTheOrganizationLevel(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	period := time.Now().UTC().Truncate(24 * time.Hour)
	record := func(level, kind string, percent int, rule string) {
		t.Helper()
		err := w.inTenant(w.gateway, w.a, func(c context.Context, tx store.Tx) error {
			_, err := tx.Exec(c, `INSERT INTO pandokos.limit_event (tenant_id, kind, rule_id, rule_level, subject_kind, subject_id, provider, model,
					metric, currency, period_start, period_end, percent, limit_value, observed)
				VALUES (pandokos.current_tenant_id(), $1, $2::uuid, $3, 'tenant', '', '', '', 'requests_per_day', '', $4, $5, $6, 100, 60)
				ON CONFLICT DO NOTHING`, kind, rule, level, period, period.Add(24*time.Hour), percent)
			return err
		})
		if err != nil {
			t.Fatalf("limit event of level %s: %v", level, err)
		}
	}
	rule := w.d.SeedOrganizationLimit(t, w.org, &w.a, "requests_per_day", 100)
	record("organization", "threshold_reached", 50, rule)
	record("organization", "exhausted", 0, rule)
	record("tenant", "threshold_reached", 50, "0192f0f0-0000-7000-8000-0000000000aa")
	record("platform", "threshold_reached", 70, "0192f0f0-0000-7000-8000-0000000000bb")

	if got := w.tenantEventTypes(w.a); len(got) != 4 {
		t.Errorf("the tenant's log holds %v, want its four events", got)
	}
	got := w.organizationEvents(w.org.String(), "io.pandokos.organization.limit_")
	if len(got) != 2 {
		t.Fatalf("the organization's log holds %d limit events, want the two of level organization: %+v", len(got), got)
	}
	if got[0].Type != "io.pandokos.organization.limit_threshold_reached.v1" || got[1].Type != "io.pandokos.organization.limit_exhausted.v1" {
		t.Errorf("types: %s, %s", got[0].Type, got[1].Type)
	}
	for _, e := range got {
		if e.Tenant != w.a.String() || e.Subject != rule {
			t.Errorf("event %s names the tenant %q and the subject %q, want %s and %s", e.Type, e.Tenant, e.Subject, w.a, rule)
		}
		if e.Data["level"] != "organization" || e.Data["tenant_id"] != w.a.String() || e.Data["rule_id"] != rule || e.Data["limit_event_id"] == nil {
			t.Errorf("data: %v", e.Data)
		}
		for _, k := range []string{"subject", "rule_level"} {
			if _, ok := e.Data[k]; ok {
				t.Errorf("the organization's event carries %q: %v", k, e.Data)
			}
		}
	}
	if other := w.organizationEvents(w.other.String(), "io.pandokos.organization.limit_"); len(other) != 0 {
		t.Errorf("the other organization's log holds %+v", other)
	}
}

// T-1545 is organization_ceiling_event: one event per rule, period, kind and percent whatever instance sees it first;
// a rule of another organization writes nothing; a default of the platform applies; the admin role cannot execute it.
func TestOrganizationCeilingEvent(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	rule := w.d.SeedOrganizationCeiling(t, &w.org, "tokens_per_day", 1000)
	ofOther := w.d.SeedOrganizationCeiling(t, &w.other, "tokens_per_day", 1000)
	def := w.d.SeedOrganizationCeiling(t, nil, "requests_per_day", 50)
	start := time.Now().UTC().Truncate(24 * time.Hour)
	call := func(db *store.DB, org any, kind string, ruleID string, from time.Time, percent int, observed string) (bool, error) {
		var written bool
		err := w.inNoScope(db, func(c context.Context, tx store.Tx) error {
			return tx.QueryRow(c, `SELECT pandokos.organization_ceiling_event($1::uuid, $2, $3::uuid, $4, $5, $6::smallint, $7::numeric)`,
				org, kind, ruleID, from, from.Add(24*time.Hour), percent, observed).Scan(&written)
		})
		return written, err
	}

	if ok, err := call(w.gateway, w.org.String(), "threshold_reached", rule, start, 80, "800"); err != nil || !ok {
		t.Fatalf("the first call: %v %v, want written", ok, err)
	}
	if ok, err := call(w.worker, w.org.String(), "threshold_reached", rule, start, 80, "812"); err != nil || ok {
		t.Errorf("the same fact seen by another instance: %v %v, want nothing written", ok, err)
	}
	for what, c := range map[string]struct {
		kind    string
		from    time.Time
		percent int
	}{
		"another percent": {"threshold_reached", start, 90},
		"another kind":    {"exhausted", start, 0},
		"another period":  {"threshold_reached", start.Add(24 * time.Hour), 80},
	} {
		if ok, err := call(w.gateway, w.org.String(), c.kind, rule, c.from, c.percent, "900"); err != nil || !ok {
			t.Errorf("%s: %v %v, want written", what, ok, err)
		}
	}
	if ok, err := call(w.gateway, w.org.String(), "exhausted", def, start, 0, "50"); err != nil || !ok {
		t.Errorf("a default of the platform: %v %v, want written", ok, err)
	}
	if ok, err := call(w.gateway, w.org.String(), "exhausted", ofOther, start, 0, "1000"); err != nil || ok {
		t.Errorf("the rule of another organization: %v %v, want nothing written", ok, err)
	}
	if ok, err := call(w.gateway, w.org.String(), "exhausted", "0192f0f0-0000-7000-8000-0000000000cc", start, 0, "1000"); err != nil || ok {
		t.Errorf("a rule that does not exist: %v %v, want nothing written", ok, err)
	}

	// The tenant session writes only to the log of its own organization; an organization that is going is not written to.
	foreign := func(tn tenant.ID, org, id string, start time.Time) (bool, error) {
		var written bool
		err := w.inTenant(w.gateway, tn, func(c context.Context, tx store.Tx) error {
			return tx.QueryRow(c, `SELECT pandokos.organization_ceiling_event($1::uuid, 'exhausted', $2::uuid, $3, $4, 0::smallint, 1::numeric)`,
				org, id, start, start.Add(24*time.Hour)).Scan(&written)
		})
		return written, err
	}
	if ok, err := foreign(w.c, w.org.String(), def, start.Add(48*time.Hour)); err != nil || ok {
		t.Errorf("a tenant of another organization writing to this one: %v %v, want nothing written", ok, err)
	}
	if ok, err := foreign(w.b, w.org.String(), def, start.Add(48*time.Hour)); err != nil || !ok {
		t.Errorf("a tenant of the organization: %v %v, want written", ok, err)
	}
	w.d.WithSuper(t, func(c context.Context, conn *dbtest.SuperConn) {
		if _, err := conn.Exec(c, `UPDATE pandokos.organization SET state = 'deleting' WHERE id = $1::uuid`, w.other.String()); err != nil {
			t.Fatal(err)
		}
	})
	if ok, err := call(w.worker, w.other.String(), "exhausted", def, start, 0, "50"); err != nil || ok {
		t.Errorf("an organization being deleted: %v %v, want nothing written", ok, err)
	}
	if got := w.organizationEvents(w.other.String(), "io.pandokos.organization.limit_"); len(got) != 0 {
		t.Errorf("the log of an organization being deleted holds %+v", got)
	}

	events := w.organizationEvents(w.org.String(), "io.pandokos.organization.limit_")
	if len(events) != 6 {
		t.Fatalf("%d events, want 6: %+v", len(events), events)
	}
	first := events[0]
	if first.Subject != rule || first.Tenant != "" || first.Data["level"] != "platform" || first.Data["metric"] != "tokens_per_day" ||
		first.Data["percent"] != float64(80) || first.Data["limit"] != float64(1000) || first.Data["observed"] != "800" {
		t.Errorf("the first event: %+v", first)
	}
	if _, ok := first.Data["subject"]; ok {
		t.Errorf("an event of level platform names a subject: %v", first.Data)
	}
	if got := w.organizationEvents(w.other.String(), "io.pandokos.organization.limit_"); len(got) != 0 {
		t.Errorf("the other organization's log holds %+v", got)
	}
	for _, tn := range []tenant.ID{w.a, w.b, w.c} {
		if got := w.tenantEventTypes(tn); len(got) != 0 {
			t.Errorf("a tenant's log holds %v after a ceiling of the platform", got)
		}
	}

	for _, kind := range []string{"threshold_reached", "bogus"} {
		_, err := call(w.gateway, w.org.String(), kind, rule, start, 150, "1")
		wantState(t, "percent "+kind, err, "23514", "")
	}
	_, err := call(w.admin, w.org.String(), "exhausted", rule, start, 0, "1")
	wantState(t, "the admin role", err, "42501", "")
}

var sqlcArg = regexp.MustCompile(`sqlc\.n?arg\((\w+)\)`)

// previousStatement returns one named statement of the queries of the previous release (test/upgrade/PREVIOUS) with the
// named arguments turned into positional ones, and the names in the order of the positions.
func previousStatement(t *testing.T, file, name string) (string, []string) {
	t.Helper()
	root, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Skipf("no git checkout: %v", err)
	}
	dir := strings.TrimSpace(string(root))
	pin, err := exec.Command("sh", "-c", "cd "+dir+" && sed -n 's/^commit=//p' test/upgrade/PREVIOUS").Output()
	if err != nil || strings.TrimSpace(string(pin)) == "" {
		t.Fatalf("no commit in test/upgrade/PREVIOUS: %v", err)
	}
	commit := strings.TrimSpace(string(pin))
	if err := exec.Command("git", "-C", dir, "cat-file", "-e", commit+"^{commit}").Run(); err != nil {
		// A shallow checkout (CI) does not hold the commit: fetch it, as make previous-binary does.
		if out, err := exec.Command("git", "-C", dir, "fetch", "--quiet", "--depth=1", "origin", commit).CombinedOutput(); err != nil {
			t.Logf("git fetch of the previous release %s: %v\n%s", commit, err, out)
		}
	}
	out, err := exec.Command("git", "-C", dir, "show", commit+":internal/store/queries/sql/"+file).Output()
	if err != nil {
		// The checkout make previous-binary made, when the commit cannot be fetched.
		local, lerr := os.ReadFile(filepath.Join(dir, "local", "previous", "src", "internal", "store", "queries", "sql", file))
		if lerr != nil {
			t.Fatalf("the queries of the previous release %s: not in this checkout (%v) and make previous-binary has not run (%v)", commit, err, lerr)
		}
		out = local
	}
	text := string(out)
	i := strings.Index(text, "-- name: "+name+" ")
	if i < 0 {
		t.Fatalf("no statement %s in %s of the previous release", name, file)
	}
	text = text[i:]
	text = text[strings.Index(text, "\n")+1:]
	if j := strings.Index(text, "\n-- name: "); j >= 0 {
		text = text[:j]
	}
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "--") {
			lines = append(lines, l)
		}
	}
	var names []string
	sql := sqlcArg.ReplaceAllStringFunc(strings.Join(lines, "\n"), func(m string) string {
		arg := sqlcArg.FindStringSubmatch(m)[1]
		for k, n := range names {
			if n == arg {
				return fmt.Sprintf("$%d", k+1)
			}
		}
		names = append(names, arg)
		return fmt.Sprintf("$%d", len(names))
	})
	return strings.TrimSuffix(strings.TrimSpace(sql), ";"), names
}

// T-1548 is what a binary of v0.4.1 does on schema 25: the statements of the previous release (read from its tag, not
// from memory) create and suspend a tenant, write the platform's limits and the tenant's grants, and record a limit
// event of level platform; every one succeeds, and the new tables follow what it wrote.
func TestPreviousBinaryStatements(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	d := w.d
	d.SeedProvider(t, "t1548")
	model := d.SeedSelectedModel(t, "t1548", "m")
	run := func(t *testing.T, file, name string, db *store.DB, scope string, args map[string]any) pgxRows {
		t.Helper()
		sql, names := previousStatement(t, file, name)
		vals := make([]any, len(names))
		for i, n := range names {
			v, ok := args[n]
			if !ok {
				t.Fatalf("%s: no value for %s", name, n)
			}
			vals[i] = v
		}
		var res pgxRows
		fn := func(c context.Context, tx store.Tx) error {
			rows, err := tx.Query(c, sql, vals...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				v, err := rows.Values()
				if err != nil {
					return err
				}
				res = append(res, v)
			}
			return rows.Err()
		}
		var err error
		switch scope {
		case "platform":
			err = w.inPlatform(db, fn)
		case "tenant":
			err = w.inTenant(db, w.a, fn)
		}
		if err != nil {
			t.Fatalf("%s as the previous binary runs it: %v", name, err)
		}
		return res
	}

	t.Run("a tenant is created and suspended", func(t *testing.T) {
		row := run(t, "tenants.sql", "CreateTenant", w.admin, "platform", map[string]any{"name": "prev-created", "display_name": "", "time_zone": "UTC", "external_reference": ""})
		id := uuidText(row[0][0])
		for _, state := range []string{"active", "suspended", "active"} {
			run(t, "tenants.sql", "SetTenantState", w.admin, "platform", map[string]any{"id": id, "state": state})
		}
		if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, id); n != 0 {
			t.Errorf("a tenant created by the previous binary has an organization before its adoption")
		}
	})
	t.Run("a tenant of an organization is suspended and its organization is told", func(t *testing.T) {
		run(t, "tenants.sql", "SetTenantState", w.admin, "platform", map[string]any{"id": w.a.String(), "state": "suspended"})
		got := w.organizationEvents(w.org.String(), "io.pandokos.organization.tenant_suspended")
		if len(got) != 1 || got[0].Subject != w.a.String() {
			t.Errorf("events after the suspension: %+v", got)
		}
		run(t, "tenants.sql", "SetTenantState", w.admin, "platform", map[string]any{"id": w.a.String(), "state": "active"})
	})
	t.Run("the platform's limits and the tenants' grants are followed by the mirror", func(t *testing.T) {
		row := run(t, "limits.sql", "CreatePlatformLimitRule", w.admin, "platform", map[string]any{"tenant_id": w.a.String(), "provider_id": nil, "model_id": nil,
			"metric": "requests_per_day", "limit_value": int64(500), "currency": "", "enforce": true, "thresholds": []int16{}})
		rule := uuidText(row[0][0])
		run(t, "limits.sql", "UpdatePlatformLimitRule", w.admin, "platform", map[string]any{"id": rule, "limit_value": int64(400), "enforce": true, "thresholds": []int16{}})
		run(t, "catalog.sql", "GrantModel", w.admin, "platform", map[string]any{"model_id": model, "tenant_id": w.a.String()})
		if r := w.convert(w.worker); r.Limits == 0 || r.Grants != 1 {
			t.Errorf("the mirror after the previous binary's writes: %+v", r)
		}
		if n := d.Count(t, `SELECT count(*)::int FROM pandokos.platform_organization_limit WHERE id = $1::uuid AND limit_value = 400 AND organization_id = $2::uuid`, rule, w.org.String()); n != 1 {
			t.Errorf("the ceiling of the platform is not the organization's")
		}
		run(t, "catalog.sql", "RevokeModelGrant", w.admin, "platform", map[string]any{"model_id": model, "tenant_id": w.a.String()})
		run(t, "limits.sql", "DeletePlatformLimitRule", w.admin, "platform", map[string]any{"id": rule})
		w.convert(w.worker)
		if n := d.Count(t, `SELECT count(*)::int FROM pandokos.platform_organization_limit WHERE id = $1::uuid`, rule); n != 0 {
			t.Errorf("the ceiling stays after the previous binary deleted its rule")
		}
	})
	t.Run("a limit event of level platform is recorded", func(t *testing.T) {
		start := time.Now().UTC().Truncate(24 * time.Hour)
		run(t, "limits.sql", "InsertLimitEvent", w.gateway, "tenant", map[string]any{"kind": "exhausted", "rule_id": "0192f0f0-0000-7000-8000-0000000000dd", "rule_level": "platform",
			"subject_kind": "tenant", "subject_id": "", "provider": "", "model": "", "metric": "requests_per_day", "currency": "", "period_start": start,
			"period_end": start.Add(24 * time.Hour), "percent": int16(0), "limit_value": int64(10), "observed": "10"})
		if got := w.tenantEventTypes(w.a); len(got) != 1 || got[0] != "io.pandokos.limit.exhausted.v1" {
			t.Errorf("the tenant's log: %v", got)
		}
		if got := w.organizationEvents(w.org.String(), "io.pandokos.organization.limit_"); len(got) != 0 {
			t.Errorf("a limit event of level platform of the old binary reached the organization's log: %+v", got)
		}
	})
}

type pgxRows [][]any

func uuidText(v any) string {
	b := v.([16]byte)
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
