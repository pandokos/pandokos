package repo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// governanceTables are the tables that sprint 13.3 adds, with the owner of each.
var governanceTables = map[string]string{
	"organization_outbox_stream":  "kernel",
	"organization_outbox_event":   "kernel",
	"organization_event_webhook":  "kernel",
	"model_organization_grant":    "llm-gateway",
	"platform_organization_limit": "llm-gateway",
	"organization_limit_setting":  "llm-gateway",
	"organization_limit_rule":     "llm-gateway",
}

// TestGovernanceOwnership is T-R146: the tables of sprint 13.3 have the owners of the design, and no function that a module's
// migration defines names a table of the kernel or the literal io.pandokos.organization, but for
// the writers of the event log (moduleEventWriters).
func TestGovernanceOwnership(t *testing.T) {
	m := contractMap(t)
	owners := m.TableOwners()
	for table, want := range governanceTables {
		if got := owners[table]; got != want {
			t.Errorf("the owner of %s is %q, want %q", table, got, want)
		}
	}
	for _, f := range contractReadMigrations(t, m) {
		if f.owner == "kernel" || f.version < 25 {
			continue
		}
		for _, g := range reFunction.FindAllStringSubmatch(f.sql, -1) {
			if sharedShrunk[g[1]] == f.version {
				continue // a function of both owners since before, created again without what was removed (T-R193)
			}
			if strings.Contains(g[3], "io.pandokos.organization") {
				t.Errorf("%s/%s: the function %s names the literal io.pandokos.organization", f.dir, f.name, g[1])
			}
			for _, n := range reTableRef.FindAllStringSubmatch(g[3], -1) {
				if owners[n[1]] == "kernel" && (n[1] != "outbox_event" || !moduleEventWriters[g[1]]) && moduleKernelAccess[g[1]] != n[1] {
					t.Errorf("%s/%s: the function %s names %s, a table of the kernel", f.dir, f.name, g[1], n[1])
				}
			}
		}
	}
}

// organizationEvents are the types of the log of an organization, without the prefix.
var organizationEvents = []string{
	"tenant_created", "tenant_suspended", "tenant_reactivated", "tenant_deletion_requested", "tenant_deletion_cancelled",
	"tenant_deleted", "limit_threshold_reached", "limit_exhausted",
}

// governanceActions are the audit actions of section 5.11 of the sprint.
var governanceActions = []string{
	"model_grant.grant", "model_grant.revoke", "organization_grant.grant", "organization_grant.revoke",
	"platform_limit.create", "platform_limit.update", "platform_limit.delete", "organization_limit_time_zone.set",
	"organization_limit.create", "organization_limit.update", "organization_limit.delete",
	"organization_event_webhook.put", "organization_event_webhook.rotate", "organization_event_webhook.delete",
	"organization_usage.export", "platform_usage.export", "organization_event.export", "governance.convert",
}

// TestGovernanceReference is T-R147: the reference lists every organization event type, the metric M82 and the audit actions.
func TestGovernanceReference(t *testing.T) {
	read := func(parts ...string) string {
		b, err := os.ReadFile(filepath.Join(append([]string{root(t)}, parts...)...))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	events := read("docs", "reference", "events.md")
	for _, e := range organizationEvents {
		if typ := "io.pandokos.organization." + e + ".v1"; !strings.Contains(events, typ) {
			t.Errorf("docs/reference/events.md does not list %s", typ)
		}
	}
	metrics := read("docs", "reference", "metrics.md")
	if !strings.Contains(metrics, "M82") || !strings.Contains(metrics, "pandokos_organization_events_total") {
		t.Error("docs/reference/metrics.md does not list M82, pandokos_organization_events_total")
	}
	audit := read("docs", "operations", "audit.md") + read("docs", "reference", "admin-api.md")
	for _, a := range governanceActions {
		if !strings.Contains(audit, a) {
			t.Errorf("neither docs/operations/audit.md nor docs/reference/admin-api.md lists the audit action %s", a)
		}
	}
}
