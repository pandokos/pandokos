package cells

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/topology"
)

// organizationOf is the ID of the organization of the tenant, read from the cell that holds it.
func organizationOf(t *testing.T, w *topology.World, tn *topology.Tenant) string {
	t.Helper()
	var id string
	w.DB.QueryRow(t, `SELECT organization_id::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, &id, tn.ID)
	return id
}

// organizationMove runs the commands of the move of an organization, each as the built binary with its world's
// configuration; the destination's commands are given the pin of its cell. It returns the bundle and every output.
type organizationMove struct {
	t        *testing.T
	from, to *topology.World
	pin      []string
	bundle   string
	digest   string // of the manifest, as the last export or rewrap printed it
	receipt  string // of the receipt, as the import printed it
	outputs  [][]byte
}

func newOrganizationMove(t *testing.T, from, to *topology.World, pin []string) *organizationMove {
	return &organizationMove{t: t, from: from, to: to, pin: pin, bundle: filepath.Join(t.TempDir(), "bundle")}
}

func (m *organizationMove) user(w *topology.World) (user, passwordFile string) {
	m.t.Helper()
	user, passwordFile = dbtest.TransferUser(m.t, w.DB)
	w.Inst.Canaries.Add(fixture.ReadTrim(passwordFile))
	return user, passwordFile
}

// run runs a subcommand of organization-move at the world and returns its exit code and outputs.
func (m *organizationMove) run(w *topology.World, extra []string, args ...string) (int, string, string) {
	m.t.Helper()
	code, out, errs := w.Command(extra, append([]string{"organization-move"}, args...)...)
	m.outputs = append(m.outputs, []byte(out), []byte(errs))
	return code, out, errs
}

func (m *organizationMove) must(w *topology.World, extra []string, args ...string) string {
	m.t.Helper()
	code, out, errs := m.run(w, extra, args...)
	if code != 0 {
		m.t.Fatalf("pandokos organization-move %s: exit %d\nstdout: %s\nstderr: %s", args[0], code, out, errs)
	}
	return out
}

func (m *organizationMove) export(orgID string) string {
	user, pw := m.user(m.from)
	out := m.must(m.from, nil, "export", "--config", m.from.ConfigFile(), "--user", user, "--password-file", pw, "--organization", orgID, "--out", m.bundle, "-o", "json")
	m.digest = PrintedDigest(m.t, out)
	return out
}

func (m *organizationMove) rewrap() string {
	out := m.must(m.to, nil, "rewrap", "--from-config", m.from.ConfigFile(), "--config", m.to.ConfigFile(), "--bundle", m.bundle, "--manifest-sha256", m.digest)
	m.digest = PrintedDigest(m.t, out)
	return out
}

func (m *organizationMove) importIn() (int, string, string) {
	user, pw := m.user(m.to)
	code, out, errs := m.run(m.to, m.pin, "import", "--config", m.to.ConfigFile(), "--user", user, "--password-file", pw, "--bundle", m.bundle, "--manifest-sha256", m.digest)
	if code == 0 {
		m.receipt = PrintedReceipt(m.t, out)
	}
	return code, out, errs
}

func (m *organizationMove) release(name string) string {
	user, pw := m.user(m.from)
	return m.must(m.from, nil, "release", "--config", m.from.ConfigFile(), "--user", user, "--password-file", pw, "--bundle", m.bundle, "--receipt-sha256", m.receipt, "--confirm", name, "-o", "json")
}

// suspend stops the organization and its tenants at the cell, as the guide says.
func suspendOrganization(w *topology.World, org *topology.Tenant, tenants ...*topology.Tenant) {
	for _, tn := range tenants {
		w.CLI(w.Inst.PlatformKey, "tenant", "suspend", "--reason", "move", tn.ID)
	}
	w.CLI(w.Inst.PlatformKey, "organization", "suspend", "--reason", "move", org.Organization)
}

func resumeOrganization(w *topology.World, org *topology.Tenant, tenants ...*topology.Tenant) {
	w.CLI(w.Inst.PlatformKey, "organization", "reactivate", "--reason", "move", org.Organization)
	for _, tn := range tenants {
		w.CLI(w.Inst.PlatformKey, "tenant", "reactivate", "--reason", "move", tn.ID)
	}
}

// TestOrganizationMoveCommand is T-1608: organization-move end to end on two cells, the destination pinned to the
// organization, the reports in JSON with the organization and its tenants; tenant-move exits 2 with the pointer.
func TestOrganizationMoveCommand(t *testing.T) {
	p := NewPair(t)
	p.Pool.DB.CompleteUpgrade(t)
	p.Silo.DB.CompleteUpgrade(t)
	alpha := p.Pool.AddTenant("alpha")
	beta := p.Pool.AddTenantIn(alpha, "beta")
	p.accept(alpha, beta)
	orgID := organizationOf(t, p.Pool, alpha)
	pin := topology.OrganizationPinEnv(orgID, "silo")

	code, out, errs := p.Pool.Command(nil, "tenant-move", "export", "--tenant", alpha.ID)
	if code != 2 || !strings.Contains(errs, "tenant-move was replaced by organization-move: a tenant moves with its organization") || out != "" {
		t.Errorf("tenant-move: exit %d, stdout %q, stderr %q, want 2 and the pointer on the standard error", code, out, errs)
	}
	if code, _, _ := p.Pool.Command(nil, "tenant-move"); code != 2 {
		t.Errorf("tenant-move with no argument: exit %d, want 2", code)
	}

	suspendOrganization(p.Pool, alpha, alpha, beta)
	waitLedger()
	p.shareCatalogue(false)
	m := newOrganizationMove(t, p.Pool, p.Silo, pin)
	for name, args := range map[string][]string{
		"no organization": {"export", "--config", p.Pool.ConfigFile(), "--out", m.bundle},
		"not an ID":       {"export", "--config", p.Pool.ConfigFile(), "--organization", "alpha", "--out", m.bundle},
		"unknown":         {"teleport"},
		"no subcommand":   {},
	} {
		if code, _, _ := m.run(p.Pool, nil, args...); code != 2 {
			t.Errorf("%s: exit %d, want 2", name, code)
		}
	}

	var export struct {
		Organization map[string]any   `json:"organization"`
		Tenants      []map[string]any `json:"tenants"`
	}
	if err := json.Unmarshal([]byte(m.export(orgID)), &export); err != nil || export.Organization == nil || len(export.Tenants) != 2 {
		t.Fatalf("the report of the export: %+v %v, want the organization and its two tenants", export, err)
	}
	m.rewrap()
	if code, out, errs := m.importIn(); code != 0 {
		t.Fatalf("import into the cell pinned to the organization: exit %d\n%s%s", code, out, errs)
	}
	verifyUser, verifyPW := m.user(p.Silo)
	if code, out, errs := m.run(p.Silo, m.pin, "verify", "--config", p.Silo.ConfigFile(), "--user", verifyUser, "--password-file", verifyPW, "--bundle", m.bundle); code != 0 {
		t.Errorf("verify: exit %d\n%s%s", code, out, errs)
	}
	var released struct {
		Organization map[string]any   `json:"organization"`
		Tenants      []map[string]any `json:"tenants"`
	}
	if err := json.Unmarshal([]byte(m.release(alpha.Organization)), &released); err != nil || released.Organization == nil || len(released.Tenants) != 2 {
		t.Errorf("the report of the release: %+v %v", released, err)
	}
	if n := p.Pool.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization WHERE id = $1::uuid`, orgID); n != 0 {
		t.Error("the pool still holds the organization")
	}
	if n := p.Silo.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization_tenant WHERE organization_id = $1::uuid`, orgID); n != 2 {
		t.Errorf("the silo holds %d tenants of the organization, want 2", n)
	}
	for _, o := range m.outputs {
		for _, canary := range []string{alpha.Key, beta.Key, alpha.Credential, beta.Credential} {
			if strings.Contains(string(o), canary) {
				t.Error("an output of a command holds a key or a credential")
			}
		}
	}
}

// TestOrganizationMovesBetweenCells is T-1644 (R5): a cell pinned to an organization refuses another one; an
// organization moves between cells with its tenants and is served at the destination only.
func TestOrganizationMovesBetweenCells(t *testing.T) {
	p := NewPair(t)
	p.Pool.DB.CompleteUpgrade(t)
	p.Silo.DB.CompleteUpgrade(t)
	alpha := p.Pool.AddTenant("alpha")
	beta := p.Pool.AddTenantIn(alpha, "beta")
	gamma := p.Pool.AddTenant("gamma")
	p.accept(alpha, beta, gamma)
	orgID := organizationOf(t, p.Pool, alpha)
	pin := topology.OrganizationPinEnv(orgID, "silo")
	p.StartSilo(organization.ID{}, append(jobEnv, pin...)...)
	p.SetRoute("old.test", p.Pool)
	for _, tn := range []*topology.Tenant{alpha, beta} {
		if code, body := chat(t, p, PoolHost, tn.Key); code != http.StatusOK {
			t.Fatalf("%s before the move: status %d\n%s", tn.Name, code, body)
		}
	}

	suspendOrganization(p.Pool, alpha, alpha, beta)
	suspendOrganization(p.Pool, gamma, gamma)
	waitLedger()
	p.shareCatalogue(false)

	// Another organization does not enter the cell pinned to this one.
	other := newOrganizationMove(t, p.Pool, p.Silo, pin)
	other.export(organizationOf(t, p.Pool, gamma))
	other.rewrap()
	if code, out, errs := other.importIn(); code != 3 || !strings.Contains(errs+out, "pinned") {
		t.Errorf("the import of another organization into the pinned cell: exit %d\n%s%s, want 3 and a reason about the pin", code, out, errs)
	}
	if n := p.Silo.DB.Count(t, `SELECT count(*)::int FROM pandokos.tenant WHERE id = $1::uuid`, gamma.ID); n != 0 {
		t.Error("the pinned cell holds a tenant of another organization")
	}

	m := newOrganizationMove(t, p.Pool, p.Silo, pin)
	m.export(orgID)
	m.rewrap()
	if code, out, errs := m.importIn(); code != 0 {
		t.Fatalf("import: exit %d\n%s%s", code, out, errs)
	}
	m.release(alpha.Organization)
	resumeOrganization(p.Silo, alpha, alpha, beta)
	p.SetRoute(PoolHost, p.Silo)

	for _, tn := range []*topology.Tenant{alpha, beta} {
		if code, body := chat(t, p, PoolHost, tn.Key); code != http.StatusOK {
			t.Errorf("%s at the destination: status %d\n%s", tn.Name, code, body)
		}
		if code, _ := chat(t, p, "old.test", tn.Key); code != http.StatusUnauthorized {
			t.Errorf("%s at the source after the release: status %d, want 401", tn.Name, code)
		}
		if n := p.Pool.DB.Count(t, `SELECT count(*)::int FROM pandokos.tenant WHERE id = $1::uuid`, tn.ID); n != 0 {
			t.Errorf("the source still holds %s", tn.Name)
		}
	}
	// The organization's own administration is served at the destination, and the pool does not know it.
	if code, b := api(t, p, PoolHost, http.MethodGet, "/v1/organizations/"+orgID+"/token-issuers", secret(alpha.OrgKey), nil); code != http.StatusOK {
		t.Errorf("the organization's key at the destination: status %d, want 200 %s", code, b)
	}
	if code, _ := api(t, p, "old.test", http.MethodGet, "/v1/organizations/"+orgID+"/token-issuers", secret(alpha.OrgKey), nil); code != http.StatusUnauthorized && code != http.StatusNotFound {
		t.Errorf("the organization's key at the source: status %d, want 401 or 404", code)
	}
	// The pinned process itself creates a tenant of the organization: it is served at once, with no restart.
	code, created := api(t, p, PoolHost, http.MethodPost, "/v1/organizations/"+orgID+"/tenants", secret(alpha.OrgKey), map[string]any{"name": "created-after-the-move"})
	if code != http.StatusCreated {
		t.Fatalf("the pinned cell creates a tenant of its organization: status %d %s", code, created)
	}
	var made struct {
		Tenant   struct{ ID string }     `json:"tenant"`
		AdminKey struct{ Secret string } `json:"admin_key"`
	}
	if err := json.Unmarshal(created, &made); err != nil {
		t.Fatal(err)
	}
	if code, b := api(t, p, PoolHost, http.MethodGet, "/v1/tenants/"+made.Tenant.ID+"/credentials", made.AdminKey.Secret, nil); code != http.StatusOK {
		t.Errorf("the tenant created in the pinned cell, through its own key: status %d %s, want 200", code, b)
	}
	// The cell that is not pinned (the pool) still serves another organization.
	resumeOrganization(p.Pool, gamma, gamma)
	if code, body := chat(t, p, "old.test", gamma.Key); code != http.StatusOK {
		t.Errorf("gamma at the pool: status %d\n%s", code, body)
	}
}
