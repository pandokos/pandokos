package llmgateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
)

// exportKinds are the module's kinds of the tenant export, with the orders that put them between the kernel's
// where v0.4 wrote them. The files, their names and their content are those of v0.4.
var exportKinds = []tenantexport.Kind{
	{Name: "settings", File: "settings.json", Def: "settings", Order: 10, Write: writeSettings},
	{Name: "credential", File: "credentials.ndjson", Def: "credential", Order: 40, List: "listCredentials"},
	{Name: "limit", File: "limits.ndjson", Def: "limit", Order: 80, List: "listLimits"},
	{Name: "platform_limit", File: "platform_limits.ndjson", Def: "platform_limit", Order: 90, List: "listTenantOrganizationLimits"},
	{Name: "limit_event", File: "limit_events.ndjson", Def: "limit_event", Order: 100, List: "listLimitEvents"},
	{Name: "price_list_version", File: "price_list_versions.ndjson", Def: "price_list_version", Order: 110, List: "listPriceListVersions"},
	{Name: "usage_record", File: "usage_records.ndjson", Def: "usage_record", Order: 150, Write: writeUsage, Stream: "exportUsageRecords"},
}

// settingsOperations are the four reads of settings.json, in the order of its members.
var settingsOperations = []struct{ Member, Operation string }{
	{"time_zone", "getTenantTimeZone"}, {"currency", "getActiveCurrency"},
	{"metadata_keys", "getMetadataKeys"}, {"model_restriction", "getModelRestriction"},
}

// writeSettings writes the one object of the four settings reads.
func writeSettings(ctx context.Context, c *adminapi.Client, tenant string, w *tenantexport.File, _ *tenantexport.Manifest, _ tenantexport.Window) error {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, s := range settingsOperations {
		path, err := tenantexport.PathOf(s.Operation, tenant)
		if err != nil {
			return err
		}
		raw, err := c.GetRaw(ctx, path, nil)
		if err != nil {
			return tenantexport.ReadError(s.Operation, err)
		}
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%q:", s.Member)
		if err := json.Compact(&b, raw); err != nil {
			return fmt.Errorf("tenantexport: %s: %w", s.Operation, err)
		}
	}
	b.WriteByte('}')
	return w.Line(b.Bytes())
}

// writeUsage reads the ledger oldest first in windows of at most 31 days.
func writeUsage(ctx context.Context, c *adminapi.Client, tenant string, w *tenantexport.File, _ *tenantexport.Manifest, win tenantexport.Window) error {
	for start := win.From; start.Before(win.To); {
		end := start.Add(tenantexport.UsageWindow)
		if end.After(win.To) {
			end = win.To
		}
		body, err := c.ExportUsageRecords(ctx, adminapi.ExportUsageRecordsInput{Tenant: tenant, From: start.Format(time.RFC3339), To: end.Format(time.RFC3339)})
		if err != nil {
			return tenantexport.ReadError("exportUsageRecords", err)
		}
		if err := tenantexport.CopyLines(body, w, "exportUsageRecords"); err != nil {
			return err
		}
		start = end
	}
	return nil
}
