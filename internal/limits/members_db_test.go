package limits

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/valkeytest"
)

// TestMemberRoles is T-1232: beat records the role of the member and reports workers with the freshness of 15 s;
// leave removes it; a member without the worker role is never counted.
func TestMemberRoles(t *testing.T) {
	t.Parallel()
	srv := valkeytest.New(t)
	clk := newClock()
	ctx := context.Background()
	mk := func(inst, roles string) *Shared {
		s, _, stop := newSharedOn(t, srv, clk, inst, func(o *SharedOptions) { o.Roles = roles })
		t.Cleanup(stop)
		return s
	}
	gw1, gw2, wk, both := mk("gw1", "g"), mk("gw2", "g"), mk("wk1", "w"), mk("all1", "gw")
	beat := func(ss ...*Shared) {
		t.Helper()
		for _, s := range ss {
			if err := s.Beat(ctx); err != nil {
				t.Fatalf("beat: %v", err)
			}
		}
	}

	if gw1.Workers() != 0 {
		t.Errorf("workers before any heartbeat: %d", gw1.Workers())
	}
	beat(gw1, gw2)
	if gw1.Workers() != 0 || gw2.Workers() != 0 {
		t.Errorf("two gateways count %d and %d workers, want 0: a member without the worker role is never counted", gw1.Workers(), gw2.Workers())
	}
	beat(wk)
	if wk.Workers() != 1 {
		t.Errorf("a worker's own heartbeat reports %d workers, want 1: the caller is included", wk.Workers())
	}
	beat(gw1)
	if gw1.Workers() != 1 {
		t.Errorf("a gateway reports %d workers with one worker beating, want 1", gw1.Workers())
	}
	beat(both)
	beat(gw1)
	if gw1.Workers() != 2 {
		t.Errorf("a member with both roles is a worker: %d workers, want 2", gw1.Workers())
	}

	// Freshness: three heartbeats, 15 s. A member that beat 14 s ago counts; 16 s ago does not.
	clk.advance(14 * time.Second)
	beat(gw1, gw2)
	if gw1.Workers() != 2 {
		t.Errorf("workers 14 s after their heartbeat: %d, want 2", gw1.Workers())
	}
	clk.advance(2 * time.Second)
	beat(gw1)
	if gw1.Workers() != 0 || gw1.Stats().Members < 1 {
		t.Errorf("workers 16 s after their heartbeat: %d, want 0", gw1.Workers())
	}
	beat(wk, gw1)
	if gw1.Workers() != 1 {
		t.Errorf("a worker that beat again: %d, want 1", gw1.Workers())
	}

	// Leave removes the member and its role.
	if err := wk.Leave(ctx); err != nil {
		t.Fatal(err)
	}
	beat(gw1)
	if gw1.Workers() != 0 {
		t.Errorf("workers after the worker left: %d, want 0", gw1.Workers())
	}
	for key, dump := range srv.Keys(t) {
		if strings.Contains(key, ":mem:") && strings.Contains(dump, "wk1") {
			t.Errorf("the member that left is still in %s: %s", key, dump)
		}
	}
	found := false
	for key := range srv.Keys(t) {
		if strings.HasSuffix(key, ":mem:role") {
			found = true
		}
	}
	if !found {
		t.Error("no member role key (P:mem:role) after the heartbeats of members with roles")
	}
}

// TestSettingsCompareCommonKeys is T-1241: two members with different key sets compare only the keys both
// publish; equal common keys give no warning (sprint 8.2, section 5.6, D-10).
func TestSettingsCompareCommonKeys(t *testing.T) {
	t.Parallel()
	srv := valkeytest.New(t)
	clk := newClock()
	ctx := context.Background()
	logsOf := func(inst string, fp map[string]string) (*Shared, *logBuffer) {
		l, buf := newLogger()
		s, _, stop := newSharedOn(t, srv, clk, inst, func(o *SharedOptions) {
			o.Logger = l
			o.Info = EncodeMemberInfo("v1", "d-"+inst, fp)
		})
		t.Cleanup(stop)
		return s, buf
	}
	older, olderLogs := logsOf("old", map[string]string{"limits.on_store_failure": "f1", "limits.time_zone": "f2"})
	newer, newerLogs := logsOf("new", map[string]string{"limits.on_store_failure": "f1", "limits.time_zone": "f2", "limits.some_new_key": "f3"})
	for range 3 {
		for _, s := range []*Shared{older, newer} {
			if err := s.Beat(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, buf := range map[string]*logBuffer{"older": olderLogs, "newer": newerLogs} {
		if strings.Contains(buf.String(), "installation settings differ") {
			t.Errorf("the %s member warns although every common key is equal:\n%s", name, buf.String())
		}
	}
	if older.Stats().SettingsMismatch != 0 || newer.Stats().SettingsMismatch != 0 {
		t.Errorf("the gauge of differing keys is %d and %d, want 0", older.Stats().SettingsMismatch, newer.Stats().SettingsMismatch)
	}

	// A common key that differs is still a difference, and only that key is named.
	diff, diffLogs := logsOf("diff", map[string]string{"limits.on_store_failure": "OTHER", "limits.time_zone": "f2", "limits.another_new_key": "f9"})
	for range 2 {
		for _, s := range []*Shared{older, diff} {
			if err := s.Beat(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	out := olderLogs.String() + diffLogs.String()
	if !strings.Contains(out, "installation settings differ") || !strings.Contains(out, "limits.on_store_failure") {
		t.Errorf("a common key that differs was not reported:\n%s", out)
	}
	for _, k := range []string{"limits.some_new_key", "limits.another_new_key"} {
		if strings.Contains(out, k) {
			t.Errorf("a key only one member publishes is named in a warning (%s):\n%s", k, out)
		}
	}
	if older.Stats().SettingsMismatch != 1 {
		t.Errorf("the gauge of differing keys is %d, want 1", older.Stats().SettingsMismatch)
	}
}
