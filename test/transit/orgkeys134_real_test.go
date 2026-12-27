//go:build transit

package transit

import "testing"

// TestOrganizationKeysReal is T-1612 and T-1613 against the service started by make transit-up.
func TestOrganizationKeysReal(t *testing.T) {
	RunOrganizationKeys(t, newRealTarget(t))
}

// TestRecoveryKeepsTheKeysOfOrganizationsReal is the recovery after the loss of the installation's key against the service
// started by make transit-up.
func TestRecoveryKeepsTheKeysOfOrganizationsReal(t *testing.T) {
	runRecovery(t, newRealTarget(t))
}
