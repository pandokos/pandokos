package queries_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/test/dbtest"
)

// identityStatements is the part of T-230 that sprint 13.2 adds: each statement of identity.sql and people.sql is
// called in the scope its comment names, and what it returns is compared with what the others wrote.
func identityStatements(c context.Context, t *testing.T, d *dbtest.Database, admin, gateway *store.DB, called map[string]bool) {
	t.Helper()
	mark := func(name string) { called[name] = true }
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	check := func(what string, ok bool, got any) {
		t.Helper()
		if !ok {
			t.Errorf("%s: %+v", what, got)
		}
	}
	org := d.NewOrganization(t)
	tid := d.SeedOrganizationTenant(t, org, "identity-tenant")
	hash := make([]byte, 32)

	// The platform's accounts, keys and mappings.
	must("platform identity", admin.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("CreatePlatformServiceAccount")
		acct, err := q.CreatePlatformServiceAccount(c, queries.CreatePlatformServiceAccountParams{Name: "operations", Description: "d", Roles: []string{"platform-admin"}})
		if err != nil {
			return err
		}
		check("CreatePlatformServiceAccount", acct.State == "active" && acct.Name == "operations", acct)
		mark("GetPlatformServiceAccount")
		got, err := q.GetPlatformServiceAccount(c, acct.ID)
		check("GetPlatformServiceAccount", err == nil && got.Name == "operations", got)
		mark("GetPlatformServiceAccountByName")
		got, err = q.GetPlatformServiceAccountByName(c, "operations")
		check("GetPlatformServiceAccountByName", err == nil && got.ID == acct.ID, got)
		mark("LockPlatformServiceAccount")
		lk, err := q.LockPlatformServiceAccount(c, acct.ID)
		check("LockPlatformServiceAccount", err == nil && lk.State == "active", lk)
		mark("ListPlatformServiceAccounts")
		for _, sortBy := range []string{"created_at", "-created_at", "name", "-name"} {
			l, err := q.ListPlatformServiceAccounts(c, queries.ListPlatformServiceAccountsParams{Sort: sortBy, AfterID: zeroID, PageSize: 10})
			check("ListPlatformServiceAccounts "+sortBy, err == nil && len(l) >= 1, l)
		}
		mark("UpdatePlatformServiceAccount")
		n, err := q.UpdatePlatformServiceAccount(c, queries.UpdatePlatformServiceAccountParams{ID: acct.ID, SetDescription: true, Description: "changed", SetRoles: true, Roles: []string{"platform-admin", "platform-auditor"}})
		check("UpdatePlatformServiceAccount", err == nil && n == 1, err)
		mark("SetPlatformServiceAccountState")
		n, err = q.SetPlatformServiceAccountState(c, queries.SetPlatformServiceAccountStateParams{ID: acct.ID, State: "disabled"})
		check("SetPlatformServiceAccountState", err == nil && n == 1, err)
		if _, err = q.SetPlatformServiceAccountState(c, queries.SetPlatformServiceAccountStateParams{ID: acct.ID, State: "active"}); err != nil {
			return err
		}

		key, err := q.CreatePlatformKey(c, queries.CreatePlatformKeyParams{KeyID: "pidentityaaaaaaaa", Description: "k", Role: "platform-admin", SecretHash: hash})
		if err != nil {
			return err
		}
		mark("CreatePlatformKeyAccount")
		if err = q.CreatePlatformKeyAccount(c, queries.CreatePlatformKeyAccountParams{KeyID: key.ID, ServiceAccountID: acct.ID}); err != nil {
			return err
		}
		mark("GetPlatformKeyAccount")
		ka, err := q.GetPlatformKeyAccount(c, "pidentityaaaaaaaa")
		check("GetPlatformKeyAccount", err == nil && ka.ServiceAccountID == acct.ID && len(ka.Roles) == 2, ka)
		mark("CountPlatformServiceAccountKeys")
		cnt, err := q.CountPlatformServiceAccountKeys(c, acct.ID)
		check("CountPlatformServiceAccountKeys", err == nil && cnt == 1, cnt)
		if _, err = q.CreatePlatformKey(c, queries.CreatePlatformKeyParams{KeyID: "pidentitybbbbbbbb", Description: "unadopted", Role: "platform-admin", SecretHash: hash}); err != nil {
			return err
		}
		mark("AdoptPlatformKeys")
		adopted, err := q.AdoptPlatformKeys(c)
		check("AdoptPlatformKeys", err == nil && adopted >= 1, adopted)

		iss, err := q.CreatePlatformIssuer(c, queries.CreatePlatformIssuerParams{Name: "platform-idp", Issuer: "https://platform-idp.example", Audience: "pandokos",
			Algorithms: []string{"RS256"}, SubjectClaim: "sub", TenantClaim: "tenant", RequiredClaims: "{}", Enabled: true})
		if err != nil {
			return err
		}
		mark("CreatePlatformSubjectMapping")
		pm, err := q.CreatePlatformSubjectMapping(c, queries.CreatePlatformSubjectMappingParams{IssuerID: iss.ID, Subject: "alice", ServiceAccountID: acct.ID, Description: "m"})
		if err != nil {
			return err
		}
		check("CreatePlatformSubjectMapping", pm.IssuerName == "platform-idp" && pm.ServiceAccountName == "operations", pm)
		mark("GetPlatformSubjectMapping")
		gm, err := q.GetPlatformSubjectMapping(c, pm.ID)
		check("GetPlatformSubjectMapping", err == nil && gm.Subject == "alice", gm)
		mark("ListPlatformSubjectMappings")
		for _, sortBy := range []string{"created_at", "-created_at"} {
			l, err := q.ListPlatformSubjectMappings(c, queries.ListPlatformSubjectMappingsParams{IssuerID: iss.ID, ServiceAccountID: acct.ID, Sort: sortBy, AfterID: zeroID, PageSize: 10})
			check("ListPlatformSubjectMappings "+sortBy, err == nil && len(l) == 1, l)
		}
		mark("GetPlatformAccountPrincipal")
		pp, err := q.GetPlatformAccountPrincipal(c, queries.GetPlatformAccountPrincipalParams{IssuerID: iss.ID, Subject: "alice"})
		check("GetPlatformAccountPrincipal", err == nil && pp.ServiceAccountID == acct.ID && pp.MappingID == pm.ID, pp)
		mark("DeletePlatformSubjectMapping")
		n, err = q.DeletePlatformSubjectMapping(c, pm.ID)
		check("DeletePlatformSubjectMapping", err == nil && n == 1, err)

		mark("ConvertIdentity")
		conv, err := q.ConvertIdentity(c)
		check("ConvertIdentity", err == nil && conv.Complete, []any{conv, err})
		mark("ListLegacyIdentities")
		legacy, err := q.ListLegacyIdentities(c)
		check("ListLegacyIdentities", err == nil, []any{legacy, err})
		mark("IdentityComplete")
		done, err := q.IdentityComplete(c)
		check("IdentityComplete", err == nil && done, done)
		mark("ConvertPlatformIssuer")
		res, err := q.ConvertPlatformIssuer(c, iss.ID)
		check("ConvertPlatformIssuer", err == nil && res == "not_legacy", []any{res, err})
		return nil
	}))

	// The organization's accounts, issuers, mappings, users and support actions.
	var issuer queries.PandokosOrganizationIssuer
	var account queries.PandokosOrganizationServiceAccount
	var action string
	must("organization identity", admin.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		var err error
		mark("CreateOrganizationServiceAccount")
		if account, err = q.CreateOrganizationServiceAccount(c, queries.CreateOrganizationServiceAccountParams{OrganizationID: org.String(), Name: "ci", Description: "d", Roles: []string{"organization-auditor"}}); err != nil {
			return err
		}
		mark("GetOrganizationServiceAccount")
		got, err := q.GetOrganizationServiceAccount(c, account.ID)
		check("GetOrganizationServiceAccount", err == nil && got.Name == "ci", got)
		mark("GetOrganizationServiceAccountByName")
		got, err = q.GetOrganizationServiceAccountByName(c, "ci")
		check("GetOrganizationServiceAccountByName", err == nil && got.ID == account.ID, got)
		mark("LockOrganizationServiceAccount")
		lk, err := q.LockOrganizationServiceAccount(c, account.ID)
		check("LockOrganizationServiceAccount", err == nil && lk.State == "active", lk)
		mark("ListOrganizationServiceAccounts")
		for _, sortBy := range []string{"created_at", "-created_at", "name", "-name"} {
			l, err := q.ListOrganizationServiceAccounts(c, queries.ListOrganizationServiceAccountsParams{Sort: sortBy, AfterID: zeroID, PageSize: 10})
			check("ListOrganizationServiceAccounts "+sortBy, err == nil && len(l) == 1, l)
		}
		mark("UpdateOrganizationServiceAccount")
		n, err := q.UpdateOrganizationServiceAccount(c, queries.UpdateOrganizationServiceAccountParams{ID: account.ID, SetRoles: true, Roles: []string{"organization-admin"}})
		check("UpdateOrganizationServiceAccount", err == nil && n == 1, err)
		mark("SetOrganizationServiceAccountState")
		n, err = q.SetOrganizationServiceAccountState(c, queries.SetOrganizationServiceAccountStateParams{ID: account.ID, State: "disabled"})
		check("SetOrganizationServiceAccountState", err == nil && n == 1, err)
		mark("GetOrganizationAccountPrincipal")
		pr, err := q.GetOrganizationAccountPrincipal(c, account.ID)
		check("GetOrganizationAccountPrincipal", err == nil && pr.ServiceAccountState == "disabled" && len(pr.Roles) == 1 && pr.Roles[0] == "organization-admin", pr)
		if _, err = q.SetOrganizationServiceAccountState(c, queries.SetOrganizationServiceAccountStateParams{ID: account.ID, State: "active"}); err != nil {
			return err
		}

		mark("CreateOrganizationIssuer")
		if issuer, err = q.CreateOrganizationIssuer(c, queries.CreateOrganizationIssuerParams{OrganizationID: org.String(), Name: "org-idp", Issuer: "https://org-idp.example",
			Audience: "pandokos", Algorithms: []string{"RS256"}, SubjectClaim: "sub", RequiredClaims: "{}", Enabled: true}); err != nil {
			return err
		}
		mark("GetOrganizationIssuer")
		gi, err := q.GetOrganizationIssuer(c, issuer.ID)
		check("GetOrganizationIssuer", err == nil && gi.Name == "org-idp" && gi.LegacySource == nil, gi)
		mark("GetOrganizationIssuerByName")
		gi, err = q.GetOrganizationIssuerByName(c, "org-idp")
		check("GetOrganizationIssuerByName", err == nil && gi.ID == issuer.ID, gi)
		mark("LockOrganizationIssuer")
		li, err := q.LockOrganizationIssuer(c, issuer.ID)
		check("LockOrganizationIssuer", err == nil && li.LegacySource == nil, li)
		mark("ListOrganizationIssuers")
		for _, sortBy := range []string{"created_at", "-created_at", "name", "-name"} {
			l, err := q.ListOrganizationIssuers(c, queries.ListOrganizationIssuersParams{Sort: sortBy, AfterID: zeroID, PageSize: 10})
			check("ListOrganizationIssuers "+sortBy, err == nil && len(l) == 1, l)
		}
		mark("UpdateOrganizationIssuer")
		desc := "changed"
		ui, err := q.UpdateOrganizationIssuer(c, queries.UpdateOrganizationIssuerParams{ID: issuer.ID, Description: &desc})
		check("UpdateOrganizationIssuer", err == nil && ui.Description == "changed" && ui.Issuer == "https://org-idp.example", ui)

		mark("CreateOrganizationIdentityMapping")
		om, err := q.CreateOrganizationIdentityMapping(c, queries.CreateOrganizationIdentityMappingParams{OrganizationID: org.String(), IssuerID: issuer.ID, Subject: "bob", ServiceAccountID: account.ID, Description: "m"})
		if err != nil {
			return err
		}
		check("CreateOrganizationIdentityMapping", om.IssuerName == "org-idp" && om.ServiceAccountName == "ci", om)
		mark("GetOrganizationIdentityMapping")
		gm, err := q.GetOrganizationIdentityMapping(c, om.ID)
		check("GetOrganizationIdentityMapping", err == nil && gm.Subject == "bob", gm)
		mark("ListOrganizationIdentityMappings")
		for _, sortBy := range []string{"created_at", "-created_at"} {
			l, err := q.ListOrganizationIdentityMappings(c, queries.ListOrganizationIdentityMappingsParams{IssuerID: issuer.ID, ServiceAccountID: account.ID, Sort: sortBy, AfterID: zeroID, PageSize: 10})
			check("ListOrganizationIdentityMappings "+sortBy, err == nil && len(l) == 1, l)
		}
		mark("CountIdentityMappingsOfIssuer")
		cnt, err := q.CountIdentityMappingsOfIssuer(c, issuer.ID)
		check("CountIdentityMappingsOfIssuer", err == nil && cnt == 1, cnt)
		mark("CountOrganizationIdentityMappingsByIssuer")
		per, err := q.CountOrganizationIdentityMappingsByIssuer(c, []string{issuer.ID, "00000000-0000-7000-8000-000000000000"})
		check("CountOrganizationIdentityMappingsByIssuer", err == nil && len(per) == 1 && per[0].IssuerID == issuer.ID && per[0].Mappings == 1, []any{per, err})

		mark("OpenOrganizationSupportAction")
		act, err := q.OpenOrganizationSupportAction(c, queries.OpenOrganizationSupportActionParams{TenantID: tid.String(), ActorType: "service_account", ActorID: account.ID,
			ActorName: "ci", KeyID: "", Reason: "a reason", Permissions: []string{"tenant:read"}, RequestID: strings.Repeat("c", 32), ExpiresAt: time.Now().Add(time.Hour)})
		check("OpenOrganizationSupportAction", err == nil && len(act) == 36, []any{act, err})
		action = act

		// The people of the organization.
		mark("CreateOrganizationUser")
		uid, err := q.CreateOrganizationUser(c, queries.CreateOrganizationUserParams{DisplayName: "Ada", Email: "ada@example.org", Roles: []string{"organization-auditor"}})
		if err != nil {
			return err
		}
		mark("CreateOrganizationLocalAccount")
		const argon = "$argon2id$v=19$m=19456,t=2,p=1$"
		pw := argon + strings.Repeat("A", 22) + "$" + strings.Repeat("A", 43)
		if err = q.CreateOrganizationLocalAccount(c, queries.CreateOrganizationLocalAccountParams{OrganizationID: org.String(), UserID: uid, Username: "ada", PasswordHash: pw, MustChange: true}); err != nil {
			return err
		}
		mark("ListOrganizationUsers")
		users, err := q.ListOrganizationUsers(c, queries.ListOrganizationUsersParams{PageSize: 10})
		check("ListOrganizationUsers", err == nil && len(users) == 1 && users[0].Username == "ada" && users[0].MustChange && !users[0].HasPasswordExpiry, []any{users, err})
		mark("UpdateOrganizationUser")
		disabled := "disabled"
		prev, err := q.UpdateOrganizationUser(c, queries.UpdateOrganizationUserParams{UserID: uid, State: &disabled})
		check("UpdateOrganizationUser", err == nil && prev == "active", prev)
		mark("ReleaseOrganizationUser")
		ended, err := q.ReleaseOrganizationUser(c, queries.ReleaseOrganizationUserParams{UserID: uid, Sessions: true})
		check("ReleaseOrganizationUser", err == nil && ended == 0, ended)
		mark("ListOrganizationUserTenants")
		tenants, err := q.ListOrganizationUserTenants(c, uid)
		check("ListOrganizationUserTenants", err == nil && len(tenants) == 0, tenants)
		mark("SetOrganizationUserRoles")
		n, err = q.SetOrganizationUserRoles(c, queries.SetOrganizationUserRolesParams{UserID: uid, Roles: []string{"organization-admin"}})
		check("SetOrganizationUserRoles", err == nil && n == 1, err)
		mark("GetOrganizationUserIDByUsername")
		byName, err := q.GetOrganizationUserIDByUsername(c, "ada")
		check("GetOrganizationUserIDByUsername", err == nil && byName == uid, []any{byName, err})
		return nil
	}))

	// The action in the organization's session with the tenant bound: read with a lock for the work that runs under it,
	// closed by the actor's next opening.
	must("organization support action", admin.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		if err := store.BindOrganizationTenant(c, tx, tid); err != nil {
			return err
		}
		q := queries.New(tx)
		get := queries.GetOpenOrganizationSupportActionParams{ID: action, TenantID: tid.String(), OrganizationID: org.String(), ActorType: "service_account", ActorID: account.ID}
		mark("GetOpenOrganizationSupportAction")
		got, err := q.GetOpenOrganizationSupportAction(c, get)
		check("GetOpenOrganizationSupportAction", err == nil && got.ID == action && len(got.Permissions) == 1 && got.TenantState == "active", []any{got, err})
		other := get
		other.ActorID = "someone-else"
		_, err = q.GetOpenOrganizationSupportAction(c, other)
		check("GetOpenOrganizationSupportAction of another actor", errors.Is(err, store.ErrNoRows), err)
		mark("CloseOpenOrganizationSupportActions")
		closed, err := q.CloseOpenOrganizationSupportActions(c, queries.CloseOpenOrganizationSupportActionsParams{
			ClosedByID: account.ID, TenantID: tid.String(), OrganizationID: org.String(), ActorType: "service_account", ActorID: account.ID})
		check("CloseOpenOrganizationSupportActions", err == nil && len(closed) == 1 && closed[0].ID == action && closed[0].ClosedBy == "organization", []any{closed, err})
		_, err = q.GetOpenOrganizationSupportAction(c, get)
		check("GetOpenOrganizationSupportAction once closed", errors.Is(err, store.ErrNoRows), err)
		return nil
	}))

	// What the platform's session reads for a sign-in and changes for a password.
	must("organization sign-in", admin.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		o, err := q.GetOrganization(c, org.String())
		if err != nil {
			return err
		}
		mark("GetOrganizationAccountForSignIn")
		si, err := q.GetOrganizationAccountForSignIn(c, queries.GetOrganizationAccountForSignInParams{Organization: o.Name, Username: "ada"})
		check("GetOrganizationAccountForSignIn", err == nil && si.UserState == "disabled" && len(si.Roles) == 1 && si.OrganizationID == org.String(), si)
		if _, err = q.GetOrganizationAccountForSignIn(c, queries.GetOrganizationAccountForSignInParams{Organization: "nobody", Username: "ada"}); err == nil {
			t.Error("GetOrganizationAccountForSignIn found a user of an organization that does not exist")
		}
		mark("SetOrganizationLocalAccountPassword")
		pw := "$argon2id$v=19$m=19456,t=2,p=1$" + strings.Repeat("B", 22) + "$" + strings.Repeat("B", 43)
		n, err := q.SetOrganizationLocalAccountPassword(c, queries.SetOrganizationLocalAccountPasswordParams{UserID: si.UserID, PasswordHash: pw})
		check("SetOrganizationLocalAccountPassword", err == nil && n == 1, err)
		mark("GetOrganizationAccountOfUser")
		of, err := q.GetOrganizationAccountOfUser(c, si.UserID)
		check("GetOrganizationAccountOfUser", err == nil && of.OrganizationName == o.Name && of.Username == "ada" && of.PasswordHash == pw && of.UserState == "disabled", []any{of, err})
		if _, err = q.GetOrganizationAccountOfUser(c, o.ID); err == nil {
			t.Error("GetOrganizationAccountOfUser found a user that is not one of an organization")
		}
		mark("UpgradeOrganizationPasswordHash")
		next := "$argon2id$v=19$m=19456,t=2,p=1$" + strings.Repeat("C", 22) + "$" + strings.Repeat("C", 43)
		n, err = q.UpgradeOrganizationPasswordHash(c, queries.UpgradeOrganizationPasswordHashParams{NewHash: next, UserID: si.UserID, OldHash: pw})
		check("UpgradeOrganizationPasswordHash", err == nil && n == 1, err)
		n, err = q.UpgradeOrganizationPasswordHash(c, queries.UpgradeOrganizationPasswordHashParams{NewHash: pw, UserID: si.UserID, OldHash: pw})
		check("UpgradeOrganizationPasswordHash with a hash that is not current", err == nil && n == 0, err)
		mark("LockOrganizationLocalAccount")
		lk, err := q.LockOrganizationLocalAccount(c, si.UserID)
		check("LockOrganizationLocalAccount", err == nil && lk.State == "disabled" && lk.PasswordHash == next, []any{lk, err})
		mark("GetUserDirectory")
		dir, err := q.GetUserDirectory(c, si.UserID)
		check("GetUserDirectory", err == nil && dir == "organization", []any{dir, err})
		mark("OrganizationUsersAmong")
		among, err := q.OrganizationUsersAmong(c, []string{si.UserID, o.ID})
		check("OrganizationUsersAmong", err == nil && len(among) == 1 && among[0] == si.UserID, []any{among, err})
		mark("UserOfTenantOrganization")
		same, err := q.UserOfTenantOrganization(c, queries.UserOfTenantOrganizationParams{UserID: o.ID, TenantID: tid.String()})
		check("UserOfTenantOrganization", err == nil && !same, []any{same, err})
		return nil
	}))

	// A tenant's mapping onto its own account; the gateway reads the principal in the tenant's session.
	var sa queries.CreateServiceAccountRow
	must("tenant identity", admin.WithTenant(c, tid, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		var err error
		if sa, err = q.CreateServiceAccount(c, queries.CreateServiceAccountParams{TenantID: tid.String(), Name: "worker"}); err != nil {
			return err
		}
		mark("CreateTenantIdentityMapping")
		tm, err := q.CreateTenantIdentityMapping(c, queries.CreateTenantIdentityMappingParams{IssuerID: issuer.ID, Subject: "carol", TenantID: tid.String(), ServiceAccountID: sa.ID, Description: "t"})
		if err != nil {
			return err
		}
		check("CreateTenantIdentityMapping", tm.IssuerName == "org-idp" && tm.ServiceAccountName == "worker" && !tm.Legacy, tm)
		mark("GetTenantIdentityMapping")
		gm, err := q.GetTenantIdentityMapping(c, queries.GetTenantIdentityMappingParams{ID: tm.ID, TenantID: tid.String()})
		check("GetTenantIdentityMapping", err == nil && gm.Subject == "carol", gm)
		_, err = q.GetTenantIdentityMapping(c, queries.GetTenantIdentityMappingParams{ID: tm.ID, TenantID: zeroID})
		check("GetTenantIdentityMapping of another tenant", err != nil, err)
		mark("ListTenantIdentityMappings")
		for _, sortBy := range []string{"created_at", "-created_at"} {
			l, err := q.ListTenantIdentityMappings(c, queries.ListTenantIdentityMappingsParams{IssuerID: issuer.ID, ServiceAccountID: sa.ID, Sort: sortBy, AfterID: zeroID, PageSize: 10})
			check("ListTenantIdentityMappings "+sortBy, err == nil && len(l) == 1, l)
		}
		mark("ListTenantOrganizationIssuers")
		is, err := q.ListTenantOrganizationIssuers(c)
		check("ListTenantOrganizationIssuers", err == nil && len(is) == 1 && is[0].Name == "org-idp", is)
		mark("GetIdentityPrincipal")
		ip, err := q.GetIdentityPrincipal(c, queries.GetIdentityPrincipalParams{IssuerID: issuer.ID, Subject: "carol"})
		check("GetIdentityPrincipal", err == nil && ip.ServiceAccountID == sa.ID && ip.TenantID == tid.String(), ip)
		return nil
	}))
	// The gateway reads the principal as the administration listener does, in the tenant's session.
	must("principal by the gateway", gateway.WithTenant(c, tid, func(c context.Context, tx store.Tx) error {
		ip, err := queries.New(tx).GetIdentityPrincipal(c, queries.GetIdentityPrincipalParams{IssuerID: issuer.ID, Subject: "carol"})
		check("GetIdentityPrincipal as the gateway", err == nil && ip.ServiceAccountID == sa.ID && ip.TenantID == tid.String(), []any{ip, err})
		return nil
	}))
	// The organization counts every mapping of its issuer, the tenants' included, and reads none of them.
	must("count of the mappings", admin.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		cnt, err := queries.New(tx).CountIdentityMappingsOfIssuer(c, issuer.ID)
		check("CountIdentityMappingsOfIssuer with a tenant's mapping", err == nil && cnt == 2, []any{cnt, err})
		return nil
	}))

	// What no scope is needed for: which registration a token is of, which account its identity is.
	must("token resolution", gateway.Unscoped(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("ResolveIssuers")
		rs, err := q.ResolveIssuers(c, queries.ResolveIssuersParams{Issuer: "https://org-idp.example", Audiences: []string{"pandokos", "other"}})
		check("ResolveIssuers", err == nil && len(rs) == 1 && rs[0].Scope == "organization" && rs[0].OrganizationID == org.String() && rs[0].IssuerID == issuer.ID, rs)
		mark("GetOrganizationIssuerRegistration")
		reg, err := q.GetOrganizationIssuerRegistration(c, issuer.ID)
		check("GetOrganizationIssuerRegistration", err == nil && reg.Issuer == "https://org-idp.example" && reg.Enabled, reg)
		mark("LookupIdentity")
		li, err := q.LookupIdentity(c, queries.LookupIdentityParams{IssuerID: issuer.ID, Subject: "carol"})
		check("LookupIdentity of a tenant's account", err == nil && li.TenantID == tid.String() && li.OrganizationID == org.String(), li)
		li, err = q.LookupIdentity(c, queries.LookupIdentityParams{IssuerID: issuer.ID, Subject: "bob"})
		check("LookupIdentity of the organization's account", err == nil && li.TenantID == "", li)
		mark("RecordOrganizationTokenFailure")
		rec, err := q.RecordOrganizationTokenFailure(c, queries.RecordOrganizationTokenFailureParams{IssuerID: issuer.ID, Reason: "wrong_audience", Subject: "bob", Listener: "admin", RequestID: strings.Repeat("a", 32)})
		check("RecordOrganizationTokenFailure", err == nil && rec, rec)
		return nil
	}))

	// The deletions, last: the tenant's mapping, the organization's, then the issuer.
	must("tenant mapping deletion", admin.WithTenant(c, tid, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		l, err := q.ListTenantIdentityMappings(c, queries.ListTenantIdentityMappingsParams{Sort: "created_at", AfterID: zeroID, PageSize: 10})
		if err != nil || len(l) != 1 {
			t.Fatalf("the tenant's mappings: %+v %v", l, err)
		}
		mark("DeleteTenantIdentityMapping")
		n, err := q.DeleteTenantIdentityMapping(c, queries.DeleteTenantIdentityMappingParams{ID: l[0].ID, TenantID: zeroID})
		check("DeleteTenantIdentityMapping of another tenant", err == nil && n == 0, err)
		n, err = q.DeleteTenantIdentityMapping(c, queries.DeleteTenantIdentityMappingParams{ID: l[0].ID, TenantID: tid.String()})
		check("DeleteTenantIdentityMapping", err == nil && n == 1, err)
		return nil
	}))
	must("organization deletions", admin.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		l, err := q.ListOrganizationIdentityMappings(c, queries.ListOrganizationIdentityMappingsParams{Sort: "created_at", AfterID: zeroID, PageSize: 10})
		if err != nil || len(l) != 1 {
			t.Fatalf("the organization's mappings: %+v %v", l, err)
		}
		mark("DeleteOrganizationIdentityMapping")
		n, err := q.DeleteOrganizationIdentityMapping(c, l[0].ID)
		check("DeleteOrganizationIdentityMapping", err == nil && n == 1, err)
		mark("DeleteOrganizationIssuer")
		di, err := q.DeleteOrganizationIssuer(c, issuer.ID)
		check("DeleteOrganizationIssuer", err == nil && di.ID == issuer.ID, di)
		return nil
	}))
}
