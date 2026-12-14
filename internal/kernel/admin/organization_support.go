package admin

// Support actions that an organization opens in its tenants (sprint 13.2, section 5.8). The row names the organization;
// the organization's principal then acts in the tenant under it (support.go, organizationSupportPrincipal), and the
// tenant reads and ends it as it does the platform's.

import (
	"context"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// recordOrganizationSupport writes the row of an opening or a closing in the log of the tenant and in the
// organization's, in the transaction of the change.
func recordOrganizationSupport(ctx context.Context, tx store.Tx, tid tenant.ID, e audit.Event) error {
	p := PrincipalOf(ctx)
	if err := audit.RecordTenant(ctx, tx, tid, e); err != nil {
		return err
	}
	org := e
	org.Detail = map[string]any{"tenant_id": tid.String()}
	for k, v := range e.Detail {
		org.Detail[k] = v
	}
	return audit.RecordOrganization(ctx, tx, p.OrganizationID, org)
}

// ListOrganizationSupportActions lists the support actions that the organization opened in a tenant of its own.
func (s *server) ListOrganizationSupportActions(ctx context.Context, in adminapi.ListOrganizationSupportActionsInput) (*adminapi.SupportActionList, error) {
	tid, err := TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	sortBy := supportSort(in.Sort)
	limit, ask := LimitOf(in.Limit)
	par, err := supportListParams(tid, in.State, sortBy, in.Cursor, ask)
	if err != nil {
		return nil, err
	}
	par.OrganizationID = PrincipalOf(ctx).OrganizationID.String()
	var rows []queries.PandokosSupportAction
	err = s.InOrganizationTenantPath(ctx, in.Organization, in.Tenant, func(ctx context.Context, _ store.Tx, q *queries.Queries, _ tenant.ID) error {
		var err error
		rows, err = q.ListSupportActions(ctx, par)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.supportList(rows, limit, sortBy), nil
}

// ownAction is the row of a support action of the tenant that the organization of the request opened, locked or not.
func ownAction(ctx context.Context, row queries.PandokosSupportAction, err error) (queries.PandokosSupportAction, error) {
	if IsNoRowsErr(err) {
		return row, ErrNotFound
	}
	if err != nil {
		return row, err
	}
	if row.OrganizationID == nil || *row.OrganizationID != PrincipalOf(ctx).OrganizationID.String() {
		return row, ErrNotFound
	}
	return row, nil
}

// GetOrganizationSupportAction reads a support action that the organization opened in a tenant of its own.
func (s *server) GetOrganizationSupportAction(ctx context.Context, in adminapi.GetOrganizationSupportActionInput) (*adminapi.SupportAction, error) {
	var out adminapi.SupportAction
	err := s.InOrganizationTenantPath(ctx, in.Organization, in.Tenant, func(ctx context.Context, _ store.Tx, q *queries.Queries, tid tenant.ID) error {
		row, err := q.GetSupportAction(ctx, queries.GetSupportActionParams{ID: in.Action, TenantID: tid.String()})
		if row, err = ownAction(ctx, row, err); err != nil {
			return err
		}
		out = supportOut(row, s.now())
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// OpenOrganizationSupportAction opens a support action of the organization in a tenant of its own: the row, and the
// event in the tenant's log and in the organization's, in one transaction. An open action of the same actor in the
// same tenant is closed first.
func (s *server) OpenOrganizationSupportAction(ctx context.Context, in adminapi.OpenOrganizationSupportActionInput) (*adminapi.SupportAction, error) {
	if !s.support.enabled {
		return nil, errSupportDisabled
	}
	if _, err := TenantID(in.Tenant); err != nil {
		return nil, err
	}
	b := in.Body
	perms, seconds, err := s.supportOpening(b)
	if err != nil {
		return nil, err
	}
	p := PrincipalOf(ctx)
	st := stateOf(ctx)
	actor := audit.ActorOf(p)
	var out adminapi.SupportAction
	err = s.InOrganizationTenantPath(ctx, in.Organization, in.Tenant, func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID) error {
		closed, err := q.CloseOpenOrganizationSupportActions(ctx, queries.CloseOpenOrganizationSupportActionsParams{
			ClosedByID: actor.ID, TenantID: tid.String(), OrganizationID: p.OrganizationID.String(), ActorType: string(actor.Type), ActorID: actor.ID,
		})
		if err != nil {
			return err
		}
		// An action that had expired is closed as expiry: it was not replaced.
		var replaced []string
		for _, c := range closed {
			if c.ClosedBy == "organization" {
				replaced = append(replaced, c.ID)
			}
		}
		id, err := q.OpenOrganizationSupportAction(ctx, queries.OpenOrganizationSupportActionParams{
			TenantID: tid.String(), ActorType: string(actor.Type), ActorID: actor.ID, ActorName: actor.Name, KeyID: actor.KeyID,
			Reason: b.Reason, Permissions: perms, RequestID: st.id, ExpiresAt: s.now().Add(time.Duration(seconds) * time.Second),
		})
		if err != nil {
			return err
		}
		row, err := q.GetSupportAction(ctx, queries.GetSupportActionParams{ID: id, TenantID: tid.String()})
		if err != nil {
			return err
		}
		out = supportOut(row, s.now())
		detail := map[string]any{"permissions": perms, "expires_at": FmtTime(&row.ExpiresAt)}
		if len(replaced) > 0 {
			detail["replaces"] = replaced
		}
		return recordOrganizationSupport(ctx, tx, tid, audit.Event{Actor: actor, Action: "support_action.open", ResourceType: "support_action",
			ResourceID: row.ID, Outcome: "success", RequestID: st.id, Reason: b.Reason, Detail: detail, SupportActionID: row.ID})
	})
	if err != nil {
		return nil, mapSupportConstraint(err)
	}
	s.stats.supportOpened.Add(1)
	return &out, nil
}

// CloseOrganizationSupportAction closes a support action that the organization opened in a tenant of its own;
// closing an action that is closed or has expired answers it unchanged.
func (s *server) CloseOrganizationSupportAction(ctx context.Context, in adminapi.CloseOrganizationSupportActionInput) (*adminapi.SupportAction, error) {
	if _, err := TenantID(in.Tenant); err != nil {
		return nil, err
	}
	reason := in.Body.Reason
	if reason != "" {
		if err := checkReasonText(reason); err != nil {
			return nil, err
		}
	}
	st := stateOf(ctx)
	actor := audit.ActorOf(PrincipalOf(ctx))
	var out adminapi.SupportAction
	changed := false
	err := s.InOrganizationTenantPath(ctx, in.Organization, in.Tenant, func(ctx context.Context, tx store.Tx, q *queries.Queries, tid tenant.ID) error {
		changed = false
		row, err := q.LockSupportAction(ctx, queries.LockSupportActionParams{ID: in.Action, TenantID: tid.String()})
		if row, err = ownAction(ctx, row, err); err != nil {
			return err
		}
		if !isOpen(row, s.now()) {
			out = supportOut(row, s.now())
			return nil
		}
		if _, err := q.CloseSupportAction(ctx, queries.CloseSupportActionParams{ClosedBy: "organization", ClosedByID: actor.ID, CloseReason: reason, ID: row.ID}); err != nil {
			return err
		}
		if row, err = q.GetSupportAction(ctx, queries.GetSupportActionParams{ID: row.ID, TenantID: tid.String()}); err != nil {
			return err
		}
		out = supportOut(row, s.now())
		changed = true
		return recordOrganizationSupport(ctx, tx, tid, audit.Event{Actor: actor, Action: "support_action.close", ResourceType: "support_action",
			ResourceID: row.ID, Outcome: "success", RequestID: st.id, Reason: reason, SupportActionID: row.ID})
	})
	if err != nil {
		return nil, err
	}
	if changed {
		s.stats.supportClosed.Add(1)
	}
	return &out, nil
}
