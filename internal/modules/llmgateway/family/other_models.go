package family

import (
	"slices"
	"strings"
)

// RouterModelMembers is the closed list of the members of a request body that let another model than "model"
// answer, in the references of the routers and proxies that serve the families. A dot goes into an object and []
// into the elements of an array. The families refuse a request that sets one.
var RouterModelMembers = []string{
	"models",
	"fallbacks",
	"preset",
	"context_window_fallbacks",
	"context_window_fallback_dict",
	"content_policy_fallbacks",
	"user_config",
	"router_settings_override.fallbacks",
	"router_settings_override.context_window_fallbacks",
	"router_settings_override.content_policy_fallbacks",
	"providerOptions.gateway.models",
	"plugins[].model",
	"plugins[].analysis_models",
	"extra_body.model",
	"extra_body.models",
	"extra_body.fallbacks",
}

// memberNode is a name on the way of RouterModelMembers: the paths that begin alike share it.
type memberNode struct {
	name  string
	list  bool         // the way goes into the elements of an array
	at    int          // of the last name of a path: its place in RouterModelMembers
	below []memberNode // nil for the last name of a path
}

var routerModelNodes = memberNodes(RouterModelMembers)

func memberNodes(paths []string) []memberNode {
	var out []memberNode
	for at, path := range paths {
		nodes := &out
		for name := range strings.SplitSeq(path, ".") {
			name, list := strings.CutSuffix(name, "[]")
			i := slices.IndexFunc(*nodes, func(n memberNode) bool { return n.name == name })
			if i < 0 {
				i = len(*nodes)
				*nodes = append(*nodes, memberNode{name: name, list: list, at: at})
			}
			nodes = &(*nodes)[i].below
		}
	}
	return out
}

// RouterModelMember returns the first member of RouterModelMembers that the body sets, or "". Every occurrence is
// looked at, case is ignored, and null means "not set". The members of an object are gone over once.
func RouterModelMember(body []byte, members []Member) string {
	if at := firstSet(body, members, routerModelNodes, len(RouterModelMembers)); at < len(RouterModelMembers) {
		return RouterModelMembers[at]
	}
	return ""
}

// firstSet returns the lowest place of a path under nodes that the members set, or first when none is lower. A value
// on the way that has not the shape of the path holds nothing.
func firstSet(body []byte, members []Member, nodes []memberNode, first int) int {
	for _, m := range members {
		for _, n := range nodes {
			if !SameName(m.Key, n.name) {
				continue
			}
			if n.below == nil {
				if !IsNull(body, m) {
					first = min(first, n.at)
				}
				continue
			}
			value := body[m.Start:m.End]
			objects := []Member{{End: len(value)}}
			if n.list {
				objects, _ = ScanArray(value)
			}
			for _, o := range objects {
				object := value[o.Start:o.End]
				if inner, _, err := ScanObject(object); err == nil {
					first = firstSet(object, inner, n.below, first)
				}
			}
		}
	}
	return first
}

// WithRouterModelMembers adds a marked row for every member of RouterModelMembers that body has no row for. What
// else an object on the way holds has no row. Nothing there is exported.
func WithRouterModelMembers(body Members) Members {
	inside := map[string]Members{}
	for _, path := range RouterModelMembers {
		at, on := body, ""
		names := strings.Split(path, ".")
		for _, name := range names[:len(names)-1] {
			on += "." + name
			if inside[on] == nil {
				inside[on] = Members{}
				row := Object(inside[on])
				if list, ok := strings.CutSuffix(name, "[]"); ok {
					name, row = list, List(row)
				}
				at[name] = row
			}
			at = inside[on]
		}
		if last := names[len(names)-1]; at[last] == nil {
			at[last] = NotExported(OtherModels(nil))
		}
	}
	return body
}
