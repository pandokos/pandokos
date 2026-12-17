package topology

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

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

// OrganizationPinEnv is the environment that pins a process to an organization: the value of
// tenancy.pinned_organization and a cell name.
func OrganizationPinEnv(organizationID, cellName string) []string {
	var env []string
	if organizationID != "" {
		env = append(env, "PANDOKOS_TENANCY_PINNED_ORGANIZATION="+organizationID)
	}
	if cellName != "" {
		env = append(env, "PANDOKOS_TENANCY_CELL_NAME="+strings.ToLower(cellName))
	}
	return env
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

// CellCheckIntervalEnv is the test-only variable that shortens the interval of the job cell-pin-check (60 s
// in production), as PANDOKOS_TEST_REFRESH_DELAY shortens the first price refresh: "1s".
const CellCheckIntervalEnv = "PANDOKOS_TEST_CELL_CHECK_INTERVAL"

// Refused is the outcome of a process that was started and was expected to refuse: its exit code and what it
// wrote.
type Refused struct {
	Code           int
	Stdout, Stderr string
	Exited         bool // false: the process was still running after the wait and was killed
}

// StartRefused starts a process with the roles and the extra environment that is expected to exit by itself
// (a refusal at start-up) and waits up to 30 s for it; a process that is still running is killed and
// reported with Exited false, so that a test of a refusal never hangs when the refusal is not built.
func (w *World) StartRefused(roles string, extra ...string) Refused {
	w.tb.Helper()
	set := parseRoles(w.tb, roles)
	p := w.Inst.Bin.WithCanaries(w.Inst.Canaries).Serve(w.tb, w.env(set, append(CommonEnv(), extra...)), "--role", roles)
	select {
	case <-p.Exited():
		return Refused{Code: p.Code(), Stdout: p.Stdout.String(), Stderr: p.Stderr.String(), Exited: true}
	case <-time.After(30 * time.Second):
		p.Kill(w.tb)
		return Refused{Code: p.Code(), Stdout: p.Stdout.String(), Stderr: p.Stderr.String()}
	}
}
