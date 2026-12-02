//go:build chart

package chart

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestMigrationHook is T-1273 (section 5.10): hook kinds and weights, the flag on upgrade only, rollingOnly
// false, backoffLimit, delete policy, and its own ConfigMap.
func TestMigrationHook(t *testing.T) {
	t.Parallel()
	args := func(objs []Object) []string {
		var out []string
		for _, a := range list(container0(t, find(t, objs, "Job", "pandokos-migrate")), "args") {
			out = append(out, a.(string))
		}
		return out
	}
	t.Run("install", func(t *testing.T) {
		objs := Render(t, "split.yaml")
		if got := args(objs); !slices.Equal(got, []string{"migrate"}) {
			t.Errorf("args on install %v, want [migrate]", got)
		}
		job := find(t, objs, "Job", "pandokos-migrate")
		if h := str(job.Doc, "metadata", "annotations", "helm.sh/hook"); !strings.Contains(h, "pre-install") {
			t.Errorf("hook %q, want pre-install", h)
		}
	})
	t.Run("upgrade", func(t *testing.T) {
		objs := RenderWith(t, Options{Values: "split.yaml", Upgrade: true})
		if got := args(objs); !slices.Equal(got, []string{"migrate", "--rolling-only"}) {
			t.Errorf("args on upgrade %v, want [migrate --rolling-only]", got)
		}
		job := find(t, objs, "Job", "pandokos-migrate")
		if h := str(job.Doc, "metadata", "annotations", "helm.sh/hook"); !strings.Contains(h, "pre-upgrade") {
			t.Errorf("hook %q, want pre-upgrade", h)
		}
		if n, ok := num(job.Doc, "spec", "backoffLimit"); !ok || n != 0 {
			t.Errorf("backoffLimit %v, want 0", at(job.Doc, "spec", "backoffLimit"))
		}
		if n, _ := num(job.Doc, "spec", "activeDeadlineSeconds"); n != 600 {
			t.Errorf("activeDeadlineSeconds %d, want 600", n)
		}
		policy := str(job.Doc, "metadata", "annotations", "helm.sh/hook-delete-policy")
		for _, want := range []string{"before-hook-creation", "hook-succeeded"} {
			if !strings.Contains(policy, want) {
				t.Errorf("hook-delete-policy %q lacks %s", policy, want)
			}
		}
		if str(podSpec(job), "restartPolicy") != "Never" {
			t.Errorf("restartPolicy %q, want Never", str(podSpec(job), "restartPolicy"))
		}
	})
	t.Run("rollingOnly false", func(t *testing.T) {
		objs := RenderWith(t, Options{Values: "split.yaml", Upgrade: true, Set: []string{"migration.rollingOnly=false"}})
		if got := args(objs); !slices.Equal(got, []string{"migrate"}) {
			t.Errorf("args with rollingOnly false %v, want [migrate]", got)
		}
	})
	t.Run("its own ConfigMap, a hook of lower weight", func(t *testing.T) {
		objs := Render(t, "split.yaml")
		job := find(t, objs, "Job", "pandokos-migrate")
		jobWeight, _ := strconv.Atoi(str(job.Doc, "metadata", "annotations", "helm.sh/hook-weight"))
		var hookMaps []Object
		for _, cm := range of(objs, "ConfigMap") {
			if str(cm.Doc, "metadata", "annotations", "helm.sh/hook") != "" {
				hookMaps = append(hookMaps, cm)
			}
		}
		if len(hookMaps) != 1 {
			t.Fatalf("%d ConfigMaps that are hooks, want one (the job's copy): %s", len(hookMaps), describe(of(objs, "ConfigMap")))
		}
		w, _ := strconv.Atoi(str(hookMaps[0].Doc, "metadata", "annotations", "helm.sh/hook-weight"))
		if w >= jobWeight {
			t.Errorf("the ConfigMap hook has weight %d, the job %d: it must be lower, so that it exists first", w, jobWeight)
		}
		found := false
		for _, v := range list(podSpec(job), "volumes") {
			if str(v, "configMap", "name") == hookMaps[0].Name {
				found = true
			}
			if str(v, "configMap", "name") == "pandokos-config" {
				t.Error("the job mounts the release's ConfigMap, which does not exist before the install")
			}
		}
		if !found {
			t.Errorf("the job does not mount its own ConfigMap %s", hookMaps[0].Name)
		}
	})
	t.Run("disabled", func(t *testing.T) {
		objs := Render(t, "split.yaml", "migration.enabled=false")
		if n := len(of(objs, "Job")); n != 0 {
			t.Errorf("%d Jobs with migration.enabled false", n)
		}
	})
}
