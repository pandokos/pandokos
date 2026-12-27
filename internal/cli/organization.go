package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/secret"
)

func init() { commands = append(commands, organizationCommands...) }

// organizationCommands are the commands of sprint 13.1 that the platform uses on organizations: their life, their
// administrator keys and the key-encryption key of each, and those that an organization uses on itself: its keys and
// its audit log. The tenant commands use the routes of the organization when the key is an organization key.
var organizationCommands = []command{
	{[]string{"organization", "list"}, "listOrganizations", func(a *app, args []string) error {
		fs := a.flags("organization list")
		var l listFlags
		l.register(fs)
		name := fs.String("name", "", "only the organization with this name")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListOrganizations(a.ctx, adminapi.ListOrganizationsInput{State: adminapi.OrganizationState(l.state), Name: *name, Sort: adminapi.NamedSort(l.sort), Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, func(items []any) any { return map[string]any{"items": items} })
	}},

	{[]string{"organization", "get"}, "getOrganization", func(a *app, args []string) error {
		fs := a.flags("organization get")
		pos, err := parseRange(fs, args, 0, 1)
		if err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		if a.orgKey { // an organization reads its own
			o, err := a.client.GetOwnOrganization(a.ctx, adminapi.GetOwnOrganizationInput{})
			if err != nil {
				return err
			}
			return a.printResource(o)
		}
		if len(pos) != 1 {
			return usagef("organization get takes 1 argument, the organization")
		}
		o, err := a.client.GetOrganization(a.ctx, adminapi.GetOrganizationInput{Organization: pos[0]})
		if err != nil {
			return err
		}
		return a.printResource(o)
	}},

	{[]string{"organization", "create"}, "createOrganization", func(a *app, args []string) error {
		fs := a.flags("organization create")
		display := fs.String("display-name", "", "display name")
		maxTenants := fs.Int("max-tenants", -1, "the number of tenants it may have (required)")
		currency := fs.String("billing-currency", "", "ISO 4217 code of its billing currency (default: the installation's)")
		description := fs.String("administrator-description", "", "description of its first administrator key")
		expires := fs.String("administrator-key-expires-at", "", "expiry of the first administrator key (RFC 3339)")
		keyFile := fs.String("administrator-key-out", "", "write the first administrator key to this new file")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		if *maxTenants < 0 {
			return usagef("organization create needs --max-tenants")
		}
		exp, err := parseTime("--administrator-key-expires-at", *expires)
		if err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		out, err := openKeyOut(*keyFile)
		if err != nil {
			return err
		}
		res, err := a.client.CreateOrganization(a.ctx, adminapi.CreateOrganizationInput{Body: adminapi.OrganizationCreate{
			Name: pos[0], DisplayName: *display, MaxTenants: *maxTenants, BillingCurrency: *currency,
			Administrator: &adminapi.OrganizationAdministrator{Description: *description, ExpiresAt: exp}}})
		if err != nil {
			out.abandon()
			return err
		}
		if res.AdministratorKey == nil { // only an idempotent replay leaves the key out; the CLI sends no Idempotency-Key
			res.AdministratorKey = &adminapi.OrganizationAdministratorKey{}
		}
		secret := res.AdministratorKey.Key
		return a.printCreated(func() error {
			if err := a.printResource(res.Organization); err != nil {
				return err
			}
			fmt.Fprintf(a.stdout, "administrator_key_id: %s\n", res.AdministratorKey.KeyID)
			return nil
		}, res, secret, out, func() { res.AdministratorKey.Key = "" })
	}},

	{[]string{"organization", "update"}, "updateOrganization", func(a *app, args []string) error {
		fs := a.flags("organization update")
		name := fs.String("name", "", "new name")
		display := fs.String("display-name", "", "new display name")
		maxTenants := fs.Int("max-tenants", 0, "new maximum of tenants")
		currency := fs.String("billing-currency", "", "new billing currency; empty is the installation's default")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		body := adminapi.OrganizationUpdate{Name: nonEmpty(*name)}
		if given(fs, "display-name") {
			body.DisplayName = adminapi.Some(*display)
		}
		if given(fs, "max-tenants") {
			body.MaxTenants = adminapi.Some(*maxTenants)
		}
		if given(fs, "billing-currency") {
			body.BillingCurrency = adminapi.Some(*currency)
		}
		if !body.Name.Set && !body.DisplayName.Set && !body.MaxTenants.Set && !body.BillingCurrency.Set {
			return usagef("organization update needs --name, --display-name, --max-tenants or --billing-currency")
		}
		o, err := a.client.UpdateOrganization(a.ctx, adminapi.UpdateOrganizationInput{Organization: pos[0], Body: body})
		if err != nil {
			return err
		}
		return a.printResource(o)
	}},

	{[]string{"organization", "suspend"}, "suspendOrganization", func(a *app, args []string) error {
		fs := a.flags("organization suspend")
		reason := fs.String("reason", "", "recorded in the audit logs (required)")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		if err := requireReason("organization suspend", *reason); err != nil {
			return err
		}
		o, err := a.client.SuspendOrganization(a.ctx, adminapi.SuspendOrganizationInput{Organization: pos[0], Body: adminapi.RequiredReason{Reason: *reason}})
		if err != nil {
			return err
		}
		return a.printResource(o)
	}},

	{[]string{"organization", "reactivate"}, "reactivateOrganization", func(a *app, args []string) error {
		fs := a.flags("organization reactivate")
		reason := fs.String("reason", "", "recorded in the audit logs (required)")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		if err := requireReason("organization reactivate", *reason); err != nil {
			return err
		}
		o, err := a.client.ReactivateOrganization(a.ctx, adminapi.ReactivateOrganizationInput{Organization: pos[0], Body: adminapi.RequiredReason{Reason: *reason}})
		if err != nil {
			return err
		}
		return a.printResource(o)
	}},

	{[]string{"organization", "delete"}, "requestOrganizationDeletion", func(a *app, args []string) error {
		fs := a.flags("organization delete")
		confirm := fs.String("confirm-name", "", "the name of the organization, as a confirmation (required)")
		reason := fs.String("reason", "", "recorded in the audit logs (required)")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		if err := requireReason("organization delete", *reason); err != nil {
			return err
		}
		if *confirm == "" {
			return usagef("organization delete needs --confirm-name")
		}
		o, err := a.client.RequestOrganizationDeletion(a.ctx, adminapi.RequestOrganizationDeletionInput{Organization: pos[0], Body: adminapi.OrganizationDeletionRequest{Reason: *reason, ConfirmName: *confirm}})
		if err != nil {
			return err
		}
		return a.printResource(o)
	}},

	{[]string{"organization", "administrator"}, "createOrganizationAdministrator", func(a *app, args []string) error {
		fs := a.flags("organization administrator")
		name := fs.String("name", "", "name of the service account (default admin)")
		description := fs.String("description", "", "description of the key")
		expires := fs.String("expires-at", "", "expiry of the key (RFC 3339)")
		keyFile := fs.String("key-out", "", "write the key to this new file")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		exp, err := parseTime("--expires-at", *expires)
		if err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		out, err := openKeyOut(*keyFile)
		if err != nil {
			return err
		}
		res, err := a.client.CreateOrganizationAdministrator(a.ctx, adminapi.CreateOrganizationAdministratorInput{Organization: pos[0], Body: adminapi.OrganizationAdministrator{Name: *name, Description: *description, ExpiresAt: exp}})
		if err != nil {
			out.abandon()
			return err
		}
		if res.AdministratorKey == nil {
			res.AdministratorKey = &adminapi.OrganizationAdministratorKey{}
		}
		secret := res.AdministratorKey.Key
		return a.printCreated(func() error {
			res.AdministratorKey.Key = ""
			return a.printResource(res.AdministratorKey)
		}, res, secret, out, func() { res.AdministratorKey.Key = "" })
	}},

	{[]string{"organization", "key", "list"}, "listOrganizationKeys", func(a *app, args []string) error {
		fs := a.flags("organization key list")
		var l listFlags
		l.register(fs)
		org := fs.String("organization", "", orgFlagUsage)
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListOrganizationKeys(a.ctx, adminapi.ListOrganizationKeysInput{Organization: oid, State: adminapi.KeyState(l.state), Sort: adminapi.Sort(l.sort), Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, func(items []any) any { return map[string]any{"items": items} })
	}},

	{[]string{"organization", "key", "create"}, "createOrganizationKey", func(a *app, args []string) error {
		fs := a.flags("organization key create")
		org := fs.String("organization", "", orgFlagUsage)
		description := fs.String("description", "", "description of the key")
		account := fs.String("service-account", "", "service account of the organization whose roles the key holds: ID or name (required)")
		expires := fs.String("expires-at", "", "expiry of the key (RFC 3339)")
		keyFile := fs.String("key-out", "", "write the key to this new file")
		if _, err := parse(fs, args, 0); err != nil {
			return err
		}
		if *account == "" {
			return usagef("organization key create needs --service-account")
		}
		exp, err := parseTime("--expires-at", *expires)
		if err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		out, err := openKeyOut(*keyFile)
		if err != nil {
			return err
		}
		res, err := a.client.CreateOrganizationKey(a.ctx, adminapi.CreateOrganizationKeyInput{Organization: oid,
			Body: adminapi.OrganizationAPIKeyCreate{Description: *description, ServiceAccount: *account, ExpiresAt: exp}})
		if err != nil {
			out.abandon()
			return err
		}
		secret := res.Key
		return a.printCreated(func() error {
			res.Key = ""
			return a.printResource(res)
		}, res, secret, out, func() { res.Key = "" })
	}},

	{[]string{"organization", "key", "revoke"}, "revokeOrganizationKey", func(a *app, args []string) error {
		fs := a.flags("organization key revoke")
		org := fs.String("organization", "", orgFlagUsage)
		reason := fs.String("reason", "", "recorded in the audit log")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		k, err := a.client.RevokeOrganizationKey(a.ctx, adminapi.RevokeOrganizationKeyInput{Organization: oid, Key: pos[0], Body: adminapi.Reason{Reason: *reason}})
		if err != nil {
			return err
		}
		return a.printResource(k)
	}},

	{[]string{"organization", "audit", "list"}, "listOrganizationAuditEvents", func(a *app, args []string) error {
		fs := a.flags("organization audit list")
		var l listFlags
		l.registerPaging(fs)
		org := fs.String("organization", "", orgFlagUsage)
		var f auditFilters
		f.register(fs, false)
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		if err := f.check(); err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListOrganizationAuditEvents(a.ctx, adminapi.ListOrganizationAuditEventsInput{Organization: oid, Limit: l.limit, Cursor: cursor,
				From: f.from, To: f.to, Action: f.action, ResourceType: f.resourceType, ResourceID: f.resourceID, ActorType: adminapi.AuditActorType(f.actorType),
				ActorID: f.actorID, Outcome: adminapi.AuditOutcome(f.outcome), RequestID: f.requestID})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, itemsOf)
	}},

	{[]string{"organization", "audit", "head"}, "getOrganizationAuditHead", func(a *app, args []string) error {
		fs := a.flags("organization audit head")
		org := fs.String("organization", "", orgFlagUsage)
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		h, err := a.client.GetOrganizationAuditHead(a.ctx, adminapi.GetOrganizationAuditHeadInput{Organization: oid})
		if err != nil {
			return err
		}
		return a.printResource(h)
	}},

	{[]string{"organization", "audit", "export"}, "exportOrganizationAudit", func(a *app, args []string) error {
		fs := a.flags("organization audit export")
		org := fs.String("organization", "", orgFlagUsage)
		fromSeq := fs.Int("from-seq", 0, "first sequence number (default: the first row kept)")
		toSeq := fs.Int("to-seq", 0, "last sequence number (default: the head when the export starts)")
		out := fs.String("out", "", "write to this file (through FILE.partial) instead of standard output")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		if *fromSeq < 0 || *toSeq < 0 {
			return usagef("--from-seq and --to-seq must be positive")
		}
		oid, err := a.organizationOf(*org)
		if err != nil {
			return err
		}
		return a.writeExport(*out, func(w io.Writer) error {
			body, err := a.client.ExportOrganizationAudit(a.ctx, adminapi.ExportOrganizationAuditInput{Organization: oid, FromSeq: *fromSeq, ToSeq: *toSeq})
			if err != nil {
				return err
			}
			defer body.Body.Close()
			_, err = io.Copy(w, body.Body)
			return err
		})
	}},

	{[]string{"kek", "list"}, "listOrganizationKeyVersions", func(a *app, args []string) error {
		fs := a.flags("kek list")
		org := fs.String("organization", "", "ID or name of the organization (required)")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		if *org == "" {
			return usagef("kek list needs --organization")
		}
		out, err := a.client.ListOrganizationKeyVersions(a.ctx, adminapi.ListOrganizationKeyVersionsInput{Organization: *org})
		if err != nil {
			return err
		}
		if a.output == "json" {
			return a.printJSON(out)
		}
		a.printTable(toAny(out.Items))
		if k := out.TransitKey; k != nil {
			fmt.Fprintf(a.stdout, "transit key: %s (%s)\n", visible(k.Name), visible(strings.ReplaceAll(string(k.State), "_", " ")))
		}
		return nil
	}},

	{[]string{"kek", "rotate"}, "rotateOrganizationKey", func(a *app, args []string) error {
		fs := a.flags("kek rotate")
		org := fs.String("organization", "", "ID or name of the organization (required)")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		if *org == "" {
			return usagef("kek rotate needs --organization")
		}
		v, err := a.client.RotateOrganizationKey(a.ctx, adminapi.RotateOrganizationKeyInput{Organization: *org})
		if err != nil {
			return err
		}
		return a.printResource(v)
	}},
}

// orgFlagUsage is the help of --organization on the commands that an organization's key uses.
const orgFlagUsage = "ID or name of the organization (default: the organization of an organization's key)"

// organizationOf is the organization a command acts on: the one named, or the organization of the key.
func (a *app) organizationOf(named string) (string, error) {
	if named != "" {
		return named, nil
	}
	if !a.orgKey {
		return "", usagef("--organization is required with a key that is not an organization's")
	}
	o, err := a.client.GetOwnOrganization(a.ctx, adminapi.GetOwnOrganizationInput{})
	if err != nil {
		return "", err
	}
	return o.ID, nil
}

// noOrganizationFlag refuses --organization on a command that the platform's routes serve.
func (a *app) noOrganizationFlag(named string) error {
	if named != "" {
		return usagef("--organization is for the key of an organization: the platform's key names the tenant")
	}
	return nil
}

// organizationTenant resolves the organization and the tenant, given by ID or by name, of a command that uses the
// organization's routes.
func (a *app) organizationTenant(org, v string) (organizationID, tenantID string, err error) {
	if organizationID, err = a.organizationOf(org); err != nil {
		return "", "", err
	}
	if reUUID.MatchString(v) {
		return organizationID, v, nil
	}
	in := adminapi.ListOrganizationTenantsInput{Organization: organizationID}
	for page := 0; page < maxNamePages; page++ {
		l, err := a.client.ListOrganizationTenants(a.ctx, in)
		if err != nil {
			return "", "", err
		}
		for _, t := range l.Items {
			if t.Name == v && t.State != adminapi.TenantStateDeleted {
				return organizationID, t.ID, nil
			}
		}
		if l.NextCursor == "" {
			break
		}
		in.Cursor = l.NextCursor
	}
	return "", "", fmt.Errorf("no tenant named %q", v)
}

// alsoServes names, for the commands that serve both the platform and an organization's key, the operation of the
// organization that the command calls for such a key: T-219 counts it as covered.
var alsoServes = map[string]string{
	"listTenants":           "listOrganizationTenants",
	"getTenant":             "getOrganizationTenant",
	"suspendTenant":         "suspendOrganizationTenant",
	"reactivateTenant":      "reactivateOrganizationTenant",
	"requestTenantDeletion": "requestOrganizationTenantDeletion",
	"getTenantDeletion":     "getOrganizationTenantDeletion",
	"cancelTenantDeletion":  "cancelOrganizationTenantDeletion",
	"getOrganization":       "getOwnOrganization",
	"getOrganizationUser":   "getOrganizationUserMembership",
}

func init() { commands = append(commands, signinProviderCommands...) }

// repeated is a flag that may be given more than once.
type repeated []string

func (r *repeated) String() string     { return strings.Join(*r, ",") }
func (r *repeated) Set(v string) error { *r = append(*r, v); return nil }

// readSigninSecret reads the client secret from the file, or from standard input for "-". It is the only way a
// command receives it: no flag carries the secret.
func readSigninSecret(path string) (string, error) {
	var (
		sec secret.Secret
		err error
	)
	if path == "-" {
		sec, err = secret.Read(os.Stdin)
	} else {
		sec, err = secret.ReadFile(path)
	}
	if err != nil {
		return "", usagef("--client-secret-file: %v", err)
	}
	return sec.Reveal(), nil // the request body is the one place where the secret is revealed
}

// signinProviderCommands are the commands of an organization on its sign-in provider (sprint 13.4).
var signinProviderCommands = []command{
	{[]string{"organization", "signin-provider", "show"}, "getOrganizationSigninProvider", func(a *app, args []string) error {
		fs := a.flags("organization signin-provider show")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		p, err := a.client.GetOrganizationSigninProvider(a.ctx, adminapi.GetOrganizationSigninProviderInput{Organization: pos[0]})
		if err != nil {
			return err
		}
		return a.printResource(p)
	}},

	{[]string{"organization", "signin-provider", "set"}, "putOrganizationSigninProvider", func(a *app, args []string) error {
		fs := a.flags("organization signin-provider set")
		issuer := fs.String("issuer", "", "issuer URL of the provider (required)")
		clientID := fs.String("client-id", "", "client ID registered at the provider (required)")
		secretFile := fs.String("client-secret-file", "", "file with the client secret, - for standard input (required the first time; left out, the secret is kept)")
		clientAuth := fs.String("client-auth", "", "how the client authenticates: basic (default) or post")
		var scopes, algorithms, rules repeated
		fs.Var(&scopes, "scope", "scope to request; repeat for several (default openid, profile, email)")
		fs.Var(&algorithms, "algorithm", "accepted signing algorithm; repeat for several (default RS256, ES256)")
		nameClaim := fs.String("name-claim", "", "claim with the display name")
		emailClaim := fs.String("email-claim", "", "claim with the email address")
		groupsClaim := fs.String("groups-claim", "", "claim with the groups")
		fs.Var(&rules, "rule", "group rule, organization:ROLE=GROUP or tenant:TENANT:ROLE=GROUP; repeat for several")
		autoProvision := fs.Bool("auto-provision", false, "create the people who sign in for the first time")
		display := fs.String("display-name", "", "name of the provider on the sign-in page")
		disabled := fs.Bool("disabled", false, "register the provider switched off")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		if *issuer == "" || *clientID == "" {
			return usagef("organization signin-provider set needs --issuer and --client-id")
		}
		body := adminapi.OrganizationSigninProviderPut{Issuer: *issuer, ClientID: *clientID, ClientAuth: adminapi.SigninClientAuth(*clientAuth),
			Scopes: scopes, Algorithms: algorithms, NameClaim: *nameClaim, EmailClaim: *emailClaim, GroupsClaim: *groupsClaim, GroupRules: rules,
			AutoProvision: *autoProvision, DisplayName: *display, Enabled: !*disabled}
		if *secretFile != "" {
			if body.ClientSecret, err = readSigninSecret(*secretFile); err != nil {
				return err
			}
		}
		if err := a.connect(); err != nil {
			return err
		}
		p, err := a.client.PutOrganizationSigninProvider(a.ctx, adminapi.PutOrganizationSigninProviderInput{Organization: pos[0], Body: body})
		if err != nil {
			return err
		}
		return a.printResource(p)
	}},

	{[]string{"organization", "signin-provider", "delete"}, "deleteOrganizationSigninProvider", func(a *app, args []string) error {
		fs := a.flags("organization signin-provider delete")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		p, err := a.client.DeleteOrganizationSigninProvider(a.ctx, adminapi.DeleteOrganizationSigninProviderInput{Organization: pos[0]})
		if err != nil {
			return err
		}
		return a.printResource(p)
	}},
}
