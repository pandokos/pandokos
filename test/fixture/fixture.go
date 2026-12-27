// Package fixture holds what the suites that run the built binary against one installation share: the
// tenant a test works with and the commands that make it (a tenant, its administrator, a provider
// credential, an inference service account and key, a limit rule), and a few readers of command output and
// logs. test/replicas (sprint 8.1) and test/topology (sprint 8.2) both use it; it was part of test/replicas.
//
// No build tag. It is a helper for tests under test/ only.
package fixture

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

var (
	reID    = regexp.MustCompile(`(?m)^id: ([0-9a-f-]{36})$`)
	reKeyID = regexp.MustCompile(`(?m)^(?:key )?id: (t[a-z2-7]{16})$`)
)

// Tenant is a tenant of a test installation: its administrator's key file, an inference service account and
// key, and the provider credential (a canary) the fake provider accepts.
type Tenant struct {
	Name, ID, Admin, SA, Key, KeyID, CredentialID, Credential string
	UUID                                                      tenant.ID
	// Organization and OrgKey are the organization of the tenant and the key file of its administrator (empty for an
	// installation whose platform makes the tenant).
	Organization, OrgKey string
}

// Tenants makes tenants of one installation, through the command line of its binary.
type Tenants struct {
	TB testing.TB
	// CLI runs a command of the line against a process of the installation with the key file and fails the
	// test on a non-zero exit; it returns the standard output.
	CLI func(keyFile string, args ...string) string
	// PlatformKey is the key file of the installation's first platform key (read when a tenant is made).
	PlatformKey func() string
	Canaries    *instance.Canaries
	Provider    *fakeprovider.Server
	// Prefix starts the name of every tenant ("replicas-" gives replicas-a).
	Prefix string
	// PlatformCreates is set for an installation of a release that has no organization (v0.4): its platform makes
	// the tenant. Every other installation has the organization make it (sprint 13.1).
	PlatformCreates bool

	creds []string
}

// Add creates a tenant with its administrator, a credential, an inference service account and a key.
func (ts *Tenants) Add(name string) *Tenant {
	tb := ts.TB
	tb.Helper()
	t := &Tenant{Name: ts.Prefix + name, Credential: "synthetic-" + ts.Prefix + "credential-" + name + "-8d1b63a7"}
	t.Admin = filepath.Join(tb.TempDir(), name+".key")
	if ts.PlatformCreates {
		t.ID = IDOf(tb, ts.CLI(ts.PlatformKey(), "tenant", "create", "--admin-key-out", t.Admin, t.Name))
	} else {
		orgKey := filepath.Join(tb.TempDir(), name+"-organization.key")
		ts.CLI(ts.PlatformKey(), "organization", "create", "--max-tenants", "10", "--administrator-key-out", orgKey, ts.Prefix+"org-"+name)
		t.Organization, t.OrgKey = ts.Prefix+"org-"+name, orgKey
		t.ID = IDOf(tb, ts.CLI(orgKey, "tenant", "create", "--organization", t.Organization, "--admin-key-out", t.Admin, t.Name))
	}
	return ts.equip(t, name)
}

// AddIn creates a second tenant in the organization of first, with the same administrator's key file, and equips it as
// Add does (sprint 13.4: an organization of several tenants).
func (ts *Tenants) AddIn(first *Tenant, name string) *Tenant {
	tb := ts.TB
	tb.Helper()
	t := &Tenant{Name: ts.Prefix + name, Credential: "synthetic-" + ts.Prefix + "credential-" + name + "-8d1b63a7", Organization: first.Organization, OrgKey: first.OrgKey}
	t.Admin = filepath.Join(tb.TempDir(), name+".key")
	t.ID = IDOf(tb, ts.CLI(t.OrgKey, "tenant", "create", "--organization", t.Organization, "--admin-key-out", t.Admin, t.Name))
	return ts.equip(t, name)
}

// equip gives the tenant a credential, an inference service account and a key.
func (ts *Tenants) equip(t *Tenant, name string) *Tenant {
	tb := ts.TB
	tb.Helper()
	var err error
	if t.UUID, err = tenant.ParseID(t.ID); err != nil {
		tb.Fatal(err)
	}
	ts.Canaries.Add(t.Credential)
	ts.Canaries.Add(ReadTrim(t.Admin))
	secret := testutil.WriteSecret(tb, "provider-secret-"+name, t.Credential)
	t.CredentialID = IDOf(tb, ts.CLI(t.Admin, "credential", "create", "--tenant", t.ID, "--provider", "openai", "--secret-file", secret, "main"))
	t.SA = IDOf(tb, ts.CLI(t.Admin, "service-account", "create", "--tenant", t.ID, "--role", "inference", "workload"))
	keyFile := filepath.Join(tb.TempDir(), name+".inference.key")
	t.KeyID = KeyIDOf(tb, ts.CLI(t.Admin, "key", "create", "--tenant", t.ID, "--service-account", t.SA, "--key-out", keyFile))
	t.Key = ReadTrim(keyFile)
	ts.Canaries.Add(t.Key)
	ts.creds = append(ts.creds, t.Credential)
	ts.Provider.Accept(ts.creds...) // Accept replaces the set: every credential of the installation is given again
	return t
}

// ReenterCredential replaces the secret of the tenant's credential with the same value, as a tenant does after the
// provider got another address: the credential is then for the address of now.
func (ts *Tenants) ReenterCredential(t *Tenant) {
	ts.TB.Helper()
	ts.CLI(t.Admin, "credential", "replace", "--tenant", t.ID, "--secret-file", testutil.WriteSecret(ts.TB, "provider-secret-again", t.Credential), t.CredentialID)
}

// SetLimit makes a limit rule of the tenant (metric as the API names it) and returns its ID.
func (ts *Tenants) SetLimit(t *Tenant, metric string, value int) string {
	ts.TB.Helper()
	return IDOf(ts.TB, ts.CLI(t.Admin, "limit", "create", "--tenant", t.ID, "--metric", metric, "--limit", fmt.Sprint(value)))
}

// IDOf returns the "id:" of the output of a create command.
func IDOf(tb testing.TB, out string) string {
	tb.Helper()
	m := reID.FindStringSubmatch(out)
	if m == nil {
		tb.Fatalf("no ID in:\n%s", out)
	}
	return m[1]
}

// KeyIDOf returns the key ID of the output of "key create".
func KeyIDOf(tb testing.TB, out string) string {
	tb.Helper()
	m := reKeyID.FindStringSubmatch(out)
	if m == nil {
		tb.Fatalf("no key ID in:\n%s", out)
	}
	return m[1]
}

// ReadTrim returns the content of the file without surrounding space, or "" when it cannot be read.
func ReadTrim(path string) string {
	if path == "" {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// SumField adds the integers that follow "field": in a JSON output.
func SumField(out, field string) int {
	n := 0
	for _, m := range regexp.MustCompile(`"`+field+`":\s*(\d+)`).FindAllStringSubmatch(out, -1) {
		k, err := strconv.Atoi(m[1])
		if err != nil {
			continue // \d+ that does not fit an int: not a count of this process
		}
		n += k
	}
	return n
}

// CompleteLines returns the JSON log lines of out whose message is msg.
func CompleteLines(out, msg string) []map[string]any {
	var lines []map[string]any
	for _, l := range strings.Split(out, "\n") {
		if !strings.Contains(l, `"msg":"`+msg+`"`) {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err == nil && m["msg"] == msg {
			lines = append(lines, m)
		}
	}
	return lines
}

// LogReference returns the messages of the log reference (docs/reference/logs.md: a level-3 heading per
// message).
func LogReference(tb testing.TB) map[string]bool {
	tb.Helper()
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(tb), "docs", "reference", "logs.md"))
	if err != nil {
		tb.Fatalf("the log reference: %v", err)
	}
	out := map[string]bool{}
	for _, m := range regexp.MustCompile("(?m)^### `(.+)`$").FindAllStringSubmatch(string(b), -1) {
		out[m[1]] = true
	}
	if len(out) < 50 {
		tb.Fatalf("the log reference lists %d messages", len(out))
	}
	return out
}
