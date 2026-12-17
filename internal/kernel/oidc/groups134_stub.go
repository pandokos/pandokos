//go:build sprint134

package oidc

import "errors"

// Part B stub: the rules of the sign-in provider of an organization (sprint 13.4); part C8 replaces and deletes this file.

// OrganizationRule is a group rule of an organization's provider.
type OrganizationRule struct {
	Organization        bool
	Tenant, Role, Group string
}

// ParseOrganizationRules is a stub.
func ParseOrganizationRules([]string) ([]OrganizationRule, error) {
	return nil, errors.New("oidc: ParseOrganizationRules is not implemented")
}

// OrganizationGrants is a stub.
func OrganizationGrants([]OrganizationRule, []string) (organizationRoles []string, tenantRoles map[string][]string) {
	return nil, nil
}
