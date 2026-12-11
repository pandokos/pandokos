package gwadmin_test

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestUsageRecordCertificateBound is T-1348 (the API half; the column is tested in internal/modules/llmgateway/ledger): the usage
// record shows certificate_bound as true or false for a token and leaves the member out for any other record, in
// the list and in the export.
func TestUsageRecordCertificateBound(t *testing.T) {
	t.Parallel()
	dbtest.Need0020(t)
	u := newUsageWorld(t)
	c := u.c
	tid := tenantID(t, c.a.ID)
	now := time.Now()
	yes, no := true, false
	mk := func(ago time.Duration, kind string, bound *bool) usage.Record {
		r := testutil.ValidRecord(tid)
		r.StartedAt = now.Add(-ago).UTC().Truncate(time.Microsecond)
		r.ID = usage.NewID(r.StartedAt)
		r.PrincipalKind, r.CertificateBound = kind, bound
		return r
	}
	recs := []usage.Record{mk(10*time.Minute, "token", &yes), mk(20*time.Minute, "token", &no), mk(30*time.Minute, "service_account", nil)}
	u.write(t, recs...)
	q := url.Values{"from": {now.Add(-time.Hour).Format(time.RFC3339Nano)}, "to": {now.Add(time.Minute).Format(time.RFC3339Nano)}}

	member := func(item map[string]json.RawMessage) string {
		if v, ok := item["certificate_bound"]; ok {
			return string(v)
		}
		return "(absent)"
	}
	want := map[string]string{recs[0].ID: "true", recs[1].ID: "false", recs[2].ID: "(absent)"}

	t.Run("the list", func(t *testing.T) {
		var doc struct {
			Items []map[string]json.RawMessage `json:"items"`
		}
		ok(t, listUsage(t, c, c.ka, c.a.ID, q), 200, &doc)
		if len(doc.Items) != 3 {
			t.Fatalf("%d items", len(doc.Items))
		}
		for _, it := range doc.Items {
			var id string
			_ = json.Unmarshal(it["id"], &id)
			if got := member(it); got != want[id] {
				t.Errorf("record %s: certificate_bound %s, want %s", id, got, want[id])
			}
		}
	})
	t.Run("the NDJSON export", func(t *testing.T) {
		resp := get(t, c.api, c.ka, "/v1/tenants/"+c.a.ID+"/usage-records/export?"+q.Encode())
		if resp.StatusCode != 200 {
			t.Fatalf("status %d", resp.StatusCode)
		}
		lines, err := ndjsonLines(t, resp.Body)
		if err != nil || len(lines) != 3 {
			t.Fatalf("%d lines (%v)", len(lines), err)
		}
		for _, l := range lines {
			var it map[string]json.RawMessage
			if err := json.Unmarshal(l, &it); err != nil {
				t.Fatal(err)
			}
			var id string
			_ = json.Unmarshal(it["id"], &id)
			if got := member(it); got != want[id] {
				t.Errorf("export, record %s: certificate_bound %s, want %s", id, got, want[id])
			}
		}
	})
	t.Run("the CSV export has the column", func(t *testing.T) {
		resp := get(t, c.api, c.ka, "/v1/tenants/"+c.a.ID+"/usage-records/export?format=csv&"+q.Encode())
		if resp.StatusCode != 200 {
			t.Fatalf("status %d", resp.StatusCode)
		}
		buf := new(strings.Builder)
		b := make([]byte, 4096)
		for {
			n, err := resp.Body.Read(b)
			buf.Write(b[:n])
			if err != nil {
				break
			}
		}
		if header := strings.SplitN(buf.String(), "\n", 2)[0]; !strings.Contains(header, "certificate_bound") {
			t.Errorf("the CSV header has no certificate_bound: %s", header)
		}
	})
}
