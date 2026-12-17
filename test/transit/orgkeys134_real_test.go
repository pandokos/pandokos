//go:build sprint134 && transit

package transit

import "testing"

// TestOrganizationKeysReal is T-1612 and T-1613 against the service started by make transit-up.
func TestOrganizationKeysReal(t *testing.T) {
	RunOrganizationKeys(t, newRealTarget(t))
}
