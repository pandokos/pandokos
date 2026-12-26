package gwadmin

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"reflect"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

// The usage totals of an organization per tenant and of the platform per organization (sprint 13.3, section 5.7):
// one call of a definer function over the hourly rollups; the names are joined here. The platform's rows name no tenant.

// totalsWindow is a validated window and period of a report or an export.
type totalsWindow struct {
	from, to time.Time
	period   adminapi.UsageTotalPeriod
}

// totalsRow is a row of the function, whichever the scope: owner is the tenant or the organization.
type totalsRow struct {
	owner         string
	periodStart   time.Time
	provider      string
	model         string
	currency      string
	requests      int64
	inputTokens   int64
	outputTokens  int64
	cost          string
	unpriced      int64
	completeUntil time.Time
}

// totalsNames name the owners of the rows and tell the billing currency of each.
type totalsNames struct {
	name     map[string]string
	currency map[string]string
}

// totalsScope is what differs between the report of an organization and the report of the platform.
type totalsScope struct {
	run    func(ctx context.Context, fn func(ctx context.Context, tx store.Tx) error) error
	read   func(ctx context.Context, tx store.Tx, from, to time.Time, period string) ([]totalsRow, error)
	names  func(ctx context.Context, tx store.Tx) (totalsNames, error)
	record func(ctx context.Context, tx store.Tx, detail map[string]any) error
	// file is the prefix of the name of an export.
	file string
}

func parseTotalsWindow(from, to string, period adminapi.UsageTotalPeriod) (totalsWindow, error) {
	var errs []adminapi.FieldError
	if period == "" {
		period = adminapi.UsageTotalPeriodMonth
	}
	if !period.Valid() {
		errs = append(errs, adminapi.FieldError{Field: "period", Message: "must be one of hour, day, month, total"})
	}
	instant := func(field, text string) time.Time {
		if text == "" {
			errs = append(errs, adminapi.FieldError{Field: field, Message: "is required"})
			return time.Time{}
		}
		t, err := time.Parse(time.RFC3339Nano, text)
		if err != nil || !t.UTC().Equal(t.UTC().Truncate(time.Hour)) {
			errs = append(errs, adminapi.FieldError{Field: field, Message: "must be an RFC 3339 instant with a zone, a whole hour"})
			return time.Time{}
		}
		return t.UTC()
	}
	w := totalsWindow{from: instant("from", from), to: instant("to", to), period: period}
	if len(errs) > 0 {
		return w, admin.InvalidFields(errs)
	}
	switch {
	case !w.from.Before(w.to):
		return w, admin.Invalid("from", "must be before to")
	case w.to.Sub(w.from) > maxReportWindow:
		return w, admin.Invalid("from", "the window is at most 400 days")
	}
	return w, nil
}

// totalsBoundaries cuts the window at the boundaries of its periods, so that an export reads a bounded number of
// rows in one transaction and no period is split between two reads.
func totalsBoundaries(w totalsWindow) []time.Time {
	cuts := []time.Time{w.from}
	if w.period != adminapi.UsageTotalPeriodTotal {
		for t := w.from; ; {
			d := t.Truncate(24 * time.Hour)
			switch w.period {
			case adminapi.UsageTotalPeriodHour:
				d = d.AddDate(0, 0, 1)
			case adminapi.UsageTotalPeriodDay:
				d = d.AddDate(0, 0, 7)
			default:
				d = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, time.UTC)
			}
			if !d.Before(w.to) {
				break
			}
			cuts = append(cuts, d)
			t = d
		}
	}
	return append(cuts, w.to)
}

// totalsReport answers a report: the rows in one call, at most maxReportRows.
func (s *server) totalsReport(ctx context.Context, sc totalsScope, w totalsWindow, row func(totalsRow, totalsNames) any) (rows []any, completeUntil *time.Time, err error) {
	err = sc.run(ctx, func(ctx context.Context, tx store.Tx) error {
		if err := store.WithoutJIT(ctx, tx); err != nil {
			return err
		}
		read, err := sc.read(ctx, tx, w.from, w.to, string(w.period))
		if err != nil {
			return err
		}
		if len(read) > maxReportRows {
			return admin.Invalid("from", "the report has more than 10000 rows: narrow the window or the period")
		}
		names, err := sc.names(ctx, tx)
		if err != nil {
			return err
		}
		for _, r := range read {
			rows = append(rows, row(r, names))
		}
		if len(read) > 0 {
			t := read[0].completeUntil.UTC()
			completeUntil = &t
		}
		return nil
	})
	return rows, completeUntil, err
}

// totalsExport streams the rows of the report, window by window, and records the export with its range and the
// number of rows when the last window was read.
func (s *server) totalsExport(ctx context.Context, sc totalsScope, w totalsWindow, format adminapi.ExportFormat, row func(totalsRow, totalsNames) any) *adminapi.Stream {
	cuts := totalsBoundaries(w)
	var (
		window int
		count  int
		names  *totalsNames
		header []string
		fields []int
	)
	page := func(ctx context.Context, buf *bytes.Buffer, first bool) (bool, error) {
		last := window+2 == len(cuts)
		var out []any
		err := sc.run(ctx, func(ctx context.Context, tx store.Tx) error {
			if err := store.WithoutJIT(ctx, tx); err != nil {
				return err
			}
			read, err := sc.read(ctx, tx, cuts[window], cuts[window+1], string(w.period))
			if err != nil {
				return err
			}
			if names == nil {
				n, err := sc.names(ctx, tx)
				if err != nil {
					return err
				}
				names = &n
			}
			out = out[:0]
			for _, r := range read {
				out = append(out, row(r, *names))
			}
			if !last {
				return nil
			}
			return sc.record(ctx, tx, map[string]any{
				"from": w.from.Format(time.RFC3339), "to": w.to.Format(time.RFC3339), "period": string(w.period),
				"format": string(format), "rows": count + len(out),
			})
		})
		if err != nil {
			return false, err
		}
		count += len(out)
		var cw *csv.Writer
		if format == adminapi.ExportFormatCsv {
			cw = csv.NewWriter(buf)
			if first {
				if header == nil {
					header, fields = structColumns(reflect.TypeOf(row(totalsRow{}, totalsNames{})))
				}
				_ = cw.Write(header)
			}
		}
		for _, item := range out {
			if cw != nil {
				_ = cw.Write(csvCells(item, fields))
				continue
			}
			b, err := json.Marshal(item)
			if err != nil {
				return false, err
			}
			buf.Write(b)
			buf.WriteByte('\n')
		}
		if cw != nil {
			cw.Flush()
			if err := cw.Error(); err != nil {
				return false, err
			}
		}
		window++
		return !last, nil
	}
	ext, contentType := "ndjson", "application/x-ndjson"
	if format == adminapi.ExportFormatCsv {
		ext, contentType = "csv", "text/csv; charset=utf-8"
	}
	name := sc.file + "-" + admin.FileStamp(w.from) + "-" + admin.FileStamp(w.to) + "." + ext
	return s.Stream(admin.ExportUsage, contentType, name, admin.RequestID(ctx), page)
}

func exportFormat(f adminapi.ExportFormat) (adminapi.ExportFormat, error) {
	if f == "" {
		return adminapi.ExportFormatNdjson, nil
	}
	if !f.Valid() {
		return "", admin.Invalid("format", "must be one of ndjson, csv")
	}
	return f, nil
}

// organizationTotals is the scope of the organization of the caller; the path must name it, by ID or by name.
func (s *server) organizationTotals(ctx context.Context, ref string) (totalsScope, error) {
	p := admin.PrincipalOf(ctx)
	if p.OrganizationID.IsZero() || (ref != p.OrganizationID.String() && ref != p.OrganizationName) {
		return totalsScope{}, admin.ErrNotFound
	}
	oid := p.OrganizationID
	return totalsScope{
		file: "usage-" + p.OrganizationName,
		run: func(ctx context.Context, fn func(ctx context.Context, tx store.Tx) error) error {
			return s.db.WithOrganization(ctx, oid, fn)
		},
		read: func(ctx context.Context, tx store.Tx, from, to time.Time, period string) ([]totalsRow, error) {
			rows, err := queries.New(tx).OrganizationUsageReport(ctx, queries.OrganizationUsageReportParams{FromTime: from, ToTime: to, Period: period})
			out := make([]totalsRow, len(rows))
			for i, r := range rows {
				out[i] = totalsRow{r.TenantID, r.PeriodStart, r.Provider, r.Model, r.Currency, r.Requests, r.InputTokens, r.OutputTokens, r.Cost, r.UnpricedRequests, r.CompleteUntil}
			}
			return out, err
		},
		names: func(ctx context.Context, tx store.Tx) (totalsNames, error) {
			kq := kqueries.New(tx)
			org, err := kq.GetOrganization(ctx, oid.String())
			if err != nil {
				return totalsNames{}, err
			}
			n := totalsNames{name: map[string]string{}, currency: map[string]string{"": org.BillingCurrency}}
			for after := ""; ; {
				par := kqueries.ListOrganizationTenantsParams{PageSize: 1000}
				if after != "" {
					par.AfterID = &after
				}
				rows, err := kq.ListOrganizationTenants(ctx, par)
				if err != nil {
					return n, err
				}
				for _, r := range rows {
					n.name[r.ID] = r.Name
				}
				if len(rows) < 1000 {
					return n, nil
				}
				after = rows[len(rows)-1].ID
			}
		},
		record: func(ctx context.Context, tx store.Tx, detail map[string]any) error {
			return audit.RecordOrganization(ctx, tx, oid, admin.TenantEvent(ctx, "organization_usage.export", "organization", oid.String(), detail))
		},
	}, nil
}

func organizationUsageRow(r totalsRow, n totalsNames) any {
	return adminapi.OrganizationUsageRow{
		TenantID: r.owner, TenantName: n.name[r.owner], PeriodStart: r.periodStart.UTC(), Provider: r.provider, Model: r.model,
		Currency: r.currency, BillingCurrency: r.currency != "" && r.currency == n.currency[""], Requests: int(r.requests),
		InputTokens: int(r.inputTokens), OutputTokens: int(r.outputTokens), Cost: reportCost(r.cost), UnpricedRequests: int(r.unpriced),
	}
}

// GetOrganizationUsageReport reports the totals of the tenants of the organization of the caller.
func (s *server) GetOrganizationUsageReport(ctx context.Context, in adminapi.GetOrganizationUsageReportInput) (*adminapi.OrganizationUsageReport, error) {
	sc, err := s.organizationTotals(ctx, in.Organization)
	if err != nil {
		return nil, err
	}
	w, err := parseTotalsWindow(in.From, in.To, in.Period)
	if err != nil {
		return nil, err
	}
	rows, until, err := s.totalsReport(ctx, sc, w, organizationUsageRow)
	if err != nil {
		return nil, err
	}
	out := &adminapi.OrganizationUsageReport{From: w.from, To: w.to, Period: w.period, CompleteUntil: until, Rows: make([]adminapi.OrganizationUsageRow, len(rows))}
	for i, r := range rows {
		out.Rows[i] = r.(adminapi.OrganizationUsageRow)
	}
	return out, nil
}

// ExportOrganizationUsage streams the rows of the report of the organization of the caller.
func (s *server) ExportOrganizationUsage(ctx context.Context, in adminapi.ExportOrganizationUsageInput) (*adminapi.Stream, error) {
	sc, err := s.organizationTotals(ctx, in.Organization)
	if err != nil {
		return nil, err
	}
	w, err := parseTotalsWindow(in.From, in.To, in.Period)
	if err != nil {
		return nil, err
	}
	format, err := exportFormat(in.Format)
	if err != nil {
		return nil, err
	}
	return s.totalsExport(ctx, sc, w, format, organizationUsageRow), nil
}

// platformTotals is the scope of the platform; filter is the organization asked for, by ID or by name, or empty.
func (s *server) platformTotals(filter string) totalsScope {
	var only *string
	return totalsScope{
		file: "platform-usage",
		run: func(ctx context.Context, fn func(ctx context.Context, tx store.Tx) error) error {
			return s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
				if filter != "" && only == nil {
					kq := kqueries.New(tx)
					var (
						org kqueries.PandokosOrganization
						err error
					)
					if _, perr := organization.ParseID(filter); perr == nil {
						org, err = kq.GetOrganization(ctx, filter)
					} else {
						org, err = kq.GetOrganizationByName(ctx, filter)
					}
					if admin.IsNoRowsErr(err) {
						return admin.ErrNotFound
					}
					if err != nil {
						return err
					}
					only = &org.ID
				}
				return fn(ctx, tx)
			})
		},
		read: func(ctx context.Context, tx store.Tx, from, to time.Time, period string) ([]totalsRow, error) {
			rows, err := queries.New(tx).PlatformUsageReport(ctx, queries.PlatformUsageReportParams{FromTime: from, ToTime: to, Period: period, OrganizationID: only})
			out := make([]totalsRow, len(rows))
			for i, r := range rows {
				out[i] = totalsRow{r.OrganizationID, r.PeriodStart, r.Provider, r.Model, r.Currency, r.Requests, r.InputTokens, r.OutputTokens, r.Cost, r.UnpricedRequests, r.CompleteUntil}
			}
			return out, err
		},
		names: func(ctx context.Context, tx store.Tx) (totalsNames, error) {
			kq := kqueries.New(tx)
			n := totalsNames{name: map[string]string{}, currency: map[string]string{}}
			for after := "00000000-0000-0000-0000-000000000000"; ; {
				rows, err := kq.ListOrganizations(ctx, kqueries.ListOrganizationsParams{Sort: "created_at", After: true, AfterID: after, PageSize: 1000})
				if err != nil {
					return n, err
				}
				for _, r := range rows {
					n.name[r.ID] = r.Name
					n.currency[r.ID] = r.BillingCurrency
				}
				if len(rows) < 1000 {
					return n, nil
				}
				after = rows[len(rows)-1].ID
			}
		},
		record: func(ctx context.Context, tx store.Tx, detail map[string]any) error {
			if only != nil {
				detail["organization_id"] = *only
			}
			return audit.RecordPlatform(ctx, tx, admin.PlatformEvent(ctx, "platform_usage.export", "platform_usage", "", detail))
		},
	}
}

func platformUsageRow(r totalsRow, n totalsNames) any {
	return adminapi.PlatformUsageRow{
		OrganizationID: r.owner, OrganizationName: n.name[r.owner], PeriodStart: r.periodStart.UTC(), Provider: r.provider, Model: r.model,
		Currency: r.currency, BillingCurrency: r.currency != "" && r.currency == n.currency[r.owner], Requests: int(r.requests),
		InputTokens: int(r.inputTokens), OutputTokens: int(r.outputTokens), Cost: reportCost(r.cost), UnpricedRequests: int(r.unpriced),
	}
}

// GetPlatformUsageReport reports the totals of the installation per organization.
func (s *server) GetPlatformUsageReport(ctx context.Context, in adminapi.GetPlatformUsageReportInput) (*adminapi.PlatformUsageReport, error) {
	w, err := parseTotalsWindow(in.From, in.To, in.Period)
	if err != nil {
		return nil, err
	}
	sc := s.platformTotals(in.Organization)
	rows, until, err := s.totalsReport(ctx, sc, w, platformUsageRow)
	if err != nil {
		return nil, err
	}
	out := &adminapi.PlatformUsageReport{From: w.from, To: w.to, Period: w.period, CompleteUntil: until, Rows: make([]adminapi.PlatformUsageRow, len(rows))}
	for i, r := range rows {
		out.Rows[i] = r.(adminapi.PlatformUsageRow)
	}
	return out, nil
}

// ExportPlatformUsage streams the rows of the report of the installation.
func (s *server) ExportPlatformUsage(ctx context.Context, in adminapi.ExportPlatformUsageInput) (*adminapi.Stream, error) {
	w, err := parseTotalsWindow(in.From, in.To, in.Period)
	if err != nil {
		return nil, err
	}
	format, err := exportFormat(in.Format)
	if err != nil {
		return nil, err
	}
	sc := s.platformTotals(in.Organization)
	return s.totalsExport(ctx, sc, w, format, platformUsageRow), nil
}
