//go:build sprint134

package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/topology"
)

func orgPinEnv(id organization.ID) []string { return topology.OrganizationPinEnv(id.String(), "silo") }

// TestOrganizationPinnedStart is T-1591: a cell pinned to an organization starts when the database holds that
// organization and its tenants only, and every role exits 1 with the line when it holds another organization or a
// tenant outside it, in any state; the tier says silo with the organization and, with no pin, pool.
func TestOrganizationPinnedStart(t *testing.T) {
	t.Parallel()
	roles := []string{"gateway", "admin", "worker", "gateway,admin,worker"}

	t.Run("it starts with the organization and its tenants, and says its tier", func(t *testing.T) {
		w := topology.New(t)
		org := w.DB.NewOrganization(t)
		w.DB.SeedOrganizationTenant(t, org, "pinned-one")
		w.DB.SeedOrganizationTenant(t, org, "pinned-two")
		for _, r := range roles {
			if r == "gateway" {
				wk := w.Start("worker", orgPinEnv(org)...)
				defer w.Stop(wk)
			}
			p := w.Start(r, orgPinEnv(org)...)
			tier := lines("cell tier", p.Stdout.String())
			if len(tier) != 1 || tier[0]["tier"] != "silo" || tier[0]["cell"] != "silo" {
				t.Errorf("%s: the line cell tier: %v", r, tier)
			}
			if code := w.Stop(p); code != 0 {
				t.Errorf("%s: exit %d after a normal stop", r, code)
			}
		}
	})

	t.Run("a pool cell says tier pool", func(t *testing.T) {
		w := topology.New(t)
		org := w.DB.NewOrganization(t)
		w.DB.SeedOrganizationTenant(t, org, "one")
		w.DB.NewOrganization(t)
		p := w.Start("gateway,admin,worker")
		if tier := lines("cell tier", p.Stdout.String()); len(tier) != 1 || tier[0]["tier"] != "pool" {
			t.Errorf("the line cell tier: %v", tier)
		}
		w.Stop(p)
	})

	outside := map[string]func(t *testing.T, w *topology.World, org organization.ID){
		"another organization, active": func(t *testing.T, w *topology.World, _ organization.ID) { w.DB.NewOrganization(t) },
		"another organization, suspended": func(t *testing.T, w *topology.World, _ organization.ID) {
			other := w.DB.NewOrganization(t)
			w.DB.SuperExecReplica(t, "suspend", "UPDATE pandokos.organization SET state = 'suspended' WHERE id = $1::uuid", other.String())
		},
		"another organization, deleted": func(t *testing.T, w *topology.World, _ organization.ID) {
			other := w.DB.NewOrganization(t)
			w.DB.SuperExecReplica(t, "delete", "UPDATE pandokos.organization SET state = 'deleted' WHERE id = $1::uuid", other.String())
		},
		"a tenant of another organization": func(t *testing.T, w *topology.World, _ organization.ID) {
			w.DB.SeedOrganizationTenant(t, w.DB.NewOrganization(t), "elsewhere")
		},
		"a tenant with no organization": func(t *testing.T, w *topology.World, _ organization.ID) { w.DB.SeedTenant(t, "unlinked") },
		"a tenant of the organization's own that is closed with kept records beside a stranger": func(t *testing.T, w *topology.World, org organization.ID) {
			id := w.DB.SeedOrganizationTenant(t, org, "closed-own")
			w.DB.CompleteDeletion(t, id)
			stranger := w.DB.SeedTenant(t, "stranger")
			w.DB.CompleteDeletion(t, stranger)
		},
	}
	for name, bring := range outside {
		t.Run(name, func(t *testing.T) {
			w := topology.New(t)
			org := w.DB.NewOrganization(t)
			w.DB.SeedOrganizationTenant(t, org, "pinned")
			bring(t, w, org)
			for _, r := range roles {
				got := w.StartRefused(r, orgPinEnv(org)...)
				if !got.Exited || got.Code != 1 {
					t.Errorf("%s: exited %v with %d, want exit 1\n%s%s", r, got.Exited, got.Code, got.Stdout, got.Stderr)
					continue
				}
				ls := lines(pinnedLine, got.Stdout, got.Stderr)
				if len(ls) != 1 || ls[0]["level"] != "ERROR" {
					t.Errorf("%s: the line %q: %v", r, pinnedLine, ls)
				}
				if l := lines("listening", got.Stdout, got.Stderr); len(l) != 0 {
					t.Errorf("%s: a listener was opened before the refusal", r)
				}
				if strings.Contains(got.Stdout+got.Stderr, "elsewhere") || strings.Contains(got.Stdout+got.Stderr, "unlinked") {
					t.Errorf("%s: the output names what is outside the pin", r)
				}
			}
		})
	}

	t.Run("one found while running fails readiness cell and sets M77", func(t *testing.T) {
		w := topology.New(t)
		org := w.DB.NewOrganization(t)
		w.DB.SeedOrganizationTenant(t, org, "pinned")
		const token = "pin-scrape-token-org-5b7e0c9a41d3f862"
		tokenPath := testutil.WriteSecret(t, "scrape-token-orgpin", token)
		p := w.Start("gateway,admin,worker", append(orgPinEnv(org), topology.CellCheckIntervalEnv+"=1s", "PANDOKOS_LISTENERS_HEALTH_METRICS_TOKEN_FILE="+tokenPath)...)
		ready := func(want int) func() bool {
			return func() bool {
				for _, addr := range []string{p.Inference, p.Admin, p.Health} {
					resp, err := http.Get("http://" + addr + "/readyz")
					if err != nil {
						return false
					}
					resp.Body.Close()
					if resp.StatusCode != want {
						return false
					}
				}
				return true
			}
		}
		if !ready(200)() {
			t.Fatal("the cell is not ready before the import")
		}
		other := w.DB.NewOrganization(t)
		testutil.Eventually(t, 15*time.Second, "every listener turns not ready", ready(503))
		if v, ok := sample(scrape(t, p, token), "pandokos_cell_other_tenants"); !ok || v != 1 {
			t.Errorf("M77 with one other organization: %v (present %v), want 1", v, ok)
		}
		w.DB.SuperExecReplica(t, "the organization leaves", "DELETE FROM pandokos.organization WHERE id = $1::uuid", other.String())
		testutil.Eventually(t, 15*time.Second, "every listener is ready again", ready(200))
		w.Stop(p)
	})
}

// TestPinnedTenantResolves is T-1592: tenancy.pinned_tenant is resolved to the organization of the tenant, serves a
// second tenant the organization creates, writes the deprecation line once per start and in config check; a tenant
// that has no organization serves nothing else and says so.
func TestPinnedTenantResolves(t *testing.T) {
	t.Parallel()
	const deprecation = "tenancy.pinned_tenant is deprecated"

	t.Run("resolved", func(t *testing.T) {
		w := topology.New(t)
		org := w.DB.NewOrganization(t)
		a := w.DB.SeedOrganizationTenant(t, org, "pinned")
		p := w.Start("gateway,admin,worker", append(pinEnv(a), topology.CellCheckIntervalEnv+"=1s")...)
		if l := lines("cell tier", p.Stdout.String()); len(l) != 1 || l[0]["tier"] != "silo" {
			t.Errorf("the line cell tier: %v", l)
		}
		out := p.Stdout.String() + p.Stderr.String()
		if n := strings.Count(out, deprecation); n != 1 {
			t.Errorf("the deprecation line was written %d times at start, want once\n%s", n, out)
		}
		if !strings.Contains(out, org.String()) {
			t.Errorf("the line does not name the organization the tenant resolved to")
		}
		// A second tenant the organization creates is served: it is not "other" for the cell.
		w.DB.SeedOrganizationTenant(t, org, "created-later")
		time.Sleep(3 * time.Second)
		if resp, err := http.Get("http://" + p.Health + "/readyz"); err != nil || resp.StatusCode != 200 {
			t.Errorf("readiness with a second tenant of the organization: %v", err)
		}
		w.Stop(p)
		code, out2, errs := w.Command(pinEnv(a), "config", "check", "--config", w.ConfigFile())
		if code != 0 || !strings.Contains(out2+errs, deprecation) || !strings.Contains(out2, "tier: silo (cell silo,") {
			t.Errorf("config check: exit %d, want 0 and the deprecation line and the tier\n%s%s", code, out2, errs)
		}
	})

	t.Run("unresolved: no organization", func(t *testing.T) {
		w := topology.New(t)
		loose := w.DB.SeedTenant(t, "no-organization")
		p := w.Start("gateway,admin,worker", append(pinEnv(loose), topology.CellCheckIntervalEnv+"=1s")...)
		out := p.Stdout.String() + p.Stderr.String()
		if !strings.Contains(out, "pinned tenant has no organization in this database") {
			t.Errorf("the start does not say that the tenant has no organization\n%s", out)
		}
		w.DB.SeedTenant(t, "another")
		testutil.Eventually(t, 15*time.Second, "another tenant is still refused: it behaves as v0.4", func() bool {
			resp, err := http.Get("http://" + p.Health + "/readyz")
			if err != nil {
				return false
			}
			resp.Body.Close()
			return resp.StatusCode == 503
		})
		w.Stop(p)
	})

	t.Run("a pin on a tenant that is not here", func(t *testing.T) {
		w := topology.New(t)
		missing := tenant.ID{0x01, 0x94, 0xd3, 0xc6, 0x9a, 0x52, 0x7c, 0x3e, 0x8f, 0x4b, 0x2d, 0x9a, 0x5c, 0x1e, 0x7b, 0x60}
		w.DB.SeedTenant(t, "somebody")
		got := w.StartRefused("gateway,admin,worker", pinEnv(missing)...)
		if !got.Exited || got.Code != 1 {
			t.Errorf("a pinned tenant that does not exist beside another: exit %d, want 1", got.Code)
		}
		if !strings.Contains(got.Stdout+got.Stderr, "pinned tenant has no organization in this database") {
			t.Errorf("the start does not say it\n%s%s", got.Stdout, got.Stderr)
		}
	})
}
