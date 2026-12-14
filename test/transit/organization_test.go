//go:build transit

package transit

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	tenantpkg "github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/dbtest"
)

// orgCell is a migrated database whose installation key is a transit key of the target.
type orgCell struct {
	t             *testing.T
	target        Target
	d             *dbtest.Database
	admin, worker *store.DB
	gw            *store.DB
	opts          Options
	kr            *vault.Keyring
}

func (c *orgCell) use(p vault.KeyProvider) {
	c.t.Helper()
	kr, err := vault.NewKeyring(vault.KeyringOptions{DB: c.admin, Provider: p})
	if err != nil {
		c.t.Fatal(err)
	}
	c.kr = kr
}

type orgSecret struct {
	tid     tenantpkg.ID
	id      string
	version int32
	sealed  []byte
	want    string
}

func (c *orgCell) seal(tid tenantpkg.ID, id, plain string) orgSecret {
	c.t.Helper()
	d, err := vault.NewDomain("llm-gateway", "provider-credentials")
	if err != nil {
		c.t.Fatal(err)
	}
	s, err := vault.NewSealer(c.kr, d)
	if err != nil {
		c.t.Fatal(err)
	}
	var sealed vault.Sealed
	err = c.admin.WithTenant(ctx(c.t), tid, func(cx context.Context, tx store.Tx) error {
		var err error
		sealed, err = s.Seal(cx, tx, tid, id, secret.New(plain))
		return err
	})
	if err != nil {
		c.t.Fatalf("seal: %v", err)
	}
	return orgSecret{tid: tid, id: id, version: sealed.KeyVersion, sealed: sealed.Secret, want: plain}
}

// requireOpen opens the secret through a new unsealer on the current keyring.
func (c *orgCell) requireOpen(s orgSecret, step string) {
	c.t.Helper()
	d, err := vault.NewDomain("llm-gateway", "provider-credentials")
	if err != nil {
		c.t.Fatal(err)
	}
	u, err := vault.NewUnsealer(vault.UnsealerOptions{Domain: d, DB: c.gw, Keyring: c.kr, Logger: slog.New(slog.DiscardHandler), DataKeyTTL: time.Minute})
	if err != nil {
		c.t.Fatal(err)
	}
	got, err := u.Unseal(ctx(c.t), s.tid, s.id, s.version, s.sealed)
	if err != nil || got.Reveal() != s.want {
		c.t.Fatalf("the secret does not open %s: %v", step, err)
	}
}

func (c *orgCell) pass() {
	c.t.Helper()
	if err := (&vault.Rewrapper{DB: c.worker, Keyring: c.kr}).Pass(ctx(c.t)); err != nil {
		c.t.Fatalf("the rewrap: %v", err)
	}
}

func (c *orgCell) formOf(tid tenantpkg.ID) int {
	c.t.Helper()
	var f int
	if err := c.d.Super(c.t).QueryRow(ctx(c.t), `SELECT get_byte(wrapped_key, 0) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, tid.String()).Scan(&f); err != nil {
		c.t.Fatal(err)
	}
	return f
}

// T-1435 is T-1427, T-1430 and T-1431 with the transit provider: the form after completion, the rotation of an
// organization key and the rotation of the installation key, secrets opening throughout.
func TestOrganizationKeysWithTransit(t *testing.T) {
	target := newDoubleTarget(t)
	d := dbtest.NewMigrated(t)
	if _, err := d.Super(t).Exec(ctx(t), `DELETE FROM pandokos.kek_version`); err != nil {
		t.Fatal(err)
	}
	c := &orgCell{t: t, target: target, d: d, admin: d.Open(t, store.RoleAdmin), worker: d.Open(t, store.RoleWorker), gw: d.Open(t, store.RoleGateway)}
	mount, key := NewKey(t, target)
	c.opts = Options{Mount: mount, Key: key, Token: PolicyToken(t, target, mount, key, "")}
	p1 := Started(t, target, &c.opts)
	if _, _, err := vault.Activate(ctx(t), c.admin, c.worker, p1); err != nil {
		t.Fatalf("activate: %v", err)
	}
	c.use(p1)

	org := d.NewOrganization(t)
	tid := d.SeedOrganizationTenant(t, org, "transit")
	before := c.seal(tid, "0192f0f0-3333-7000-8000-000000000001", "synthetic-before-completion")
	if got := c.formOf(tid); got != 0x02 {
		t.Fatalf("the form before completion is %#x, want 0x02", got)
	}
	c.requireOpen(before, "before completion")

	d.CompleteUpgrade(t)
	c.pass()
	if got := c.formOf(tid); got != 0x03 {
		t.Fatalf("the form after completion is %#x, want 0x03", got)
	}
	c.requireOpen(before, "after completion")
	after := c.seal(tid, "0192f0f0-3333-7000-8000-000000000002", "synthetic-after-completion")
	c.requireOpen(after, "sealed after completion")

	// The organization key.
	err := c.admin.Platform(ctx(t), func(cx context.Context, tx store.Tx) error {
		if _, err := queries.New(tx).SetOrganizationKEKState(cx, queries.SetOrganizationKEKStateParams{State: "retiring", OrganizationID: org.String(), Version: 1}); err != nil {
			return err
		}
		_, err := c.kr.CreateOrganizationKey(cx, tx, org)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	c.kr.Invalidate(org)
	c.requireOpen(before, "while the organization key retires")
	c.pass()
	c.kr.Invalidate(org)
	c.requireOpen(before, "after the rotation of the organization key")
	c.requireOpen(after, "after the rotation of the organization key")

	// The installation key.
	target.Admin(t, "POST", mount+"/keys/"+key+"/rotate", nil)
	p2 := Started(t, target, &c.opts)
	r, err := vault.NewRouter(p2) // version 1 is the same key of the service
	if err != nil {
		t.Fatal(err)
	}
	if _, res, err := vault.Activate(ctx(t), c.admin, c.worker, r); err != nil || res != "activated" {
		t.Fatalf("activate the rotated key: %q %v", res, err)
	}
	c.use(r)
	c.requireOpen(before, "while the installation key retires")
	c.pass()
	c.requireOpen(before, "after the rotation of the installation key")
	c.requireOpen(after, "after the rotation of the installation key")
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.kek_version WHERE state = 'retired'`); n != 1 {
		t.Errorf("%d retired installation versions, want 1", n)
	}
}
