package outbox_test

import (
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/outbox/schema"
)

var update = flag.Bool("update", false, "rewrite test/fixtures/v0.4/event-types.txt from the code of v0.4")

// TestEventTypesOfV04 is T-1386 as sprint 14.3 part A writes it: the event types that have a schema,
// sorted, are the nine of test/fixtures/v0.4/event-types.txt. The test lives here and not in the
// schema directory, which holds nothing but schema files (TestEventReference). The fixture is written from the code of
// v0.4 with -update and never again; part C3 moves this test to the gateway's event package, where it
// reads the types of both owners.
func TestEventTypesOfV04(t *testing.T) {
	const path = "../../../test/fixtures/v0.4/event-types.txt"
	got := strings.Join(schema.Types(), "\n") + "\n"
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
