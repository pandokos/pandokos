//go:build chart

package chart

import "testing"

// TestSecurityContext is T-1271 (section 5.10, "Pods"): every container of every pod, the job included, has
// the security context of the design, and the schema refuses a weaker one.
func TestSecurityContext(t *testing.T) {
	t.Parallel()
	for _, f := range []string{"split.yaml", "single.yaml"} {
		t.Run(f, func(t *testing.T) {
			t.Parallel()
			objs := Render(t, f)
			pods := append(of(objs, "Deployment"), of(objs, "Job")...)
			if len(pods) < 2 {
				t.Fatalf("%d pod templates in %s", len(pods), describe(objs))
			}
			for _, o := range pods {
				spec := podSpec(o)
				if spec["automountServiceAccountToken"] != false {
					t.Errorf("%s: automountServiceAccountToken %v, want false", o.Name, spec["automountServiceAccountToken"])
				}
				cs := containers(spec)
				if len(cs) == 0 {
					t.Fatalf("%s has no containers", o.Name)
				}
				for _, c := range cs {
					sc := mapAt(c, "securityContext")
					if sc == nil {
						t.Errorf("%s/%s: no security context", o.Name, str(c, "name"))
						continue
					}
					if sc["runAsNonRoot"] != true {
						t.Errorf("%s/%s: runAsNonRoot %v", o.Name, str(c, "name"), sc["runAsNonRoot"])
					}
					for _, k := range []string{"runAsUser", "runAsGroup"} {
						if n, _ := num(sc, k); n != 65532 {
							t.Errorf("%s/%s: %s %d, want 65532", o.Name, str(c, "name"), k, n)
						}
					}
					if sc["readOnlyRootFilesystem"] != true {
						t.Errorf("%s/%s: readOnlyRootFilesystem %v", o.Name, str(c, "name"), sc["readOnlyRootFilesystem"])
					}
					if sc["allowPrivilegeEscalation"] != false {
						t.Errorf("%s/%s: allowPrivilegeEscalation %v", o.Name, str(c, "name"), sc["allowPrivilegeEscalation"])
					}
					drop := list(sc, "capabilities", "drop")
					if len(drop) != 1 || drop[0] != "ALL" {
						t.Errorf("%s/%s: capabilities.drop %v, want [ALL]", o.Name, str(c, "name"), drop)
					}
					if len(list(sc, "capabilities", "add")) != 0 {
						t.Errorf("%s/%s: capabilities added", o.Name, str(c, "name"))
					}
					if str(sc, "seccompProfile", "type") != "RuntimeDefault" {
						t.Errorf("%s/%s: seccompProfile %q", o.Name, str(c, "name"), str(sc, "seccompProfile", "type"))
					}
					if sc["privileged"] == true {
						t.Errorf("%s/%s: privileged", o.Name, str(c, "name"))
					}
				}
				for _, v := range list(spec, "volumes") {
					if mapAt(v, "emptyDir") != nil {
						t.Errorf("%s: an emptyDir %s: the process writes no file", o.Name, str(v, "name"))
					}
					if mapAt(v, "hostPath") != nil {
						t.Errorf("%s: a hostPath volume", o.Name)
					}
				}
				if spec["hostNetwork"] == true || spec["hostPID"] == true || spec["hostIPC"] == true {
					t.Errorf("%s: shares the host's namespaces", o.Name)
				}
			}
		})
	}
	for _, set := range []string{
		"securityContext.runAsUser=0", "securityContext.privileged=true", "gateway.securityContext.runAsNonRoot=false",
		"worker.securityContext.readOnlyRootFilesystem=false", "admin.securityContext.allowPrivilegeEscalation=true",
		"gateway.podSecurityContext.runAsUser=0", "migration.securityContext.privileged=true",
	} {
		t.Run("the schema refuses "+set, func(t *testing.T) {
			t.Parallel()
			if err := RenderErr(t, "split.yaml", set); err == nil {
				t.Fatal("no error")
			}
		})
	}
}
