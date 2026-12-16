package governance_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/test/apitest"
)

// organizationRoutes are the operations of sprint 13.3 under /v1/organizations/{organization}.
var organizationRoutes = []string{
	"listOrganizationModelGrants", "grantOrganizationModel", "revokeOrganizationModel",
	"listOrganizationPlatformLimits",
	"listOrganizationLimits", "createOrganizationLimit", "getOrganizationLimit", "updateOrganizationLimit", "deleteOrganizationLimit",
	"getOrganizationUsageReport", "exportOrganizationUsage",
	"getOrganizationEventWebhook", "putOrganizationEventWebhook", "deleteOrganizationEventWebhook", "rotateOrganizationEventWebhookSecret",
	"exportOrganizationEvents",
}

// platformRoutes are the operations of sprint 13.3 that only the platform makes, two of them under an organization's path.
var platformRoutes = []string{"getPlatformUsageReport", "exportPlatformUsage", "getOrganizationLimitTimeZone", "setOrganizationLimitTimeZone"}

// T-1575 is the cross-organization test: every route of 13.3 under /v1/organizations/{organization} refuses another
// organization's principal as not found, and the routes of the platform refuse an organization's principal. The set is
// checked against the document: a route under the organization that the list does not name fails the test.
func TestGovernanceRoutesAreIsolated(t *testing.T) {
	w := newWorld(t)
	w.converted(t)
	known := map[string]bool{}
	for _, id := range append(append([]string{}, organizationRoutes...), platformRoutes...) {
		known[id] = true
	}
	ops := map[string]adminapi.Operation{}
	for _, op := range adminapi.Operations {
		ops[op.ID] = op
		if strings.HasPrefix(op.Path, "/v1/organizations/{organization}/") && !known[op.ID] && sprintGovernance(op.Path) {
			t.Errorf("%s %s is under the organization and is not in the list of T-1575", op.Method, op.Path)
		}
	}
	params := apitest.Params{Organization: w.org.ID, Tenant: w.a, Model: w.cat.Selected.ID}
	for _, id := range organizationRoutes {
		op, ok := ops[id]
		if !ok {
			t.Errorf("%s is in the list of T-1575 and not in the document", id)
			continue
		}
		if op.Permission == "" {
			continue
		}
		if op.Owner == "" {
			t.Errorf("%s has no owner", id)
		}
		r := apitest.Probe(t, w.other.Admin, op, params)
		if r.Status != http.StatusNotFound {
			t.Errorf("%s as another organization's administrator: %d %s, want 404", id, r.Status, r.Body)
		}
	}
	for _, id := range platformRoutes {
		if _, ok := ops[id]; !ok {
			t.Errorf("%s is in the list of T-1575 and not in the document", id)
			continue
		}
		if r := apitest.Probe(t, w.org.Admin, ops[id], params); r.Status != http.StatusForbidden && r.Status != http.StatusNotFound {
			t.Errorf("%s as an organization's administrator: %d %s", id, r.Status, r.Body)
		}
	}
}

// sprintGovernance names the routes that carry what 13.3 adds: grants, limits, usage, events, webhook.
func sprintGovernance(path string) bool {
	for _, part := range []string{"/model-grants", "/limits", "/platform-limits", "/limit-time-zone", "/usage-", "/event-webhook"} {
		if strings.Contains(path, part) {
			return true
		}
	}
	// The events of an organization, not its audit log.
	return strings.Contains(path, "/events") && !strings.Contains(path, "/audit/events")
}
