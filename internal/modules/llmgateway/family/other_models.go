package family

import "strings"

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

// RouterModelMember returns the first member of RouterModelMembers that the body sets, or "". Every occurrence is
// looked at, case is ignored, and null means "not set".
func RouterModelMember(body []byte, members []Member) string {
	for _, path := range RouterModelMembers {
		if isSet(body, members, path) {
			return path
		}
	}
	return ""
}

// isSet reports whether an occurrence of the member at path holds a value other than null. A value on the way that
// has not the shape of the path holds nothing.
func isSet(body []byte, members []Member, path string) bool {
	name, below, nested := strings.Cut(path, ".")
	name, list := strings.CutSuffix(name, "[]")
	for _, m := range MembersNamed(members, name) {
		if !nested {
			if !IsNull(body, m) {
				return true
			}
			continue
		}
		value := body[m.Start:m.End]
		objects := []Member{{End: len(value)}}
		if list {
			objects, _ = ScanArray(value)
		}
		for _, o := range objects {
			object := value[o.Start:o.End]
			if inner, _, err := ScanObject(object); err == nil && isSet(object, inner, below) {
				return true
			}
		}
	}
	return false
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
