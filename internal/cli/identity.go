package cli

import (
	"flag"
	"fmt"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

func init() { commands = append(commands, identityCommands...) }

// removedCommands are the commands that identity by level removed, by their words, and what replaces each.
var removedCommands = map[string]string{
	"token-issuer create":            "organization-issuer create --organization ORG",
	"token-issuer update":            "organization-issuer update --organization ORG ISSUER",
	"token-issuer delete":            "organization-issuer delete --organization ORG ISSUER",
	"platform-issuer add-tenant":     "organization-issuer create --organization ORG: an issuer belongs to an organization, and a platform issuer no longer takes tenants",
	"organization administrator-key": "organization administrator ORG",
}

// printNone is the answer of a command whose operation has no content.
func (a *app) printNone() error {
	if a.output == "json" {
		return a.printJSON(map[string]any{})
	}
	return nil
}

// accountAction is a command that disables or enables an account by a name or an ID, with an optional reason.
func accountAction(group, verb, op string, org bool, call func(a *app, org, id, reason string) (any, error)) command {
	return command{[]string{group, verb}, op, func(a *app, args []string) error {
		fs := a.flags(group + " " + verb)
		orgFlag := ""
		if org {
			fs.StringVar(&orgFlag, "organization", "", orgFlagUsage)
		}
		reason := fs.String("reason", "", "recorded in the audit log")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		oid := ""
		if org {
			if oid, err = a.organizationOf(orgFlag); err != nil {
				return err
			}
		}
		out, err := call(a, oid, pos[0], *reason)
		if err != nil {
			return err
		}
		return a.printResource(out)
	}}
}

// tenantAction is a command on one item of a tenant of the organization: --tenant names the tenant, and the reason
// is required when requireReason is set.
func tenantAction(group, verb, op string, requireReasonFlag bool, call func(a *app, org, tenant, id, reason string) (any, error)) command {
	return command{[]string{group, verb}, op, func(a *app, args []string) error {
		fs := a.flags(group + " " + verb)
		orgFlag := fs.String("organization", "", orgFlagUsage)
		tenant := fs.String("tenant", "", "tenant ID or name (required)")
		reason := fs.String("reason", "", "recorded in the audit logs")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		if *tenant == "" {
			return usagef("%s %s needs --tenant", group, verb)
		}
		if requireReasonFlag {
			if err := requireReason(group+" "+verb, *reason); err != nil {
				return err
			}
		}
		oid, tid, err := a.organizationTenant(*orgFlag, *tenant)
		if err != nil {
			return err
		}
		out, err := call(a, oid, tid, pos[0], *reason)
		if err != nil {
			return err
		}
		return a.printResource(out)
	}}
}

// orgUserAction is a command on an organization user that takes an optional reason.
func orgUserAction(verb, op string, call func(a *app, org, user, reason string) (any, error)) command {
	return accountAction("organization-user", verb, op, true, call)
}

// accountFlags are the flags of the creation and update of a service account.
type accountFlags struct {
	description string
	roles       multi
	noRoles     bool
}

func (f *accountFlags) register(fs *flag.FlagSet, update bool) {
	fs.StringVar(&f.description, "description", "", "description")
	if update {
		fs.Var(&f.roles, "role", "role (repeatable; replaces the set)")
		fs.BoolVar(&f.noRoles, "no-roles", false, "remove every role")
		return
	}
	fs.Var(&f.roles, "role", "role (repeatable)")
}

// updateBody is the description and the roles of an update; none given is a usage error.
func (f *accountFlags) updateBody(fs *flag.FlagSet, command string) (description adminapi.Optional[string], roles adminapi.Optional[[]string], err error) {
	if given(fs, "description") {
		description = adminapi.Some(f.description) // an empty description clears it
	}
	switch {
	case f.noRoles && len(f.roles) > 0:
		return description, roles, usagef("--no-roles cannot be combined with --role")
	case f.noRoles:
		roles = adminapi.Some([]string{})
	case len(f.roles) > 0:
		roles = adminapi.Some([]string(f.roles))
	}
	if !description.Set && !roles.Set {
		return description, roles, usagef("%s needs a member to change", command)
	}
	return description, roles, nil
}

// mappingFlags are the flags of the creation of a subject mapping.
type mappingFlags struct{ issuer, subject, account, description string }

func (m *mappingFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&m.issuer, "issuer", "", "name or ID of the issuer (required)")
	fs.StringVar(&m.subject, "subject", "", "the subject of the token (required)")
	fs.StringVar(&m.account, "service-account", "", "service account the subject acts as: name or ID (required)")
	fs.StringVar(&m.description, "description", "", "description")
}

func (m *mappingFlags) check(command string) error {
	if m.issuer == "" || m.subject == "" || m.account == "" {
		return usagef("%s needs --issuer, --subject and --service-account", command)
	}
	return nil
}

// mappingFilter are the filters of the lists of subject mappings.
type mappingFilter struct{ issuer, account, subject string }

func (m *mappingFilter) register(fs *flag.FlagSet) {
	fs.StringVar(&m.issuer, "issuer", "", "only mappings of this issuer (name or ID)")
	fs.StringVar(&m.account, "service-account", "", "only mappings to this service account (name or ID)")
	fs.StringVar(&m.subject, "subject", "", "only mappings of this subject")
}

var identityCommands = []command{
	{[]string{"platform-service-account", "list"}, "listPlatformServiceAccounts", func(a *app, args []string) error {
		fs := a.flags("platform-service-account list")
		var l listFlags
		l.register(fs)
		name := fs.String("name", "", "only the service account with this name")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListPlatformServiceAccounts(a.ctx, adminapi.ListPlatformServiceAccountsInput{State: adminapi.ServiceAccountState(l.state), Name: *name, Sort: adminapi.NamedSort(l.sort), Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, itemsOf)
	}},

	{[]string{"platform-service-account", "create"}, "createPlatformServiceAccount", func(a *app, args []string) error {
		fs := a.flags("platform-service-account create")
		var f accountFlags
		f.register(fs, false)
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		out, err := a.client.CreatePlatformServiceAccount(a.ctx, adminapi.CreatePlatformServiceAccountInput{Body: adminapi.PlatformServiceAccountCreate{Name: pos[0], Description: f.description, Roles: f.roles}})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"platform-service-account", "get"}, "getPlatformServiceAccount", func(a *app, args []string) error {
		pos, err := a.begin(a.flags("platform-service-account get"), args, 1)
		if err != nil {
			return err
		}
		out, err := a.client.GetPlatformServiceAccount(a.ctx, adminapi.GetPlatformServiceAccountInput{ServiceAccount: pos[0]})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"platform-service-account", "update"}, "updatePlatformServiceAccount", func(a *app, args []string) error {
		fs := a.flags("platform-service-account update")
		var f accountFlags
		f.register(fs, true)
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		description, roles, err := f.updateBody(fs, "platform-service-account update")
		if err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		out, err := a.client.UpdatePlatformServiceAccount(a.ctx, adminapi.UpdatePlatformServiceAccountInput{ServiceAccount: pos[0], Body: adminapi.PlatformServiceAccountUpdate{Description: description, Roles: roles}})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	accountAction("platform-service-account", "disable", "disablePlatformServiceAccount", false, func(a *app, _, id, reason string) (any, error) {
		return a.client.DisablePlatformServiceAccount(a.ctx, adminapi.DisablePlatformServiceAccountInput{ServiceAccount: id, Body: adminapi.Reason{Reason: reason}})
	}),
	accountAction("platform-service-account", "enable", "enablePlatformServiceAccount", false, func(a *app, _, id, reason string) (any, error) {
		return a.client.EnablePlatformServiceAccount(a.ctx, adminapi.EnablePlatformServiceAccountInput{ServiceAccount: id, Body: adminapi.Reason{Reason: reason}})
	}),

	{[]string{"platform-subject-mapping", "list"}, "listPlatformSubjectMappings", func(a *app, args []string) error {
		fs := a.flags("platform-subject-mapping list")
		var l listFlags
		l.registerSorted(fs)
		var m mappingFilter
		m.register(fs)
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListPlatformSubjectMappings(a.ctx, adminapi.ListPlatformSubjectMappingsInput{Issuer: m.issuer, ServiceAccount: m.account, Subject: m.subject, Sort: adminapi.Sort(l.sort), Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, itemsOf)
	}},

	{[]string{"platform-subject-mapping", "create"}, "createPlatformSubjectMapping", func(a *app, args []string) error {
		fs := a.flags("platform-subject-mapping create")
		var m mappingFlags
		m.register(fs)
		if _, err := parse(fs, args, 0); err != nil {
			return err
		}
		if err := m.check("platform-subject-mapping create"); err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		out, err := a.client.CreatePlatformSubjectMapping(a.ctx, adminapi.CreatePlatformSubjectMappingInput{Body: adminapi.PlatformSubjectMappingCreate{Issuer: m.issuer, Subject: m.subject, ServiceAccount: m.account, Description: m.description}})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"platform-subject-mapping", "get"}, "getPlatformSubjectMapping", func(a *app, args []string) error {
		pos, err := a.begin(a.flags("platform-subject-mapping get"), args, 1)
		if err != nil {
			return err
		}
		out, err := a.client.GetPlatformSubjectMapping(a.ctx, adminapi.GetPlatformSubjectMappingInput{Mapping: pos[0]})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"platform-subject-mapping", "delete"}, "deletePlatformSubjectMapping", func(a *app, args []string) error {
		pos, err := a.begin(a.flags("platform-subject-mapping delete"), args, 1)
		if err != nil {
			return err
		}
		if _, err := a.client.DeletePlatformSubjectMapping(a.ctx, adminapi.DeletePlatformSubjectMappingInput{Mapping: pos[0]}); err != nil {
			return err
		}
		return a.printNone()
	}},

	{[]string{"platform-issuer", "convert"}, "convertPlatformIssuer", func(a *app, args []string) error {
		fs := a.flags("platform-issuer convert")
		reason := fs.String("reason", "", "recorded in the audit logs")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		out, err := a.client.ConvertPlatformIssuer(a.ctx, adminapi.ConvertPlatformIssuerInput{Issuer: pos[0], Body: adminapi.Reason{Reason: *reason}})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"platform-issuer", "legacy"}, "listLegacyIdentities", func(a *app, args []string) error {
		if _, err := a.begin(a.flags("platform-issuer legacy"), args, 0); err != nil {
			return err
		}
		out, err := a.client.ListLegacyIdentities(a.ctx, adminapi.ListLegacyIdentitiesInput{})
		if err != nil {
			return err
		}
		if a.output == "json" {
			return a.printJSON(out)
		}
		a.printTable(toAny(out.Items))
		return nil
	}},

	{[]string{"organization-service-account", "list"}, "listOrganizationServiceAccounts", func(a *app, args []string) error {
		fs := a.flags("organization-service-account list")
		var l listFlags
		l.register(fs)
		orgFlag := fs.String("organization", "", orgFlagUsage)
		name := fs.String("name", "", "only the service account with this name")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListOrganizationServiceAccounts(a.ctx, adminapi.ListOrganizationServiceAccountsInput{Organization: oid, State: adminapi.ServiceAccountState(l.state), Name: *name, Sort: adminapi.NamedSort(l.sort), Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, itemsOf)
	}},

	{[]string{"organization-service-account", "create"}, "createOrganizationServiceAccount", func(a *app, args []string) error {
		fs := a.flags("organization-service-account create")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		var f accountFlags
		f.register(fs, false)
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		out, err := a.client.CreateOrganizationServiceAccount(a.ctx, adminapi.CreateOrganizationServiceAccountInput{Organization: oid, Body: adminapi.OrganizationServiceAccountCreate{Name: pos[0], Description: f.description, Roles: f.roles}})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"organization-service-account", "get"}, "getOrganizationServiceAccount", func(a *app, args []string) error {
		fs := a.flags("organization-service-account get")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		out, err := a.client.GetOrganizationServiceAccount(a.ctx, adminapi.GetOrganizationServiceAccountInput{Organization: oid, ServiceAccount: pos[0]})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"organization-service-account", "update"}, "updateOrganizationServiceAccount", func(a *app, args []string) error {
		fs := a.flags("organization-service-account update")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		var f accountFlags
		f.register(fs, true)
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		description, roles, err := f.updateBody(fs, "organization-service-account update")
		if err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		out, err := a.client.UpdateOrganizationServiceAccount(a.ctx, adminapi.UpdateOrganizationServiceAccountInput{Organization: oid, ServiceAccount: pos[0], Body: adminapi.OrganizationServiceAccountUpdate{Description: description, Roles: roles}})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	accountAction("organization-service-account", "disable", "disableOrganizationServiceAccount", true, func(a *app, org, id, reason string) (any, error) {
		return a.client.DisableOrganizationServiceAccount(a.ctx, adminapi.DisableOrganizationServiceAccountInput{Organization: org, ServiceAccount: id, Body: adminapi.Reason{Reason: reason}})
	}),
	accountAction("organization-service-account", "enable", "enableOrganizationServiceAccount", true, func(a *app, org, id, reason string) (any, error) {
		return a.client.EnableOrganizationServiceAccount(a.ctx, adminapi.EnableOrganizationServiceAccountInput{Organization: org, ServiceAccount: id, Body: adminapi.Reason{Reason: reason}})
	}),

	{[]string{"organization-issuer", "list"}, "listOrganizationIssuers", func(a *app, args []string) error {
		fs := a.flags("organization-issuer list")
		var l listFlags
		l.registerSorted(fs)
		orgFlag := fs.String("organization", "", orgFlagUsage)
		name := fs.String("name", "", "only the issuer with this name")
		enabled := fs.String("enabled", "", "only issuers that are enabled (true) or disabled (false)")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		filter, err := parseEnabled(*enabled)
		if err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListOrganizationIssuers(a.ctx, adminapi.ListOrganizationIssuersInput{Organization: oid, Name: *name, Enabled: filter, Sort: adminapi.NamedSort(l.sort), Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, itemsOf)
	}},

	{[]string{"organization-issuer", "create"}, "createOrganizationIssuer", func(a *app, args []string) error {
		fs := a.flags("organization-issuer create")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		var r registrationFlags
		r.register(fs, false, true)
		if _, err := parse(fs, args, 0); err != nil {
			return err
		}
		claims, err := r.createValues(false)
		if err != nil {
			return err
		}
		bundle, _, err := r.authorities()
		if err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		out, err := a.client.CreateOrganizationIssuer(a.ctx, adminapi.CreateOrganizationIssuerInput{Organization: oid, Body: adminapi.OrganizationIssuerCreate{
			Name: r.name, Description: r.description, Issuer: r.issuer, Audience: r.audience, JwksUri: r.jwksURI, Algorithms: r.algorithms,
			SubjectClaim: r.subjectClaim, RequiredClaims: claims, Enabled: !r.disabled,
			RequireCertificateBinding: r.requireBinding, ClientCertificateAuthorities: bundle}})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"organization-issuer", "get"}, "getOrganizationIssuer", func(a *app, args []string) error {
		fs := a.flags("organization-issuer get")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		out, err := a.client.GetOrganizationIssuer(a.ctx, adminapi.GetOrganizationIssuerInput{Organization: oid, Issuer: pos[0]})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"organization-issuer", "update"}, "updateOrganizationIssuer", func(a *app, args []string) error {
		fs := a.flags("organization-issuer update")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		var r registrationFlags
		r.register(fs, false, false)
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		body, _, err := r.updateBody(fs, false)
		if err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		out, err := a.client.UpdateOrganizationIssuer(a.ctx, adminapi.UpdateOrganizationIssuerInput{Organization: oid, Issuer: pos[0], Body: body})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"organization-issuer", "delete"}, "deleteOrganizationIssuer", func(a *app, args []string) error {
		fs := a.flags("organization-issuer delete")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		if _, err := a.client.DeleteOrganizationIssuer(a.ctx, adminapi.DeleteOrganizationIssuerInput{Organization: oid, Issuer: pos[0]}); err != nil {
			return err
		}
		return a.printNone()
	}},

	{[]string{"organization-subject-mapping", "list"}, "listOrganizationSubjectMappings", func(a *app, args []string) error {
		fs := a.flags("organization-subject-mapping list")
		var l listFlags
		l.registerSorted(fs)
		orgFlag := fs.String("organization", "", orgFlagUsage)
		var m mappingFilter
		m.register(fs)
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListOrganizationSubjectMappings(a.ctx, adminapi.ListOrganizationSubjectMappingsInput{Organization: oid, Issuer: m.issuer, ServiceAccount: m.account, Subject: m.subject, Sort: adminapi.Sort(l.sort), Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, itemsOf)
	}},

	{[]string{"organization-subject-mapping", "create"}, "createOrganizationSubjectMapping", func(a *app, args []string) error {
		fs := a.flags("organization-subject-mapping create")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		var m mappingFlags
		m.register(fs)
		if _, err := parse(fs, args, 0); err != nil {
			return err
		}
		if err := m.check("organization-subject-mapping create"); err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		out, err := a.client.CreateOrganizationSubjectMapping(a.ctx, adminapi.CreateOrganizationSubjectMappingInput{Organization: oid, Body: adminapi.OrganizationSubjectMappingCreate{Issuer: m.issuer, Subject: m.subject, ServiceAccount: m.account, Description: m.description}})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"organization-subject-mapping", "get"}, "getOrganizationSubjectMapping", func(a *app, args []string) error {
		fs := a.flags("organization-subject-mapping get")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		out, err := a.client.GetOrganizationSubjectMapping(a.ctx, adminapi.GetOrganizationSubjectMappingInput{Organization: oid, Mapping: pos[0]})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"organization-subject-mapping", "delete"}, "deleteOrganizationSubjectMapping", func(a *app, args []string) error {
		fs := a.flags("organization-subject-mapping delete")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		if _, err := a.client.DeleteOrganizationSubjectMapping(a.ctx, adminapi.DeleteOrganizationSubjectMappingInput{Organization: oid, Mapping: pos[0]}); err != nil {
			return err
		}
		return a.printNone()
	}},

	{[]string{"organization-user", "list"}, "listOrganizationUsers", func(a *app, args []string) error {
		fs := a.flags("organization-user list")
		var l listFlags
		l.register(fs)
		orgFlag := fs.String("organization", "", orgFlagUsage)
		username := fs.String("username", "", "only the user with this username")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListOrganizationUsers(a.ctx, adminapi.ListOrganizationUsersInput{Organization: oid, State: adminapi.UserState(l.state), Username: *username, Sort: adminapi.UserSort(l.sort), Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, itemsOf)
	}},

	{[]string{"organization-user", "create"}, "createOrganizationUser", func(a *app, args []string) error {
		fs := a.flags("organization-user create")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		display := fs.String("display-name", "", "display name")
		email := fs.String("email", "", "e-mail address")
		var roles multi
		fs.Var(&roles, "role", "organization role (repeatable)")
		passwordOut := fs.String("password-out", "", "write the first password to this new file (mode 0600) instead of printing it")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		out, err := openSecretOut(*passwordOut, "password")
		if err != nil {
			return err
		}
		res, err := a.client.CreateOrganizationUser(a.ctx, adminapi.CreateOrganizationUserInput{Organization: oid, Body: adminapi.OrganizationUserCreate{Username: pos[0], DisplayName: *display, Email: *email, Roles: roles}})
		if err != nil {
			out.abandon()
			return err
		}
		return a.printCreatedAccount(res.InitialPassword, out, res, func() error { return a.printResource(res.User) }, func() { res.InitialPassword = "" })
	}},

	{[]string{"organization-user", "get"}, "getOrganizationUser", func(a *app, args []string) error {
		fs := a.flags("organization-user get")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		tenant := fs.String("tenant", "", "read the membership of the user in this tenant (ID or name) instead of the user")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		if *tenant != "" {
			oid, tid, err := a.organizationTenant(*orgFlag, *tenant)
			if err != nil {
				return err
			}
			m, err := a.client.GetOrganizationUserMembership(a.ctx, adminapi.GetOrganizationUserMembershipInput{Organization: oid, User: pos[0], Tenant: tid})
			if err != nil {
				return err
			}
			return a.printResource(m)
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		out, err := a.client.GetOrganizationUser(a.ctx, adminapi.GetOrganizationUserInput{Organization: oid, User: pos[0]})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"organization-user", "update"}, "updateOrganizationUser", func(a *app, args []string) error {
		fs := a.flags("organization-user update")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		display := fs.String("display-name", "", "new display name")
		email := fs.String("email", "", "new e-mail address")
		var roles multi
		fs.Var(&roles, "role", "organization role (repeatable; replaces the set)")
		noRoles := fs.Bool("no-roles", false, "remove every role")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		var body adminapi.OrganizationUserUpdate
		if given(fs, "display-name") {
			body.DisplayName = adminapi.Some(*display)
		}
		if given(fs, "email") {
			body.Email = adminapi.Some(*email)
		}
		switch {
		case *noRoles && len(roles) > 0:
			return usagef("--no-roles cannot be combined with --role")
		case *noRoles:
			body.Roles = adminapi.Some([]string{})
		case len(roles) > 0:
			body.Roles = adminapi.Some([]string(roles))
		}
		if !body.DisplayName.Set && !body.Email.Set && !body.Roles.Set {
			return usagef("organization-user update needs a member to change")
		}
		if err := a.connect(); err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		out, err := a.client.UpdateOrganizationUser(a.ctx, adminapi.UpdateOrganizationUserInput{Organization: oid, User: pos[0], Body: body})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	orgUserAction("disable", "disableOrganizationUser", func(a *app, org, user, reason string) (any, error) {
		return a.client.DisableOrganizationUser(a.ctx, adminapi.DisableOrganizationUserInput{Organization: org, User: user, Body: adminapi.Reason{Reason: reason}})
	}),
	orgUserAction("enable", "enableOrganizationUser", func(a *app, org, user, reason string) (any, error) {
		return a.client.EnableOrganizationUser(a.ctx, adminapi.EnableOrganizationUserInput{Organization: org, User: user, Body: adminapi.Reason{Reason: reason}})
	}),
	orgUserAction("unlock", "unlockOrganizationUser", func(a *app, org, user, reason string) (any, error) {
		return a.client.UnlockOrganizationUser(a.ctx, adminapi.UnlockOrganizationUserInput{Organization: org, User: user, Body: adminapi.Reason{Reason: reason}})
	}),
	orgUserAction("revoke-sessions", "revokeOrganizationUserSessions", func(a *app, org, user, reason string) (any, error) {
		return a.client.RevokeOrganizationUserSessions(a.ctx, adminapi.RevokeOrganizationUserSessionsInput{Organization: org, User: user, Body: adminapi.Reason{Reason: reason}})
	}),

	{[]string{"organization-user", "reset-password"}, "resetOrganizationUserPassword", func(a *app, args []string) error {
		fs := a.flags("organization-user reset-password")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		reason := fs.String("reason", "", "recorded in the audit logs")
		passwordOut := fs.String("password-out", "", "write the new password to this new file (mode 0600) instead of printing it")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		oid, err := a.organizationOf(*orgFlag)
		if err != nil {
			return err
		}
		out, err := openSecretOut(*passwordOut, "password")
		if err != nil {
			return err
		}
		res, err := a.client.ResetOrganizationUserPassword(a.ctx, adminapi.ResetOrganizationUserPasswordInput{Organization: oid, User: pos[0], Body: adminapi.Reason{Reason: *reason}})
		if err != nil {
			out.abandon()
			return err
		}
		return a.printCreatedAccount(res.InitialPassword, out, res, func() error { return a.printResource(res.User) }, func() { res.InitialPassword = "" })
	}},

	{[]string{"organization-user", "set-membership"}, "putOrganizationUserMembership", func(a *app, args []string) error {
		fs := a.flags("organization-user set-membership")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		tenant := fs.String("tenant", "", "tenant ID or name (required)")
		var roles multi
		fs.Var(&roles, "role", "role in the tenant (repeatable; replaces the set)")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		if *tenant == "" || len(roles) == 0 {
			return usagef("organization-user set-membership needs --tenant and --role")
		}
		oid, tid, err := a.organizationTenant(*orgFlag, *tenant)
		if err != nil {
			return err
		}
		out, err := a.client.PutOrganizationUserMembership(a.ctx, adminapi.PutOrganizationUserMembershipInput{Organization: oid, User: pos[0], Tenant: tid, Body: adminapi.OrganizationUserMembershipPut{Roles: roles}})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"organization-user", "remove-membership"}, "deleteOrganizationUserMembership", func(a *app, args []string) error {
		fs := a.flags("organization-user remove-membership")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		tenant := fs.String("tenant", "", "tenant ID or name (required)")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		if *tenant == "" {
			return usagef("organization-user remove-membership needs --tenant")
		}
		oid, tid, err := a.organizationTenant(*orgFlag, *tenant)
		if err != nil {
			return err
		}
		if _, err := a.client.DeleteOrganizationUserMembership(a.ctx, adminapi.DeleteOrganizationUserMembershipInput{Organization: oid, User: pos[0], Tenant: tid}); err != nil {
			return err
		}
		return a.printNone()
	}},

	{[]string{"organization-support", "list"}, "listOrganizationSupportActions", func(a *app, args []string) error {
		fs := a.flags("organization-support list")
		var l listFlags
		l.register(fs)
		orgFlag := fs.String("organization", "", orgFlagUsage)
		tenant := fs.String("tenant", "", "tenant ID or name (required)")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		if *tenant == "" {
			return usagef("organization-support list needs --tenant")
		}
		oid, tid, err := a.organizationTenant(*orgFlag, *tenant)
		if err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListOrganizationSupportActions(a.ctx, adminapi.ListOrganizationSupportActionsInput{Organization: oid, Tenant: tid, State: adminapi.SupportActionFilter(l.state), Sort: adminapi.SupportActionSort(l.sort), Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, itemsOf)
	}},

	{[]string{"organization-support", "open"}, "openOrganizationSupportAction", func(a *app, args []string) error {
		fs := a.flags("organization-support open")
		orgFlag := fs.String("organization", "", orgFlagUsage)
		tenant := fs.String("tenant", "", "tenant ID or name (required)")
		reason := fs.String("reason", "", "recorded in the audit log of the tenant (required)")
		duration := fs.String("duration", "", "how long the action lasts, e.g. 30m; the default is support.max_duration")
		var perms multi
		fs.Var(&perms, "permission", "a permission of the action (repeatable)")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		if *tenant == "" {
			return usagef("organization-support open needs --tenant")
		}
		if err := requireReason("organization-support open", *reason); err != nil {
			return err
		}
		seconds := 0
		if *duration != "" {
			d, err := time.ParseDuration(*duration)
			if err != nil || d < time.Second || d%time.Second != 0 {
				return usagef("--duration must be a whole number of seconds, like 30m or 1h")
			}
			seconds = int(d / time.Second)
		}
		oid, tid, err := a.organizationTenant(*orgFlag, *tenant)
		if err != nil {
			return err
		}
		out, err := a.client.OpenOrganizationSupportAction(a.ctx, adminapi.OpenOrganizationSupportActionInput{Organization: oid, Tenant: tid, Body: adminapi.SupportActionOpen{Reason: *reason, Permissions: []string(perms), DurationSeconds: seconds}})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	tenantAction("organization-support", "get", "getOrganizationSupportAction", false, func(a *app, org, tenant, id, _ string) (any, error) {
		return a.client.GetOrganizationSupportAction(a.ctx, adminapi.GetOrganizationSupportActionInput{Organization: org, Tenant: tenant, Action: id})
	}),
	tenantAction("organization-support", "close", "closeOrganizationSupportAction", false, func(a *app, org, tenant, id, reason string) (any, error) {
		return a.client.CloseOrganizationSupportAction(a.ctx, adminapi.CloseOrganizationSupportActionInput{Organization: org, Tenant: tenant, Action: id, Body: adminapi.Reason{Reason: reason}})
	}),

	{[]string{"organization-credential", "list"}, "listOrganizationTenantCredentials", func(a *app, args []string) error {
		fs := a.flags("organization-credential list")
		var l listFlags
		l.register(fs)
		orgFlag := fs.String("organization", "", orgFlagUsage)
		tenant := fs.String("tenant", "", "tenant ID or name (required)")
		provider := fs.String("provider", "", "only the credentials of this provider")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		if *tenant == "" {
			return usagef("organization-credential list needs --tenant")
		}
		oid, tid, err := a.organizationTenant(*orgFlag, *tenant)
		if err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListOrganizationTenantCredentials(a.ctx, adminapi.ListOrganizationTenantCredentialsInput{Organization: oid, Tenant: tid, State: adminapi.CredentialState(l.state), Provider: *provider, Sort: adminapi.Sort(l.sort), Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, itemsOf)
	}},

	tenantAction("organization-credential", "get", "getOrganizationTenantCredential", false, func(a *app, org, tenant, id, _ string) (any, error) {
		return a.client.GetOrganizationTenantCredential(a.ctx, adminapi.GetOrganizationTenantCredentialInput{Organization: org, Tenant: tenant, Credential: id})
	}),
	tenantAction("organization-credential", "disable", "disableOrganizationTenantCredential", true, func(a *app, org, tenant, id, reason string) (any, error) {
		return a.client.DisableOrganizationTenantCredential(a.ctx, adminapi.DisableOrganizationTenantCredentialInput{Organization: org, Tenant: tenant, Credential: id, Body: adminapi.RequiredReason{Reason: reason}})
	}),
	tenantAction("organization-credential", "revoke", "revokeOrganizationTenantCredential", true, func(a *app, org, tenant, id, reason string) (any, error) {
		return a.client.RevokeOrganizationTenantCredential(a.ctx, adminapi.RevokeOrganizationTenantCredentialInput{Organization: org, Tenant: tenant, Credential: id, Body: adminapi.RequiredReason{Reason: reason}})
	}),
}

// removedHint is the message of a removed command, or "" when the words name none.
func removedHint(args []string) string {
	if len(args) < 2 {
		return ""
	}
	if to, ok := removedCommands[args[0]+" "+args[1]]; ok {
		return fmt.Sprintf("%s %s was removed: use %s", args[0], args[1], to)
	}
	return ""
}
