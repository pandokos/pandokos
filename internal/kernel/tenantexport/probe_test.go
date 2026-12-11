//go:build contract

package tenantexport_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/internal/modules/llmgateway"
	"github.com/pandokos/pandokos/test/probe"
)

// TestTenantExportKinds is the probe block of T-1392: the kinds of the kernel, of the gateway and of the
// probe, in one list, write the files of v0.4 unchanged (TestTenantExportOfV04 compares them) and, with the
// probe's kind, its file at its order, listed in the manifest. The probe's kind writes one line,
// {"note":"old"}, to probe_items.ndjson with an order after every kind of the other owners.
func TestTenantExportKinds(t *testing.T) {
	t.Parallel()
	kinds := slices.Concat(tenantexport.Kinds, llmgateway.New(llmgateway.Options{}).ExportKinds())
	write := func(t *testing.T, kinds []tenantexport.Kind) (tenantexport.Manifest, string) {
		t.Helper()
		f := newFakeAPI(t)
		dir := filepath.Join(t.TempDir(), "export")
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		m, err := tenantexport.Write(ctx, f.client(), tenantID, dir, tenantexport.Options{
			UsageFrom: fixedNow.AddDate(0, 0, -70), Now: func() time.Time { return fixedNow }, PandokosVersion: "v0.2.0-test", Kinds: kinds,
		})
		if err != nil {
			t.Fatal(err)
		}
		return m, dir
	}
	names := func(m tenantexport.Manifest) []string {
		var out []string
		for _, f := range m.Files {
			out = append(out, f.Name)
		}
		return out
	}

	without, _ := write(t, kinds)
	with, dir := write(t, slices.Concat(kinds, probe.New(probe.Options{ExportKind: true}).ExportKinds()))

	a, b := names(without), names(with)
	if len(b) != len(a)+1 || b[len(b)-1] != "probe_items.ndjson" || !slices.Equal(a, b[:len(a)]) {
		t.Fatalf("files without the probe %v, with it %v: want the probe's file added after the others", a, b)
	}
	got, err := os.ReadFile(filepath.Join(dir, "probe_items.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "{\"note\":\"old\"}\n" {
		t.Fatalf("the probe's file is %q", got)
	}
	if _, err := json.Marshal(with); err != nil {
		t.Fatal(err)
	}
	// The kinds are sorted by Order whatever the order of the list.
	rev := slices.Clone(slices.Concat(kinds, probe.New(probe.Options{ExportKind: true}).ExportKinds()))
	slices.Reverse(rev)
	again, _ := write(t, rev)
	if !slices.Equal(names(again), b) {
		t.Fatalf("the files in the order of a reversed list are %v, want %v: the order is the kinds' Order", names(again), b)
	}
}
