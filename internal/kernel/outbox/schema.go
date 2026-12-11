package outbox

import (
	"io/fs"
	"slices"
	"sort"
	"strings"
)

// EventType is an event type with its JSON Schema (2020-12), as an owner declares it (sprint 14.3, D-5).
type EventType struct {
	Name   string
	Schema []byte
}

// ReadTypes returns the event types whose schemas are the files "NAME.schema.json" at the root of files: the
// type is "io.pandokos." and the file name without its suffix. The result is sorted by name. A file that
// cannot be read is a programming error of the owner that embedded it: it panics.
func ReadTypes(files fs.FS) []EventType {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		panic("outbox: reading the schemas: " + err.Error())
	}
	var out []EventType
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".schema.json")
		if !ok {
			continue
		}
		b, err := fs.ReadFile(files, e.Name())
		if err != nil {
			panic("outbox: reading the schemas: " + err.Error())
		}
		out = append(out, EventType{Name: "io.pandokos." + name, Schema: b})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Types returns the names of the given event types, sorted.
func Types(all []EventType) []string {
	out := make([]string, 0, len(all))
	for _, t := range all {
		out = append(out, t.Name)
	}
	slices.Sort(out)
	return out
}

// Schema returns the JSON Schema (2020-12) of an event type, envelope included, among the given types. A
// name that is not exactly the name of one of them, a path included, has none.
func Schema(all []EventType, typ string) ([]byte, bool) {
	for _, t := range all {
		if t.Name == typ {
			return t.Schema, true
		}
	}
	return nil, false
}
