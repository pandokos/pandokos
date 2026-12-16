package isolation

import (
	"slices"
	"strings"
	"testing"
)

// T-1533 is the harness of governance: the seven tables of sprint 13.3 that carry an organization are in the harness's
// list with their access in every scope (so that TestOrganizationTableMatrix, which runs two organizations through the
// five scopes and the three runtime roles, covers them), their grants are listed to the column, and governance_state is
// a restricted global table the three roles read and none writes.
func TestGovernanceTablesAreInTheHarness(t *testing.T) {
	t.Parallel()
	spec := DefaultSpec()
	listed := map[string]OrganizationTable{}
	for _, ot := range spec.Organization {
		listed[ot.Table] = ot
	}
	for _, name := range []string{"model_organization_grant", "platform_organization_limit", "organization_limit_setting", "organization_limit_rule",
		"organization_outbox_stream", "organization_outbox_event", "organization_event_webhook"} {
		ot, ok := listed[name]
		if !ok {
			t.Errorf("%s is not in Spec.Organization", name)
			continue
		}
		if ot.Insert == "" || len(ot.Access) == 0 {
			t.Errorf("%s has no fixture or no access matrix", name)
		}
		if len(spec.Grants[name]) == 0 {
			t.Errorf("%s has no grants in the harness", name)
		}
		for role, privileges := range spec.Grants[name] {
			if slices.Contains(privileges, "TRUNCATE") || slices.Contains(privileges, "REFERENCES") || slices.Contains(privileges, "TRIGGER") {
				t.Errorf("%s: %s may %v", name, role, privileges)
			}
		}
	}
	for _, name := range []string{"organization_outbox_event", "organization_outbox_stream"} {
		for role, privileges := range spec.Grants[name] {
			if len(privileges) != 1 || privileges[0] != "SELECT" {
				t.Errorf("%s: %s holds %v, want SELECT only (the log is written by the owner's functions)", name, role, privileges)
			}
		}
	}
	state, ok := spec.Global["governance_state"]
	if !ok || !state.Restricted {
		t.Errorf("governance_state is not a restricted global table: %+v", state)
	}
	for _, role := range []string{"pandokos_gateway", "pandokos_admin", "pandokos_worker"} {
		if got := spec.Grants["governance_state"][role]; len(got) != 1 || got[0] != "SELECT" {
			t.Errorf("governance_state: %s holds %v, want SELECT", role, got)
		}
	}
	for _, grant := range spec.Grants["organization_event_webhook"]["pandokos_admin"] {
		if columns, ok := strings.CutPrefix(grant, "SELECT("); ok {
			if cols := strings.Split(strings.TrimSuffix(columns, ")"), ","); slices.Contains(cols, "secret") || slices.Contains(cols, "previous_secret") {
				t.Errorf("the admin role reads a sealed secret of the webhook: %s", grant)
			}
		}
		if grant == "SELECT" {
			t.Error("the admin role reads every column of the webhook, the sealed secrets included")
		}
	}
}
