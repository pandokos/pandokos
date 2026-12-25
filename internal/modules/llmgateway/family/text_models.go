package family

import "slices"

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
