// The test of the metrics M78 and M79 of sprint 13.1 (T-1468).
package telemetry_test

import (
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/telemetry"
)

// T-1468 is the metrics M78 (pandokos_upgrade_pending, 1 while the schema is newer than the completed version)
// and M79 (pandokos_vault_installation_data_keys, from the worker's pass): catalogued, with no label.
func TestUpgradeMetrics(t *testing.T) {
	r := newRig(t, nil)
	if _, found := r.collect().Series["pandokos.upgrade.pending"]; found {
		t.Error("M78 is exported before the process said anything")
	}
	r.m.UpgradePending(true)
	r.m.InstallationDataKeys(3)
	snap := r.collect()
	expectValue(t, snap, "pandokos.upgrade.pending", 1)
	expectValue(t, snap, "pandokos.vault.installation_data_keys", 3)
	r.m.UpgradePending(false)
	expectValue(t, r.collect(), "pandokos.upgrade.pending", 0)

	m := scrapeMetrics(t, telemetry.Sources{})
	m.UpgradePending(true)
	m.InstallationDataKeys(3)
	text := scrape(t, m, "GET").Body.String()
	for _, want := range []string{"pandokos_upgrade_pending 1", "pandokos_vault_installation_data_keys 3"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q not in the scrape:\n%s", want, text)
		}
	}
}
