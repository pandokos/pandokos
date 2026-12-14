package ownership

import (
	"os"
	"slices"
	"testing"
)

// T-1469 is the owner of the packages and tables of sprint 13.1: the organization package, the job of the
// worker (once it exists) and the tables of the organization level are owned by kernel; the map has no
// offence.
func TestOrganizationOwnership(t *testing.T) {
	m, err := Load("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range m.Check() {
		t.Error(err)
	}
	packages := []string{"internal/kernel/organization"}
	if _, err := os.Stat("../../internal/kernel/orgjob/job.go"); err == nil {
		packages = append(packages, "internal/kernel/orgjob")
	}
	for _, p := range packages {
		if !slices.Contains(m.Packages[ownerKernel], p) {
			t.Errorf("%s is not owned by kernel", p)
		}
	}
	for _, table := range []string{"organization", "organization_audit_chain", "organization_audit_event", "organization_kek", "organization_key", "organization_tenant"} {
		if !slices.Contains(m.Tables[ownerKernel], table) {
			t.Errorf("table %s is not owned by kernel", table)
		}
	}
}

// T-1528 (the ownership half) is the tables of identity by level of sprint 13.2: owned by kernel, with the map free of
// offences.
func TestIdentityOwnership(t *testing.T) {
	m, err := Load("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range m.Check() {
		t.Error(err)
	}
	for _, table := range []string{"platform_service_account", "platform_key_account", "platform_subject_mapping", "organization_service_account",
		"organization_issuer", "identity_mapping", "organization_user", "organization_local_account"} {
		if !slices.Contains(m.Tables[ownerKernel], table) {
			t.Errorf("table %s is not owned by kernel", table)
		}
	}
}
