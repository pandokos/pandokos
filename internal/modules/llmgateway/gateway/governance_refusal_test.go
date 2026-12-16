package gateway_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/test/testutil"
)

// T-1553 is the refusal at the three levels: the headers and the body of a refusal of the tenant, of the organization (its own
// rule on the tenant's counters, level organization) and of the platform (level platform), as golden values. A refusal of
// level platform has no limit and no remaining, and nothing in it names another tenant of the organization.
func TestRefusalOfEachLevel(t *testing.T) {
	t.Parallel()
	base := gateway.LimitRefusal{Code: "rate_limited", Scope: "all", Subject: "tenant", Metric: "requests_per_minute", RetryAfter: 30 * time.Second, Reset: 45 * time.Second}
	cases := []struct {
		level           string
		limit, remain   int64
		wantLimitHeader bool
	}{
		{"tenant", 5, 0, true},
		{"organization", 7, 2, true},
		{"platform", 0, 0, false},
	}
	for _, f := range limFamilies() {
		for _, c := range cases {
			t.Run(f.name+"/"+c.level, func(t *testing.T) {
				ref := base
				ref.Level, ref.Limit, ref.Remaining = c.level, c.limit, c.remain
				h := f.newH(t, func(o *gateway.Options) { o.Limits = testutil.NewStaticLimits().Refuse(ref) })
				got := f.send(t, h, f.body("fake-basic", false))
				if got.status != http.StatusTooManyRequests {
					t.Fatalf("%d %s", got.status, got.body)
				}
				for header, want := range map[string]string{"Retry-After": "30", family.HeaderLimitMetric: "requests_per_minute", family.HeaderLimitSubject: "tenant", family.HeaderLimitScope: "all", family.HeaderLimitReset: "45", family.HeaderLimitLevel: c.level} {
					if v := got.header.Get(header); v != want {
						t.Errorf("%s: %q, want %q", header, v, want)
					}
				}
				for _, header := range []string{family.HeaderLimit, family.HeaderLimitRemaining} {
					_, present := got.header[http.CanonicalHeaderKey(header)]
					if present != c.wantLimitHeader {
						t.Errorf("%s present %v at level %s, want %v", header, present, c.level, c.wantLimitHeader)
					}
				}
				if c.wantLimitHeader && got.header.Get(family.HeaderLimit) != strconv.FormatInt(c.limit, 10) {
					t.Errorf("%s %q, want %d", family.HeaderLimit, got.header.Get(family.HeaderLimit), c.limit)
				}
				if strings.Contains(string(got.body), "organization_id") || strings.Contains(string(got.body), "tenant_id") {
					t.Errorf("the body names an identifier: %s", got.body)
				}
			})
		}
	}
}
