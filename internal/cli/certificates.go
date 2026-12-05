package cli

import (
	"fmt"

	"github.com/pandokos/pandokos/internal/adminapi"
)

func init() { commands = append(commands, certificateCommands...) }

// certificateKind reads --kind, which names the kind of identity a scope covers.
func certificateKind(v string) (adminapi.CertificateKind, error) {
	switch k := adminapi.CertificateKind(v); k {
	case adminapi.CertificateKindUri, adminapi.CertificateKindDns:
		return k, nil
	}
	return "", usagef("--kind must be uri or dns")
}

// certificateCommands are the commands of the certificate scopes (the platform's) and of the certificate mappings
// (the tenant's).
var certificateCommands = []command{
	{[]string{"certificate-scope", "list"}, "listCertificateScopes", func(a *app, args []string) error {
		fs := a.flags("certificate-scope list")
		var l listFlags
		l.registerSorted(fs)
		tenantFlag := fs.String("tenant", "", "only the scopes of this tenant (ID or name)")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		tid := ""
		if *tenantFlag != "" {
			var err error
			if tid, err = a.resolveTenant(*tenantFlag); err != nil {
				return err
			}
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListCertificateScopes(a.ctx, adminapi.ListCertificateScopesInput{Tenant: tid, Sort: adminapi.Sort(l.sort), Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, itemsOf)
	}},

	{[]string{"certificate-scope", "create"}, "createCertificateScope", func(a *app, args []string) error {
		fs := a.flags("certificate-scope create")
		tenantFlag := fs.String("tenant", "", "tenant that owns the identities (ID or name, required)")
		kind := fs.String("kind", "", "uri or dns (required)")
		pattern := fs.String("pattern", "", "an exact identity, a URI prefix ending in \"/\" or a DNS suffix starting with \".\" (required)")
		desc := fs.String("description", "", "description")
		disabled := fs.Bool("disabled", false, "make the scope disabled")
		if _, err := parse(fs, args, 0); err != nil {
			return err
		}
		if *tenantFlag == "" || *pattern == "" {
			return usagef("--tenant, --kind and --pattern are required")
		}
		k, err := certificateKind(*kind)
		if err != nil {
			return err
		}
		if err := a.connect(); err != nil {
			return err
		}
		tid, err := a.resolveTenant(*tenantFlag)
		if err != nil {
			return err
		}
		out, err := a.client.CreateCertificateScope(a.ctx, adminapi.CreateCertificateScopeInput{Body: adminapi.CertificateScopeCreate{
			TenantID: tid, Kind: k, Pattern: *pattern, Description: *desc, Enabled: !*disabled}})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"certificate-scope", "get"}, "getCertificateScope", func(a *app, args []string) error {
		pos, err := a.begin(a.flags("certificate-scope get"), args, 1)
		if err != nil {
			return err
		}
		out, err := a.client.GetCertificateScope(a.ctx, adminapi.GetCertificateScopeInput{Scope: pos[0]})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"certificate-scope", "update"}, "updateCertificateScope", func(a *app, args []string) error {
		fs := a.flags("certificate-scope update")
		desc := fs.String("description", "", "description")
		enable := fs.Bool("enable", false, "enable the scope")
		disable := fs.Bool("disable", false, "disable the scope")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		if *enable && *disable {
			return usagef("--enable and --disable cannot be used together")
		}
		var b adminapi.CertificateScopeUpdate
		if given(fs, "description") {
			b.Description = adminapi.Some(*desc)
		}
		switch {
		case *enable:
			b.Enabled = adminapi.Some(true)
		case *disable:
			b.Enabled = adminapi.Some(false)
		}
		if !b.Description.Set && !b.Enabled.Set {
			return usagef("an update needs at least one flag")
		}
		if err := a.connect(); err != nil {
			return err
		}
		out, err := a.client.UpdateCertificateScope(a.ctx, adminapi.UpdateCertificateScopeInput{Scope: pos[0], Body: b})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"certificate-scope", "delete"}, "deleteCertificateScope", func(a *app, args []string) error {
		pos, err := a.begin(a.flags("certificate-scope delete"), args, 1)
		if err != nil {
			return err
		}
		if _, err := a.client.DeleteCertificateScope(a.ctx, adminapi.DeleteCertificateScopeInput{Scope: pos[0]}); err != nil {
			return err
		}
		if a.output != "json" {
			fmt.Fprintf(a.stdout, "certificate scope %s deleted\n", pos[0])
		}
		return nil
	}},

	{[]string{"certificate-mapping", "list"}, "listCertificateMappings", func(a *app, args []string) error {
		fs := a.flags("certificate-mapping list")
		var l listFlags
		l.registerSorted(fs)
		tenantFlag := fs.String("tenant", "", "tenant ID or name")
		scope := fs.String("scope", "", "only mappings in this scope (ID)")
		account := fs.String("service-account", "", "only mappings to this service account (ID or name)")
		identity := fs.String("identity", "", "only the mapping of this identity")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		tid, err := a.resolveTenant(*tenantFlag)
		if err != nil {
			return err
		}
		sa := ""
		if *account != "" {
			if sa, err = a.resolveServiceAccount(tid, *account); err != nil {
				return err
			}
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListCertificateMappings(a.ctx, adminapi.ListCertificateMappingsInput{Tenant: tid, Scope: *scope, ServiceAccount: sa, Identity: *identity,
				Sort: adminapi.Sort(l.sort), Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, itemsOf)
	}},

	{[]string{"certificate-mapping", "scopes"}, "listTenantCertificateScopes", func(a *app, args []string) error {
		fs := a.flags("certificate-mapping scopes")
		var l listFlags
		l.registerSorted(fs)
		tenantFlag := fs.String("tenant", "", "tenant ID or name")
		if _, err := a.begin(fs, args, 0); err != nil {
			return err
		}
		tid, err := a.resolveTenant(*tenantFlag)
		if err != nil {
			return err
		}
		return a.paged(&l, func(cursor string) ([]any, string, error) {
			out, err := a.client.ListTenantCertificateScopes(a.ctx, adminapi.ListTenantCertificateScopesInput{Tenant: tid, Sort: adminapi.Sort(l.sort), Limit: l.limit, Cursor: cursor})
			if err != nil {
				return nil, "", err
			}
			return toAny(out.Items), out.NextCursor, nil
		}, itemsOf)
	}},

	{[]string{"certificate-mapping", "create"}, "createCertificateMapping", func(a *app, args []string) error {
		fs := a.flags("certificate-mapping create")
		tenantFlag := fs.String("tenant", "", "tenant ID or name")
		scope := fs.String("scope", "", "ID of the scope the identity is in (required)")
		identity := fs.String("identity", "", "the URI or DNS name of the certificate (required)")
		account := fs.String("service-account", "", "service account the identity acts as: ID or name (required)")
		desc := fs.String("description", "", "description")
		if _, err := parse(fs, args, 0); err != nil {
			return err
		}
		if *scope == "" || *identity == "" || *account == "" {
			return usagef("--scope, --identity and --service-account are required")
		}
		if err := a.connect(); err != nil {
			return err
		}
		tid, err := a.resolveTenant(*tenantFlag)
		if err != nil {
			return err
		}
		sa, err := a.resolveServiceAccount(tid, *account)
		if err != nil {
			return err
		}
		out, err := a.client.CreateCertificateMapping(a.ctx, adminapi.CreateCertificateMappingInput{Tenant: tid, Body: adminapi.CertificateMappingCreate{
			ScopeID: *scope, Identity: *identity, ServiceAccountID: sa, Description: *desc}})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"certificate-mapping", "get"}, "getCertificateMapping", func(a *app, args []string) error {
		fs := a.flags("certificate-mapping get")
		tenantFlag := fs.String("tenant", "", "tenant ID or name")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		tid, err := a.resolveTenant(*tenantFlag)
		if err != nil {
			return err
		}
		out, err := a.client.GetCertificateMapping(a.ctx, adminapi.GetCertificateMappingInput{Tenant: tid, Mapping: pos[0]})
		if err != nil {
			return err
		}
		return a.printResource(out)
	}},

	{[]string{"certificate-mapping", "delete"}, "deleteCertificateMapping", func(a *app, args []string) error {
		fs := a.flags("certificate-mapping delete")
		tenantFlag := fs.String("tenant", "", "tenant ID or name")
		pos, err := a.begin(fs, args, 1)
		if err != nil {
			return err
		}
		tid, err := a.resolveTenant(*tenantFlag)
		if err != nil {
			return err
		}
		if _, err := a.client.DeleteCertificateMapping(a.ctx, adminapi.DeleteCertificateMappingInput{Tenant: tid, Mapping: pos[0]}); err != nil {
			return err
		}
		if a.output != "json" {
			fmt.Fprintf(a.stdout, "certificate mapping %s deleted\n", pos[0])
		}
		return nil
	}},
}
