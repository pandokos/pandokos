package cli

import (
	"fmt"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

func init() { commands = append(commands, organizationCommands...) }

// organizationCommands are the commands of sprint 13.1 that the platform uses on organizations: their life, their
// administrator keys and the key-encryption key of each. The organization's own commands come with its routes.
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
		pos, err := a.begin(a.flags("organization get"), args, 1)
		if err != nil {
			return err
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

	{[]string{"organization", "administrator-key"}, "createOrganizationAdministratorKey", func(a *app, args []string) error {
		fs := a.flags("organization administrator-key")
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
		res, err := a.client.CreateOrganizationAdministratorKey(a.ctx, adminapi.CreateOrganizationAdministratorKeyInput{Organization: pos[0], Body: adminapi.OrganizationAdministrator{Description: *description, ExpiresAt: exp}})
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
