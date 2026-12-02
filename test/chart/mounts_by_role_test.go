//go:build chart

package chart

import (
	"strings"
	"testing"
)

// TestMountsByRole is T-1269 (section 5.1, 5.10): each pod mounts exactly the secrets of its role, read-only
// under /run/pandokos/secrets/; the owner's password only in the job's pod; no pod mounts the service account
// token.
func TestMountsByRole(t *testing.T) {
	t.Parallel()
	objs := Render(t, "split.yaml")
	deps := deployments(objs)
	type want struct{ has, not []string }
	expect := map[string]want{
		"pandokos-gateway": {
			has: []string{"pandokos-db-gateway", "pandokos-db-ca", "pandokos-kek", "pandokos-valkey", "pandokos-valkey-ca", "pandokos-tls-inference", "pandokos-scrape"},
			not: []string{"pandokos-db-admin", "pandokos-db-worker", "pandokos-db-owner", "pandokos-tls-admin"},
		},
		"pandokos-admin": {
			has: []string{"pandokos-db-admin", "pandokos-db-ca", "pandokos-kek", "pandokos-tls-admin", "pandokos-scrape"},
			not: []string{"pandokos-db-gateway", "pandokos-db-worker", "pandokos-db-owner", "pandokos-valkey", "pandokos-valkey-ca", "pandokos-tls-inference"},
		},
		"pandokos-worker": {
			has: []string{"pandokos-db-worker", "pandokos-db-ca", "pandokos-kek", "pandokos-valkey", "pandokos-valkey-ca", "pandokos-scrape"},
			not: []string{"pandokos-db-gateway", "pandokos-db-admin", "pandokos-db-owner", "pandokos-tls-inference", "pandokos-tls-admin"},
		},
	}
	for name, w := range expect {
		t.Run(name, func(t *testing.T) {
			d, ok := deps[name]
			if !ok {
				t.Fatalf("no Deployment %s", name)
			}
			got := secretNames(podSpec(d))
			for _, s := range w.has {
				if !got[s] {
					t.Errorf("%s does not mount %s (mounts %v)", name, s, got)
				}
			}
			for _, s := range w.not {
				if got[s] {
					t.Errorf("%s mounts %s, which is not of its role", name, s)
				}
			}
			checkMounts(t, name, podSpec(d))
		})
	}

	t.Run("the job holds the owner's password and nothing else secret", func(t *testing.T) {
		job := find(t, objs, "Job", "pandokos-migrate")
		got := secretNames(podSpec(job))
		if !got["pandokos-db-owner"] {
			t.Errorf("the migration job does not mount the owner's password: %v", got)
		}
		for s := range got {
			if s != "pandokos-db-owner" && s != "pandokos-db-ca" {
				t.Errorf("the migration job mounts %s", s)
			}
		}
		checkMounts(t, "the job", podSpec(job))
	})

	t.Run("single: the union of the roles, without the owner's", func(t *testing.T) {
		single := Render(t, "single.yaml")
		got := secretNames(podSpec(deployments(single)["pandokos"]))
		for _, s := range []string{"pandokos-db-gateway", "pandokos-db-admin", "pandokos-db-worker", "pandokos-tls-inference", "pandokos-tls-admin", "pandokos-kek", "pandokos-valkey"} {
			if !got[s] {
				t.Errorf("a pod with every role does not mount %s", s)
			}
		}
		if got["pandokos-db-owner"] {
			t.Error("a pod with every role mounts the owner's password")
		}
	})
}

// checkMounts: every secret volume is mounted read-only under /run/pandokos/secrets/, and no token is mounted.
func checkMounts(t *testing.T, who string, spec map[string]any) {
	t.Helper()
	secretVolumes := map[string]bool{}
	for _, v := range list(spec, "volumes") {
		if str(v, "secret", "secretName") != "" || len(list(v, "projected", "sources")) > 0 {
			secretVolumes[str(v, "name")] = true
		}
	}
	for _, c := range containers(spec) {
		for _, m := range list(c, "volumeMounts") {
			if !secretVolumes[str(m, "name")] {
				continue
			}
			if m.(map[string]any)["readOnly"] != true {
				t.Errorf("%s: the secret volume %s is not mounted read-only", who, str(m, "name"))
			}
			if !strings.HasPrefix(str(m, "mountPath"), "/run/pandokos/secrets/") {
				t.Errorf("%s: the secret volume %s is mounted at %s", who, str(m, "name"), str(m, "mountPath"))
			}
		}
	}
	if spec["automountServiceAccountToken"] != false {
		t.Errorf("%s: automountServiceAccountToken is %v, want false", who, spec["automountServiceAccountToken"])
	}
}
