package outbox_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/outbox/schema"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/events"
)

// TestSchemas is part of T-1026 and T-R82: the types of a tenant's log, and a schema for each of the nine.
func TestSchemas(t *testing.T) {
	if got, want := outbox.Types(events.Types()), []string{"io.pandokos.limit.exhausted.v1", "io.pandokos.limit.threshold_reached.v1", "io.pandokos.usage.recorded.v1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Types(events.Types()) = %v, want the three types of a tenant's log, sorted", got)
	}
	// the organization types (sprint 13.3) have their own test (TestOrganizationEventSchemas)
	all := slices.Concat(events.Types(), slices.DeleteFunc(slices.Clone(schema.Types()), func(e outbox.EventType) bool { return strings.HasPrefix(e.Name, "io.pandokos.organization.") }))
	if len(all) != 9 {
		t.Fatalf("%d types, want the nine", len(all))
	}
	for _, e := range all {
		typ := e.Name
		b, ok := outbox.Schema(all, typ)
		if !ok {
			t.Errorf("no schema for %s", typ)
			continue
		}
		var doc struct {
			Schema     string `json:"$schema"`
			Properties map[string]struct {
				Const string `json:"const"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Errorf("the schema of %s is not JSON: %v", typ, err)
			continue
		}
		if doc.Schema != "https://json-schema.org/draft/2020-12/schema" || doc.Properties["type"].Const != typ || doc.Properties["specversion"].Const != "1.0" {
			t.Errorf("the schema of %s: $schema %q, type const %q, specversion const %q", typ, doc.Schema, doc.Properties["type"].Const, doc.Properties["specversion"].Const)
		}
	}
	if _, ok := outbox.Schema(all, "io.pandokos.nothing.v1"); ok {
		t.Error("a schema of a type that does not exist")
	}
}
