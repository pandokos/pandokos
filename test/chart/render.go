//go:build chart

// Package chart is the harness of the chart tests (sprint 8.2, build tag chart, make chart-lint): it renders
// deploy/helm/pandokos with the Helm binaries of local/tools (make chart-tools) and gives the rendered
// objects to the tests as decoded documents. The package fails, never skips, when helm is missing.
package chart

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/test/testutil"
)

// Object is one rendered Kubernetes object.
type Object struct {
	Kind, Name string
	// Doc is the whole decoded document.
	Doc map[string]any
}

// Options say how the chart is rendered.
type Options struct {
	// Values is a values file of the chart's ci directory (its name, "split.yaml") or a path.
	Values string
	// More is the path of a second values file, over the first.
	More string
	// Set are --set arguments ("key=value").
	Set []string
	// Upgrade renders as helm upgrade does (--is-upgrade).
	Upgrade bool
	// Helm is the binary of local/tools: "helm" (Helm 4) or "helm3"; empty means the PANDOKOS_CHART_HELM
	// environment variable, else "helm". make chart-lint runs every render test with each.
	Helm string
	// Chart is the directory of the chart; the one of the repository by default.
	Chart string
	// Release is the release name; "pandokos" by default.
	Release string
}

// Dir is the directory of the chart.
func Dir(tb testing.TB) string {
	tb.Helper()
	return filepath.Join(testutil.RepoRoot(tb), "deploy", "helm", "pandokos")
}

// Tool returns the path of a tool of local/tools, or of the PATH; it fails the test when it is missing.
func Tool(tb testing.TB, name string) string {
	tb.Helper()
	local := filepath.Join(testutil.RepoRoot(tb), "local", "tools", name)
	if _, err := os.Stat(local); err == nil {
		return local
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	tb.Fatalf("%s is not installed: run make chart-tools", name)
	return ""
}

func valuesPath(tb testing.TB, v string) string {
	if v == "" || filepath.IsAbs(v) || filepath.Dir(v) != "." {
		return v
	}
	return filepath.Join(Dir(tb), "ci", v)
}

// template runs helm template and returns its output and error.
func template(tb testing.TB, o Options) ([]byte, error) {
	tb.Helper()
	helm := o.Helm
	if helm == "" {
		helm = os.Getenv("PANDOKOS_CHART_HELM")
	}
	if helm == "" {
		helm = "helm"
	}
	release := o.Release
	if release == "" {
		release = "pandokos"
	}
	chart := o.Chart
	if chart == "" {
		chart = Dir(tb)
	}
	args := []string{"template", release, chart, "--namespace", "pandokos"}
	if v := valuesPath(tb, o.Values); v != "" {
		args = append(args, "-f", v)
	}
	if o.More != "" {
		args = append(args, "-f", o.More)
	}
	for _, s := range o.Set {
		args = append(args, "--set", s)
	}
	if o.Upgrade {
		args = append(args, "--is-upgrade")
	}
	var out, errb bytes.Buffer
	cmd := exec.Command(Tool(tb, helm), args...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, errors.New(errb.String())
	}
	return out.Bytes(), nil
}

// RenderWith renders the chart and fails the test when helm does.
func RenderWith(tb testing.TB, o Options) []Object {
	tb.Helper()
	out, err := template(tb, o)
	if err != nil {
		tb.Fatalf("helm template: %v", err)
	}
	return Decode(tb, out)
}

// Render renders the chart with a values file of ci/ and --set arguments.
func Render(tb testing.TB, valuesFile string, set ...string) []Object {
	tb.Helper()
	return RenderWith(tb, Options{Values: valuesFile, Set: set})
}

// RenderErr renders the chart and returns the error helm reported, for a render that is expected to fail;
// it fails the test when the render succeeds.
func RenderErr(tb testing.TB, valuesFile string, set ...string) error {
	tb.Helper()
	_, err := template(tb, Options{Values: valuesFile, Set: set})
	if err == nil {
		tb.Fatal("helm template succeeded, an error was expected")
	}
	return err
}

// Decode splits the output of helm template into objects.
func Decode(tb testing.TB, manifest []byte) []Object {
	tb.Helper()
	var objs []Object
	dec := yaml.NewDecoder(bytes.NewReader(manifest))
	for {
		var doc map[string]any
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return objs
		}
		if err != nil {
			tb.Fatalf("decoding the rendered manifest: %v", err)
		}
		if doc == nil {
			continue
		}
		kind, _ := doc["kind"].(string)
		meta, _ := doc["metadata"].(map[string]any)
		name, _ := meta["name"].(string)
		objs = append(objs, Object{Kind: kind, Name: name, Doc: doc})
	}
}

// Find returns the objects of a kind.
func Find(objs []Object, kind string) []Object {
	var out []Object
	for _, o := range objs {
		if o.Kind == kind {
			out = append(out, o)
		}
	}
	return out
}

// Deployment returns the Deployment called name; it fails the test when there is none.
func Deployment(tb testing.TB, objs []Object, name string) Object {
	tb.Helper()
	for _, o := range objs {
		if o.Kind == "Deployment" && o.Name == name {
			return o
		}
	}
	tb.Fatalf("no Deployment %q in the render", name)
	return Object{}
}

// At follows a path of map keys and list indexes (a key, or "[0]") in the document and returns what it
// finds, or nil.
func (o Object) At(path ...any) any {
	var cur any = o.Doc
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, ok := cur.(map[string]any)
			if !ok {
				return nil
			}
			cur = m[k]
		case int:
			l, ok := cur.([]any)
			if !ok || k < 0 || k >= len(l) {
				return nil
			}
			cur = l[k]
		default:
			return nil
		}
	}
	return cur
}

// Container returns the container called name of the pod template of a workload (a Deployment or a Job),
// as a map; it fails the test when there is none.
func Container(tb testing.TB, o Object, name string) map[string]any {
	tb.Helper()
	spec := o.At("spec", "template", "spec", "containers")
	list, _ := spec.([]any)
	for _, c := range list {
		if m, ok := c.(map[string]any); ok && m["name"] == name {
			return m
		}
	}
	tb.Fatalf("%s %q has no container %q", o.Kind, o.Name, name)
	return nil
}

// Mounts returns the volume mounts of a container as name to mount path.
func Mounts(c map[string]any) map[string]string {
	out := map[string]string{}
	list, _ := c["volumeMounts"].([]any)
	for _, v := range list {
		if m, ok := v.(map[string]any); ok {
			n, _ := m["name"].(string)
			p, _ := m["mountPath"].(string)
			out[n] = p
		}
	}
	return out
}
