package store_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/outbox/schema"
	"github.com/pandokos/pandokos/test/dbtest"
)

var organizationEventTypes = []string{
	"tenant_created", "tenant_suspended", "tenant_reactivated", "tenant_deletion_requested", "tenant_deletion_cancelled",
	"tenant_deleted", "limit_threshold_reached", "limit_exhausted",
}

// T-1579 is the schemas of the organization events: each of the eight types has a schema in the kernel's package, is
// registered with the type of its name, and the payload that the database wrote for a tenant's creation validates.
func TestOrganizationEventSchemas(t *testing.T) {
	t.Parallel()
	all := schema.Types()
	registered := outbox.Types(all)
	for _, name := range organizationEventTypes {
		typ := "io.pandokos.organization." + name + ".v1"
		if !slices.Contains(registered, typ) {
			t.Errorf("%s is not registered", typ)
			continue
		}
		b, ok := outbox.Schema(all, typ)
		if !ok {
			t.Errorf("no schema for %s", typ)
			continue
		}
		var doc struct {
			Properties map[string]struct {
				Const string `json:"const"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(b, &doc); err != nil || doc.Properties["type"].Const != typ || doc.Properties["specversion"].Const != "1.0" {
			t.Errorf("the schema of %s: %v, type const %q", typ, err, doc.Properties["type"].Const)
		}
		if _, has := doc.Properties["organizationid"]; !has {
			t.Errorf("the schema of %s has no organizationid", typ)
		}
	}
	for _, typ := range registered {
		if strings.HasPrefix(typ, "io.pandokos.organization.") && !strings.HasSuffix(typ, ".v1") {
			t.Errorf("%s is not a v1", typ)
		}
	}

	e := newOrgEnv(t)
	org := dbtest.NewOrganization(t, e.d)
	e.createTenant(org, "schema")
	var data string
	e.d.SuperQueryRow(t, `SELECT data::text FROM pandokos.organization_outbox_event WHERE organization_id = $1::uuid AND type = 'io.pandokos.organization.tenant_created.v1'`, &data, org.String())
	b, _ := outbox.Schema(all, "io.pandokos.organization.tenant_created.v1")
	var doc struct {
		Properties map[string]struct {
			Required   []string       `json:"required"`
			Properties map[string]any `json:"properties"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(b, &doc); err != nil || doc.Properties["data"].Properties == nil {
		t.Fatalf("the schema of tenant_created has no data member: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(data), &payload); err != nil {
		t.Fatal(err)
	}
	for _, name := range doc.Properties["data"].Required {
		if _, has := payload[name]; !has {
			t.Errorf("the payload %s lacks %s, which the schema requires", data, name)
		}
	}
	for name := range payload {
		if _, has := doc.Properties["data"].Properties[name]; !has {
			t.Errorf("the payload has %s, which the schema does not describe", name)
		}
	}
}
