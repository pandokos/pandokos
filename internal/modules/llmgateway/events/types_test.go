package events_test

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/outbox/schema"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/events"
)

// TestEventTypesPerOwner is T-1386 for the owners: the names of the kernel's types and the gateway's
// together are the nine of v0.4 (test/fixtures/v0.4/event-types.txt), the kernel keeps six and the gateway
// three, each schema is valid JSON that names its type in the constant of its "type" member, and
// outbox.Schema finds each and refuses a path.
func TestEventTypesPerOwner(t *testing.T) {
	t.Parallel()
	kernel, gateway := slices.DeleteFunc(slices.Clone(schema.Types()), func(e outbox.EventType) bool { return strings.HasPrefix(e.Name, "io.pandokos.organization.") }), events.Types()
	if len(kernel) != 6 || len(gateway) != 3 {
		t.Fatalf("the kernel has %d types and the gateway %d, want 6 and 3", len(kernel), len(gateway))
	}
	all := slices.Concat(kernel, gateway)
	var names []string
	for _, e := range all {
		names = append(names, e.Name)
	}
	slices.Sort(names)
	b, err := os.ReadFile("../../../../test/fixtures/v0.4/event-types.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(names, "\n")+"\n", string(b); got != want {
		t.Fatalf("the types of both owners are\n%s\nwant the nine of v0.4\n%s", got, want)
	}
	for _, e := range all {
		var doc struct {
			Properties struct {
				Type struct {
					Const string `json:"const"`
				} `json:"type"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(e.Schema, &doc); err != nil {
			t.Errorf("%s: the schema is not valid JSON: %v", e.Name, err)
			continue
		}
		if doc.Properties.Type.Const != e.Name {
			t.Errorf("%s: the schema's type constant is %q", e.Name, doc.Properties.Type.Const)
		}
		got, ok := outbox.Schema(all, e.Name)
		if !ok || string(got) != string(e.Schema) {
			t.Errorf("outbox.Schema does not give the schema of %s", e.Name)
		}
	}
	if got := outbox.Types(all); !slices.Equal(got, names) {
		t.Errorf("outbox.Types = %v, want %v", got, names)
	}
	for _, bad := range []string{"../usage.recorded.v1", "io.pandokos.no.such.v1", "", "io.pandokos.usage.recorded.v1/../x"} {
		if _, ok := outbox.Schema(all, bad); ok {
			t.Errorf("outbox.Schema found %q", bad)
		}
	}
}
