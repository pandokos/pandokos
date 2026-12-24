package module

import (
	"fmt"
	"regexp"
	"slices"
	"sort"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/outbox/schema"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
)

// kernelOwner is the owner label of what the kernel itself declares.
const kernelOwner = "kernel"

var kebab = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

// reExportOption is the form of the option of a kind of the tenant export: what --with takes.
var reExportOption = regexp.MustCompile(`^[a-z]+$`)

// Check refuses a list that cannot be composed: an empty or repeated name, a name that is not kebab case, a
// table named twice or not sorted, a permission or a role that the catalogue does not hold under the module's name,
// an owner of the catalogue that is not in the list, a role of a module that no module of the list returns, an event type, a section key, an export kind or a table
// of the move declared twice or already the kernel's, an Order used twice in one list or already the kernel's. Every error starts with "module: " and names
// the module and the item. It reads the declarations only; nothing runs.
func Check(ms []Module) error {
	authz.Roles() // the first read checks the declarations of permissions and roles against each other
	names := map[string]bool{}
	returned := map[string]bool{}        // role names that the modules return
	tables := map[string]string{}        // table -> module
	events := map[string]string{}        // event type -> module
	sectionKeys := map[[2]string]bool{}  // kind, key
	sectionOrders := map[[2]any]string{} // kind, order
	stepOrders := map[[2]any]string{}    // kind, order
	kinds := map[string]bool{}           // export kind names
	kindOrders := map[int]string{}       // export order -> kind name
	moveTables := map[string]bool{}      // move table names
	moveOrders := map[int]string{}       // move order -> table name
	orgTables := map[string]bool{}       // move table names of an organization
	orgOrders := map[int]string{}        // move order of an organization -> table name
	// What the kernel declares is taken: a module cannot reuse a key, a name or an order of it.
	for _, s := range declare.KernelSections() {
		sectionKeys[[2]string{s.Kind, s.Key}] = true
		sectionOrders[[2]any{s.Kind, s.Order}] = s.Key
		for _, st := range s.Steps {
			stepOrders[[2]any{s.Kind, st.Order}] = s.Key
		}
	}
	for _, e := range schema.Types() {
		events[e.Name] = kernelOwner
	}
	for _, k := range tenantexport.Kinds {
		kinds[k.Name] = true
		kindOrders[k.Order] = k.Name
	}
	for _, t := range move.Inventory(nil) {
		moveTables[t.Name] = true
		moveOrders[t.Order] = t.Name
	}
	for _, t := range move.OrganizationInventory(nil) {
		orgTables[t.Name] = true
		orgOrders[t.Order] = t.Name
	}
	for _, m := range ms {
		name := m.Name()
		switch {
		case name == "":
			return fmt.Errorf("module: a module has no name")
		case !kebab.MatchString(name):
			return fmt.Errorf("module: %q: the name is not in kebab case", name)
		case name == kernelOwner:
			return fmt.Errorf("module: %q: the name is reserved", name)
		case names[name]:
			return fmt.Errorf("module: %q: listed twice", name)
		}
		names[name] = true

		own := map[string]bool{}
		prev := ""
		for i, t := range m.Tables() {
			switch {
			case own[t]:
				return fmt.Errorf("module: %q: table %q is listed twice", name, t)
			case i > 0 && t < prev:
				return fmt.Errorf("module: %q: table %q is not in order", name, t)
			}
			if other, ok := tables[t]; ok {
				return fmt.Errorf("module: %q: table %q is also a table of %q", name, t, other)
			}
			own[t] = true
			prev = t
		}
		for t := range own {
			tables[t] = name
		}

		for _, p := range m.Permissions() {
			if got, ok := authz.Lookup(p.Name); !ok || got.Owner != name {
				return fmt.Errorf("module: %q: permission %q is not in the catalogue under owner %q", name, p.Name, name)
			}
		}

		for _, r := range m.Roles() {
			if got, ok := authz.RoleByName(r.Name); !ok || got.Owner != name {
				return fmt.Errorf("module: %q: role %q is not in the catalogue under owner %q", name, r.Name, name)
			}
			returned[r.Name] = true
		}

		for _, e := range m.EventTypes() {
			if other, ok := events[e.Name]; ok {
				if other == name {
					return fmt.Errorf("module: %q: event type %q is declared twice", name, e.Name)
				}
				return fmt.Errorf("module: %q: event type %q is also declared by %q", name, e.Name, other)
			}
			events[e.Name] = name
		}

		for _, s := range m.Sections() {
			k := [2]string{s.Kind, s.Key}
			if sectionKeys[k] {
				return fmt.Errorf("module: %q: section %q of kind %q is declared twice", name, s.Key, s.Kind)
			}
			sectionKeys[k] = true
			o := [2]any{s.Kind, s.Order}
			if other, ok := sectionOrders[o]; ok {
				return fmt.Errorf("module: %q: section %q of kind %q has order %d, which section %q has", name, s.Key, s.Kind, s.Order, other)
			}
			sectionOrders[o] = s.Key
			for _, st := range s.Steps {
				so := [2]any{s.Kind, st.Order}
				if other, ok := stepOrders[so]; ok {
					return fmt.Errorf("module: %q: section %q has a step with order %d, which section %q has", name, s.Key, st.Order, other)
				}
				stepOrders[so] = s.Key
			}
		}

		for _, k := range m.ExportKinds() {
			if kinds[k.Name] {
				return fmt.Errorf("module: %q: export kind %q is declared twice", name, k.Name)
			}
			kinds[k.Name] = true
			if k.Option != "" && !reExportOption.MatchString(k.Option) {
				return fmt.Errorf("module: %q: export kind %q has an option that is not a lower-case word", name, k.Name)
			}
			if other, ok := kindOrders[k.Order]; ok {
				return fmt.Errorf("module: %q: export kind %q has order %d, which %q has", name, k.Name, k.Order, other)
			}
			kindOrders[k.Order] = k.Name
		}

		part := m.Lifecycle().Move
		if part.Owner != "" || len(part.Tables) > 0 || len(part.OrganizationTables) > 0 {
			if part.Owner != name {
				return fmt.Errorf("module: %q: the move part names owner %q", name, part.Owner)
			}
		}
		for _, t := range part.Tables {
			if moveTables[t.Name] {
				return fmt.Errorf("module: %q: move table %q is declared twice", name, t.Name)
			}
			moveTables[t.Name] = true
			if other, ok := moveOrders[t.Order]; ok {
				return fmt.Errorf("module: %q: move table %q has order %d, which %q has", name, t.Name, t.Order, other)
			}
			moveOrders[t.Order] = t.Name
		}
		for _, t := range append(slices.Clone(part.OrganizationTables), part.OrganizationDependencies...) {
			if orgTables[t.Name] {
				return fmt.Errorf("module: %q: move table of an organization %q is declared twice", name, t.Name)
			}
			orgTables[t.Name] = true
			if other, ok := orgOrders[t.Order]; ok {
				return fmt.Errorf("module: %q: move table of an organization %q has order %d, which %q has", name, t.Name, t.Order, other)
			}
			orgOrders[t.Order] = t.Name
		}
	}

	var owners []string
	seen := map[string]bool{}
	for _, p := range authz.Catalogue() {
		if p.Owner != kernelOwner && !seen[p.Owner] {
			seen[p.Owner] = true
			owners = append(owners, p.Owner)
		}
	}
	sort.Strings(owners)
	for _, o := range owners {
		if !names[o] {
			return fmt.Errorf("module: catalogue owner %q has no module in the list", o)
		}
	}
	for _, r := range authz.Roles() {
		if r.Owner != kernelOwner && !returned[r.Name] {
			return fmt.Errorf("module: role %q of owner %q is returned by no module of the list", r.Name, r.Owner)
		}
	}
	return nil
}
