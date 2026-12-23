package credentialbroker_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/test/testutil"
)

// T-1810: the module declares one event type; its schema names it, is closed over the members and values of this
// release and requires them; the list of the binary passes the module check; the published reference is the embedded
// schema and the enumeration of the API document has the type.
func TestEventType(t *testing.T) {
	const name = "io.pandokos.connection.renewal_failed.v1"
	if err := module.Check(composition.Declared()); err != nil {
		t.Errorf("module.Check: %v", err)
	}
	types := broker(t).EventTypes()
	if len(types) != 1 || types[0].Name != name {
		t.Fatalf("the event types are %v, want %s", types, name)
	}
	var doc struct {
		Properties struct {
			Type struct {
				Const string `json:"const"`
			} `json:"type"`
			Data struct {
				Properties map[string]struct {
					Enum []string `json:"enum"`
				} `json:"properties"`
				Required             []string `json:"required"`
				AdditionalProperties *bool    `json:"additionalProperties"`
			} `json:"data"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(types[0].Schema, &doc); err != nil {
		t.Fatalf("the schema is not JSON: %v", err)
	}
	if doc.Properties.Type.Const != name {
		t.Errorf("the schema's type is %q", doc.Properties.Type.Const)
	}
	members := []string{"application", "connection_id", "connection_name", "consent_required", "failed_at", "grant", "reason"}
	always := []string{"connection_id", "connection_name", "failed_at", "grant", "reason"}
	required := slices.Clone(doc.Properties.Data.Required)
	slices.Sort(required)
	var have []string
	for member := range doc.Properties.Data.Properties {
		have = append(have, member)
	}
	slices.Sort(have)
	if !slices.Equal(have, members) || !slices.Equal(required, always) {
		t.Errorf("the data has %v and requires %v, want %v and %v", have, required, members, always)
	}
	if a := doc.Properties.Data.AdditionalProperties; a == nil || *a {
		t.Error("the data accepts other members")
	}
	if got := doc.Properties.Data.Properties["grant"].Enum; !slices.Equal(got, []string{"client_credentials", "authorization_code"}) {
		t.Errorf("grant is %v", got)
	}
	if got := doc.Properties.Data.Properties["reason"].Enum; !slices.Equal(got, []string{"invalid_client", "refused", "invalid_grant", "expired"}) {
		t.Errorf("reason is %v", got)
	}
	root := testutil.RepoRoot(t)
	published, err := os.ReadFile(filepath.Join(root, "docs/reference/events/connection.renewal_failed.v1.schema.json"))
	if err != nil || string(published) != string(types[0].Schema) {
		t.Errorf("the published schema is not the embedded one (make generate copies it): %v", err)
	}
	api, err := os.ReadFile(filepath.Join(root, "api/openapi/admin.v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	enum := regexp.MustCompile(`(?ms)^    EventType:\n(.*?)^    [A-Z]`).FindStringSubmatch(string(api))
	if enum == nil || !strings.Contains(enum[1], name) {
		t.Error("the enumeration EventType of the API document does not have the type")
	}
}
