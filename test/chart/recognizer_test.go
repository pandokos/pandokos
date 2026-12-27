//go:build chart

package chart

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const recognizerContainer = "recognizer"

// named returns the container of the pod with the name, or nil.
func named(o Object, name string) map[string]any {
	for _, c := range containers(podSpec(o)) {
		if str(c, "name") == name {
			return c
		}
	}
	return nil
}

// addressOf is the address of the recognizer that the main container is given: by its environment or by the
// configuration file.
func addressOf(t *testing.T, objs []Object, main map[string]any) string {
	t.Helper()
	for _, e := range list(main, "env") {
		if str(e, "name") == "PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS" {
			return str(e, "value")
		}
	}
	return str(configOf(t, objs), "pseudonymization", "recognizer", "address")
}

// TestRecognizerSidecar is T-1901: by default nothing of the recognizer; enabled, the sidecar of the pods that
// serve the gateway or the administration API, never of the worker, with its probes, limits and security context,
// and its address on loopback; the schema refuses an unknown value.
func TestRecognizerSidecar(t *testing.T) {
	t.Parallel()

	t.Run("by default, no container and no key", func(t *testing.T) {
		for _, f := range []string{"split.yaml", "single.yaml"} {
			objs := Render(t, f)
			for _, o := range append(of(objs, "Deployment"), of(objs, "Job")...) {
				if named(o, recognizerContainer) != nil {
					t.Errorf("%s of %s has the container", o.Name, f)
				}
			}
			if text := fmt.Sprint(objs); strings.Contains(text, "recognizer") || strings.Contains(text, "RECOGNIZER") || strings.Contains(text, "pseudonymization") {
				t.Errorf("%s names the recognizer", f)
			}
		}
		// A recognizer elsewhere is configuration keys.
		objs := Render(t, "split.yaml", "config.pseudonymization.recognizer.address=https://recognizer.example:8090")
		if got := str(configOf(t, objs), "pseudonymization", "recognizer", "address"); got != "https://recognizer.example:8090" {
			t.Errorf("the address of the user's config: %q", got)
		}
	})

	// The deployments that have the sidecar; none named: the one deployment of topology single.
	for f, deployments := range map[string][]string{"split.yaml": {"pandokos-gateway", "pandokos-admin"}, "single.yaml": nil} {
		t.Run("enabled, "+f, func(t *testing.T) {
			objs := Render(t, f, "recognizer.enabled=true")
			var serving []Object
			for _, o := range of(objs, "Deployment") {
				if deployments == nil || slices.Contains(deployments, o.Name) {
					serving = append(serving, o)
				} else if named(o, recognizerContainer) != nil {
					t.Errorf("%s has the sidecar", o.Name)
				} else if got := addressOf(t, objs, named(o, "pandokos")); got != "" {
					t.Errorf("%s is given the address %q", o.Name, got)
				}
			}
			if len(serving) != max(len(deployments), 1) {
				t.Fatalf("the deployments: %s", describe(objs))
			}
			for _, o := range of(objs, "Job") {
				if named(o, recognizerContainer) != nil {
					t.Errorf("%s has the sidecar", o.Name)
				}
			}
			for _, o := range serving {
				main, side := named(o, "pandokos"), named(o, recognizerContainer)
				if main == nil || side == nil {
					t.Fatalf("%s has no recognizer container", o.Name)
				}
				if image := str(side, "image"); !strings.HasPrefix(image, "ghcr.io/pandokos/pandokos-recognizer:") {
					t.Errorf("image %q", image)
				}
				// A probe that a loading or failing recognizer does not pass would take the gateway out of service with it.
				for _, probe := range []string{"startupProbe", "readinessProbe"} {
					if mapAt(side, probe) != nil {
						t.Errorf("the sidecar has a %s", probe)
					}
				}
				for probe, path := range map[string]string{"livenessProbe": "/healthz"} {
					got := mapAt(side, probe, "httpGet")
					port := got["port"]
					if name, ok := port.(string); ok {
						for _, p := range list(side, "ports") {
							if str(p, "name") == name {
								port, _ = num(p, "containerPort")
							}
						}
					}
					if got == nil || fmt.Sprint(port) != "8091" || path != "" && str(got, "path") != path {
						t.Errorf("%s: %v", probe, got)
					}
				}
				res := mapAt(side, "resources")
				if str(res, "requests", "memory") != "600Mi" || str(res, "limits", "memory") != "600Mi" ||
					fmt.Sprint(at(res, "requests", "cpu")) != "1" || at(res, "limits", "cpu") != nil {
					t.Errorf("resources: %v", res)
				}
				if !reflect.DeepEqual(mapAt(side, "securityContext"), mapAt(main, "securityContext")) {
					t.Errorf("security context: %v", mapAt(side, "securityContext"))
				}
				if len(list(side, "volumeMounts")) != 0 {
					t.Errorf("the sidecar mounts %v", list(side, "volumeMounts"))
				}
				if got := addressOf(t, objs, main); got != "http://127.0.0.1:8090" {
					t.Errorf("the address: %q", got)
				}
				// The API has no authentication over http: the sidecar listens to its own pod only.
				var listens []string
				for _, e := range list(side, "env") {
					if str(e, "name") == "RECOGNIZER_ADDRESS" {
						listens = append(listens, str(e, "value"))
					}
				}
				if !slices.Equal(listens, []string{"127.0.0.1:8090"}) {
					t.Errorf("the sidecar listens on %v, want 127.0.0.1:8090", listens)
				}
			}
			err := RenderErr(t, f, "recognizer.enabled=true", "config.pseudonymization.recognizer.address=http://elsewhere:8090")
			if !strings.Contains(err.Error(), "config.pseudonymization.recognizer.address is set by the chart") {
				t.Errorf("the address set twice: %v", err)
			}
		})
	}

	// The two keys that change nothing of where the recognizer is: with the sidecar they are settings of the
	// pods with the sidecar, in split too, where the file is read by the worker, which has no address.
	t.Run("the digest and the timeout", func(t *testing.T) {
		digest := "sha256:" + strings.Repeat("cd", 32)
		set := []string{"recognizer.enabled=true", "config.pseudonymization.recognizer.model_digest=" + digest,
			"config.pseudonymization.recognizer.request_timeout=20s"}
		single := Render(t, "single.yaml", set...)
		if got := str(configOf(t, single), "pseudonymization", "recognizer", "model_digest"); got != digest {
			t.Errorf("single: the file has the digest %q", got)
		}
		for f, deployments := range map[string][]string{"split.yaml": {"pandokos-gateway", "pandokos-admin"}} {
			objs := Render(t, f, set...)
			with := 0
			for _, o := range of(objs, "Deployment") {
				serving := named(o, recognizerContainer) != nil
				env := map[string]string{}
				for _, e := range list(named(o, "pandokos"), "env") {
					env[str(e, "name")] = str(e, "value")
				}
				got := [2]string{env["PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_MODEL_DIGEST"], env["PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_REQUEST_TIMEOUT"]}
				want := [2]string{}
				if serving && slices.Contains(deployments, o.Name) {
					with++
					want = [2]string{digest, "20s"}
				}
				if got != want {
					t.Errorf("%s of %s: %v, want %v", o.Name, f, got, want)
				}
			}
			if with != len(deployments) {
				t.Errorf("%s: %d deployments serve with the sidecar", f, with)
			}
			if got := at(configOf(t, objs), "pseudonymization", "recognizer"); got != nil && len(got.(map[string]any)) != 0 {
				t.Errorf("%s: the file that every role reads holds %v", f, got)
			}
		}
		err := RenderErr(t, "split.yaml", "recognizer.enabled=true", "config.pseudonymization.recognizer.max_request_bytes=2048")
		if !strings.Contains(err.Error(), "cannot be set with recognizer.enabled and topology split") {
			t.Errorf("another key in split: %v", err)
		}
	})

	t.Run("image, variables", func(t *testing.T) {
		digest := "sha256:" + strings.Repeat("ab", 32)
		objs := Render(t, "split.yaml", "recognizer.enabled=true", "recognizer.image.digest="+digest, "recognizer.env.RECOGNIZER_QUEUE=32")
		for _, deployment := range []string{"pandokos-gateway", "pandokos-admin"} {
			side := named(find(t, objs, "Deployment", deployment), recognizerContainer)
			if side == nil {
				t.Fatalf("%s: no sidecar", deployment)
			}
			if image := str(side, "image"); image != "ghcr.io/pandokos/pandokos-recognizer@"+digest {
				t.Errorf("%s: image %q", deployment, image)
			}
			if env := fmt.Sprint(list(side, "env")); !strings.Contains(env, "RECOGNIZER_QUEUE") || !strings.Contains(env, "32") {
				t.Errorf("%s: env: %s", deployment, env)
			}
		}
	})

	t.Run("ci/recognizer.yaml enables it", func(t *testing.T) {
		if _, err := os.Stat(filepath.Join(Dir(t), "ci", "recognizer.yaml")); err != nil {
			t.Fatalf("%v (step D2 writes it)", err)
		}
		objs := Render(t, "recognizer.yaml")
		if !slices.ContainsFunc(of(objs, "Deployment"), func(o Object) bool { return named(o, recognizerContainer) != nil }) {
			t.Error("no deployment of ci/recognizer.yaml has the sidecar")
		}
	})

	for _, set := range []string{
		"recognizer.nonsense=1", "recognizer.enabled=maybe", "recognizer.image.digest=sha256:abc",
		"recognizer.image.pullPolicy=Sometimes", "recognizer.image.nonsense=1",
	} {
		t.Run("the schema refuses "+set, func(t *testing.T) {
			// The values the schema knows are accepted: the refusal is of this one.
			if _, err := template(t, Options{Values: "split.yaml", Set: []string{"recognizer.enabled=true"}}); err != nil {
				t.Fatalf("recognizer.enabled=true is refused: %v", err)
			}
			_ = RenderErr(t, "split.yaml", "recognizer.enabled=true", set)
		})
	}
}
