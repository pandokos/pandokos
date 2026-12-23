//go:build chart

package chart

import (
	"bytes"
	"os/exec"
	"sort"
	"strings"
	"testing"
)

// ciFiles are the values files of deploy/helm/pandokos/ci.
var ciFiles = []string{"split.yaml", "single.yaml", "ingress.yaml", "transit.yaml", "valkey-sentinel.yaml", "no-policies.yaml", "silo.yaml", "bound-tokens.yaml", "recognizer.yaml"}

// find returns the object of the kind and name; it fails the test when there is none.
func find(tb testing.TB, objs []Object, kind, name string) Object {
	tb.Helper()
	for _, o := range objs {
		if o.Kind == kind && o.Name == name {
			return o
		}
	}
	tb.Fatalf("no %s %q among %s", kind, name, describe(objs))
	return Object{}
}

// of returns the objects of a kind.
func of(objs []Object, kind string) []Object {
	var out []Object
	for _, o := range objs {
		if o.Kind == kind {
			out = append(out, o)
		}
	}
	return out
}

func describe(objs []Object) string {
	var s []string
	for _, o := range objs {
		s = append(s, o.Kind+"/"+o.Name)
	}
	sort.Strings(s)
	return strings.Join(s, ", ")
}

// at walks a decoded document: a string key into a map, an int into a list. nil when the path is not there.
func at(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, ok := v.(map[string]any)
			if !ok {
				return nil
			}
			v = m[k]
		case int:
			l, ok := v.([]any)
			if !ok || k >= len(l) {
				return nil
			}
			v = l[k]
		}
	}
	return v
}

func str(v any, path ...any) string { s, _ := at(v, path...).(string); return s }

func list(v any, path ...any) []any { l, _ := at(v, path...).([]any); return l }

func mapAt(v any, path ...any) map[string]any { m, _ := at(v, path...).(map[string]any); return m }

// num reads a number the decoder may have made an int or a float.
func num(v any, path ...any) (int, bool) {
	switch n := at(v, path...).(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	}
	return 0, false
}

// podSpec is the pod spec of a Deployment or a Job.
func podSpec(o Object) map[string]any {
	return mapAt(o.Doc, "spec", "template", "spec")
}

// containers returns the containers of a pod spec, init containers included.
func containers(spec map[string]any) []map[string]any {
	var out []map[string]any
	for _, key := range []string{"containers", "initContainers"} {
		for _, c := range list(spec, key) {
			if m, ok := c.(map[string]any); ok {
				out = append(out, m)
			}
		}
	}
	return out
}

// secretNames returns the Secrets a pod spec mounts as volumes.
func secretNames(spec map[string]any) map[string]bool {
	out := map[string]bool{}
	for _, v := range list(spec, "volumes") {
		if n := str(v, "secret", "secretName"); n != "" {
			out[n] = true
		}
		for _, src := range list(v, "projected", "sources") {
			if n := str(src, "secret", "name"); n != "" {
				out[n] = true
			}
		}
	}
	return out
}

// deployments returns the Deployments by name.
func deployments(objs []Object) map[string]Object {
	out := map[string]Object{}
	for _, o := range of(objs, "Deployment") {
		out[o.Name] = o
	}
	return out
}

// run runs a tool and returns its combined output and error.
func run(tb testing.TB, dir string, stdin []byte, name string, args ...string) (string, error) {
	tb.Helper()
	cmd := exec.Command(Tool(tb, name), args...)
	cmd.Dir = dir
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.String(), err
}

// container0 returns the first container of the pod of a Deployment or Job; it fails the test when there is
// none (an object that was not rendered is an empty Object).
func container0(tb testing.TB, o Object) map[string]any {
	tb.Helper()
	cs := containers(podSpec(o))
	if len(cs) == 0 {
		tb.Fatalf("%q has no container", o.Name)
	}
	return cs[0]
}
