//go:build contract

package declare_test

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gwdeclare"
	"github.com/pandokos/pandokos/test/probe"
)

// probeSections are the members the probe module adds to a tenant document: probe_items, a list of
// {note}. Its Read gives the state one item, "old"; its step creates an item that the target does not
// hold and records it (probe.Applied); its Export writes the items of the state. Its orders come after
// every order of the kernel and the gateway.
func probeSections() []declare.Section {
	return probe.New(probe.Options{Section: true}).Sections()
}

func allSections(extra ...declare.Section) []declare.Section {
	return slices.Concat(declare.KernelSections(), gwdeclare.Sections(), extra)
}

// TestSections is T-1391: an unknown member is refused with the text of v0.4 (a literal); a key or an order
// declared twice is refused when the sections are assembled (declare.New panics, as authz.Declare does); with the probe's section added, its member is
// parsed, planned at its order, applied and exported, and no file of declare names it.
func TestSections(t *testing.T) {
	t.Parallel()
	const tenantDoc = "pandokos: v1\nkind: tenant\n"

	t.Run("an unknown member has the text of v0.4", func(t *testing.T) {
		t.Parallel()
		_, err := declare.New(allSections()).Parse([]byte(tenantDoc + "bogus: []\n"))
		want := "invalid document: unmarshal errors:\n  line 3: field bogus not found in type declare.Document"
		if err == nil || err.Error() != want {
			t.Fatalf("Parse gave %v, want %q", err, want)
		}
	})
	t.Run("a member of the other kind is unknown", func(t *testing.T) {
		t.Parallel()
		if _, err := declare.New(allSections(probeSections()...)).Parse([]byte("pandokos: v1\nkind: platform\nprobe_items: []\n")); err == nil {
			t.Fatal("a tenant member was accepted in a platform document")
		}
	})
	t.Run("a key twice, an order twice", func(t *testing.T) {
		t.Parallel()
		p := probeSections()
		if len(p) != 1 {
			t.Fatalf("the probe has %d sections, want 1", len(p))
		}
		panics := func(ss []declare.Section) string {
			var msg string
			func() {
				defer func() {
					if r := recover(); r != nil {
						msg = fmt.Sprint(r)
					}
				}()
				declare.New(ss)
			}()
			return msg
		}
		if msg := panics(allSections(p[0], p[0])); !strings.Contains(msg, p[0].Key) {
			t.Errorf("a key declared twice: New said %q, want it to name %q", msg, p[0].Key)
		}
		same := p[0]
		same.Key = "probe_other"
		if msg := panics(allSections(p[0], same)); !strings.Contains(msg, "order") {
			t.Errorf("an order declared twice: New said %q, want it to name the order", msg)
		}
		if msg := panics(allSections(p...)); msg != "" {
			t.Errorf("the probe's section was refused: %s", msg)
		}
	})
	t.Run("the probe's member", func(t *testing.T) {
		d := declare.New(allSections(probeSections()...))
		doc, err := d.Parse([]byte(tenantDoc + "probe_items:\n  - note: old\n  - note: new\n"))
		if err != nil {
			t.Fatal(err)
		}
		items, err := declare.Get[[]probe.Item](doc, "probe_items")
		if err != nil || len(items) != 2 || items[1].Note != "new" {
			t.Fatalf("Get = %v, %v", items, err)
		}

		// Planned at its order: after the lines of every member the kernel and the gateway own.
		full, err := d.Parse([]byte(tenantDoc + "settings:\n  time_zone: UTC\nprobe_items:\n  - note: new\n"))
		if err != nil {
			t.Fatal(err)
		}
		f := newFake(t, emptyTenantState())
		plan, err := d.Diff(ctx(t), f.client(), declare.Target{Tenant: tidAcme}, full)
		if err != nil {
			t.Fatal(err)
		}
		var lines []string
		for _, c := range plan.Preview().Changes {
			lines = append(lines, c.Line())
		}
		if n := len(lines); n < 2 || !strings.Contains(lines[n-1], "probe_item") {
			t.Fatalf("the plan is %q: the probe's line must be the last", lines)
		}

		// Applied: its step ran.
		probe.ResetApplied()
		if _, err := plan.Apply(ctx(t), f.client()); err != nil {
			t.Fatal(err)
		}
		if got := probe.Applied(); !slices.Equal(got, []string{"new"}) {
			t.Fatalf("the probe's step applied %v", got)
		}

		// Exported: after the kernel's members.
		exp, err := d.Export(ctx(t), newFake(t, emptyTenantState()).client(), declare.Target{Tenant: tidAcme})
		if err != nil {
			t.Fatal(err)
		}
		out := string(marshal(t, exp))
		if !strings.Contains(out, "probe_items:\n  - note: old") {
			t.Fatalf("the export is\n%s\nwant the probe's member", out)
		}
		if i, j := strings.Index(out, "pandokos:"), strings.Index(out, "probe_items:"); i < 0 || j < i {
			t.Fatalf("the probe's member is not after the header:\n%s", out)
		}
	})
	t.Run("no file of declare names the probe", func(t *testing.T) {
		t.Parallel()
		entries, err := os.ReadDir(".")
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			b, err := os.ReadFile(e.Name())
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), "probe") {
				t.Errorf("%s names the probe: a section is declared by its module", e.Name())
			}
		}
	})
}
