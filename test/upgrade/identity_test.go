//go:build upgrade

// The tests of the upgrade to identity by level (T-1525, T-1526, T-1527). They run in sprint 13.2 part D, with the
// previous binary's own commands building the world: no SQL writes it.
package upgrade

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

const (
	ownAudience    = "pandokos-upgrade-own"
	secondAudience = "pandokos-upgrade-second"
)

// identityWorld is what v0.4 knows of identity beyond the world: a tenant issuer of tenant a with a mapping, a second
// platform issuer that lists tenants a and b, a platform-managed local user with a membership, and an auditor key.
type identityWorld struct {
	ownIssuer, secondIssuer string
	user, password          string
	auditorKey              string // key file
}

func (w *world) subjectToken(sub, audience string, claims ...string) string {
	c := w.idp.Standard(sub, audience, 10*time.Minute)
	for i := 0; i+1 < len(claims); i += 2 {
		c = c.With(claims[i], claims[i+1])
	}
	return w.idp.Sign("ES256", c)
}

func (w *world) accepts(t *testing.T, p *instance.Process, token string) bool {
	t.Helper()
	status, _ := p.Call(t, token, fakeprovider.ModelBasic)
	return status == http.StatusOK
}

// addIdentity builds the identity of the world with the commands of v0.4 (the process of old serves them).
func (w *world) addIdentity(t *testing.T, old *instance.Process) identityWorld {
	t.Helper()
	cli := func(keyFile string, args ...string) string {
		t.Helper()
		code, out, errs := old.CLI(t, keyFile, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d\n%s%s", args, code, out, errs)
		}
		return out
	}
	a, b := w.tenants["a"], w.tenants["b"]
	var iw identityWorld
	iw.ownIssuer = idOf(t, cli(a.Admin, "token-issuer", "create", "--tenant", a.ID, "--name", "own", "--issuer", w.idp.Issuer(), "--audience", ownAudience))
	cli(a.Admin, "subject-mapping", "create", "--tenant", a.ID, "--issuer", iw.ownIssuer, "--subject", "own-svc", "--service-account", a.SA)
	iw.secondIssuer = idOf(t, cli(w.admin, "platform-issuer", "create", "--name", "second", "--issuer", w.idp.Issuer(), "--audience", secondAudience, "--tenant-claim", "org"))
	cli(w.admin, "platform-issuer", "add-tenant", "--claim-value", "org-a", iw.secondIssuer, a.ID)
	cli(w.admin, "platform-issuer", "add-tenant", "--claim-value", "org-b", iw.secondIssuer, b.ID)
	cli(b.Admin, "subject-mapping", "create", "--tenant", b.ID, "--issuer", iw.secondIssuer, "--platform", "--subject", "second-svc", "--service-account", b.SA)

	pw := filepath.Join(t.TempDir(), "person.password")
	cli(w.admin, "platform-user", "create", "--sign-in", "local", "--username", "upgrade.person", "--password-out", pw)
	iw.user, iw.password = "upgrade.person", readFile(t, pw)
	w.inst.Canaries.Add(iw.password)
	cli(a.Admin, "member", "add", "--tenant", a.ID, "--username", iw.user, "--role", "tenant-admin")

	iw.auditorKey = filepath.Join(t.TempDir(), "auditor.key")
	cli(w.admin, "platform-key", "create", "--role", "platform-auditor", "--key-out", iw.auditorKey)
	w.inst.Canaries.Add(readFile(t, iw.auditorKey))
	return iw
}

// T-1525 is the v0.4 binary on schema 22: the tokens of its tenant issuer and of both platform issuers authenticate,
// it creates and deletes an issuer and a mapping, issues a platform key, a user signs in; v0.5 follows each change.
func TestV04ServesOnSchema22Identity(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, _, proc := quietUpgrade(t, w)
	old := w.inst.Serve(t)
	old.Ready(t)
	w.proc = old
	iw := w.addIdentity(t, old)

	tokens := map[string]string{
		"tenant issuer":          w.subjectToken("own-svc", ownAudience),
		"platform issuer shared": w.subjectToken("svc", "pandokos-upgrade", "org", "org-c"),
		"platform issuer second": w.subjectToken("second-svc", secondAudience, "org", "org-b"),
	}
	for name, token := range tokens {
		if !w.accepts(t, old, token) {
			t.Errorf("v0.4 on schema 22 refuses the token of the %s", name)
		}
		testutil.Eventually(t, time.Minute, "v0.5 follows the "+name, func() bool { return w.accepts(t, proc, token) })
	}

	a := w.tenants["a"]
	extra := idOf(t, old2cli(t, old, a.Admin, "token-issuer", "create", "--tenant", a.ID, "--name", "extra", "--issuer", w.idp.Issuer(), "--audience", "pandokos-upgrade-extra"))
	old2cli(t, old, a.Admin, "subject-mapping", "create", "--tenant", a.ID, "--issuer", extra, "--subject", "extra-svc", "--service-account", a.SA)
	extraToken := w.subjectToken("extra-svc", "pandokos-upgrade-extra")
	testutil.Eventually(t, time.Minute, "v0.5 follows the issuer v0.4 made", func() bool { return w.accepts(t, proc, extraToken) })
	old2cli(t, old, a.Admin, "token-issuer", "delete", "--tenant", a.ID, extra)
	testutil.Eventually(t, time.Minute, "v0.5 follows the issuer v0.4 deleted", func() bool { return !w.accepts(t, proc, extraToken) })

	if code, _, errs := old.CLI(t, iw.auditorKey, "tenant", "list"); code != 0 {
		t.Errorf("the platform key v0.4 issued does not work on v0.4: %s", errs)
	}
	for _, pr := range []*instance.Process{old, proc} {
		if status := signInOf(t, pr, "", iw.user, iw.password); status != http.StatusOK {
			t.Errorf("the user of v0.4 signs in with %d on %s", status, pr.Admin)
		}
	}
}

// T-1526 is the mixed fleet on schema 22: the same token authenticates on both versions; an issuer made by v0.5 is
// refused by v0.4 and accepted by v0.5; a platform key of an auditor account made by v0.5 is an auditor on v0.4.
func TestMixedFleetIdentity(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, _, proc := quietUpgrade(t, w)
	old := w.inst.Serve(t)
	old.Ready(t)
	w.addIdentity(t, old)

	token := w.subjectToken("svc", "pandokos-upgrade", "org", "org-c")
	testutil.Eventually(t, time.Minute, "both versions authenticate the token", func() bool {
		return w.accepts(t, old, token) && w.accepts(t, proc, token)
	})

	a := w.tenants["a"]
	org := w.organizationOf(t, a.ID)
	// The platform makes the administrator key of the organization; the organization registers its issuer.
	orgKey := filepath.Join(t.TempDir(), "organization.key")
	if code, out, errs := proc.CLI(t, w.admin, "organization", "administrator", "--key-out", orgKey, org); code != 0 {
		t.Fatalf("organization administrator: exit %d\n%s%s", code, out, errs)
	}
	w.inst.Canaries.Add(readFile(t, orgKey))
	code, out, errs := proc.CLI(t, orgKey, "organization-issuer", "create", "--organization", org, "--name", "fresh", "--issuer", w.idp.Issuer(), "--audience", "pandokos-upgrade-fresh")
	if code != 0 {
		t.Fatalf("organization-issuer create by v0.5: exit %d\n%s%s", code, out, errs)
	}
	issuer := idOf(t, out)
	if code, out, errs := proc.CLI(t, orgKey, "organization-service-account", "list", "--organization", org); code != 0 {
		t.Fatalf("organization-service-account list: exit %d\n%s%s", code, out, errs)
	}
	code, out, errs = proc.CLI(t, a.Admin, "subject-mapping", "create", "--tenant", a.ID, "--issuer", issuer, "--subject", "fresh-svc", "--service-account", a.SA)
	if code != 0 {
		t.Fatalf("organization-subject-mapping create by v0.5: exit %d\n%s%s", code, out, errs)
	}
	fresh := w.subjectToken("fresh-svc", "pandokos-upgrade-fresh")
	testutil.Eventually(t, time.Minute, "v0.5 accepts the issuer it made", func() bool { return w.accepts(t, proc, fresh) })
	if w.accepts(t, old, fresh) {
		t.Error("v0.4 accepts a token of an organization issuer")
	}

	account := filepath.Join(t.TempDir(), "auditor-account.key")
	code, out, errs = proc.CLI(t, w.admin, "platform-service-account", "create", "--role", "platform-auditor", "mixed-auditor")
	if code != 0 {
		t.Fatalf("platform-service-account create: exit %d\n%s%s", code, out, errs)
	}
	accountID := idOf(t, out)
	if code, out, errs = proc.CLI(t, w.admin, "platform-key", "create", "--service-account", accountID, "--key-out", account); code != 0 {
		t.Fatalf("platform-key create for an account: exit %d\n%s%s", code, out, errs)
	}
	w.inst.Canaries.Add(readFile(t, account))
	if code, _, errs := old.CLI(t, account, "tenant", "list"); code != 0 {
		t.Errorf("the auditor key v0.5 made does not read on v0.4: %s", errs)
	}
	if code, _, _ := old.CLI(t, account, "platform-key", "create", "--description", "x"); code == 0 {
		t.Error("the auditor key v0.5 made acts as an administrator on v0.4")
	}
}

// T-1527 is the world after `upgrade complete`: tokens authenticate with no tenant claim where the conversion made the
// issuer one organization's, the two-tenant issuer still works by claim and is listed, the split user signs in, and a
// v0.4 started afterwards answers 503.
func TestCompletionConvertsTheWorld(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	p, _, proc := quietUpgrade(t, w)
	old := w.inst.Serve(t)
	old.Ready(t)
	iw := w.addIdentity(t, old)
	old.Stop(t)
	testutil.Eventually(t, time.Minute, "the identity of v0.4 mirrored", func() bool {
		return w.accepts(t, proc, w.subjectToken("own-svc", ownAudience))
	})

	completeUpgrade(t, w)
	proc.Stop(t)
	proc = p.Start(t)
	proc.Ready(t)

	for name, token := range map[string]string{
		"the tenant issuer":                  w.subjectToken("own-svc", ownAudience),
		"the platform issuer of one tenant":  w.subjectToken("svc", "pandokos-upgrade"),
		"the platform issuer of two tenants": w.subjectToken("second-svc", secondAudience, "org", "org-b"),
	} {
		testutil.Eventually(t, 2*time.Minute, name+" authenticates after completion", func() bool { return w.accepts(t, proc, token) })
	}
	if w.accepts(t, proc, w.subjectToken("second-svc", secondAudience)) {
		t.Error("the issuer of two tenants authenticates with no tenant claim")
	}

	var left int
	w.db.WithSuper(t, func(ctx context.Context, c *pgx.Conn) {
		if err := c.QueryRow(ctx, `SELECT count(*)::int FROM pandokos.identity_mapping WHERE legacy`).Scan(&left); err != nil {
			t.Fatal(err)
		}
	})
	if left != 0 {
		t.Errorf("%d mirrored rows remain after completion", left)
	}
	if code, out, errs := proc.CLI(t, w.admin, "platform-issuer", "legacy"); code != 0 {
		t.Errorf("platform-issuer legacy: exit %d\n%s%s", code, out, errs)
	} else if out == "" {
		t.Error("the issuer of two tenants is not listed as legacy")
	}
	if status := signInOf(t, proc, w.organizationOf(t, w.tenants["a"].ID), iw.user, iw.password); status != http.StatusOK {
		t.Errorf("the split user signs in with %d", status)
	}
	if status := signInOf(t, proc, "", iw.user, iw.password); status == http.StatusOK {
		t.Error("the platform account of the split user, which holds no platform role, still signs in")
	}

	stray := w.inst.Serve(t)
	stray.Ready(t)
	for name := range w.tenants {
		if status := w.call(t, stray, name); status != http.StatusServiceUnavailable {
			t.Errorf("v0.4 after completion answers %d for tenant %s, want 503", status, name)
		}
	}
}

// organizationOf is the name of the organization that holds the tenant.
func (w *world) organizationOf(t *testing.T, tenantID string) string {
	t.Helper()
	var org string
	w.db.WithSuper(t, func(ctx context.Context, c *pgx.Conn) {
		if err := c.QueryRow(ctx, `SELECT o.name FROM pandokos.organization o JOIN pandokos.organization_tenant l ON l.organization_id = o.id
			WHERE l.tenant_id = $1::uuid`, tenantID).Scan(&org); err != nil {
			t.Fatal(err)
		}
	})
	return org
}

func old2cli(t *testing.T, p *instance.Process, keyFile string, args ...string) string {
	t.Helper()
	code, out, errs := p.CLI(t, keyFile, args...)
	if code != 0 {
		t.Fatalf("%v: exit %d\n%s%s", args, code, out, errs)
	}
	return out
}

// signInOf signs in at the platform, or in the organization when one is named.
func signInOf(t *testing.T, p *instance.Process, organization, username, password string) int {
	t.Helper()
	body := map[string]any{"username": username, "password": password}
	if organization != "" {
		body["organization"] = organization
	}
	return apitest.NewBrowserAt(p.Scheme+"://"+p.Admin, http.DefaultTransport).Do(t, http.MethodPost, "/v1/auth/sign-in", body, nil).Status
}
