package authz_test

import (
	"encoding/json"
	"flag"
	"os"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/authz"
)

var update = flag.Bool("update", false, "rewrite test/fixtures/v0.4/catalogue.json from the code of v0.4")

// TestCatalogueOfV04 is T-1385 as sprint 14.3 part A writes it: the catalogue of permissions and the
// built-in roles, in order, with every field, equal test/fixtures/v0.4/catalogue.json. The fixture
// is written from the code of v0.4 with -update and never again; sprint 14.3 part C3 moves this test
// to the gateway's permission package and adds the owner assertions.
func TestCatalogueOfV04(t *testing.T) {
	const path = "../../../test/fixtures/v0.4/catalogue.json"
	got, err := json.MarshalIndent(struct {
		Permissions []authz.Permission `json:"permissions"`
		Roles       []authz.Role       `json:"roles"`
	}{authz.Catalogue(), authz.Roles()}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the fixture is missing (run with -update on the code of v0.4): %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("the catalogue or the roles differ from test/fixtures/v0.4/catalogue.json (a permission, a role, a field or the order changed)")
	}
}
