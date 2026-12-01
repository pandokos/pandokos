package replicas

import (
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testutil"
)

func differs(w *World, i int) bool {
	return strings.Contains(w.Replica(i).Stdout.String(), "installation settings differ")
}

// TestInstallationSettingsCheck is T-1191: a replica with another limits.time_zone makes every replica log
// the key's name and show the gauge; an instance key that differs does not; no value is logged.
func TestInstallationSettingsCheck(t *testing.T) {
	t.Parallel()
	w := New(t)
	// The counter store's address is an installation key; the proxies that give every replica its own
	// address are for the tests of an outage, so here all three reach the store directly.
	direct := "PANDOKOS_LIMITS_STORE_VALKEY_ADDRESSES=" + w.Valkey.Addr()
	w.Boot(direct)
	// An instance key that differs (the log level, a cache lifetime): not a difference that matters.
	w.Start(2, CommonEnv(direct, "PANDOKOS_LOG_LEVEL=debug", "PANDOKOS_CACHE_PRINCIPAL_TTL=20s")...)
	time.Sleep(15 * time.Second) // three heartbeats
	for i := range Count {
		if differs(w, i) {
			t.Errorf("replica %d warned about settings that differ although only an instance key does", i)
		}
		if v, ok := w.Gauge(i, "pandokos_installation_settings_mismatch"); ok && v != 0 {
			t.Errorf("replica %d shows a mismatch of %v for an instance key", i, v)
		}
	}
	// An installation key that differs.
	w.Start(2, CommonEnv(direct, "PANDOKOS_LIMITS_TIME_ZONE=Europe/Rome")...)
	for i := range Count {
		testutil.Eventually(t, 40*time.Second, "the warning on replica "+string(rune('0'+i)), func() bool { return differs(w, i) })
		lines := completeLines(w.Replica(i).Stdout.String(), "installation settings differ")
		if len(lines) == 0 || !strings.Contains(strings.Join(anyStrings(lines[0]["keys"]), ","), "limits.time_zone") {
			t.Errorf("replica %d: the warning %v must name limits.time_zone", i, lines)
		}
		testutil.Eventually(t, 20*time.Second, "the gauge", func() bool {
			v, ok := w.Gauge(i, "pandokos_installation_settings_mismatch")
			return ok && v >= 1
		})
		// The warning names the key, never a value (a replica's own start-up line "limits ready" reports its own
		// zone: that is a different line).
		if w := grepLines(w.Replica(i).Stdout.String(), "installation settings differ"); strings.Contains(w, "Europe/Rome") {
			t.Errorf("replica %d logged the value of a setting: %s", i, w)
		}
	}
}

func anyStrings(v any) []string {
	var out []string
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
	case string:
		out = strings.Split(x, ",")
	}
	return out
}

func grepLines(s, sub string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, sub) {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
