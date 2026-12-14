//go:build sprint131c2

// The test of the metrics M78 and M79 (T-1468) needs the instruments of part C2 of sprint 13.1, which deletes the
// build constraint above and adapts the names it chooses.
package telemetry_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/telemetry"
)

// T-1468 is the metrics M78 (pandokos_upgrade_pending, 1 while the schema is newer than the completed version)
// and M79 (pandokos_vault_installation_data_keys, from the worker's pass): catalogued, with no label.
func TestUpgradeMetrics(t *testing.T) {
	text := scrape(t, func(m *telemetry.Metrics) {
		m.UpgradePending(true)
		m.InstallationDataKeys(3)
	})
	for _, want := range []string{"pandokos_upgrade_pending 1", "pandokos_vault_installation_data_keys 3"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q not in the scrape:\n%s", want, text)
		}
	}
}
