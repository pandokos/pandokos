package cbadmin

// The read of the records of the calls made through the connections of a tenant.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/queries"
)

// callsSort is the one order of the records, newest first; a cursor names it.
const callsSort = "connection-calls"

// ListConnectionCalls lists the records of calls of a tenant, newest first.
func (s *Server) ListConnectionCalls(ctx context.Context, in adminapi.ListConnectionCallsInput) (*adminapi.ConnectionCallList, error) {
	p, filters, err := callsPage(in)
	if err != nil {
		return nil, err
	}
	limit, ask := admin.LimitOf(in.Limit)
	p.PageSize = ask
	out := &adminapi.ConnectionCallList{Items: []adminapi.ConnectionCall{}}
	err = s.inTenant(ctx, in.Tenant, func(ctx context.Context, ses *session) error {
		rows, err := ses.q.ListConnectionCalls(ctx, p)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			last := rows[limit-1]
			out.NextCursor = admin.EncodeFullCursor(admin.Cursor{S: callsSort, N: last.StartedAt.UTC().Format(time.RFC3339Nano), I: last.ID, Q: filters})
		}
		for _, r := range rows {
			out.Items = append(out.Items, adminapi.ConnectionCall{
				ID: r.ID, StartedAt: r.StartedAt.UTC(), RequestID: r.RequestID, ConnectionID: r.ConnectionID, ConnectionName: r.ConnectionName,
				ActorID: r.ActorID, ActorName: r.ActorName, KeyID: r.KeyID, Method: r.Method,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// callsPage checks the filters and the cursor of a request, and returns the statement's parameters and the digest of
// the filters that the cursor of the next page carries: a cursor holds for the filters it was issued for only.
func callsPage(in adminapi.ListConnectionCallsInput) (queries.ListConnectionCallsParams, string, error) {
	p := queries.ListConnectionCallsParams{
		ConnectionName: admin.NilIfEmpty(in.Connection), ActorID: admin.NilIfEmpty(in.ServiceAccount), RequestID: admin.NilIfEmpty(in.RequestID),
	}
	sum := sha256.Sum256([]byte(url.Values{"from": {in.From}, "to": {in.To}, "connection": {in.Connection},
		"service_account": {in.ServiceAccount}, "request_id": {in.RequestID}}.Encode()))
	filters := hex.EncodeToString(sum[:16])

	var faults []*adminapi.FieldError
	instant := func(name, v string) *time.Time {
		if v == "" {
			return nil
		}
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			faults = append(faults, &adminapi.FieldError{Field: name, Message: "must be an RFC 3339 instant with a zone"})
			return nil
		}
		return &t
	}
	p.FromAt, p.ToAt = instant("from", in.From), instant("to", in.To)
	if p.FromAt != nil && p.ToAt != nil && !p.FromAt.Before(*p.ToAt) {
		faults = append(faults, &adminapi.FieldError{Field: "from", Message: "must be before to"})
	}
	if err := admin.FieldsError(faults...); err != nil {
		return p, filters, err
	}
	if in.Cursor == "" {
		return p, filters, nil
	}
	const msg = "is not a cursor of this collection and sort"
	c, err := admin.DecodeFullCursor(in.Cursor, callsSort)
	if err != nil {
		return p, filters, err
	}
	at, err := time.Parse(time.RFC3339Nano, c.N)
	if err != nil || c.Q != filters {
		return p, filters, admin.Invalid("cursor", msg)
	}
	p.BeforeStartedAt, p.BeforeID = &at, &c.I
	return p, filters, nil
}
