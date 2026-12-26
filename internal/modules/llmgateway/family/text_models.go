package family

import (
	"cmp"
	"maps"
	"slices"
)

// OtherModelRows returns the paths, with dots, that the table marks as letting other models answer, sorted.
// The request of such a member is refused before its texts are read; the test that keeps the marks and the
// lists of the families in step reads this.
func (t Table) OtherModelRows() []string {
	var out []string
	seen := map[*Rule]bool{} // the rows on the way here: a table can hold itself
	var walk func(path string, r *Rule)
	members := func(path string, m Members) {
		for name, r := range m {
			p := name
			if path != "" {
				p = path + "." + name
			}
			walk(p, r)
		}
	}
	walk = func(path string, r *Rule) {
		if r == nil || seen[r] {
			return
		}
		seen[r] = true
		defer delete(seen, r)
		if r.otherModel {
			out = append(out, path)
		}
		members(path, r.members)
		members(path, r.closed)
		members(path, r.open)
		walk(path, r.elem)
		for _, part := range r.types {
			walk(path, part)
		}
	}
	walk("", t.root)
	slices.Sort(out)
	return slices.Compact(out)
}

// BlockMember is a member of a block of one type.
type BlockMember struct{ Type, Member string }

// BlockMembers returns, for each type of the table, the members that can hold blocks and those that hold the
// arguments of a tool. The test that keeps the search of a family for tools in step with its table reads this.
func (t Table) BlockMembers() (blocks, arguments []BlockMember) {
	seen := map[*Rule]bool{}
	found, args := map[BlockMember]bool{}, map[BlockMember]bool{}
	var walk func(kind string, r *Rule)
	walk = func(kind string, r *Rule) {
		if r == nil || seen[r] {
			return
		}
		seen[r] = true
		for _, m := range []Members{r.members, r.closed, r.open} {
			for name, row := range m {
				if row != nil && kind != "" {
					switch row.kind {
					case ruleParts:
						found[BlockMember{kind, name}] = true
					case ruleDocument:
						args[BlockMember{kind, name}] = true
					}
				}
				walk("", row)
			}
		}
		walk("", r.elem)
		for name, row := range r.types {
			walk(name, row)
		}
	}
	walk("", t.root)
	order := func(a, b BlockMember) int {
		return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(a.Member, b.Member))
	}
	return slices.SortedFunc(maps.Keys(found), order), slices.SortedFunc(maps.Keys(args), order)
}
