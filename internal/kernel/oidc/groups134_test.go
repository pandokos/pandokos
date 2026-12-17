//go:build sprint134

package oidc_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/oidc"
)

// TestOrganizationRules is T-1624: the parsing of the group rules of an organization's provider, what it refuses and
// the grants for a set of groups.
func TestOrganizationRules(t *testing.T) {
	t.Parallel()
	t.Run("parsing", func(t *testing.T) {
		rules, err := oidc.ParseOrganizationRules([]string{
			"organization:organization-admin=admins",
			"organization:organization-auditor=auditors",
			"organization:organization-billing=finance",
			"tenant:acme:tenant-admin=acme-admins",
			"tenant:acme:custom-reader=a=b", // the group is everything after the first "="
		})
		if err != nil {
			t.Fatalf("ParseOrganizationRules: %v", err)
		}
		want := []oidc.OrganizationRule{
			{Organization: true, Role: "organization-admin", Group: "admins"},
			{Organization: true, Role: "organization-auditor", Group: "auditors"},
			{Organization: true, Role: "organization-billing", Group: "finance"},
			{Tenant: "acme", Role: "tenant-admin", Group: "acme-admins"},
			{Tenant: "acme", Role: "custom-reader", Group: "a=b"},
		}
		if !reflect.DeepEqual(rules, want) {
			t.Errorf("rules %+v, want %+v", rules, want)
		}
		if none, err := oidc.ParseOrganizationRules(nil); err != nil || len(none) != 0 {
			t.Errorf("no rules: %v %v", none, err)
		}
	})

	t.Run("refusals", func(t *testing.T) {
		for _, bad := range []string{
			"platform:platform-admin=admins",           // the platform's roles are not an organization's to give
			"organization:platform-admin=admins",       // not a role of the organization
			"organization:tenant-admin=admins",         // a tenant role as an organization role
			"organization:no-such-role=admins",         // unknown
			"organization:organization-admin=",         // an empty group
			"organization:organization-admin",          // no group
			"organization:=admins",                     // no role
			"tenant:acme=admins",                       // no role
			"tenant::tenant-admin=admins",              // no tenant
			"tenant:acme:tenant-admin:extra=admins",    // too many parts
			"organization:organization-admin:acme=any", // too many parts
			"admins",                          // nothing
			"=admins",                         // no target
			"group:organization-admin=admins", // unknown kind
		} {
			if rules, err := oidc.ParseOrganizationRules([]string{bad}); err == nil {
				t.Errorf("%q is accepted: %+v", bad, rules)
			} else if strings.Contains(err.Error(), "admins") && !strings.Contains(bad, "no-such") {
				t.Errorf("the error for %q quotes the group: %v", bad, err)
			}
		}
	})

	t.Run("the limit", func(t *testing.T) {
		var list []string
		for i := 0; i < 200; i++ {
			list = append(list, fmt.Sprintf("organization:organization-auditor=group-%d", i))
		}
		if rules, err := oidc.ParseOrganizationRules(list); err != nil || len(rules) != 200 {
			t.Fatalf("200 rules: %d %v", len(rules), err)
		}
		if _, err := oidc.ParseOrganizationRules(append(list, "organization:organization-auditor=one-more")); err == nil {
			t.Error("201 rules are accepted")
		}
	})

	t.Run("grants", func(t *testing.T) {
		rules, err := oidc.ParseOrganizationRules([]string{
			"organization:organization-admin=admins",
			"organization:organization-auditor=auditors",
			"organization:organization-auditor=staff", // a role given twice is given once
			"tenant:acme:tenant-admin=acme-admins",
			"tenant:acme:tenant-viewer=staff",
			"tenant:globex:tenant-admin=globex-admins",
		})
		if err != nil {
			t.Fatal(err)
		}
		org, ten := oidc.OrganizationGrants(rules, []string{"auditors", "staff", "unrelated"})
		if !reflect.DeepEqual(org, []string{"organization-auditor"}) {
			t.Errorf("organization roles %v, want [organization-auditor]", org)
		}
		if !reflect.DeepEqual(ten, map[string][]string{"acme": {"tenant-viewer"}}) {
			t.Errorf("tenant roles %v", ten)
		}
		org, ten = oidc.OrganizationGrants(rules, []string{"admins", "acme-admins", "globex-admins", "staff"})
		if !reflect.DeepEqual(org, []string{"organization-admin", "organization-auditor"}) {
			t.Errorf("organization roles %v", org)
		}
		if !reflect.DeepEqual(ten, map[string][]string{"acme": {"tenant-admin", "tenant-viewer"}, "globex": {"tenant-admin"}}) {
			t.Errorf("tenant roles %v", ten)
		}
		// A group is compared exactly.
		if org, ten = oidc.OrganizationGrants(rules, []string{"Admins", "admins "}); len(org) != 0 || len(ten) != 0 {
			t.Errorf("grants for near groups: %v %v", org, ten)
		}
		if org, ten = oidc.OrganizationGrants(rules, nil); len(org) != 0 || len(ten) != 0 {
			t.Errorf("grants for no group: %v %v", org, ten)
		}
		if org, ten = oidc.OrganizationGrants(nil, []string{"admins"}); len(org) != 0 || len(ten) != 0 {
			t.Errorf("grants without rules: %v %v", org, ten)
		}
	})
}
