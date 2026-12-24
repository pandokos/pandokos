package gwadmin

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/catalog"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

// ExportUsageRecords streams the usage records of a tenant in a window of at most 31 days, oldest
// first, as NDJSON (the items of listUsageRecords) or CSV.
func (s *server) ExportUsageRecords(ctx context.Context, in adminapi.ExportUsageRecordsInput) (*adminapi.Stream, error) {
	tid, err := admin.TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	format := in.Format
	var fromErr, toErr, provErr, formatErr *adminapi.FieldError
	if format == "" {
		format = adminapi.ExportFormatNdjson
	}
	if !format.Valid() {
		formatErr = &adminapi.FieldError{Field: "format", Message: "must be one of ndjson, csv"}
	}
	to := time.Now().UTC()
	if in.To != "" {
		t, perr := time.Parse(time.RFC3339Nano, in.To)
		if perr != nil {
			toErr = &adminapi.FieldError{Field: "to", Message: "must be an RFC 3339 instant with a zone"}
		} else {
			to = t.UTC()
		}
	}
	from := to.Add(-defaultUsageWindow)
	if in.From != "" {
		t, perr := time.Parse(time.RFC3339Nano, in.From)
		if perr != nil {
			fromErr = &adminapi.FieldError{Field: "from", Message: "must be an RFC 3339 instant with a zone"}
		} else {
			from = t.UTC()
		}
	}
	if in.Provider != "" && catalog.ValidateProviderName(in.Provider) != nil {
		provErr = &adminapi.FieldError{Field: "provider", Message: "is not a provider name"}
	}
	if err := admin.FieldsError(fromErr, toErr, provErr, formatErr); err != nil {
		return nil, err
	}
	switch {
	case !from.Before(to):
		fromErr = &adminapi.FieldError{Field: "from", Message: "must be before to"}
	case to.Sub(from) > maxUsageWindow:
		fromErr = &adminapi.FieldError{Field: "from", Message: "the window is at most 31 days"}
	}
	if err := admin.FieldsError(fromErr); err != nil {
		return nil, err
	}

	var (
		after     bool
		afterAt   time.Time
		afterKey  string
		header    []string
		csvFields []int
	)
	if format == adminapi.ExportFormatCsv {
		header, csvFields = usageCSVColumns()
	}
	page := func(ctx context.Context, buf *bytes.Buffer, first bool) (bool, error) {
		var rows []queries.ExportUsageRecordsRow
		err := s.db.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
			var err error
			rows, err = queries.New(tx).ExportUsageRecords(ctx, queries.ExportUsageRecordsParams{
				FromAt: from, ToAt: to, Provider: in.Provider, After: after, AfterStartedAt: afterAt, AfterID: admin.AfterID(after, afterKey), PageSize: admin.ExportPage,
			})
			return err
		})
		if err != nil {
			return false, err
		}
		var cw *csv.Writer
		if format == adminapi.ExportFormatCsv {
			cw = csv.NewWriter(buf)
			if first {
				_ = cw.Write(header)
			}
		}
		for _, r := range rows {
			item := usageRecordOut(queries.ListUsageRecordsRow(r))
			if cw != nil {
				_ = cw.Write(csvCells(item, csvFields))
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
		if len(rows) > 0 {
			last := rows[len(rows)-1]
			after, afterAt, afterKey = true, last.StartedAt, last.ID
		}
		return len(rows) == admin.ExportPage, nil
	}
	ext, contentType := "ndjson", "application/x-ndjson"
	if format == adminapi.ExportFormatCsv {
		ext, contentType = "csv", "text/csv; charset=utf-8"
	}
	name := "usage-" + in.Tenant + "-" + admin.FileStamp(from) + "-" + admin.FileStamp(to) + "." + ext
	return s.Stream(admin.ExportUsage, contentType, name, admin.RequestID(ctx), page), nil
}

// usageCSVColumns returns the header of the CSV of usage records: the members of the UsageRecord
// schema in the order of its definition, and the index of each field.
func usageCSVColumns() ([]string, []int) {
	return structColumns(reflect.TypeOf(adminapi.UsageRecord{}))
}

// structColumns returns the JSON member names of a struct in the order of its definition, and the index of each field.
func structColumns(typ reflect.Type) ([]string, []int) {
	var names []string
	var idx []int
	for i := 0; i < typ.NumField(); i++ {
		name := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]
		if name == "" || name == "-" {
			continue
		}
		names = append(names, name)
		idx = append(idx, i)
	}
	return names, idx
}

// csvCells writes the fields of a struct at idx as the cells of a CSV line: text, numbers and times as text, arrays
// as their JSON text in one cell, a cost as its decimal string, empty when there is none.
func csvCells(r any, idx []int) []string {
	v := reflect.ValueOf(r)
	out := make([]string, 0, len(idx))
	for _, i := range idx {
		f := v.Field(i)
		switch x := f.Interface().(type) {
		case string:
			out = append(out, csvSafe(x))
		case int:
			out = append(out, strconv.Itoa(x))
		case bool:
			out = append(out, strconv.FormatBool(x))
		case time.Time:
			out = append(out, x.UTC().Format(time.RFC3339Nano))
		case adminapi.Nullable[bool]:
			if x.Set && !x.Null {
				out = append(out, strconv.FormatBool(x.Value))
			} else {
				out = append(out, "")
			}
		case adminapi.Nullable[int]:
			if x.Set && !x.Null {
				out = append(out, strconv.Itoa(x.Value))
			} else {
				out = append(out, "")
			}
		case adminapi.Nullable[string]:
			if x.Set && !x.Null {
				out = append(out, x.Value)
			} else {
				out = append(out, "")
			}
		default:
			b, err := json.Marshal(x)
			if err != nil {
				b = nil
			}
			out = append(out, string(b))
		}
	}
	return out
}

// csvSafe keeps a spreadsheet from reading a text cell as a formula: a cell that starts with =, +,
// -, @, a tab or a carriage return is written with a leading apostrophe (OWASP's advice).
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
