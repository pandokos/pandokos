package gwadmin

import (
	"context"
	"net/http"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// The writes of grants and ceilings by level (sprint 13.3, section 5.11): the platform writes in platform scope and its row is in
// the platform's log and in the organization's; an organization writes in its own session and its row is in its log and in the
// tenant's. A write before the conversion is refused.

// requireConverted refuses a write of governance until the operator declared the upgrade complete.
func (s *server) requireConverted(ctx context.Context) error {
	done, err := s.gate.Converted(ctx)
	if err != nil {
		return err
	}
	if !done {
		return &adminapi.RequestError{Status: http.StatusConflict, Code: adminapi.ProblemCodeUpgradePending}
	}
	return nil
}

// inOwnOrganization runs fn in the session of the organization of the caller, after checking again that the path names it, by ID or
// by name: any other organization is not found, as one that does not exist.
func (s *server) inOwnOrganization(ctx context.Context, ref string, fn func(ctx context.Context, tx store.Tx) error) error {
	p := admin.PrincipalOf(ctx)
	if p.OrganizationID.IsZero() || (ref != p.OrganizationID.String() && ref != p.OrganizationName) {
		return admin.ErrNotFound
	}
	return s.db.WithOrganization(ctx, p.OrganizationID, fn)
}

// modelNotGranted is the answer to a grant of a model the organization does not hold.
func modelNotGranted() error {
	return &adminapi.RequestError{Status: http.StatusConflict, Code: adminapi.ProblemCodeModelNotGranted}
}

// organizationByRef reads the organization that a path or a body names, by ID or by name, in platform scope. Only an active or a
// suspended organization is a target of a write: a deleted or a deleting one is not found, by ID as by name.
func organizationByRef(ctx context.Context, kq *kqueries.Queries, ref string) (kqueries.PandokosOrganization, error) {
	row, err := readOrganizationByRef(ctx, kq, ref)
	if err != nil {
		return row, err
	}
	if row.State != "active" && row.State != "suspended" {
		return kqueries.PandokosOrganization{}, admin.ErrNotFound
	}
	return row, nil
}

func readOrganizationByRef(ctx context.Context, kq *kqueries.Queries, ref string) (kqueries.PandokosOrganization, error) {
	if id, err := organization.ParseID(ref); err == nil {
		row, err := kq.GetOrganization(ctx, id.String())
		if err == nil || !admin.IsNoRowsErr(err) {
			return row, err
		}
	}
	row, err := kq.GetOrganizationByName(ctx, ref)
	if admin.IsNoRowsErr(err) {
		return row, admin.ErrNotFound
	}
	return row, err
}

// organizationNames reads, once each, the names of the organizations that rows name, in platform scope.
type organizationNames map[string]string

func (n organizationNames) of(ctx context.Context, kq *kqueries.Queries, id string) (string, error) {
	if name, ok := n[id]; ok {
		return name, nil
	}
	row, err := kq.GetOrganization(ctx, id)
	if err != nil {
		return "", err
	}
	n[id] = row.Name
	return row.Name, nil
}

// recordPlatformOnOrganization writes what the platform did to an organization's grants or ceilings in the platform's log and in the
// organization's, in the transaction of the write; tx is in platform scope.
func recordPlatformOnOrganization(ctx context.Context, tx store.Tx, organizationID string, e audit.Event) error {
	if err := audit.RecordPlatform(ctx, tx, e); err != nil {
		return err
	}
	if organizationID == "" {
		return nil
	}
	oid, err := organization.ParseID(organizationID)
	if err != nil {
		return err
	}
	return audit.RecordOrganization(ctx, tx, oid, e)
}

// organizationTenantOf resolves a tenant of the organization of the session, by ID or by name: a tenant that is another
// organization's, that does not exist or that is deleted is not found.
func organizationTenantOf(ctx context.Context, kq *kqueries.Queries, ref string) (kqueries.ListOrganizationTenantsRow, error) {
	if _, err := tenant.ParseID(ref); err == nil {
		rows, err := kq.ListOrganizationTenants(ctx, kqueries.ListOrganizationTenantsParams{Tenant: &ref, PageSize: 1})
		if err != nil {
			return kqueries.ListOrganizationTenantsRow{}, err
		}
		if len(rows) == 1 && rows[0].State != "deleted" {
			return rows[0], nil
		}
		return kqueries.ListOrganizationTenantsRow{}, admin.ErrNotFound
	}
	after := ""
	for {
		par := kqueries.ListOrganizationTenantsParams{PageSize: 200}
		if after != "" {
			par.AfterID = &after
		}
		rows, err := kq.ListOrganizationTenants(ctx, par)
		if err != nil {
			return kqueries.ListOrganizationTenantsRow{}, err
		}
		for _, r := range rows {
			if r.Name == ref && r.State != "deleted" {
				return r, nil
			}
		}
		if len(rows) < 200 {
			return kqueries.ListOrganizationTenantsRow{}, admin.ErrNotFound
		}
		after = rows[len(rows)-1].ID
	}
}

// recordOrganizationOnTenant writes what an organization did to a tenant's grants or ceilings in the organization's log and in the
// tenant's, in the transaction of the write; tx is the organization's, with the tenant bound.
func recordOrganizationOnTenant(ctx context.Context, tx store.Tx, tid tenant.ID, e audit.Event) error {
	p := admin.PrincipalOf(ctx)
	if err := audit.RecordOrganization(ctx, tx, p.OrganizationID, e); err != nil {
		return err
	}
	return audit.RecordTenant(ctx, tx, tid, e)
}

// recordOrganizationOnOrganization writes what an organization did to its own ceilings in its log, for a rule that is every tenant's.
func recordOrganizationOnOrganization(ctx context.Context, tx store.Tx, e audit.Event) error {
	return audit.RecordOrganization(ctx, tx, admin.PrincipalOf(ctx).OrganizationID, e)
}
