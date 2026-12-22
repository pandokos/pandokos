// Package probe is a module that exists in tests only (sprint 14.3): it has a migration, a table and, when
// the test asks, one of each declaration of the contract, so that the mechanisms of the kernel are proved
// with a second owner without a second product module. Only test files import it (T-R138).
package probe

import (
	"context"
	"embed"
	"io/fs"
	"slices"
	"sync"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
)

//go:embed sql/*.sql
var files embed.FS

// Name is the name of the module and the owner of everything it declares.
const Name = "probe"

// Table is the table of the module.
const Table = "probe_item"

// Options switch each declaration on; the zero value declares the table and its migration only. A
// permission is not declared at init: the test that needs one declares it in a child process.
type Options struct {
	Eraser     bool // Lifecycle().Erase removes the rows of the tenant of the session
	Section    bool // Sections() has a member of a declarative document
	ExportKind bool // ExportKinds() has a kind of the tenant export
	Move       bool // Lifecycle().Move has the table
}

type probe struct{ o Options }

// New returns the module. It does no I/O.
func New(o Options) module.Module { return &probe{o: o} }

// List returns the modules of the binary and, after them, the probe.
func List(o Options) []module.Module { return append(composition.Declared(), New(o)) }

func (*probe) Name() string { return Name }

func (*probe) Permissions() []authz.Permission { return nil }

func (*probe) Roles() []authz.Role { return authz.RolesOf(Name) }

func (*probe) Migrations() fs.FS {
	sub, err := fs.Sub(files, "sql")
	if err != nil {
		panic(err) // the directory is embedded: a defect of the build
	}
	return sub
}

func (*probe) Tables() []string { return []string{Table} }

func (*probe) EventTypes() []outbox.EventType { return nil }

// The orders of the probe come after every order of the kernel and of the gateway.
const (
	orderSection = 9001
	orderStep    = 9001
	orderKind    = 9001
	orderTable   = 9001
)

func (p *probe) Sections() []declare.Section {
	if !p.o.Section {
		return nil
	}
	return []declare.Section{{
		Key: "probe_items", Kind: declare.KindTenant, Order: orderSection,
		New: func() any { return new([]Item) },
		Read: func(_ context.Context, _ *adminapi.Client, st *declare.State) error {
			st.Put("probe_items", []Item{{Note: "old"}})
			return nil
		},
		Export: func(st *declare.State) (any, []string) { return declare.StateGet[[]Item](st, "probe_items"), nil },
		Steps:  []declare.Step{{Order: orderStep, Plan: plan}},
	}}
}

// Item is a member of the probe's section of a tenant document: probe_items is a list of {note}.
type Item struct {
	Note string `yaml:"note"`
}

var (
	appliedMu sync.Mutex
	applied   []string
)

// Applied are the notes of the items the probe's step created since ResetApplied.
func Applied() []string {
	appliedMu.Lock()
	defer appliedMu.Unlock()
	return slices.Clone(applied)
}

// ResetApplied forgets what Applied holds.
func ResetApplied() {
	appliedMu.Lock()
	defer appliedMu.Unlock()
	applied = nil
}

// plan creates the items of the document that the state does not hold, and names those it holds that the
// document leaves out.
func plan(p *declare.Planner, st *declare.State, v any) error {
	have := map[string]bool{}
	for _, it := range declare.StateGet[[]Item](st, "probe_items") {
		have[it.Note] = true
	}
	inDoc := map[string]bool{}
	for _, it := range v.([]Item) {
		inDoc[it.Note] = true
		if have[it.Note] {
			continue
		}
		note := it.Note
		p.Create("probe_item "+note, func(context.Context, *adminapi.Client) error {
			appliedMu.Lock()
			defer appliedMu.Unlock()
			applied = append(applied, note)
			return nil
		})
	}
	for _, n := range declare.SortedKeys(have) {
		if !inDoc[n] {
			p.NotInDocument("probe_item " + n)
		}
	}
	return nil
}

func (p *probe) ExportKinds() []tenantexport.Kind {
	if !p.o.ExportKind {
		return nil
	}
	return []tenantexport.Kind{{Name: Table, File: "probe_items.ndjson", Def: Table, Order: orderKind, Write: writeItems}}
}

func (p *probe) Lifecycle() module.Lifecycle {
	var l module.Lifecycle
	if p.o.Eraser {
		l.Erase = erase
	}
	if p.o.Move {
		l.Move = move.Part{Owner: Name, Tables: []move.Table{{Name: Table, Class: move.ClassState, Order: orderTable}}}
	}
	return l
}

func (*probe) Register(module.Kernel, module.Registrar) error { return nil }

// erase removes up to batch rows of the tenant of the session and reports how many are left.
func erase(ctx context.Context, tx store.Tx, batch int) (int64, error) {
	if _, err := tx.Exec(ctx, `DELETE FROM pandokos.probe_item WHERE ctid IN (SELECT ctid FROM pandokos.probe_item LIMIT $1)`, batch); err != nil {
		return 0, err
	}
	var left int64
	err := tx.QueryRow(ctx, `SELECT count(*) FROM pandokos.probe_item`).Scan(&left)
	return left, err
}

// writeItems writes the one line of the probe's file.
func writeItems(_ context.Context, _ *adminapi.Client, _ string, w *tenantexport.File, _ *tenantexport.Manifest, _ tenantexport.Window) error {
	return w.Line([]byte(`{"note":"old"}`))
}
