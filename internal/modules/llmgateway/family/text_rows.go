package family

import (
	"maps"
	"slices"
)

// TextRows names every place of the table where a text is read, one line each, in order, and says which are not
// exported. A string in the place of a number is not named: it is read as in a member without a row. Nothing below such a
// place is named, and a place that is on the way to itself is named once more, "as
// above". A test of a table holds
// the list, so that a new member is decided there.
func (t Table) TextRows() []string {
	seen := map[string]bool{}
	var walk func(path string, r *Rule, above []*Rule)
	walk = func(path string, r *Rule, above []*Rule) {
		switch {
		case r == nil || r.kind == ruleOpen && !r.unexported:
			seen[path] = true
			return
		case r.unexported:
			seen[path+" (not exported)"] = true
			return
		case slices.Contains(above, r):
			seen[path+" (as above)"] = true
			return
		}
		above = append(above, r)
		switch r.kind {
		case ruleText, ruleTexts, ruleDocument:
			seen[path] = true
		case ruleObject:
			for _, name := range slices.Sorted(maps.Keys(r.members)) {
				walk(path+"."+name, r.members[name], above)
			}
		case ruleList:
			walk(path+"[]", r.elem, above)
		case ruleMap:
			walk(path+".*", r.elem, above)
		case ruleParts:
			seen[path] = true // a string in the place of the parts
			for _, name := range slices.Sorted(maps.Keys(r.types)) {
				walk(path+"{"+name+"}", r.types[name], above)
			}
		}
	}
	walk("", t.root, nil)
	return slices.Sorted(maps.Keys(seen))
}
