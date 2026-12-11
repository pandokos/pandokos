package limits

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"
)

// fakeCall is one call to the counter store as a fake saw it.
type fakeCall struct {
	script     string // the script's name; "" for a plain command
	keys, args []string
	cmd        []string
}

// fakeScripter is a Scripter that records every call and answers with handle (a status-0 answer of the
// script when handle is nil).
type fakeScripter struct {
	mu     sync.Mutex
	calls  []fakeCall
	handle func(c fakeCall) (Reply, error)
}

func (f *fakeScripter) Run(_ context.Context, s Script, keys, args []string) (Reply, error) {
	c := fakeCall{script: s.Name, keys: append([]string(nil), keys...), args: append([]string(nil), args...)}
	return f.answer(c)
}

func (f *fakeScripter) Do(_ context.Context, cmd ...string) (Reply, error) {
	return f.answer(fakeCall{cmd: append([]string(nil), cmd...)})
}

func (f *fakeScripter) answer(c fakeCall) (Reply, error) {
	f.mu.Lock()
	f.calls = append(f.calls, c)
	h := f.handle
	f.mu.Unlock()
	if h != nil {
		return h(c)
	}
	return ints(0), nil
}

func (f *fakeScripter) taken() []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeCall(nil), f.calls...)
}

func (f *fakeScripter) named(script string) []fakeCall {
	var out []fakeCall
	for _, c := range f.taken() {
		if c.script == script {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeScripter) setHandle(h func(fakeCall) (Reply, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handle = h
}

// ints is an array reply of integers: the shape of every answer of a script.
func ints(v ...int64) Reply {
	r := Reply{Kind: ReplyArray}
	for _, n := range v {
		r.Array = append(r.Array, Reply{Kind: ReplyInt, Int: n})
	}
	return r
}

// newFakeShared returns a Shared over a fake, with the clock of clk, prefix "pk:1" and instance "i1".
func newFakeShared(t *testing.T, clk *clock, edit func(*SharedOptions)) (*Shared, *fakeScripter, *logBuffer) {
	t.Helper()
	f := &fakeScripter{}
	l, buf := newLogger()
	o := SharedOptions{Conn: f, Prefix: "pk:1", Instance: "i1", Logger: l, Horizon: testHorizon, Timeout: time.Second}
	if edit != nil {
		edit(&o)
	}
	s, err := NewShared(o)
	if err != nil {
		t.Fatalf("NewShared: %v", err)
	}
	SetSharedClocks(s, clk.now, nil)
	return s, f, buf
}

// takenFor reserves r on a store whose fake answers with status 5 (before the cut: a valid answer that
// changes nothing and is not a failure of the store) and returns the keys and arguments of the call.
func reserveCall(t *testing.T, s *Shared, f *fakeScripter, r Request) fakeCall {
	t.Helper()
	n := len(f.named("reserve"))
	_, _, _ = s.Reserve(context.Background(), r)
	calls := f.named("reserve")
	if len(calls) != n+1 {
		t.Fatalf("a reserve made %d calls of the reserve script, want 1", len(calls)-n)
	}
	return calls[n]
}

func before5(fakeCall) (Reply, error) { return ints(5), nil }

// TestStoreKeys is T-1148: the layout of section 5.3 (prefix, version, hash tag), the counter ID
// injective over random and hostile identifiers, identifiers only and never a name, and the keys of
// one request all carrying one tenant.
func TestStoreKeys(t *testing.T) {
	t.Parallel()
	clk := newClock()
	s, f, _ := newFakeShared(t, clk, nil)
	f.setHandle(before5)
	a, b := tid(1), tid(2)

	t.Run("layout", func(t *testing.T) {
		const names = "NAME-OF-A-PROVIDER NAME-OF-A-MODEL"
		per := Period{Start: time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)}
		ls := []Limit{
			lim(a, SubjectTenant, "", ConcurrentRequests, 3),
			lim(a, SubjectServiceAccount, "sa-1", RequestsPerMinute, 30),
			lim(a, SubjectKey, "key-1", TokensPerMinute, 1000),
			perLimit(a, SubjectTenant, "", RequestsPerDay, 100, per),
		}
		ls[1].ProviderID, ls[1].Provider = "prov-id", "NAME-OF-A-PROVIDER"
		ls[2].ModelID, ls[2].Model = "model-id", "NAME-OF-A-MODEL"
		c := reserveCall(t, s, f, periodReq("req-1", per.Start.Add(time.Hour), time.Minute, 10, pricing.Cost{}, ls...))
		if len(c.keys) != 4+len(ls) {
			t.Fatalf("%d keys for %d limits, want gen, exp, m, record and one per limit", len(c.keys), len(ls))
		}
		if c.keys[0] != "pk:1:gen" || c.keys[1] != "pk:1:exp" {
			t.Errorf("KEYS[1], KEYS[2] = %q, %q, want pk:1:gen and pk:1:exp", c.keys[0], c.keys[1])
		}
		tag := "{" + a.String() + "}"
		if c.keys[2] != "pk:1:"+tag+":m" {
			t.Errorf("the tenant's state is %q, want pk:1:%s:m", c.keys[2], tag)
		}
		if !strings.HasPrefix(c.keys[3], "pk:1:"+tag+":r:") {
			t.Errorf("the record is %q, want the prefix pk:1:%s:r:", c.keys[3], tag)
		}
		for i, kind := range []string{"g", "w", "w", "p"} {
			if want := "pk:1:" + tag + ":" + kind + ":"; !strings.HasPrefix(c.keys[4+i], want) {
				t.Errorf("limit %d (%s) has the key %q, want the prefix %s", i, ls[i].Metric, c.keys[4+i], want)
			}
		}
		all := strings.Join(append(append([]string{}, c.keys...), c.args...), "\x00")
		for _, n := range strings.Fields(names) {
			if strings.Contains(all, n) {
				t.Errorf("the name %q reached the store: only identifiers do", n)
			}
		}
		for _, id := range []string{"sa-1", "key-1", "prov-id", "model-id"} {
			if !strings.Contains(strings.Join(c.keys, "\x00"), id) {
				t.Errorf("the identifier %q is not in any key", id)
			}
		}
		// Keys 2 onwards belong to the tenant, and only to it.
		for i, k := range c.keys[2:] {
			if strings.Count(k, "{") != 1 || strings.Count(k, "}") != 1 || !strings.Contains(k, tag) {
				t.Errorf("key %d %q does not carry exactly the hash tag of the tenant", i+2, k)
			}
		}
		if strings.Contains(strings.Join(c.keys, "\x00"), b.String()) {
			t.Error("the keys of a request of tenant A mention tenant B")
		}
	})

	t.Run("injective", func(t *testing.T) {
		seed := seedOf(t)
		rng := rngOf(seed, 0)
		alphabet := []string{"a", "b", "1", "|", "{", "}", "%", ":", "/", " ", "é", "-", "_", "%7C", "%7B", "||", "{}", "}{", "%25", "\n"}
		field := func() string {
			var sb strings.Builder
			for range rng.IntN(5) {
				sb.WriteString(alphabet[rng.IntN(len(alphabet))])
			}
			return sb.String()
		}
		seen := map[string]string{}
		metrics := []Metric{ConcurrentRequests, RequestsPerMinute, TokensPerMinute}
		for i := range 3000 {
			tn := a
			if rng.IntN(2) == 0 {
				tn = b
			}
			kind := SubjectKinds()[rng.IntN(3)]
			l := lim(tn, kind, field(), metrics[rng.IntN(3)], 5)
			l.ProviderID, l.ModelID = field(), field()
			c := reserveCall(t, s, f, request(fmt.Sprintf("r%d", i), time.Minute, 1, l))
			key := c.keys[4]
			if strings.Count(key, "{") != 1 || strings.Count(key, "}") != 1 {
				t.Fatalf("limit %+v: the key %q has a brace that is not the tenant's hash tag", l, key)
			}
			id := fmt.Sprintf("%v|%s|%q|%q|%q|%s", tn, kind, l.ID, l.ProviderID, l.ModelID, l.Metric)
			if prev, dup := seen[key]; dup && prev != id {
				t.Fatalf("two counters share the key %q: %s and %s", key, prev, id)
			}
			seen[key] = id
		}
		keysOf := map[string]string{}
		for k, id := range seen {
			if prev, dup := keysOf[id]; dup && prev != k {
				t.Fatalf("one counter has two keys: %q and %q", prev, k)
			}
			keysOf[id] = k
		}
	})

	t.Run("a prefix is a boundary", func(t *testing.T) {
		clk := newClock()
		s2, f2, _ := newFakeShared(t, clk, func(o *SharedOptions) { o.Prefix = "other:1" })
		f2.setHandle(before5)
		c := reserveCall(t, s2, f2, request("r", time.Minute, 1, lim(a, SubjectTenant, "", RequestsPerMinute, 5)))
		for i, k := range c.keys {
			if !strings.HasPrefix(k, "other:1:") {
				t.Errorf("key %d %q is outside the prefix", i, k)
			}
		}
	})
}
