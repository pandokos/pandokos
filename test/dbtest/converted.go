package dbtest

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	gwqueries "github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

// ConvertedWorld is the data of an installation whose identities, users, keys and ceilings are all in the
// structures of organizations: what an upgrade must carry over unchanged.
type ConvertedWorld struct {
	OrgA, OrgB organization.ID
	A1, A2, B1 tenant.ID // A1 and A2 belong to OrgA, B1 to OrgB

	ServiceAccount string // of A1
	Issuer         OrganizationIssuerSeed
	Subject        string // of Issuer, mapped onto ServiceAccount; a rule of A1 names the mapping

	PlatformIssuerID, PlatformIssuer, PlatformAudience string
	PlatformSubject, PlatformAccount                   string

	OrganizationUser Person // of OrgA, a member of A1
	TenantUser       Person // managed by A1, a member of it

	PlatformKeyID, OrganizationKeyID, VirtualKeyID string
}

// SeedConvertedWorld writes a ConvertedWorld, records that the upgrade is complete and converts the grants and
// ceilings, on a database that holds the schema of the previous release (version 44).
func (d *Database) SeedConvertedWorld(tb testing.TB) ConvertedWorld {
	tb.Helper()
	s := seedSuffix(tb)
	w := ConvertedWorld{OrgA: NewOrganization(tb, d), OrgB: NewOrganization(tb, d), Subject: "workload-" + s, PlatformSubject: "operator-" + s}
	w.A1 = d.SeedOrganizationTenant(tb, w.OrgA, "converted-a1-"+s)
	w.A2 = d.SeedOrganizationTenant(tb, w.OrgA, "converted-a2-"+s)
	w.B1 = d.SeedOrganizationTenant(tb, w.OrgB, "converted-b1-"+s)

	w.ServiceAccount = d.SeedServiceAccount(tb, w.A1, "workload")
	d.seedExec(tb, "seed role assignment", `INSERT INTO pandokos.role_assignment (tenant_id, service_account_id, role)
		VALUES ($1::uuid, $2::uuid, 'inference')`, w.A1.String(), w.ServiceAccount)
	w.Issuer = d.SeedOrganizationIssuer(tb, w.OrgA)
	mapping := d.SeedTenantIdentityMapping(tb, w.OrgA, w.Issuer.ID, w.A1, w.ServiceAccount, w.Subject)
	d.SeedLimitRule(tb, w.A1, "key", mapping, "requests_per_day", 100)

	w.PlatformIssuerID = d.SeedPlatformIssuer(tb, "platform-"+s) // no tenant listed: an issuer of the platform's own accounts
	d.SuperQueryRow(tb, `SELECT issuer FROM pandokos.platform_issuer WHERE id = $1::uuid`, &w.PlatformIssuer, w.PlatformIssuerID)
	d.SuperQueryRow(tb, `SELECT audience FROM pandokos.platform_issuer WHERE id = $1::uuid`, &w.PlatformAudience, w.PlatformIssuerID)
	w.PlatformAccount = d.SeedPlatformServiceAccount(tb, "platform-"+s, "platform-auditor")
	d.seedExec(tb, "seed platform mapping", `INSERT INTO pandokos.platform_subject_mapping (issuer_id, subject, service_account_id)
		VALUES ($1::uuid, $2, $3::uuid)`, w.PlatformIssuerID, w.PlatformSubject, w.PlatformAccount)

	w.OrganizationUser = d.SeedOrganizationUser(tb, w.OrgA, "org-user-"+s, "organization-admin")
	d.Member(tb, w.A1, w.OrganizationUser.ID, []string{"tenant-admin"})
	w.TenantUser = d.TenantUser(tb, w.A1, "tenant-user-"+s, []string{"tenant-admin"})

	// The key of the platform is written with the role of its account, as the product makes one.
	w.PlatformKeyID = "p" + NewKeyID(tb)[1:]
	keyRow := d.seedScalar(tb, "seed platform key", `INSERT INTO pandokos.platform_key (key_id, role, secret_hash)
		VALUES ($1::text, 'platform-auditor', sha256(convert_to($1::text, 'UTF8'))) RETURNING id::text`, w.PlatformKeyID)
	d.seedExec(tb, "seed platform key account", `INSERT INTO pandokos.platform_key_account (key_id, service_account_id)
		VALUES ($1::uuid, $2::uuid)`, keyRow, w.PlatformAccount)
	w.OrganizationKeyID = d.SeedOrganizationKey(tb, w.OrgA)
	w.VirtualKeyID, _ = d.SeedVirtualKey(tb, w.A1, w.ServiceAccount)

	d.CompleteUpgrade(tb)
	d.ConvertGovernance(tb)
	provider := "converted-" + s
	d.SeedProvider(tb, provider)
	d.GrantModelToTenant(tb, d.SeedSelectedModel(tb, provider, "selected"), w.A1.String())
	d.SeedOrganizationCeiling(tb, &w.OrgA, "requests_per_day", 1000)
	return w
}

// Observe returns, as sorted lines, what the callers of the world get: who each token and key is, what each user
// signs in as, the ceilings and rules that hold, and the number of rows of the tables that keep them. It reads
// with the statements and the roles that the product uses, so that the lines of two schemas can be compared.
func (d *Database) Observe(tb testing.TB, w ConvertedWorld) []string {
	tb.Helper()
	o := observer{tb: tb, d: d, gateway: d.Open(tb, store.RoleGateway), admin: d.Open(tb, store.RoleAdmin)}
	o.organizationToken(w)
	o.platformToken(w)
	o.keys(w)
	o.users(w)
	o.limits(w)
	for _, table := range []string{"identity_mapping", "organization_issuer", "limit_rule", "membership", "platform_organization_limit", "model_tenant_grant"} {
		o.add("count %s: %d", table, d.Count(tb, `SELECT count(*) FROM pandokos.`+table))
	}
	slices.Sort(o.lines)
	return o.lines
}

type observer struct {
	tb             testing.TB
	d              *Database
	gateway, admin *store.DB
	lines          []string
}

func (o *observer) add(format string, args ...any) {
	o.lines = append(o.lines, fmt.Sprintf(format, args...))
}

// in runs fn with the queries of one transaction that run opens. "No row" is an answer, returned as false.
func (o *observer) in(run func(context.Context, func(context.Context, store.Tx) error) error, fn func(context.Context, *queries.Queries, store.Tx) error) bool {
	o.tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	err := run(ctx, func(ctx context.Context, tx store.Tx) error { return fn(ctx, queries.New(tx), tx) })
	if errors.Is(err, store.ErrNoRows) {
		return false
	}
	if err != nil {
		o.tb.Fatalf("observe: %v", err)
	}
	return true
}

func inTenant(db *store.DB, id tenant.ID) func(context.Context, func(context.Context, store.Tx) error) error {
	return func(ctx context.Context, fn func(context.Context, store.Tx) error) error {
		return db.WithTenant(ctx, id, fn)
	}
}

func inOrganization(db *store.DB, id organization.ID) func(context.Context, func(context.Context, store.Tx) error) error {
	return func(ctx context.Context, fn func(context.Context, store.Tx) error) error {
		return db.WithOrganization(ctx, id, fn)
	}
}

func (o *observer) organizationToken(w ConvertedWorld) {
	o.tb.Helper()
	var issuers []queries.ResolveIssuersRow
	o.in(o.gateway.Unscoped, func(ctx context.Context, q *queries.Queries, _ store.Tx) (err error) {
		issuers, err = q.ResolveIssuers(ctx, queries.ResolveIssuersParams{Issuer: w.Issuer.Issuer, Audiences: []string{w.Issuer.Audience}})
		return err
	})
	for _, r := range issuers {
		o.add("organization token: issuer scope=%s organization=%s id=%s", r.Scope, r.OrganizationID, r.IssuerID)
		var id queries.LookupIdentityRow
		if !o.in(o.gateway.Unscoped, func(ctx context.Context, q *queries.Queries, _ store.Tx) (err error) {
			id, err = q.LookupIdentity(ctx, queries.LookupIdentityParams{IssuerID: r.IssuerID, Subject: w.Subject})
			return err
		}) {
			o.add("organization token: not mapped")
			continue
		}
		o.add("organization token: organization=%s tenant=%s mapping=%s", id.OrganizationID, id.TenantID, id.MappingID)
		// A token is accepted on the tenant of its mapping only: the tenant of another organization sees none.
		for _, t := range []struct {
			name string
			id   tenant.ID
		}{{"own tenant", w.A1}, {"tenant of another organization", w.B1}} {
			var p queries.GetIdentityPrincipalRow
			if !o.in(inTenant(o.gateway, t.id), func(ctx context.Context, q *queries.Queries, _ store.Tx) (err error) {
				p, err = q.GetIdentityPrincipal(ctx, queries.GetIdentityPrincipalParams{IssuerID: r.IssuerID, Subject: w.Subject})
				return err
			}) {
				o.add("organization token on the %s: refused, not mapped", t.name)
				continue
			}
			o.add("organization token on the %s: tenant=%s account=%s state=%s roles=%v granted=%v",
				t.name, p.TenantID, p.ServiceAccountID, p.ServiceAccountState, p.Roles, p.Granted)
		}
	}
}

func (o *observer) platformToken(w ConvertedWorld) {
	o.tb.Helper()
	var issuers []queries.ResolveIssuersRow
	o.in(o.gateway.Unscoped, func(ctx context.Context, q *queries.Queries, _ store.Tx) (err error) {
		issuers, err = q.ResolveIssuers(ctx, queries.ResolveIssuersParams{Issuer: w.PlatformIssuer, Audiences: []string{w.PlatformAudience}})
		return err
	})
	for _, r := range issuers {
		o.add("platform token: issuer scope=%s id=%s", r.Scope, r.IssuerID)
		var p queries.GetPlatformAccountPrincipalRow
		if !o.in(o.admin.Platform, func(ctx context.Context, q *queries.Queries, _ store.Tx) (err error) {
			p, err = q.GetPlatformAccountPrincipal(ctx, queries.GetPlatformAccountPrincipalParams{IssuerID: r.IssuerID, Subject: w.PlatformSubject})
			return err
		}) {
			o.add("platform token: not mapped")
			continue
		}
		o.add("platform token: account=%s state=%s roles=%v", p.ServiceAccountID, p.ServiceAccountState, p.Roles)
	}
}

func (o *observer) keys(w ConvertedWorld) {
	o.tb.Helper()
	var platform queries.GetPlatformKeyAccountRow
	if o.in(o.admin.Platform, func(ctx context.Context, q *queries.Queries, _ store.Tx) (err error) {
		platform, err = q.GetPlatformKeyAccount(ctx, w.PlatformKeyID)
		return err
	}) {
		o.add("platform key: account=%s state=%s roles=%v", platform.ServiceAccountID, platform.ServiceAccountState, platform.Roles)
	}

	var org string
	o.in(o.admin.Unscoped, func(ctx context.Context, q *queries.Queries, _ store.Tx) (err error) {
		org, err = q.LookupOrganizationKey(ctx, w.OrganizationKeyID)
		return err
	})
	if oid, err := organization.ParseID(org); err == nil {
		var account queries.GetOrganizationAccountPrincipalRow
		o.in(inOrganization(o.admin, oid), func(ctx context.Context, q *queries.Queries, _ store.Tx) error {
			key, err := q.GetOrganizationKeyByKeyID(ctx, w.OrganizationKeyID)
			if err != nil {
				return err
			}
			account, err = q.GetOrganizationAccountPrincipal(ctx, key.ServiceAccountID)
			return err
		})
		o.add("organization key: organization=%s account=%s state=%s roles=%v", org, account.ServiceAccountID, account.ServiceAccountState, account.Roles)
	}

	var owner string
	o.in(o.gateway.Unscoped, func(ctx context.Context, q *queries.Queries, _ store.Tx) (err error) {
		owner, err = q.LookupVirtualKeyTenant(ctx, w.VirtualKeyID)
		return err
	})
	if tid, err := tenant.ParseID(owner); err == nil {
		var p queries.GetKeyPrincipalRow
		if o.in(inTenant(o.gateway, tid), func(ctx context.Context, q *queries.Queries, _ store.Tx) (err error) {
			p, err = q.GetKeyPrincipal(ctx, w.VirtualKeyID)
			return err
		}) {
			o.add("virtual key: tenant=%s account=%s state=%s roles=%v granted=%v", p.TenantID, p.ServiceAccountID, p.ServiceAccountState, p.Roles, p.Granted)
		}
	}
}

func (o *observer) users(w ConvertedWorld) {
	o.tb.Helper()
	var organizationName string
	o.d.SuperQueryRow(o.tb, `SELECT name FROM pandokos.organization WHERE id = $1::uuid`, &organizationName, w.OrgA.String())
	var org queries.GetOrganizationAccountForSignInRow
	if o.in(o.admin.Platform, func(ctx context.Context, q *queries.Queries, _ store.Tx) (err error) {
		org, err = q.GetOrganizationAccountForSignIn(ctx, queries.GetOrganizationAccountForSignInParams{Organization: organizationName, Username: w.OrganizationUser.Username})
		return err
	}) {
		o.add("organization user sign-in: user=%s state=%s roles=%v password=%x", org.UserID, org.UserState, org.Roles, sha256.Sum256([]byte(org.PasswordHash)))
	}
	var tu queries.GetAccountForSignInRow
	if o.in(o.admin.Platform, func(ctx context.Context, q *queries.Queries, _ store.Tx) (err error) {
		tu, err = q.GetAccountForSignIn(ctx, w.TenantUser.Username)
		return err
	}) {
		o.add("tenant user sign-in: user=%s state=%s managed by=%s password=%x", tu.UID, tu.State, tu.ManagingTenantID, sha256.Sum256([]byte(tu.PasswordHash)))
	}
	for _, u := range []struct {
		name string
		p    Person
	}{{"organization user", w.OrganizationUser}, {"tenant user", w.TenantUser}} {
		var tenants []string
		o.in(o.admin.Platform, func(ctx context.Context, q *queries.Queries, _ store.Tx) (err error) {
			tenants, err = q.UserTenants(ctx, u.p.ID)
			return err
		})
		for _, t := range tenants {
			tid, err := tenant.ParseID(t)
			if err != nil {
				o.tb.Fatal(err)
			}
			var roles []queries.ListMembershipRolesRow
			o.in(inTenant(o.admin, tid), func(ctx context.Context, q *queries.Queries, _ store.Tx) (err error) {
				roles, err = q.ListMembershipRoles(ctx, u.p.ID)
				return err
			})
			names := make([]string, len(roles))
			for i, r := range roles {
				names[i] = r.Role
			}
			o.add("%s member: tenant=%s roles=%s", u.name, t, strings.Join(names, ","))
		}
	}
}

func (o *observer) limits(w ConvertedWorld) {
	o.tb.Helper()
	for _, t := range []struct {
		name string
		id   tenant.ID
	}{{"a1", w.A1}, {"a2", w.A2}, {"b1", w.B1}} {
		var ceilings []gwqueries.LoadOrganizationCeilingsRow
		var rules []gwqueries.ListLimitRulesRow
		o.in(inTenant(o.gateway, t.id), func(ctx context.Context, _ *queries.Queries, tx store.Tx) (err error) {
			ceilings, err = gwqueries.New(tx).LoadOrganizationCeilings(ctx)
			return err
		})
		o.in(inTenant(o.admin, t.id), func(ctx context.Context, _ *queries.Queries, tx store.Tx) (err error) {
			rules, err = gwqueries.New(tx).ListLimitRules(ctx)
			return err
		})
		for _, c := range ceilings {
			o.add("ceiling on tenant %s: id=%s organization=%s default=%t metric=%s value=%d enforce=%t", t.name, c.ID, c.OrganizationID, c.IsDefault, c.Metric, c.LimitValue, c.Enforce)
		}
		for _, r := range rules {
			o.add("rule of tenant %s: id=%s subject=%s %s metric=%s value=%d enforce=%t", t.name, r.ID, r.SubjectKind, r.SubjectID, r.Metric, r.LimitValue, r.Enforce)
		}
	}
}
