package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// ExportPage is the number of rows an export reads in one transaction (section 5.5).
const ExportPage = 1000

// The kinds of export, the values of the attribute of the metric M46.
const (
	ExportUsage         = "usage"
	exportAudit         = "audit"
	exportPlatformAudit = "platform_audit"
	// exportDeletedTenantAudit is the log kept for a deleted tenant.
	exportDeletedTenantAudit = "deleted_tenant_audit"
	// exportEvent and exportPlatformEvent are the pull exports of the events of a tenant and of the
	// platform (sprint 6.4).
	exportEvent         = "event"
	exportPlatformEvent = "platform_event"
)

// ExportPageFunc reads the next page of an export into buf (with the header of a CSV when first) and
// says whether another page may follow.
type ExportPageFunc func(ctx context.Context, buf *bytes.Buffer, first bool) (more bool, err error)

// flusher is what the writer of a streamed answer offers: send what is buffered.
type flusher interface{ Flush() error }

// Stream builds the streamed answer of an export from a function that reads one page at a time:
// each page is read completely before a byte of it is written, so that a failure to read leaves
// the answer as it was (a problem before the first page, an aborted transfer after it).
func (s *Base) Stream(kind, contentType, filename, requestID string, page ExportPageFunc) *adminapi.Stream {
	return &adminapi.Stream{ContentType: contentType, Filename: filename, Write: func(ctx context.Context, w io.Writer) error {
		started := time.Now()
		wrote := false
		fail := func(err error) error {
			s.stats.exportDone(kind, false)
			if wrote {
				s.log.Warn("export aborted", "request_id", requestID, "error_class", exportErrorClass(err), "duration_ms", time.Since(started).Milliseconds())
			}
			return err
		}
		var buf bytes.Buffer
		for first := true; ; first = false {
			buf.Reset()
			more, err := page(ctx, &buf, first)
			if err != nil {
				return fail(err)
			}
			if buf.Len() > 0 || first {
				wrote = true
				if _, err := w.Write(buf.Bytes()); err != nil {
					return fail(err)
				}
				if f, ok := w.(flusher); ok {
					if err := f.Flush(); err != nil {
						return fail(err)
					}
				}
			}
			if !more {
				break
			}
		}
		s.stats.exportDone(kind, true)
		return nil
	}}
}

// exportErrorClass names a failure without its text, which could hold data.
func exportErrorClass(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case store.IsUnavailable(err):
		return "unavailable"
	case store.SQLState(err) != "":
		return "database"
	default:
		return "write"
	}
}

// FileStamp writes an instant for a file name.
func FileStamp(t time.Time) string { return t.UTC().Format("20060102T150405Z") }

// auditRange reads from_seq and to_seq against the head read at the start of an export: from
// defaults to the anchor, to to the head, and a to past the head is the head.
func auditRange(in struct{ From, To int }, head *adminapi.AuditHead) (from, to int64, err error) {
	from, to = int64(head.AnchorSeq), int64(head.Seq)
	if in.From > 0 {
		from = int64(in.From)
	}
	if in.To > 0 {
		to = min(int64(in.To), to)
	}
	if in.From > 0 && in.To > 0 && in.From > in.To {
		return 0, 0, Invalid("from_seq", "must not be after to_seq")
	}
	return from, to, nil
}

// auditExport streams rows of a log by sequence number, oldest first, in pages, each read in its
// own transaction, with the projection of the list (withheld price details included).
func (s *server) auditExport(kind, namePrefix string, st *reqState, from, to int64, prices bool,
	read func(ctx context.Context, after, to int64) ([]auditRow, error)) *adminapi.Stream {
	after := from - 1
	page := func(ctx context.Context, buf *bytes.Buffer, _ bool) (bool, error) {
		if after >= to {
			return false, nil
		}
		rows, err := read(ctx, after, to)
		if err != nil {
			return false, err
		}
		for _, r := range rows {
			e, err := auditEvent(r, prices)
			if err != nil {
				return false, err
			}
			b, err := json.Marshal(e)
			if err != nil {
				return false, err
			}
			buf.Write(b)
			buf.WriteByte('\n')
		}
		if len(rows) > 0 {
			after = rows[len(rows)-1].Seq
		}
		return len(rows) == ExportPage, nil
	}
	name := namePrefix + "-" + strconv.FormatInt(from, 10) + "-" + strconv.FormatInt(to, 10) + ".ndjson"
	return s.Stream(kind, "application/x-ndjson", name, st.id, page)
}

// ExportAuditEvents streams the audit log of a tenant from the anchor (or from_seq) to the head
// read at the start (or to_seq), oldest first.
func (s *server) ExportAuditEvents(ctx context.Context, in adminapi.ExportAuditEventsInput) (*adminapi.Stream, error) {
	tid, err := TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	return s.tenantAuditExport(ctx, in.Tenant, exportAudit, in.FromSeq, in.ToSeq, s.canReadPrices(ctx, authz.Target{TenantID: tid}))
}

// tenantAuditExport streams the chain of a tenant in its own session, of the kind given.
func (s *server) tenantAuditExport(ctx context.Context, tenantParam, kind string, fromSeq, toSeq int, prices bool) (*adminapi.Stream, error) {
	head, err := s.GetAuditHead(ctx, adminapi.GetAuditHeadInput{Tenant: tenantParam})
	if err != nil {
		return nil, err
	}
	from, to, err := auditRange(struct{ From, To int }{fromSeq, toSeq}, head)
	if err != nil {
		return nil, err
	}
	tid, _ := TenantID(tenantParam) // GetAuditHead checked it
	read := func(ctx context.Context, after, to int64) ([]auditRow, error) {
		var out []auditRow
		err := s.db.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
			rows, err := queries.New(tx).ExportAuditEvents(ctx, queries.ExportAuditEventsParams{AfterSeq: after, ToSeq: to, PageSize: ExportPage})
			for _, r := range rows {
				out = append(out, auditRow{r.Seq, r.ID, r.OccurredAt, r.ActorType, r.ActorID, r.ActorName, r.KeyID, r.Action,
					r.ResourceType, r.ResourceID, r.Outcome, r.RequestID, r.Reason, r.SupportActionID, r.Detail, r.PrevHash, r.Hash})
			}
			return err
		})
		return out, err
	}
	return s.auditExport(kind, "audit-"+tenantParam, stateOf(ctx), from, to, prices, read), nil
}

// ExportPlatformAuditEvents streams the platform's audit log the same way.
func (s *server) ExportPlatformAuditEvents(ctx context.Context, in adminapi.ExportPlatformAuditEventsInput) (*adminapi.Stream, error) {
	head, err := s.GetPlatformAuditHead(ctx, adminapi.GetPlatformAuditHeadInput{})
	if err != nil {
		return nil, err
	}
	from, to, err := auditRange(struct{ From, To int }{in.FromSeq, in.ToSeq}, head)
	if err != nil {
		return nil, err
	}
	prices := s.canReadPrices(ctx, authz.Target{})
	read := func(ctx context.Context, after, to int64) ([]auditRow, error) {
		var out []auditRow
		err := s.InPlatform(ctx, func(ctx context.Context, _ store.Tx, q *queries.Queries) error {
			rows, err := q.ExportPlatformAuditEvents(ctx, queries.ExportPlatformAuditEventsParams{AfterSeq: after, ToSeq: to, PageSize: ExportPage})
			for _, r := range rows {
				out = append(out, auditRow{r.Seq, r.ID, r.OccurredAt, r.ActorType, r.ActorID, r.ActorName, r.KeyID, r.Action,
					r.ResourceType, r.ResourceID, r.Outcome, r.RequestID, r.Reason, "", r.Detail, r.PrevHash, r.Hash})
			}
			return err
		})
		return out, err
	}
	return s.auditExport(exportPlatformAudit, "platform-audit", stateOf(ctx), from, to, prices, read), nil
}
