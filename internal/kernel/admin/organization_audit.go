package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// The audit log of an organization (sprint 13.1, section 5.7) is read as the tenant's is: the same projection, the
// same cursor, the same export. Every statement runs in the session of the organization of the caller, so the row
// policy returns that organization's rows and no others.

// exportOrganizationAudit is the kind of export of an organization's log.
const exportOrganizationAudit = "organization"

// ListOrganizationAuditEvents lists the audit log of the organization of the caller, newest first.
func (s *server) ListOrganizationAuditEvents(ctx context.Context, in adminapi.ListOrganizationAuditEventsInput) (*adminapi.AuditEventList, error) {
	const sortKey = "organization-audit"
	pg, err := parseAuditPage(sortKey, in.Cursor, auditFilters{From: in.From, To: in.To, Action: in.Action,
		ResourceType: in.ResourceType, ResourceID: in.ResourceID, ActorType: string(in.ActorType), ActorID: in.ActorID,
		Outcome: string(in.Outcome), RequestID: in.RequestID})
	if err != nil {
		return nil, err
	}
	limit, ask := LimitOf(in.Limit)
	f := pg.filters
	var rows []queries.ListOrganizationAuditEventsRow
	err = s.db.WithOrganization(ctx, PrincipalOf(ctx).OrganizationID, func(ctx context.Context, tx store.Tx) error {
		var err error
		rows, err = queries.New(tx).ListOrganizationAuditEvents(ctx, queries.ListOrganizationAuditEventsParams{
			BeforeSeq: pg.before, FromAt: pg.from, ToAt: pg.to, Action: f.Action, ResourceType: f.ResourceType,
			ResourceID: f.ResourceID, ActorType: f.ActorType, ActorID: f.ActorID, Outcome: f.Outcome,
			RequestID: f.RequestID, PageSize: ask,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.AuditEventList{Items: []adminapi.AuditEvent{}}
	for i, r := range rows {
		if i == limit {
			last := rows[limit-1]
			out.NextCursor = nextAuditCursor(sortKey, auditRow{Seq: last.Seq, ID: last.ID}, f)
			break
		}
		e, err := auditEvent(auditRow{r.Seq, r.ID, r.OccurredAt, r.ActorType, r.ActorID, r.ActorName, r.KeyID, r.Action,
			r.ResourceType, r.ResourceID, r.Outcome, r.RequestID, r.Reason, "", r.Detail, r.PrevHash, r.Hash}, false)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, e)
	}
	return out, nil
}

// GetOrganizationAuditHead reads the head and the anchor of the chain of the organization of the caller.
func (s *server) GetOrganizationAuditHead(ctx context.Context, _ adminapi.GetOrganizationAuditHeadInput) (*adminapi.AuditHead, error) {
	var h queries.GetOrganizationAuditHeadRow
	err := s.db.WithOrganization(ctx, PrincipalOf(ctx).OrganizationID, func(ctx context.Context, tx store.Tx) error {
		var err error
		h, err = queries.New(tx).GetOrganizationAuditHead(ctx)
		return err
	})
	if IsNoRowsErr(err) {
		return emptyHead(), nil
	}
	if err != nil {
		return nil, err
	}
	return auditHeadOut(h.Seq, h.Hash, h.AnchorSeq, h.AnchorHash), nil
}

// ExportOrganizationAudit streams the audit log of the organization of the caller from the anchor (or from_seq) to
// the head read at the start (or to_seq), oldest first, in the format of the tenant's export.
func (s *server) ExportOrganizationAudit(ctx context.Context, in adminapi.ExportOrganizationAuditInput) (*adminapi.Stream, error) {
	head, err := s.GetOrganizationAuditHead(ctx, adminapi.GetOrganizationAuditHeadInput{})
	if err != nil {
		return nil, err
	}
	from, to, err := auditRange(struct{ From, To int }{in.FromSeq, in.ToSeq}, head)
	if err != nil {
		return nil, err
	}
	oid := PrincipalOf(ctx).OrganizationID
	read := func(ctx context.Context, after, to int64) ([]auditRow, error) {
		var out []auditRow
		err := s.db.WithOrganization(ctx, oid, func(ctx context.Context, tx store.Tx) error {
			rows, err := queries.New(tx).ExportOrganizationAuditEvents(ctx, queries.ExportOrganizationAuditEventsParams{AfterSeq: after, ToSeq: to, PageSize: ExportPage})
			for _, r := range rows {
				out = append(out, auditRow{r.Seq, r.ID, r.OccurredAt, r.ActorType, r.ActorID, r.ActorName, r.KeyID, r.Action,
					r.ResourceType, r.ResourceID, r.Outcome, r.RequestID, r.Reason, "", r.Detail, r.PrevHash, r.Hash})
			}
			return err
		})
		return out, err
	}
	return s.auditExport(exportOrganizationAudit, "organization-audit", stateOf(ctx), from, to, false, read), nil
}
