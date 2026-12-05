package telemetry_test

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestCellAndCertificateInstruments is T-1334: M76 counts the refusals of the pin by guard and nothing else; M77 is
// the last count of other tenants of a silo cell and is absent where there is no count (a pool cell); the
// authentication instruments carry the value certificate, with the reasons of the certificate path, and no
// attribute of any of them names a tenant, an identity or a cell; and the reference lists the two instruments and
// the new values.
func TestCellAndCertificateInstruments(t *testing.T) {
	t.Run("M76 counts the refusals by guard", func(t *testing.T) {
		r := newRig(t, nil)
		for i, g := range telemetry.CellGuards {
			for n := 0; n <= i; n++ {
				r.m.ObserveCellRefusal(g)
			}
		}
		r.m.ObserveCellRefusal("a-guard-that-does-not-exist")
		snap := r.collect()
		for i, g := range telemetry.CellGuards {
			expectValue(t, snap, "pandokos.cell.refusals", float64(i+1), "pandokos.cell.guard", g)
		}
		expectValue(t, snap, "pandokos.cell.refusals", 1, "pandokos.cell.guard", "_OTHER")
		for _, p := range snap.points(t, "pandokos.cell.refusals") {
			if len(p.Attrs) != 1 {
				t.Errorf("a refusal point has the attributes %v, want the guard only", p.Attrs)
			}
		}
		if got := strings.Join(telemetry.CellGuards, ","); got != "store,authn,admin,create" {
			t.Errorf("the guards are %s, want store, authn, admin and create", got)
		}
	})

	t.Run("M77 is the last count, and absent without one", func(t *testing.T) {
		var ok atomic.Bool // the periodic reader calls the source from its own goroutine
		ok.Store(true)
		r := newRig(t, func(o *telemetry.MetricsOptions) {
			o.Sources = telemetry.Sources{Cell: func() (int64, bool) { return 3, ok.Load() }}
		})
		snap := r.collect()
		expectValue(t, snap, "pandokos.cell.other_tenants", 3)
		ok.Store(false) // a pool cell, or a silo before its first check
		if _, found := r.collect().Series["pandokos.cell.other_tenants"]; found {
			t.Error("M77 is exported although there is no count")
		}
		none := newRig(t, func(o *telemetry.MetricsOptions) { o.Sources = telemetry.Sources{} })
		if _, found := none.collect().Series["pandokos.cell.other_tenants"]; found {
			t.Error("M77 is exported by a process that has no cell source")
		}
	})

	t.Run("the authentication instrument carries certificate and its reasons", func(t *testing.T) {
		r := newRig(t, func(o *telemetry.MetricsOptions) {
			o.Sources = telemetry.Sources{Authn: map[string]func() telemetry.AuthnStats{"inference": func() telemetry.AuthnStats {
				return telemetry.AuthnStats{Attempts: map[telemetry.AuthnKey]int64{
					{Kind: "certificate", Result: "ok"}:                                    4,
					{Kind: "certificate", Result: "failed", Reason: "no_certificate"}:      2,
					{Kind: "certificate", Result: "failed", Reason: "identity_not_mapped"}: 1,
					{Kind: "certificate", Result: "failed", Reason: "scope_unknown"}:       1,
				}}
			}}}
		})
		snap := r.collect()
		expectValue(t, snap, "pandokos.authn.attempts", 4, "pandokos.listener", "inference", "pandokos.authn.kind", "certificate", "pandokos.authn.result", "ok")
		expectValue(t, snap, "pandokos.authn.attempts", 2, "pandokos.authn.kind", "certificate", "pandokos.authn.reason", "no_certificate")
		for _, p := range snap.points(t, "pandokos.authn.attempts") {
			for k, v := range p.Attrs {
				if !closedValue("pandokos.authn.attempts", k, v, nil) {
					t.Errorf("the attribute %s=%s is not a closed value of the reference", k, v)
				}
			}
		}
	})

	t.Run("no attribute names a tenant, an identity or a cell", func(t *testing.T) {
		r := newRig(t, withFullSources)
		r.m.ObserveCellRefusal("create")
		snap := r.collect()
		for _, name := range []string{"pandokos.cell.refusals", "pandokos.cell.other_tenants"} {
			for _, p := range snap.points(t, name) {
				for k, v := range p.Attrs {
					if k != "pandokos.cell.guard" {
						t.Errorf("%s has the attribute %s=%s", name, k, v)
					}
					testutil.AssertAbsent(t, name, k+"="+v, "spiffe://", "tenant", "cell-")
				}
			}
		}
	})

	t.Run("the reference", func(t *testing.T) {
		rows := metricsRows(t)
		for id, name := range map[string]string{"M76": "pandokos.cell.refusals", "M77": "pandokos.cell.other_tenants"} {
			row, ok := rows[name]
			if !ok || len(row) < 3 || row[1] != id {
				t.Errorf("docs/reference/metrics.md has no row of %s for %s: %v", id, name, row)
			}
		}
		raw, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "docs", "reference", "metrics.md"))
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		for _, want := range []string{"| `pandokos.cell.guard` | `store`, `authn`, `admin`, `create` |", "| `pandokos.authn.kind` | `key`, `token`, `certificate`, `unknown` |"} {
			if !strings.Contains(text, want) {
				t.Errorf("the attribute table of the reference lacks the row %s", want)
			}
		}
		for _, reason := range []string{"no_certificate", "identity_not_mapped", "scope_unknown", "tenant_not_pinned"} {
			if !strings.Contains(text, "`"+reason+"`") {
				t.Errorf("the authn reason %s is not in the reference", reason)
			}
		}
	})
}
