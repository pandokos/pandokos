package limits

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// hostile is a set of identifiers that would break an encoding that does not escape.
var hostile = []string{
	"", "a", "k1", "t0123456789abcdef", "a|b", "|", "||", "{", "}", "{x}", "%", "%7C", "%41", "%%", "a%b", "{tenant}",
	"pipe|brace{}percent%", "é", "日本語", "a b", "a\nb", "a\x00b", strings.Repeat("x", 200), "tk-7|3|k", ":", "/", "#",
}

// randomKey is a counter key of any metric with identifiers drawn from the hostile set and random text.
func randomKey(r *rand.Rand) counterKey {
	pick := func() string {
		if r.IntN(3) == 0 {
			b := make([]byte, r.IntN(12))
			for i := range b {
				b[i] = byte(r.IntN(256))
			}
			return strings.ToValidUTF8(string(b), "?")
		}
		return hostile[r.IntN(len(hostile))]
	}
	metrics := make([]Metric, 0, len(metricCodes))
	for m := range metricCodes {
		metrics = append(metrics, m)
	}
	k := counterKey{
		kind: []SubjectKind{SubjectTenant, SubjectServiceAccount, SubjectKey}[r.IntN(3)],
		id:   pick(), provider: pick(), model: pick(), currency: pick(),
		metric: metrics[r.IntN(len(metrics))],
	}
	if isPeriod(k.metric) {
		k.periodStart = r.Int64N(1 << 40)
	}
	return k
}

// TestCounterIDRoundTrip is T-1229: parseCounterID(counterID(k)) == k over random and hostile identifiers; text
// that counterID cannot produce is refused.
func TestCounterIDRoundTrip(t *testing.T) {
	t.Parallel()
	t.Run("every metric, every subject, hostile identifiers", func(t *testing.T) {
		for m := range metricCodes {
			for _, kind := range []SubjectKind{SubjectTenant, SubjectServiceAccount, SubjectKey} {
				for _, id := range hostile {
					k := counterKey{kind: kind, id: id, provider: id, model: id + "|m", metric: m, currency: id}
					if isPeriod(m) {
						k.periodStart = 1_800_000_000
					}
					got, err := parseCounterID(counterID(k))
					if err != nil {
						t.Fatalf("%+v: %v (the ID %q)", k, err, counterID(k))
					}
					if !reflect.DeepEqual(got, k) {
						t.Fatalf("round trip of %q: got %+v, want %+v", counterID(k), got, k)
					}
				}
			}
		}
	})
	t.Run("random keys", func(t *testing.T) {
		r := rand.New(rand.NewPCG(8, 2))
		for range 5000 {
			k := randomKey(r)
			id := counterID(k)
			got, err := parseCounterID(id)
			if err != nil || !reflect.DeepEqual(got, k) {
				t.Fatalf("round trip of %q: got %+v, %v; want %+v", id, got, err, k)
			}
			if counterID(got) != id {
				t.Fatalf("counterID(parse(%q)) = %q", id, counterID(got))
			}
		}
	})
	t.Run("the key has no tenant: it is the hash tag, not a field", func(t *testing.T) {
		k := counterKey{tenant: tid(1), kind: SubjectTenant, metric: RequestsPerDay, periodStart: 5}
		got, err := parseCounterID(counterID(k))
		if err != nil {
			t.Fatal(err)
		}
		if !got.tenant.IsZero() {
			t.Errorf("the parsed key carries the tenant %v", got.tenant)
		}
	})
	t.Run("text counterID cannot produce is refused", func(t *testing.T) {
		const ok = "t||||rd||1800000000"
		if _, err := parseCounterID(ok); err != nil {
			t.Fatalf("the reference text %q: %v", ok, err)
		}
		for name, bad := range map[string]string{
			"empty":                     "",
			"too few fields":            "t|||rd|",
			"too few fields for period": "t||||rd|",
			"too many fields":           "t||||rd||1800000000|1",
			"unknown subject code":      "x||||rd||1800000000",
			"fallback subject":          "?tenant||||rd||1800000000",
			"unknown metric code":       "t||||zz||1800000000",
			"empty metric code":         "t|||||1800000000",
			"upper-case metric code":    "t||||RD||1800000000",
			"period without a start":    "t||||rd||",
			"start not a number":        "t||||rd||abc",
			"start with a sign":         "t||||rd||+5",
			"start negative":            "t||||rd||-5",
			"start with a leading zero": "t||||rd||05",
			"start too large":           "t||||rd||99999999999999999999",
			"a start on a rate metric":  "t||||rm||1800000000",
			"an escape that is not one": "t|%41|||rd||1800000000",
			"a dangling percent":        "t|%|||rd||1800000000",
			"a truncated escape":        "t|%7|||rd||1800000000",
			"a lower-case escape":       "t|%7c|||rd||1800000000",
			"an unknown escape":         "t|%ZZ|||rd||1800000000",
			"a raw brace":               "t|{|||rd||1800000000",
		} {
			if k, err := parseCounterID(bad); err == nil {
				t.Errorf("%s: %q parsed as %+v", name, bad, k)
			}
		}
		// Rate metrics have no start field.
		if _, err := parseCounterID("t||||rm|"); err != nil {
			t.Errorf("a rate counter: %v", err)
		}
	})
}

func loadCounters(n int) []loadCounter {
	out := make([]loadCounter, n)
	for i := range out {
		k := counterKey{kind: SubjectKey, id: "k" + strconv.Itoa(i), metric: TokensPerDay, periodStart: 1_800_000_000}
		out[i] = loadCounter{ID: counterID(k), PeriodEnd: 1_800_086_400}
	}
	return out
}

func validLoadRequest(n int) loadRequest {
	return loadRequest{Version: 1, Tenant: tid(7).String(), Deadline: time.Date(2026, 12, 2, 12, 0, 5, 0, time.UTC).UnixMilli(), Counters: loadCounters(n)}
}

// TestLoadRequestWire is T-1230: the request round-trips; the decoder is strict; the two caps; a request splits at
// 64 counters.
func TestLoadRequestWire(t *testing.T) {
	t.Parallel()
	t.Run("round trip, and the text of the wire", func(t *testing.T) {
		for _, n := range []int{1, 2, 63, 64} {
			req := validLoadRequest(n)
			b, err := encodeLoadRequest(req)
			if err != nil {
				t.Fatalf("%d counters: %v", n, err)
			}
			got, err := decodeLoadRequest(b)
			if err != nil || !reflect.DeepEqual(got, req) {
				t.Fatalf("%d counters: got %+v, %v", n, got, err)
			}
		}
		b, err := encodeLoadRequest(validLoadRequest(1))
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("not JSON: %q", b)
		}
		if len(m) != 4 || m["v"] != float64(1) || m["t"] != tid(7).String() || m["d"] == nil || m["c"] == nil {
			t.Errorf("the members of the request: %v", m)
		}
		c := m["c"].([]any)[0].(map[string]any)
		if len(c) != 2 || c["k"] == nil || c["e"] == nil {
			t.Errorf("the members of a counter: %v", c)
		}
	})

	t.Run("the decoder is strict", func(t *testing.T) {
		good, err := encodeLoadRequest(validLoadRequest(2))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := decodeLoadRequest(good); err != nil {
			t.Fatal(err)
		}
		tn := tid(7).String()
		cs := `[{"k":"k|a|||td||1800000000","e":1800086400}]`
		for name, bad := range map[string]string{
			"empty":                   ``,
			"not JSON":                `{`,
			"null":                    `null`,
			"an array":                `[]`,
			"unknown member":          `{"v":1,"t":"` + tn + `","d":1,"c":[{"k":"t||||td||1","e":1}],"x":1}`,
			"unknown counter member":  `{"v":1,"t":"` + tn + `","d":1,"c":[{"k":"t||||td||1","e":1,"x":1}]}`,
			"another version":         `{"v":2,"t":"` + tn + `","d":1,"c":[{"k":"t||||td||1","e":1}]}`,
			"no version":              `{"t":"` + tn + `","d":1,"c":[{"k":"t||||td||1","e":1}]}`,
			"a tenant that is no ID":  `{"v":1,"t":"acme","d":1,"c":[{"k":"t||||td||1","e":1}]}`,
			"an empty tenant":         `{"v":1,"t":"","d":1,"c":[{"k":"t||||td||1","e":1}]}`,
			"a number for the tenant": `{"v":1,"t":5,"d":1,"c":[{"k":"t||||td||1","e":1}]}`,
			"a counter ID that counterID cannot produce": `{"v":1,"t":"` + tn + `","d":1,"c":[{"k":"x||||td||1","e":1}]}`,
			"a counter ID with an escape of no kind":     `{"v":1,"t":"` + tn + `","d":1,"c":[{"k":"t|%41|||td||1","e":1}]}`,
			"a string for the deadline":                  `{"v":1,"t":"` + tn + `","d":"1","c":` + cs + `}`,
			"a fractional deadline":                      `{"v":1,"t":"` + tn + `","d":1.5,"c":` + cs + `}`,
			"a string for the period end":                `{"v":1,"t":"` + tn + `","d":1,"c":[{"k":"t||||td||1","e":"1"}]}`,
			"trailing data":                              string(good) + ` {}`,
			"trailing garbage":                           string(good) + `x`,
		} {
			if got, err := decodeLoadRequest([]byte(bad)); err == nil {
				t.Errorf("%s: %q decoded as %+v", name, bad, got)
			}
		}
		if _, err := decodeLoadRequest(append(bytes.TrimSpace(good), '\n')); err != nil {
			t.Errorf("a trailing newline: %v", err)
		}
	})

	t.Run("the two caps", func(t *testing.T) {
		over := validLoadRequest(maxLoadRequestCounters + 1)
		if b, err := encodeLoadRequest(over); err == nil {
			if _, derr := decodeLoadRequest(b); derr == nil {
				t.Errorf("a request of %d counters round-trips", len(over.Counters))
			}
		}
		raw, err := json.Marshal(over)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := decodeLoadRequest(raw); err == nil {
			t.Errorf("a request of %d counters was decoded", len(over.Counters))
		}
		long := validLoadRequest(1)
		long.Counters[0].ID = counterID(counterKey{kind: SubjectKey, id: strings.Repeat("x", maxLoadRequestBytes), metric: TokensPerDay, periodStart: 1})
		if raw, _ := json.Marshal(long); len(raw) <= maxLoadRequestBytes {
			t.Fatalf("the test's own request is %d bytes", len(raw))
		} else if _, err := decodeLoadRequest(raw); err == nil {
			t.Errorf("a request of %d bytes was decoded", len(raw))
		}
		if b, err := encodeLoadRequest(long); err == nil && len(b) > maxLoadRequestBytes {
			t.Errorf("a request of %d bytes was encoded", len(b))
		}
		if _, err := encodeLoadRequest(validLoadRequest(0)); err == nil {
			if b, _ := encodeLoadRequest(validLoadRequest(0)); len(b) == 0 {
				t.Error("an empty request encodes to nothing")
			}
		}
	})

	t.Run("a request splits at 64 counters", func(t *testing.T) {
		dl := validLoadRequest(1).Deadline
		for _, n := range []int{1, 63, 64, 65, 128, 129, 200} {
			cs := loadCounters(n)
			reqs := splitLoadRequests(tid(7).String(), dl, cs)
			if want := (n + maxLoadRequestCounters - 1) / maxLoadRequestCounters; len(reqs) != want {
				t.Fatalf("%d counters: %d requests, want %d", n, len(reqs), want)
			}
			var all []loadCounter
			for _, r := range reqs {
				if r.Version != 1 || r.Tenant != tid(7).String() || r.Deadline != dl || len(r.Counters) == 0 || len(r.Counters) > maxLoadRequestCounters {
					t.Errorf("%d counters: a request %+v", n, r)
				}
				b, err := encodeLoadRequest(r)
				if err != nil || len(b) > maxLoadRequestBytes {
					t.Errorf("%d counters: a request that does not encode in %d bytes: %d, %v", n, maxLoadRequestBytes, len(b), err)
				}
				all = append(all, r.Counters...)
			}
			if !reflect.DeepEqual(all, cs) {
				t.Errorf("%d counters: the requests do not hold the counters in order", n)
			}
		}
		if got := splitLoadRequests(tid(7).String(), dl, nil); len(got) != 0 {
			t.Errorf("no counters: %d requests", len(got))
		}
	})
}
