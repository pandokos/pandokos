package move_test

import (
	"os"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/modules/llmgateway"
	"github.com/pandokos/pandokos/test/probe"
)

// moveParts is the parts of the cells of these tests: those of the modules of the binary.
func moveParts() []move.Part {
	var out []move.Part
	for _, m := range composition.Declared() {
		if part := m.Lifecycle().Move; part.Owner != "" {
			out = append(out, part)
		}
	}
	return out
}

// inventoryText is the inventory in the form of test/fixtures/v0.4/move/inventory.txt.
func inventoryText(parts []move.Part) string {
	var b strings.Builder
	for _, tb := range move.Inventory(parts) {
		b.WriteString(tb.Name + " " + string(tb.Class) + "\n")
	}
	return b.String()
}

// sinceV04 is the fixture of v0.4 as the inventory of a tenant stands now: the rows of what v1.0.0 removes are gone, the kept records of a deleted
// tenant travel (they are records), and the platform rows the gateway's tables point at are the organization's
// dependencies, which are not in the tenant's inventory.
func sinceV04(fixture string) string {
	var out []string
	for _, l := range strings.Split(strings.TrimSuffix(fixture, "\n"), "\n") {
		switch l {
		case "provider dependency", "provider_endpoint dependency", "model dependency":
			continue
		case "trusted_issuer record", "platform_issuer_tenant record", "subject_mapping record", "platform_issuer dependency",
			"platform_limit_rule record", // the path of v0.4, removed in v1.0.0
			"issuer_directory rebuilt":   // holds no row of a tenant since v1.0.0
			continue
		case "tenant_deletion excluded", "tenant_closed excluded":
			l = strings.Replace(l, "excluded", "record", 1)
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n") + "\n"
}

// TestInventoryOfParts is the part of T-1394 that needs no database: the kernel's tables and the gateway's
// part give the tables of v0.4, as sinceV04 changes them, in the order of the fixture, whatever the order of the parts;
// the probe's table comes after them; a table of a part is placed by its Order among the others.
func TestInventoryOfParts(t *testing.T) {
	t.Parallel()
	fixture, err := os.ReadFile("../../../test/fixtures/v0.4/move/inventory.txt")
	if err != nil {
		t.Fatal(err)
	}
	want := sinceV04(string(fixture))
	// The gateway alone: the fixture is the inventory of v0.4, before any other module.
	gw := llmgateway.New(llmgateway.Options{}).Lifecycle().Move
	if got := inventoryText([]move.Part{gw}); got != want {
		t.Fatalf("the inventory of the kernel and the gateway is\n%s\nwant the 57 of v0.4 as sprint 13.4 changes them\n%s", got, want)
	}
	if got := inventoryText([]move.Part{{}, gw}); got != want {
		t.Fatal("an empty part changed the inventory")
	}

	pr := probe.New(probe.Options{Move: true}).Lifecycle().Move
	if pr.Owner != "probe" || len(pr.Tables) != 1 || pr.Tables[0].Name != "probe_item" {
		t.Fatalf("the probe's part is %+v", pr)
	}
	with := inventoryText([]move.Part{gw, pr})
	if with != want+"probe_item "+string(pr.Tables[0].Class)+"\n" {
		t.Fatalf("with the probe's part the inventory is\n%s\nwant the fixture's lines and the probe's table last", with)
	}
	if inventoryText([]move.Part{pr, gw}) != with {
		t.Fatal("the order of the parts changed the inventory: it is the tables' Order")
	}

	// A table with a small Order goes between kernel tables, wherever its part stands in the list.
	early := move.Part{Owner: "early", Tables: []move.Table{{Name: "early_item", Class: pr.Tables[0].Class, Order: 15}}}
	lines := strings.Split(strings.TrimSpace(inventoryText([]move.Part{gw, early})), "\n")
	if len(lines) != 49 || !strings.HasPrefix(lines[1], "early_item ") {
		t.Fatalf("a table with Order 15 is not second: %q", lines[:3])
	}
}
