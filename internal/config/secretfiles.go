package config

import (
	"os"
	"runtime"

	"github.com/pandokos/pandokos/internal/kernel/secret"
)

// The files that hold a secret are checked by whatever reads them, on the descriptor that the content is read
// from, so that the file that was checked is the file that was read. They are:
//
//	vault.kek.local.key_file, vault.kek.local.unwrap_key_files
//	vault.kek.transit.auth.token_file, ...approle.role_id_file, ...approle.secret_id_file
//	database.{gateway,admin,worker,owner}.password_file
//	limits.store.valkey.password_file, limits.store.valkey.sentinel.password_file
//	listeners.{inference,admin}.tls.key_file, listeners.health.metrics_token_file
//	auth.oidc.client_secret_file
//	telemetry.otlp.headers_file, pseudonymization.recognizer.tls.client_key_file
//
// Certificates and files of certificate authorities are not secrets.

// Security configures what the process refuses about its own installation.
type Security struct {
	// StrictSecretFiles refuses a secret file that users other than its owner and group can access.
	StrictSecretFiles bool `yaml:"strict_secret_files"`
}

// accessibleToOthers reports whether users other than the owner and the group can access the open file. It is
// never so on Windows, whose files have no such mode.
func accessibleToOthers(f *os.File) bool {
	if runtime.GOOS == "windows" {
		return false
	}
	fi, err := f.Stat()
	return err != nil || fi.Mode().Perm()&0o007 != 0
}

// openToOthers is the problem of the key whose file others can access, or nil when open is false. The caller
// decides open only when security.strict_secret_files is on.
func openToOthers(key string, open bool) []Problem {
	if !open {
		return nil
	}
	return []Problem{{Key: key, Message: "the file can be accessed by other users and security.strict_secret_files is on (chmod 0640 or stricter; for a Kubernetes Secret, defaultMode 0440)"}}
}

// readSecret reads the secret file of key with the rules of secret.ReadFile and, when
// security.strict_secret_files is on, refuses a file that others can access. No message quotes content.
func (c *Config) readSecret(key, path string) (secret.Secret, []Problem) {
	f, err := secret.Open(path)
	if err != nil {
		return secret.Secret{}, []Problem{{Key: key, Message: err.Error()}}
	}
	defer func() { _ = f.Close() }()
	if ps := openToOthers(key, c.Security.StrictSecretFiles && accessibleToOthers(f)); ps != nil {
		return secret.Secret{}, ps
	}
	s, err := secret.Read(f)
	if err != nil {
		return secret.Secret{}, []Problem{{Key: key, Message: err.Error()}}
	}
	return s, nil
}
