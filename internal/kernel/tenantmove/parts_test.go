package tenantmove_test

import (
	"os"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenantmove"
	"github.com/pandokos/pandokos/internal/modules/llmgateway"
	"github.com/pandokos/pandokos/test/probe"
)

// moveParts is the parts of the cells of these tests: the gateway's.
func moveParts() []tenantmove.Part {
	return []tenantmove.Part{llmgateway.New(llmgateway.Options{}).Lifecycle().Move}
}

// inventoryText is the inventory in the form of test/fixtures/v0.4/move/inventory.txt.
func inventoryText(parts []tenantmove.Part) string {
	var b strings.Builder
	for _, tb := range tenantmove.Inventory(parts) {
		b.WriteString(tb.Name + " " + string(tb.Class) + "\n")
	}
	return b.String()
}

// TestInventoryOfParts is the part of T-1394 that needs no database: the kernel's tables and the gateway's
// part give the 57 of v0.4 in the order of the fixture, whatever the order of the parts; the probe's table
// comes after them; a table of a part is placed by its Order among the others.
func TestInventoryOfParts(t *testing.T) {
	t.Parallel()
	want, err := os.ReadFile("../../../test/fixtures/v0.4/move/inventory.txt")
	if err != nil {
		t.Fatal(err)
	}
	gw := llmgateway.New(llmgateway.Options{}).Lifecycle().Move
	if got := inventoryText([]tenantmove.Part{gw}); got != string(want) {
		t.Fatalf("the inventory of the kernel and the gateway is\n%s\nwant the 57 of v0.4\n%s", got, want)
	}
	if got := inventoryText([]tenantmove.Part{{}, gw}); got != string(want) {
		t.Fatal("an empty part changed the inventory")
	}

	pr := probe.New(probe.Options{Move: true}).Lifecycle().Move
	if pr.Owner != "probe" || len(pr.Tables) != 1 || pr.Tables[0].Name != "probe_item" {
		t.Fatalf("the probe's part is %+v", pr)
	}
	with := inventoryText([]tenantmove.Part{gw, pr})
	if with != string(want)+"probe_item "+string(pr.Tables[0].Class)+"\n" {
		t.Fatalf("with the probe's part the inventory is\n%s\nwant the fixture's lines and the probe's table last", with)
	}
	if inventoryText([]tenantmove.Part{pr, gw}) != with {
		t.Fatal("the order of the parts changed the inventory: it is the tables' Order")
	}

	// A table with a small Order goes between kernel tables, wherever its part stands in the list.
	early := tenantmove.Part{Owner: "early", Tables: []tenantmove.Table{{Name: "early_item", Class: pr.Tables[0].Class, Order: 15}}}
	lines := strings.Split(strings.TrimSpace(inventoryText([]tenantmove.Part{gw, early})), "\n")
	if len(lines) != 58 || !strings.HasPrefix(lines[1], "early_item ") {
		t.Fatalf("a table with Order 15 is not second: %q", lines[:3])
	}
}
