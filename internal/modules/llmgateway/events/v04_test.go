package events_test

import (
	"flag"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/outbox/schema"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/events"
)

var update = flag.Bool("update", false, "rewrite test/fixtures/v0.4/event-types.txt from the code of v0.4")

// TestEventTypesOfV04 is T-1386 as sprint 14.3 part A writes it: the event types that have a schema, of the
// kernel and of the gateway, sorted, are the nine of test/fixtures/v0.4/event-types.txt. The test lives
// here and not in the schema directory, which holds nothing but schema files (TestEventReference). The
// fixture is written from the code of v0.4 with -update and never again.
func TestEventTypesOfV04(t *testing.T) {
	const path = "../../../../test/fixtures/v0.4/event-types.txt"
	got := strings.Join(outbox.Types(slices.Concat(slices.DeleteFunc(slices.Clone(schema.Types()), func(e outbox.EventType) bool { return strings.HasPrefix(e.Name, "io.pandokos.organization.") }), events.Types())), "\n") + "\n"
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the fixture is missing (run with -update on the code of v0.4): %v", err)
	}
	if got != string(want) {
		t.Errorf("the event types differ from test/fixtures/v0.4/event-types.txt:\n%s\nwant:\n%s", got, want)
	}
}
