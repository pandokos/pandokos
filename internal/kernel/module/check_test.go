package module_test

import (
	"context"
	"fmt"
	"io/fs"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/outbox/schema"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	_ "github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
)

// fake is a module of the test: every declaration is a field, so that a case sets what it refuses.
type fake struct {
	name     string
	perms    []authz.Permission
	mig      fs.FS
	tables   []string
	events   []outbox.EventType
	sections []declare.Section
	kinds    []tenantexport.Kind
	roles    []authz.Role
	life     module.Lifecycle
	register func(k module.Kernel, r module.Registrar) error
}

func (f *fake) Name() string                     { return f.name }
func (f *fake) Permissions() []authz.Permission  { return f.perms }
func (f *fake) Roles() []authz.Role              { return f.roles }
func (f *fake) Migrations() fs.FS                { return f.mig }
func (f *fake) Tables() []string                 { return f.tables }
func (f *fake) EventTypes() []outbox.EventType   { return f.events }
func (f *fake) Sections() []declare.Section      { return f.sections }
func (f *fake) ExportKinds() []tenantexport.Kind { return f.kinds }
func (f *fake) Lifecycle() module.Lifecycle      { return f.life }
func (f *fake) Register(k module.Kernel, r module.Registrar) error {
	if f.register == nil {
		return nil
	}
	return f.register(k, r)
}

// listOf is the modules of the binary and the fakes: the catalogue holds their owners (their permissions are
// imported), so a list without them is refused, and the fakes carry nothing the catalogue could object to.
func listOf(fs ...*fake) []module.Module {
	ms := composition.Declared()
	for _, f := range fs {
		ms = append(ms, f)
	}
	return ms
}

// TestCheck is T-1383: each refusal of module.Check with its text, over small fake modules; the real list
// of the binary passes; Kernel and Registrar are used by a fake Register that registers a part and a job.
func TestCheck(t *testing.T) {
	t.Parallel()
	section := func(key, kind string, order int, steps ...int) declare.Section {
		s := declare.Section{Key: key, Kind: kind, Order: order}
		for _, o := range steps {
			s.Steps = append(s.Steps, declare.Step{Order: o})
		}
		return s
	}
	cases := []struct {
		name string
		list []module.Module
		want string // "" passes
	}{
		{"the real list", composition.Declared(), ""},
		{"a valid module beside the gateway", listOf(&fake{name: "alpha", tables: []string{"a", "b"}}), ""},
		{"empty name", listOf(&fake{}), `module: a module has no name`},
		{"name not in kebab case", listOf(&fake{name: "Alpha_One"}), `module: "Alpha_One": the name is not in kebab case`},
		{"name listed twice", listOf(&fake{name: "alpha"}, &fake{name: "alpha"}), `module: "alpha": listed twice`},
		{"the name of the kernel", listOf(&fake{name: "kernel"}), `module: "kernel": the name is reserved`},
		{"table twice", listOf(&fake{name: "alpha", tables: []string{"a", "a"}}), `module: "alpha": table "a" is listed twice`},
		{"tables not sorted", listOf(&fake{name: "alpha", tables: []string{"b", "a"}}), `module: "alpha": table "a" is not in order`},
		{"table of another module", listOf(&fake{name: "alpha", tables: []string{"model"}}), `module: "alpha": table "model" is also a table of "llm-gateway"`},
		{
			"permission not in the catalogue",
			listOf(&fake{name: "alpha", perms: []authz.Permission{{Name: "alpha:read", Scope: authz.ScopeTenant}}}),
			`module: "alpha": permission "alpha:read" is not in the catalogue under owner "alpha"`,
		},
		{"owner without a module", []module.Module{&fake{name: "alpha"}}, `module: catalogue owner "credential-broker" has no module in the list`},
		// T-1689: the roles of a module are in the catalogue under its name, and the catalogue has no role of a
		// module that no module returns.
		{
			"role not in the catalogue",
			listOf(&fake{name: "alpha", roles: []authz.Role{{Name: "alpha-user"}}}),
			`module: "alpha": role "alpha-user" is not in the catalogue under owner "alpha"`,
		},
		{
			"role of another owner",
			listOf(&fake{name: "alpha", roles: []authz.Role{{Name: "inference"}}}),
			`module: "alpha": role "inference" is not in the catalogue under owner "alpha"`,
		},
		{
			"role that no module returns",
			[]module.Module{composition.Declared()[0], &fake{name: "credential-broker"}, composition.Declared()[2]},
			`module: role "connection-user" of owner "credential-broker" is returned by no module of the list`,
		},
		{
			"event type twice",
			listOf(
				&fake{name: "alpha", events: []outbox.EventType{{Name: "alpha.done", Schema: []byte(`{}`)}}},
				&fake{name: "beta", events: []outbox.EventType{{Name: "alpha.done", Schema: []byte(`{}`)}}},
			),
			`module: "beta": event type "alpha.done" is also declared by "alpha"`,
		},
		{
			"event type of the kernel",
			listOf(&fake{name: "alpha", events: []outbox.EventType{{Name: schema.Types()[0].Name, Schema: []byte(`{}`)}}}),
			fmt.Sprintf(`module: "alpha": event type %q is also declared by "kernel"`, schema.Types()[0].Name),
		},
		{
			"section key twice in one kind",
			listOf(&fake{name: "alpha", sections: []declare.Section{section("things", declare.KindTenant, 9001), section("things", declare.KindTenant, 9002)}}),
			`module: "alpha": section "things" of kind "tenant" is declared twice`,
		},
		{
			"section key in two kinds is fine",
			listOf(&fake{name: "alpha", sections: []declare.Section{section("things", declare.KindTenant, 9001), section("things", declare.KindPlatform, 9001)}}),
			"",
		},
		{
			"section order twice in one kind",
			listOf(&fake{name: "alpha", sections: []declare.Section{section("one", declare.KindTenant, 9001), section("two", declare.KindTenant, 9001)}}),
			`module: "alpha": section "two" of kind "tenant" has order 9001, which section "one" has`,
		},
		{
			"step order twice",
			listOf(&fake{name: "alpha", sections: []declare.Section{section("one", declare.KindTenant, 9001, 9100), section("two", declare.KindTenant, 9002, 9100)}}),
			`module: "alpha": section "two" has a step with order 9100, which section "one" has`,
		},
		{
			"export kind twice",
			listOf(&fake{name: "alpha", kinds: []tenantexport.Kind{{Name: "thing", Order: 9001}, {Name: "thing", Order: 9002}}}),
			`module: "alpha": export kind "thing" is declared twice`,
		},
		{
			"export order twice",
			listOf(&fake{name: "alpha", kinds: []tenantexport.Kind{{Name: "one", Order: 9001}, {Name: "two", Order: 9001}}}),
			`module: "alpha": export kind "two" has order 9001, which "one" has`,
		},
		{
			"export option that is no word",
			listOf(&fake{name: "alpha", kinds: []tenantexport.Kind{{Name: "thing", Order: 9001, Option: "The vault"}}}),
			`module: "alpha": export kind "thing" has an option that is not a lower-case word`,
		},
		{
			"move table twice",
			listOf(&fake{name: "alpha", life: module.Lifecycle{Move: move.Part{Owner: "alpha", Tables: []move.Table{{Name: "x", Order: 9001}, {Name: "x", Order: 9002}}}}}),
			`module: "alpha": move table "x" is declared twice`,
		},
		{
			"move order twice",
			listOf(&fake{name: "alpha", life: module.Lifecycle{Move: move.Part{Owner: "alpha", Tables: []move.Table{{Name: "x", Order: 9001}, {Name: "y", Order: 9001}}}}}),
			`module: "alpha": move table "y" has order 9001, which "x" has`,
		},
		{
			"move table of an organization twice",
			listOf(&fake{name: "alpha", life: module.Lifecycle{Move: move.Part{Owner: "alpha", OrganizationTables: []move.Table{{Name: "x", Order: 9001}}, OrganizationDependencies: []move.Table{{Name: "x", Order: 9002}}}}}),
			`module: "alpha": move table of an organization "x" is declared twice`,
		},
		{
			"move order of an organization twice",
			listOf(&fake{name: "alpha", life: module.Lifecycle{Move: move.Part{Owner: "alpha", OrganizationTables: []move.Table{{Name: "x", Order: 9001}, {Name: "y", Order: 9001}}}}}),
			`module: "alpha": move table of an organization "y" has order 9001, which "x" has`,
		},
		{
			"move part of another owner",
			listOf(&fake{name: "alpha", life: module.Lifecycle{Move: move.Part{Owner: "beta"}}}),
			`module: "alpha": the move part names owner "beta"`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			err := module.Check(c.list)
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("Check refused a list that composes: %v", err)
			case c.want != "" && err == nil:
				t.Fatalf("Check accepted the list, want %q", c.want)
			case c.want != "" && err.Error() != c.want:
				t.Fatalf("Check said\n  %q\nwant\n  %q", err.Error(), c.want)
			}
		})
	}
}

// recorder is a Registrar that remembers what a module registered.
type recorder struct {
	parts []admin.Part
	jobs  []string
	roles []module.Role
	run   []func(context.Context)
}

func (r *recorder) Admin(p admin.Part) { r.parts = append(r.parts, p) }
func (r *recorder) Job(role module.Role, name string, run func(context.Context)) {
	r.roles = append(r.roles, role)
	r.jobs = append(r.jobs, name)
	r.run = append(r.run, run)
}

// TestRegisterUsesKernelAndRegistrar is part of T-1383: a fake Register receives the Kernel and registers
// a part and a job through the Registrar.
func TestRegisterUsesKernelAndRegistrar(t *testing.T) {
	t.Parallel()
	ran := false
	f := &fake{name: "alpha", register: func(k module.Kernel, r module.Registrar) error {
		if k.Logger == nil || k.Now == nil {
			t.Errorf("Register got a Kernel without Logger or Now: %+v", k)
		}
		if len(k.Roles) != 2 || k.Roles[0] != module.RoleAdmin || k.Roles[1] != module.RoleWorker {
			t.Errorf("Kernel.Roles = %v", k.Roles)
		}
		r.Admin(admin.Part{})
		r.Job(module.RoleWorker, "alpha-sweep", func(context.Context) { ran = true })
		return nil
	}}
	rec := &recorder{}
	k := module.Kernel{Logger: discard(), Now: fixedNow, Roles: []module.Role{module.RoleAdmin, module.RoleWorker}}
	if err := f.Register(k, rec); err != nil {
		t.Fatal(err)
	}
	if len(rec.parts) != 1 || len(rec.jobs) != 1 || rec.jobs[0] != "alpha-sweep" || rec.roles[0] != module.RoleWorker {
		t.Fatalf("the registrar saw parts=%d jobs=%v roles=%v", len(rec.parts), rec.jobs, rec.roles)
	}
	rec.run[0](context.Background())
	if !ran {
		t.Fatal("the job the module registered is not the one it passed")
	}
	if module.RoleGateway == module.RoleAdmin || module.RoleAdmin == module.RoleWorker || module.RoleGateway == module.RoleWorker {
		t.Fatal("the three roles must differ")
	}
}
