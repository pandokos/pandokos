package credentialbroker_test

import (
	"context"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gwadmin"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

var brokerTables = []string{"connection", "connection_call", "connection_consent", "connection_credential", "connection_grant",
	"connection_revocation", "connection_service_account", "organization_oauth_application"}

// carriedTables are those of a tenant that the move carries, in no particular order.
var carriedTables = []string{"connection", "connection_call", "connection_credential", "connection_grant", "connection_service_account"}

// broker is the module of the credential broker of the binary's list.
func broker(t *testing.T) module.Module {
	t.Helper()
	for _, m := range composition.Declared() {
		if m.Name() == "credential-broker" {
			return m
		}
	}
	t.Fatal("the binary's list has no credential-broker")
	return nil
}

// T-1654: module.Check accepts the binary's list; composition.Declared is llm-gateway, credential-broker and
// pseudonymization in this order; the module's declarations.
func TestModuleDeclarations(t *testing.T) {
	list := composition.Declared()
	if err := module.Check(list); err != nil {
		t.Errorf("module.Check of the binary's list: %v", err)
	}
	var names []string
	for _, m := range list {
		names = append(names, m.Name())
	}
	if want := []string{"llm-gateway", "credential-broker", "pseudonymization"}; !slices.Equal(names, want) {
		t.Fatalf("composition.Declared() is %v, want %v", names, want)
	}
	m := broker(t)
	if got := m.Tables(); !slices.Equal(got, brokerTables) {
		t.Errorf("Tables() is %v, want %v", got, brokerTables)
	}
	var perms []string
	for _, p := range m.Permissions() {
		perms = append(perms, p.Name)
	}
	if len(perms) != 12 {
		t.Errorf("Permissions() is %v, want the twelve of the module", perms)
	}
	if n := len(m.EventTypes()); n != 1 {
		t.Errorf("%d event types, want one", n)
	}
	if n := len(m.ExportKinds()); n != 2 {
		t.Errorf("%d export kinds, want the connections and the records of their calls", n)
	}
	secs := m.Sections()
	if len(secs) != 2 {
		t.Errorf("%d sections, want the members connections and oauth_applications", len(secs))
	} else {
		if o := secs[1]; o.Key != "oauth_applications" || o.Kind != declare.KindOrganization || o.Order != 90 || len(o.Steps) != 1 || o.Steps[0].Order != 90 {
			t.Errorf("the second section is %q of kind %q, order %d, %d steps", o.Key, o.Kind, o.Order, len(o.Steps))
		}
		s := secs[0]
		if s.Key != "connections" || s.Kind != declare.KindTenant || s.Order != 110 || len(s.Steps) != 1 || s.Steps[0].Order != 110 {
			t.Errorf("the section is %q of kind %q, order %d, %d steps", s.Key, s.Kind, s.Order, len(s.Steps))
		}
	}
	lc := m.Lifecycle()
	if lc.Erase == nil {
		t.Error("the module has no eraser")
	}
	if lc.Convert != nil {
		t.Error("the module has a conversion")
	}
	if lc.Move.Owner != "credential-broker" || len(lc.Move.Tables) != 7 {
		t.Errorf("the move part is owned by %q with %d tables", lc.Move.Owner, len(lc.Move.Tables))
	}
	for _, tb := range lc.Move.Tables {
		want := move.ClassRecord
		if tb.Name == "connection_consent" || tb.Name == "connection_revocation" {
			want = move.ClassExcluded
		}
		if tb.Class != want || !slices.Contains(brokerTables, tb.Name) {
			t.Errorf("the move table %s has the class %q, want %q", tb.Name, tb.Class, want)
		}
	}
	if o := lc.Move.OrganizationTables; len(o) != 1 || o[0].Name != "organization_oauth_application" || o[0].Class != move.ClassRecord || o[0].Order != 840 {
		t.Errorf("the organization's tables of the move are %v", o)
	}
}

// registrar records what a module registers.
type registrar struct {
	parts []admin.Part
	jobs  int
}

func (r *registrar) Admin(p admin.Part)                             { r.parts = append(r.parts, p) }
func (r *registrar) Job(module.Role, string, func(context.Context)) { r.jobs++ }

// T-1686: without the admin role the module registers no part and opens nothing, and with the worker role it
// registers its two jobs, the hygiene and the retention of the records; with the admin role, the part has the owner credential-broker.
func TestModuleRegister(t *testing.T) {
	d := dbtest.NewMigrated(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	prov := vaulttest.ProviderFor(t, d)
	db := d.Open(t, store.RoleAdmin)
	keys, err := vault.NewKeyring(vault.KeyringOptions{Provider: prov, DB: db})
	if err != nil {
		t.Fatal(err)
	}
	zones, err := limits.NewZones(time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	base, err := admin.NewBase(admin.BaseOptions{Logger: logger, DB: db, Zones: gwadmin.Zones(zones)})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("without the admin role", func(t *testing.T) {
		r := &registrar{}
		k := module.Kernel{Logger: logger, Now: time.Now, Roles: []module.Role{module.RoleGateway, module.RoleWorker},
			DB: map[module.Role]*store.DB{module.RoleGateway: d.Open(t, store.RoleGateway), module.RoleWorker: d.Open(t, store.RoleWorker)}, Keys: keys}
		if err := broker(t).Register(k, r); err != nil {
			t.Fatal(err)
		}
		if len(r.parts) != 0 || r.jobs != 2 {
			t.Errorf("%d parts and %d jobs registered, want no part and two jobs", len(r.parts), r.jobs)
		}
	})

	t.Run("with the admin role", func(t *testing.T) {
		r := &registrar{}
		k := module.Kernel{Logger: logger, Now: time.Now, Roles: []module.Role{module.RoleAdmin},
			DB: map[module.Role]*store.DB{module.RoleAdmin: db}, Keys: keys, Admin: base}
		if err := broker(t).Register(k, r); err != nil {
			t.Fatal(err)
		}
		if len(r.parts) != 1 || r.jobs != 0 {
			t.Fatalf("%d parts and %d jobs registered, want one part and no job", len(r.parts), r.jobs)
		}
		if r.parts[0].Owner != "credential-broker" {
			t.Errorf("the part is owned by %q", r.parts[0].Owner)
		}
		fns := reflect.ValueOf(r.parts[0].Routes).FieldByName("fns")
		if fns.Len() != 24 {
			t.Errorf("the part has %d routes, want 24", fns.Len())
		}
	})
}
