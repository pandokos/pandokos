package cli

// The read of the records of calls, the oversight of connections by the platform and by an organization, and the
// connections that use an application.

import (
	"flag"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

func init() { commands = append(commands, connectionOversightCommands()...) }

// pageFlags registers the flags of a list that has no state and no sort.
func pageFlags(fs *flag.FlagSet, l *listFlags) {
	fs.StringVar(&l.cursor, "cursor", "", "the next_cursor of the previous page")
	fs.IntVar(&l.limit, "limit", 0, "page size")
	fs.BoolVar(&l.all, "all", false, "follow the cursors to the end")
}

// connectionPage is what the lists of the connections of another's tenant take.
func connectionPage(fs *flag.FlagSet, l *listFlags) (status *string) {
	pageFlags(fs, l)
	fs.StringVar(&l.sort, "sort", "", "order of the items")
	return fs.String("status", "", "only connections in this status")
}

// platformStop is a command of the platform that disables or revokes a connection, with its reason.
func platformStop(verb, op string, call func(a *app, tenant, name string, reason adminapi.RequiredReason) (*adminapi.Connection, error)) command {
	return command{[]string{"tenant-connection", verb}, op, func(a *app, args []string) error {
		fs := a.flags("tenant-connection " + verb)
		tenantFlag := fs.String("tenant", "", "tenant ID or name (required with a platform key)")
		reason := fs.String("reason", "", "recorded in the audit log of the tenant and on the connection (required)")
		pos, err := parse(fs, args, 1)
		if err != nil {
			return err
		}
		if *reason == "" {
			return usagef("tenant-connection %s needs --reason", verb)
		}
		if err := a.connect(); err != nil {
			return err
		}
		tid, err := a.resolveTenant(*tenantFlag)
		if err != nil {
			return err
		}
		c, err := call(a, tid, pos[0], adminapi.RequiredReason{Reason: *reason})
		if err != nil {
			return err
		}
		return a.printResource(c)
	}}
}

func connectionOversightCommands() []command {
	return []command{
		{[]string{"connection", "calls"}, "listConnectionCalls", func(a *app, args []string) error {
			fs := a.flags("connection calls")
			tenantFlag := fs.String("tenant", "", "tenant ID or name")
			connectionName := fs.String("connection", "", "only calls through the connection of this name")
			account := fs.String("service-account", "", "only calls of the service account with this ID")
			requestID := fs.String("request-id", "", "only the record of this request")
			from := fs.String("from", "", "only calls begun at this instant or later (RFC 3339)")
			to := fs.String("to", "", "only calls begun before this instant (RFC 3339)")
			var l listFlags
			pageFlags(fs, &l)
			if _, err := a.begin(fs, args, 0); err != nil {
				return err
			}
			tid, err := a.resolveTenant(*tenantFlag)
			if err != nil {
				return err
			}
			return a.paged(&l, func(cursor string) ([]any, string, error) {
				out, err := a.client.ListConnectionCalls(a.ctx, adminapi.ListConnectionCallsInput{Tenant: tid, Connection: *connectionName,
					ServiceAccount: *account, RequestID: *requestID, From: *from, To: *to, Limit: l.limit, Cursor: cursor})
				if err != nil {
					return nil, "", err
				}
				return toAny(out.Items), out.NextCursor, nil
			}, itemsOf)
		}},

		{[]string{"tenant-connection", "list"}, "listTenantConnections", func(a *app, args []string) error {
			fs := a.flags("tenant-connection list")
			tenantFlag := fs.String("tenant", "", "tenant ID or name (required with a platform key)")
			var l listFlags
			status := connectionPage(fs, &l)
			if _, err := a.begin(fs, args, 0); err != nil {
				return err
			}
			tid, err := a.resolveTenant(*tenantFlag)
			if err != nil {
				return err
			}
			return a.paged(&l, func(cursor string) ([]any, string, error) {
				out, err := a.client.ListTenantConnections(a.ctx, adminapi.ListTenantConnectionsInput{Tenant: tid,
					Status: adminapi.ConnectionStatus(*status), Sort: adminapi.NamedSort(l.sort), Limit: l.limit, Cursor: cursor})
				if err != nil {
					return nil, "", err
				}
				return toAny(out.Items), out.NextCursor, nil
			}, itemsOf)
		}},
		{[]string{"tenant-connection", "get"}, "getTenantConnection", func(a *app, args []string) error {
			tid, name, err := a.connectionTarget(a.flags("tenant-connection get"), args)
			if err != nil {
				return err
			}
			c, err := a.client.GetTenantConnection(a.ctx, adminapi.GetTenantConnectionInput{Tenant: tid, Connection: name})
			if err != nil {
				return err
			}
			return a.printResource(c)
		}},
		platformStop("disable", "disableTenantConnection", func(a *app, tenant, name string, reason adminapi.RequiredReason) (*adminapi.Connection, error) {
			return a.client.DisableTenantConnection(a.ctx, adminapi.DisableTenantConnectionInput{Tenant: tenant, Connection: name, Body: reason})
		}),
		platformStop("revoke", "revokeTenantConnection", func(a *app, tenant, name string, reason adminapi.RequiredReason) (*adminapi.Connection, error) {
			return a.client.RevokeTenantConnection(a.ctx, adminapi.RevokeTenantConnectionInput{Tenant: tenant, Connection: name, Body: reason})
		}),

		{[]string{"organization-connection", "list"}, "listOrganizationTenantConnections", func(a *app, args []string) error {
			fs := a.flags("organization-connection list")
			orgFlag := fs.String("organization", "", orgFlagUsage)
			tenant := fs.String("tenant", "", "tenant ID or name (required)")
			var l listFlags
			status := connectionPage(fs, &l)
			if _, err := a.begin(fs, args, 0); err != nil {
				return err
			}
			if *tenant == "" {
				return usagef("organization-connection list needs --tenant")
			}
			oid, tid, err := a.organizationTenant(*orgFlag, *tenant)
			if err != nil {
				return err
			}
			return a.paged(&l, func(cursor string) ([]any, string, error) {
				out, err := a.client.ListOrganizationTenantConnections(a.ctx, adminapi.ListOrganizationTenantConnectionsInput{Organization: oid,
					Tenant: tid, Status: adminapi.ConnectionStatus(*status), Sort: adminapi.NamedSort(l.sort), Limit: l.limit, Cursor: cursor})
				if err != nil {
					return nil, "", err
				}
				return toAny(out.Items), out.NextCursor, nil
			}, itemsOf)
		}},
		tenantAction("organization-connection", "get", "getOrganizationTenantConnection", false, func(a *app, org, tenant, name, _ string) (any, error) {
			return a.client.GetOrganizationTenantConnection(a.ctx, adminapi.GetOrganizationTenantConnectionInput{Organization: org, Tenant: tenant, Connection: name})
		}),
		tenantAction("organization-connection", "disable", "disableOrganizationTenantConnection", true, func(a *app, org, tenant, name, reason string) (any, error) {
			return a.client.DisableOrganizationTenantConnection(a.ctx, adminapi.DisableOrganizationTenantConnectionInput{Organization: org,
				Tenant: tenant, Connection: name, Body: adminapi.RequiredReason{Reason: reason}})
		}),
		tenantAction("organization-connection", "revoke", "revokeOrganizationTenantConnection", true, func(a *app, org, tenant, name, reason string) (any, error) {
			return a.client.RevokeOrganizationTenantConnection(a.ctx, adminapi.RevokeOrganizationTenantConnectionInput{Organization: org,
				Tenant: tenant, Connection: name, Body: adminapi.RequiredReason{Reason: reason}})
		}),

		{[]string{"organization", "oauth-application", "connections"}, "listOrganizationOAuthApplicationConnections", func(a *app, args []string) error {
			fs := a.flags("organization oauth-application connections")
			var l listFlags
			pageFlags(fs, &l)
			pos, err := a.begin(fs, args, 2)
			if err != nil {
				return err
			}
			return a.paged(&l, func(cursor string) ([]any, string, error) {
				out, err := a.client.ListOrganizationOAuthApplicationConnections(a.ctx,
					adminapi.ListOrganizationOAuthApplicationConnectionsInput{Organization: pos[0], Name: pos[1], Limit: l.limit, Cursor: cursor})
				if err != nil {
					return nil, "", err
				}
				return toAny(out.Items), out.NextCursor, nil
			}, itemsOf)
		}},
	}
}
