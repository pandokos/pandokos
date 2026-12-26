package config

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

const envStrict = "PANDOKOS_SECURITY_STRICT_SECRET_FILES"

// secretFileCase is one key that names a file holding a secret, with a source that reads it.
type secretFileCase struct {
	key string
	src func(t *testing.T) (Source, string) // the source and the path of the file of key
}

func secretFileCases() []secretFileCase {
	// with adds the variable of a key to a source and returns the path it names.
	with := func(t *testing.T, src Source, key, path string) (Source, string) {
		t.Helper()
		env := envOfKeys()[key]
		src.Environ = append(without(src.Environ, env), env+"="+path)
		return src, path
	}
	// pathIn returns the path a source already gives to key.
	pathIn := func(t *testing.T, src Source, key string) (Source, string) {
		t.Helper()
		prefix := envOfKeys()[key] + "="
		for _, e := range src.Environ {
			if p, ok := strings.CutPrefix(e, prefix); ok {
				return src, p
			}
		}
		t.Fatalf("the source does not set %s", key)
		return src, ""
	}
	already := func(key string, source func(t *testing.T) Source) secretFileCase {
		return secretFileCase{key, func(t *testing.T) (Source, string) { return pathIn(t, source(t), key) }}
	}
	valkey := func(t *testing.T) Source {
		src := validSource(t)
		src.Environ = append(src.Environ,
			"PANDOKOS_LIMITS_STORE_KIND=valkey",
			"PANDOKOS_LIMITS_STORE_VALKEY_ADDRESSES=127.0.0.1:26379",
			"PANDOKOS_LIMITS_STORE_VALKEY_SENTINEL_MASTER_NAME=pandokos",
			"PANDOKOS_LIMITS_STORE_VALKEY_TLS_MODE=disable",
			"PANDOKOS_LIMITS_STORE_VALKEY_PASSWORD_FILE="+testutil.WriteSecret(t, "valkey", randomSecret(t)),
			"PANDOKOS_LIMITS_STORE_VALKEY_SENTINEL_PASSWORD_FILE="+testutil.WriteSecret(t, "sentinel", randomSecret(t)))
		return src
	}
	listener := func(name string) secretFileCase {
		key := "listeners." + name + ".tls.key_file"
		return secretFileCase{key, func(t *testing.T) (Source, string) {
			cert, private := validPair(t)
			src, _ := with(t, validSource(t), "listeners."+name+".tls.cert_file", cert)
			return with(t, src, key, private)
		}}
	}
	return []secretFileCase{
		already("vault.kek.local.key_file", validSource),
		{"vault.kek.local.unwrap_key_files", func(t *testing.T) (Source, string) {
			return with(t, validSource(t), "vault.kek.local.unwrap_key_files", testutil.WriteKEK(t))
		}},
		already("vault.kek.transit.auth.token_file", func(t *testing.T) Source { return transitSource(t, "token") }),
		already("vault.kek.transit.auth.approle.role_id_file", func(t *testing.T) Source { return transitSource(t, "approle") }),
		already("vault.kek.transit.auth.approle.secret_id_file", func(t *testing.T) Source { return transitSource(t, "approle") }),
		already("database.gateway.password_file", validSource),
		already("database.admin.password_file", validSource),
		already("database.worker.password_file", validSource),
		already("database.owner.password_file", validMigrateSource),
		already("limits.store.valkey.password_file", valkey),
		already("limits.store.valkey.sentinel.password_file", valkey),
		listener("inference"),
		listener("admin"),
		{"listeners.health.metrics_token_file", func(t *testing.T) (Source, string) {
			return with(t, validSource(t), "listeners.health.metrics_token_file",
				testutil.WriteSecret(t, "scrape", randomSecret(t)+randomSecret(t)))
		}},
		{"telemetry.otlp.headers_file", func(t *testing.T) (Source, string) {
			return with(t, validSource(t), "telemetry.otlp.headers_file",
				testutil.WriteSecret(t, "headers", "X-Scope: one"))
		}},
		{"auth.oidc.client_secret_file", func(t *testing.T) (Source, string) {
			src := validSource(t)
			src.Environ = append(src.Environ, "PANDOKOS_AUTH_OIDC_ENABLED=true", "PANDOKOS_AUTH_OIDC_ISSUER=https://idp.example.test",
				"PANDOKOS_AUTH_OIDC_CLIENT_ID=pandokos", "PANDOKOS_AUTH_PUBLIC_ORIGIN=https://console.example.test")
			return with(t, src, "auth.oidc.client_secret_file", testutil.WriteSecret(t, "idp_client", randomSecret(t)))
		}},
		{"pseudonymization.recognizer.tls.client_key_file", func(t *testing.T) (Source, string) {
			ca, cert, private := testcert.Files(t, []string{"recognizer.example"}, nil)
			src := recognizerSource(t, map[string]string{
				"address": "https://recognizer.example:8090", "tls.ca_file": ca,
				"tls.client_cert_file": cert, "tls.client_key_file": private,
			})
			return pathIn(t, src, "pseudonymization.recognizer.tls.client_key_file")
		}},
	}
}

func chmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func strict(src Source) Source {
	src.Environ = append(slices.Clone(src.Environ), envStrict+"=true")
	return src
}

const strictMessage = "the file can be accessed by other users and security.strict_secret_files is on (chmod 0640 or stricter; for a Kubernetes Secret, defaultMode 0440)"

func TestStrictSecretFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not checked on Windows")
	}
	for _, c := range secretFileCases() {
		t.Run(c.key, func(t *testing.T) {
			src, path := c.src(t)
			for _, mode := range []os.FileMode{0o600, 0o640, 0o440} {
				chmod(t, path, mode)
				mustLoad(t, strict(src))
			}
			for _, mode := range []os.FileMode{0o644, 0o604, 0o602, 0o601} {
				chmod(t, path, mode)
				_, _, err := Load(strict(src))
				msg, _ := problemMessage(err, c.key)
				if msg != strictMessage {
					t.Errorf("%04o: problem %q in %v", mode, msg, err)
				}
				if got := problemKeys(err); !slices.Equal(got, []string{c.key}) {
					t.Errorf("%04o: problem keys %v", mode, got)
				}
			}
		})
	}
}

// With the key off, a file that others can read starts the process and only the warnings of the
// key-encryption key and of the key service's login say so.
func TestStrictSecretFilesOff(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not checked on Windows")
	}
	warned := map[string]bool{
		"vault.kek.local.key_file": true, "vault.kek.local.unwrap_key_files": true,
		"vault.kek.transit.auth.token_file": true, "vault.kek.transit.auth.approle.role_id_file": true,
		"vault.kek.transit.auth.approle.secret_id_file": true,
	}
	for _, c := range secretFileCases() {
		t.Run(c.key, func(t *testing.T) {
			src, path := c.src(t)
			chmod(t, path, 0o600)
			_, before := mustLoad(t, src)
			chmod(t, path, 0o644)
			_, after := mustLoad(t, src)
			var added []string
			for _, w := range after {
				if !slices.Contains(before, w) {
					added = append(added, w.Key)
				}
			}
			var want []string
			if warned[c.key] {
				want = []string{c.key}
			}
			if !slices.Equal(added, want) {
				t.Errorf("warnings added: %v, want %v", added, want)
			}
		})
	}
}

// The mode that counts is the one of the file a link leads to.
func TestStrictSecretFilesFollowLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not checked on Windows")
	}
	const key = "database.gateway.password_file"
	src := validSource(t)
	target := testutil.WriteSecret(t, "target", randomSecret(t))
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	env := envOfKeys()[key]
	src.Environ = append(without(src.Environ, env), env+"="+link)
	chmod(t, target, 0o440)
	mustLoad(t, strict(src))
	chmod(t, target, 0o444)
	if _, _, err := Load(strict(src)); !hasProblem(err, key) {
		t.Errorf("a link to a file others can read: %v", err)
	}
}

// Certificates and authority files are not secrets.
func TestStrictSecretFilesLeavesCertificates(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not checked on Windows")
	}
	cert, private := validPair(t)
	ca := testutil.WriteCA(t)
	chmod(t, cert, 0o644)
	chmod(t, ca, 0o644)
	src := validSource(t)
	src.Environ = append(src.Environ,
		"PANDOKOS_LISTENERS_ADMIN_TLS_CERT_FILE="+cert, "PANDOKOS_LISTENERS_ADMIN_TLS_KEY_FILE="+private,
		"PANDOKOS_UPSTREAM_TLS_CA_FILE="+ca)
	mustLoad(t, strict(src))
}

// Every key that names a file is either one that the strict check covers or a certificate or an authority file.
func TestEveryFileKeyIsClassified(t *testing.T) {
	public := []string{
		"database.tls.ca_file", "limits.store.valkey.tls.ca_file", "upstream.tls.ca_file", "vault.kek.transit.tls.ca_file",
		"pseudonymization.recognizer.tls.ca_file", "pseudonymization.recognizer.tls.client_cert_file",
		"listeners.inference.tls.cert_file", "listeners.admin.tls.cert_file",
	}
	var covered []string
	for _, c := range secretFileCases() {
		covered = append(covered, c.key)
	}
	for _, k := range Keys() {
		if !strings.HasSuffix(k.Name, "_file") && !strings.HasSuffix(k.Name, "_files") || k.Name == "security.strict_secret_files" {
			continue
		}
		if slices.Contains(covered, k.Name) == slices.Contains(public, k.Name) {
			t.Errorf("%s: a key that names a file is either a secret file that is checked or a public one, not both and not neither", k.Name)
		}
	}
}

func TestHSTSMaxAge(t *testing.T) {
	const key = "listeners.admin.tls.hsts_max_age"
	const env = "PANDOKOS_LISTENERS_ADMIN_TLS_HSTS_MAX_AGE"
	c, _ := mustLoad(t, validSource(t))
	if got := c.Listeners.Admin.TLS.HSTSMaxAge; got != Duration(8760*60*60*1e9) {
		t.Errorf("default: %v", got)
	}
	for _, v := range []string{"0", "1s", "17520h"} {
		src := validSource(t)
		src.Environ = append(src.Environ, env+"="+v)
		mustLoad(t, src)
	}
	for _, v := range []string{"-1s", "17520h1s", "500ms", "1s500ms", "1ns"} {
		src := validSource(t)
		src.Environ = append(src.Environ, env+"="+v)
		if _, _, err := Load(src); !hasProblem(err, key) {
			t.Errorf("%s: %v", v, err)
		}
	}
	src := validSource(t)
	src.File = writeFile(t, "listeners:\n  admin:\n    tls:\n      hsts_max_age: 2h\n")
	if c, _ := mustLoad(t, src); c.Listeners.Admin.TLS.HSTSMaxAge != Duration(2*60*60*1e9) {
		t.Error("the key is not read from the file")
	}
	// Only the administration listener has the key.
	src.File = writeFile(t, "listeners:\n  inference:\n    tls:\n      hsts_max_age: 2h\n")
	if _, _, err := Load(src); !hasProblem(err, "file") {
		t.Errorf("the inference listener accepted the key: %v", err)
	}
}
