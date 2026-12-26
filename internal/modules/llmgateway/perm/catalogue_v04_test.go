package perm_test

import (
	"encoding/json"
	"flag"
	"os"
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authz"
)

var update = flag.Bool("update", false, "rewrite test/fixtures/v0.4/catalogue.json from the code of v0.4")

// TestCatalogueOfV04 is T-1385 as sprint 14.3 part A writes it: the catalogue of permissions and the
// built-in roles, in order, with every field, equal test/fixtures/v0.4/catalogue.json. The fixture
// is written from the code of v0.4 with -update and never again. It lives in the gateway's permission
// package, which links both owners' permissions; TestCatalogueOwners adds the owner assertions.
func TestCatalogueOfV04(t *testing.T) {
	const path = "../../../../test/fixtures/v0.4/catalogue.json"
	got, err := json.MarshalIndent(struct {
		Permissions []authz.Permission `json:"permissions"`
		Roles       []authz.Role       `json:"roles"`
	}{authz.Catalogue(), authz.Roles()}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the fixture is missing (run with -update on the code of v0.4): %v", err)
	}
	if string(without131(t, got)) != string(without131(t, want)) {
		t.Errorf("the catalogue or the roles differ from test/fixtures/v0.4/catalogue.json (a permission, a role, a field or the order changed)")
	}
}

// sprint131 are the documented differences of sprint 13.1 from v0.4: the fourteen permissions of the organization
// scope and the platform's operations on organizations are added, tenant:write is removed (a tenant is created by
// its organization), and the three roles of an organization are added.
var (
	sprint131Permissions = []string{
		"organization:read", "organization_tenant:read", "organization_tenant:write", "organization_tenant:suspend", "organization_tenant:delete",
		"organization_key:read", "organization_key:write", "organization_key:revoke", "organization_audit:read", "platform_organization:read",
		"organization:write", "organization:suspend", "organization:delete", "kek:rotate", "tenant:write",
	}
	sprint131Roles = []string{"organization-admin", "organization-auditor", "organization-billing"}
)

// sprint132 are the documented differences of sprint 13.2 from v0.4: the nineteen permissions of the service accounts,
// issuers, mappings, users and support actions of the platform and of the organizations (two of them the gateway's),
// token_issuer:write and token_issuer:delete are removed (the issuers of a tenant are its organization's), and thirteen
// permissions keep their name and have a new description for what they now name.
var (
	sprint132Permissions = []string{
		"platform_service_account:read", "platform_service_account:write", "platform_subject_mapping:read", "platform_subject_mapping:write",
		"platform_subject_mapping:delete", "organization_service_account:read", "organization_service_account:write", "organization_issuer:read",
		"organization_issuer:write", "organization_issuer:delete", "organization_subject_mapping:read", "organization_subject_mapping:write",
		"organization_subject_mapping:delete", "organization_user:read", "organization_user:write", "organization_support:read",
		"organization_support:open", "organization_credential:read", "organization_credential:revoke",
		"token_issuer:write", "token_issuer:delete",
	}
	sprint132Redescribed = []string{
		"token_issuer:read", "subject_mapping:read", "subject_mapping:write", "subject_mapping:delete", "platform_key:read", "platform_key:write",
		"platform_key:revoke", "platform_issuer:read", "platform_issuer:write", "platform_issuer:delete", "organization_key:read", "organization_key:write",
		"organization_key:revoke",
	}
)

// sprint133 are the documented differences of sprint 13.3 from v0.4: the nine permissions of governance, and four
// permissions that keep their name and now name organizations in their description.
var (
	sprint133Permissions = []string{
		"organization_grant:read", "organization_grant:write", "organization_limit:read", "organization_limit:write", "organization_limit:delete",
		"organization_usage:read", "platform_usage:read", "organization_event:read", "organization_event:write",
	}
	sprint133Redescribed = []string{"catalog:write", "platform_limit:read", "platform_limit:write", "platform_limit:delete"}
)

// sprint134 are the two permissions of sprint 13.4 for the sign-in provider of an organization.
var sprint134Permissions = []string{"organization_signin_provider:read", "organization_signin_provider:write"}

// without131 returns the catalogue document without the differences of sprints 13.1 to 13.4, so that everything else is
// compared with the fixture exactly. Sprint 15.1 changes the description of credential-manager, which now manages
// the credentials of connections too.
func without131(t *testing.T, doc []byte) []byte {
	t.Helper()
	var d struct {
		Permissions []map[string]any `json:"permissions"`
		Roles       []map[string]any `json:"roles"`
	}
	if err := json.Unmarshal(doc, &d); err != nil {
		t.Fatal(err)
	}
	d.Permissions = slices.DeleteFunc(d.Permissions, func(p map[string]any) bool {
		n, _ := p["Name"].(string)
		return slices.Contains(sprint131Permissions, n) || slices.Contains(sprint132Permissions, n) || slices.Contains(sprint133Permissions, n) || slices.Contains(sprint134Permissions, n)
	})
	for _, p := range d.Permissions {
		if n, _ := p["Name"].(string); slices.Contains(sprint132Redescribed, n) || slices.Contains(sprint133Redescribed, n) {
			delete(p, "Description")
		}
	}
	d.Roles = slices.DeleteFunc(d.Roles, func(r map[string]any) bool {
		n, _ := r["Name"].(string)
		return slices.Contains(sprint131Roles, n) || n == "platform-metrics" // added in v1.0: it reads the metrics only
	})
	for _, r := range d.Roles {
		if n, _ := r["Name"].(string); n == "credential-manager" {
			delete(r, "Description")
		}
		perms, _ := r["Permissions"].([]any)
		r["Permissions"] = slices.DeleteFunc(perms, func(p any) bool {
			n, _ := p.(string)
			return slices.Contains(sprint131Permissions, n) || slices.Contains(sprint132Permissions, n) || slices.Contains(sprint133Permissions, n) || slices.Contains(sprint134Permissions, n)
		})
	}
	out, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
