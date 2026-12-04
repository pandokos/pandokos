package topology

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/test/instance"
)

// What the cells harness (sprint 8.3, test/cells) needs from a World, and no more: the configuration file
// the commands of the move are given, the address of PostgreSQL itself, the environment of a command and a
// way to run one.

// DirectAddress returns host:port of the PostgreSQL of the World, the address the move connects to
// (database.direct_address): the test database is reached directly.
func (w *World) DirectAddress() string {
	return net.JoinHostPort(w.DB.Host, strconv.Itoa(w.DB.Port))
}

// ConfigFile writes, once, the configuration file of the World (mode 0600): the database, the direct
// address and the local key-encryption key file, the keys a command of the move reads from a file with
// --config. Everything else, the passwords included, comes from Env. It returns the path.
func (w *World) ConfigFile() string {
	w.tb.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.configFile != "" {
		return w.configFile
	}
	doc := map[string]any{
		"database": map[string]any{
			"address":        w.DirectAddress(),
			"direct_address": w.DirectAddress(),
			"name":           w.DB.Name,
			"tls":            map[string]any{"mode": "disable"},
		},
		"vault": map[string]any{"kek": map[string]any{"local": map[string]any{"key_file": w.DB.KEKFile(w.tb)}}},
	}
	b, err := yaml.Marshal(doc)
	if err != nil {
		w.tb.Fatal(err)
	}
	w.configFile = filepath.Join(w.dir, "config.yaml")
	if err := os.WriteFile(w.configFile, b, 0o600); err != nil {
		w.tb.Fatal(err)
	}
	return w.configFile
}

// Env returns the environment of a command run against the World: the installation's, then extra.
func (w *World) Env(extra ...string) []string {
	return append(append([]string(nil), w.Inst.Env...), extra...)
}

// Command runs the binary to completion against the World with Env(extra...) and returns what the command
// printed; its outputs are scanned by the canaries of the World. It does not fail on a non-zero exit.
func (w *World) Command(extra []string, args ...string) (code int, stdout, stderr string) {
	w.tb.Helper()
	return w.Inst.Bin.Run(w.tb, w.Env(extra...), args...)
}

// PinEnv is the environment that pins a process to a tenant: the value of tenancy.pinned_tenant and a cell
// name.
func PinEnv(tenantID, cellName string) []string {
	var env []string
	if tenantID != "" {
		env = append(env, "PANDOKOS_TENANCY_PINNED_TENANT="+tenantID)
	}
	if cellName != "" {
		env = append(env, "PANDOKOS_TENANCY_CELL_NAME="+strings.ToLower(cellName))
	}
	return env
}

// TryAdmin is Admin for a caller that is not the test's goroutine, such as an edge: it returns nil, and does
// not fail the test, when no process has the admin role.
func (w *World) TryAdmin() *instance.Process {
	if ps := w.with("admin"); len(ps) > 0 {
		return ps[0]
	}
	return nil
}
