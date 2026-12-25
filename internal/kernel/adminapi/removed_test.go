package adminapi_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// TestRemovedFromTheDocument is the document's half of T-2107: the operations, members and codes that v1.0.0
// removes are gone from the OpenAPI document and from the generated operations.
func TestRemovedFromTheDocument(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../../api/openapi/admin.v1.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Info struct {
			Version string `yaml:"version"`
		} `yaml:"info"`
		Components struct {
			Schemas map[string]struct {
				Properties map[string]yaml.Node `yaml:"properties"`
				Required   []string             `yaml:"required"`
				Enum       []string             `yaml:"enum"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}

	if doc.Info.Version != "1.0.0" {
		t.Errorf("info.version is %q, want 1.0.0", doc.Info.Version)
	}
	if n := len(adminapi.Operations); n != 313 {
		t.Errorf("there are %d operations, want 313", n)
	}
	removed := []string{"convertPlatformIssuer", "listLegacyIdentities", "listTenantPlatformIssuers",
		"listPlatformIssuerTenants", "deletePlatformIssuerTenant"}
	for i := range adminapi.Operations {
		if id := adminapi.Operations[i].ID; slices.Contains(removed, id) {
			t.Errorf("the operation %s still exists", id)
		}
	}

	members := map[string][]string{
		"role":         {"PlatformKey", "PlatformKeyCreate"},
		"tenant_claim": {"PlatformIssuer", "PlatformIssuerCreate", "PlatformIssuerUpdate"},
		"legacy":       {"OrganizationIssuer", "SubjectMapping", "OrganizationSubjectMapping", "PlatformSubjectMapping"},
	}
	for member, schemas := range members {
		for _, s := range schemas {
			schema, ok := doc.Components.Schemas[s]
			if !ok {
				t.Errorf("the document has no schema %s: the test names a schema that must exist", s)
				continue
			}
			if _, ok := schema.Properties[member]; ok {
				t.Errorf("schema %s still has the member %s", s, member)
			}
		}
	}
	for name, s := range doc.Components.Schemas {
		for _, code := range []string{"issuer_legacy", "issuer_not_convertible"} {
			if slices.Contains(s.Enum, code) {
				t.Errorf("the enumeration %s still has the code %s", name, code)
			}
		}
	}
	ref := doc.Components.Schemas["TenantRef"]
	if !slices.Contains(ref.Required, "organization_id") {
		t.Errorf("TenantRef.organization_id is not required: %s", strings.Join(ref.Required, ", "))
	}
}
