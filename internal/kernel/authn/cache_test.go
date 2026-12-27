package authn

import (
	"fmt"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestCache(ttl time.Duration) (*cache, *clock) {
	clk := &clock{t: time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)}
	return newCache(clk.now, ttl, slog.New(slog.NewTextHandler(io.Discard, nil))), clk
}

func keyIDFor(i int) string { return fmt.Sprintf("t%016d", i) }

// TestCache is T-208, extended in sprint 2.1 (T-306): a payload `vault:<tenant>` removes no
// principal, whatever it names; and in sprint 2.2 (T-381): `catalog` and `catalog:<tenant>`
// remove none either.
func TestCache(t *testing.T) {
	t.Parallel()
	const tenantA, tenantB = "0192f0f0-0000-7000-8000-00000000000a", "0192f0f0-0000-7000-8000-00000000000b"

	t.Run("an entry lives for the lifetime from its creation however often it is read", func(t *testing.T) {
		c, clk := newTestCache(30 * time.Second)
		c.put("tkey", tenantA, &entry{})
		for i := 0; i < 29; i++ {
			clk.advance(time.Second)
			if _, ok := c.get("tkey"); !ok {
				t.Fatalf("the entry is gone after %d s", i+1)
			}
		}
		clk.advance(time.Second - time.Nanosecond)
		if _, ok := c.get("tkey"); !ok {
			t.Fatal("the entry is gone before its lifetime ends")
		}
		clk.advance(time.Nanosecond)
		if _, ok := c.get("tkey"); ok {
			t.Fatal("the entry outlived its lifetime: use extends it")
		}
		if pos, _ := c.sizes(); pos != 0 {
			t.Errorf("an expired entry is still counted: %d", pos)
		}
	})

	t.Run("the lifetime counts from the start of the lookup, not from its end", func(t *testing.T) {
		c, clk := newTestCache(30 * time.Second)
		start := clk.now()
		clk.advance(10 * time.Second) // the reads took 10 s
		c.putAt("tkey", tenantA, &entry{}, start)
		c.putNegativeAt("tunknown", start)
		clk.advance(20*time.Second - time.Nanosecond)
		if _, ok := c.get("tkey"); !ok {
			t.Fatal("the entry is gone before its lifetime from the start ends")
		}
		clk.advance(time.Nanosecond)
		if _, ok := c.get("tkey"); ok {
			t.Fatal("the entry outlived start + lifetime: it was stamped at the end of the reads")
		}
		if c.negative("tunknown") {
			t.Fatal("the negative entry (5 s) outlived start + lifetime")
		}
	})

	t.Run("negative entries last 5 seconds", func(t *testing.T) {
		c, clk := newTestCache(time.Minute)
		c.putNegative("tunknown")
		if !c.negative("tunknown") || c.negative("tother") {
			t.Fatal("a negative entry is missing or too wide")
		}
		clk.advance(5*time.Second - time.Nanosecond)
		if !c.negative("tunknown") {
			t.Fatal("the negative entry expired early")
		}
		clk.advance(time.Nanosecond)
		if c.negative("tunknown") {
			t.Fatal("the negative entry lasted more than 5 s")
		}
	})

	t.Run("a tenant payload removes the entries of that tenant only", func(t *testing.T) {
		c, _ := newTestCache(time.Minute)
		c.put("ta1", tenantA, &entry{})
		c.put("ta2", tenantA, &entry{})
		c.put("tb1", tenantB, &entry{})
		c.putNegative("tunknown")
		c.invalidate("tenant:" + tenantA)
		if _, ok := c.get("ta1"); ok {
			t.Error("ta1 survived")
		}
		if _, ok := c.get("ta2"); ok {
			t.Error("ta2 survived")
		}
		if _, ok := c.get("tb1"); !ok {
			t.Error("the other tenant lost an entry")
		}
		if !c.negative("tunknown") {
			t.Error("a negative entry was removed by a tenant payload")
		}
		// A key that is put again after the invalidation is cached again.
		c.put("ta1", tenantA, &entry{})
		if _, ok := c.get("ta1"); !ok {
			t.Error("the cache refuses an entry after an invalidation")
		}
	})

	t.Run("platform and probes remove nothing", func(t *testing.T) {
		c, _ := newTestCache(time.Minute)
		c.put("ta1", tenantA, &entry{})
		c.putNegative("tunknown")
		for _, p := range []string{"platform", "probe:0123456789abcdef", "probe:", "vault:" + tenantA, "vault:" + tenantB, "vault:", "issuers", "limits", "limits:" + tenantA, "limits:" + tenantB, "limits:",
			"organization:" + tenantA} {
			c.invalidate(p)
		}
		if pos, neg := c.sizes(); pos != 1 || neg != 1 {
			t.Errorf("sizes %d/%d after payloads that remove nothing", pos, neg)
		}
	})

	t.Run("a vault payload removes no principal", func(t *testing.T) {
		c, _ := newTestCache(time.Minute)
		c.put("ta1", tenantA, &entry{})
		c.put("tb1", tenantB, &entry{})
		c.putNegative("tunknown")
		c.invalidate("vault:" + tenantA)
		if _, ok := c.get("ta1"); !ok {
			t.Error("the principal of the tenant named by a vault payload was removed")
		}
		if _, ok := c.get("tb1"); !ok {
			t.Error("the principal of another tenant was removed")
		}
		if !c.negative("tunknown") {
			t.Error("a negative entry was removed by a vault payload")
		}
		// A payload of a kind nobody knows still flushes (ADR 0030).
		c.invalidate("vaults:" + tenantA)
		if pos, neg := c.sizes(); pos != 0 || neg != 0 {
			t.Errorf("sizes %d/%d after an unknown payload", pos, neg)
		}
	})

	// Sprint 4.1: the payload that platform-level registrations and their tenant lists send is
	// not about virtual keys: it removes no principal of a key, and "issuers:" and its
	// look-alikes are payloads nobody knows, which flush.
	t.Run("an issuers payload removes no principal of a key", func(t *testing.T) {
		c, _ := newTestCache(time.Minute)
		c.put("ta1", tenantA, &entry{})
		c.put("tb1", tenantB, &entry{})
		c.putNegative("tunknown")
		c.invalidate("issuers")
		if pos, neg := c.sizes(); pos != 2 || neg != 1 {
			t.Fatalf("sizes %d/%d after the payload issuers", pos, neg)
		}
		for _, k := range []string{"ta1", "tb1"} {
			if _, ok := c.get(k); !ok {
				t.Errorf("%s was removed by the payload issuers", k)
			}
		}
		c.invalidate("issuers:" + tenantA)
		if pos, neg := c.sizes(); pos != 0 || neg != 0 {
			t.Errorf("sizes %d/%d after a look-alike payload nobody knows", pos, neg)
		}
	})

	t.Run("a catalogue payload removes no principal", func(t *testing.T) {
		c, _ := newTestCache(time.Minute)
		c.put("ta1", tenantA, &entry{})
		c.put("tb1", tenantB, &entry{})
		c.putNegative("tunknown")
		for _, p := range []string{"catalog", "catalog:" + tenantA, "catalog:" + tenantB, "catalog:", "catalog:not-a-tenant"} {
			c.invalidate(p)
			if pos, neg := c.sizes(); pos != 2 || neg != 1 {
				t.Fatalf("sizes %d/%d after %q", pos, neg, p)
			}
		}
		for _, k := range []string{"ta1", "tb1"} {
			if _, ok := c.get(k); !ok {
				t.Errorf("%s was removed by a catalogue payload", k)
			}
		}
		// The limit rules of sprint 5.1 are not about principals either.
		for _, p := range []string{"limits", "limits:" + tenantA, "limits:" + tenantB, "limits:"} {
			c.invalidate(p)
			if pos, neg := c.sizes(); pos != 2 || neg != 1 {
				t.Fatalf("sizes %d/%d after %q", pos, neg, p)
			}
		}
		// "catalogue" and other look-alikes are payloads nobody knows: they flush (ADR 0030).
		c.invalidate("catalogue")
		if pos, neg := c.sizes(); pos != 0 || neg != 0 {
			t.Errorf("sizes %d/%d after an unknown payload", pos, neg)
		}
	})

	t.Run("an unknown payload and Flush remove everything", func(t *testing.T) {
		for _, how := range []string{"unknown", "flush", "malformed tenant", "empty"} {
			c, _ := newTestCache(time.Minute)
			c.put("ta1", tenantA, &entry{})
			c.put("tb1", tenantB, &entry{})
			c.putNegative("tunknown")
			switch how {
			case "unknown":
				c.invalidate("something:else")
			case "flush":
				c.flush("reset")
			case "malformed tenant":
				c.invalidate("tenant:")
			case "empty":
				c.invalidate("")
			}
			if how == "malformed tenant" {
				// A tenant payload without an ID names nobody; forward compatibility says flush.
				if pos, neg := c.sizes(); pos != 0 || neg != 0 {
					t.Errorf("%s: sizes %d/%d", how, pos, neg)
				}
				continue
			}
			if pos, neg := c.sizes(); pos != 0 || neg != 0 {
				t.Errorf("%s: sizes %d/%d, want 0/0", how, pos, neg)
			}
		}
	})

	t.Run("a full map is emptied", func(t *testing.T) {
		c, _ := newTestCache(time.Minute)
		for i := 0; i < maxEntries; i++ {
			c.put(keyIDFor(i), tenantA, &entry{})
		}
		if pos, _ := c.sizes(); pos != maxEntries {
			t.Fatalf("%d positive entries, want %d", pos, maxEntries)
		}
		c.put("tone-more", tenantA, &entry{})
		if _, ok := c.get(keyIDFor(0)); ok {
			t.Error("the map was not emptied when it was full")
		}
		if _, ok := c.get("tone-more"); !ok {
			t.Error("the new entry is missing after the flush")
		}
		if pos, _ := c.sizes(); pos != 1 {
			t.Errorf("%d positive entries after the flush, want 1", pos)
		}
		for i := 0; i < maxEntries; i++ {
			c.putNegative(keyIDFor(i))
		}
		c.putNegative("tone-more")
		if c.negative(keyIDFor(0)) || !c.negative("tone-more") {
			t.Error("the negative map was not emptied when it was full")
		}
	})
}

// The payload organization:<id> says that an account or an issuer of that organization changed: it drops the entries of
// the organization that are no tenant's, and none of a tenant or of another organization. It drops the refusals, whose
// they are is not known, and so does tenant:<id>: an identity that was not mapped may be now.
func TestLookupCacheOrganizationPayload(t *testing.T) {
	t.Parallel()
	const one, two, tenantID = "0192f0f0-0000-7000-8000-0000000000a1", "0192f0f0-0000-7000-8000-0000000000a2", "0192f0f0-0000-7000-8000-0000000000b1"
	clk := &clock{t: time.Unix(1_700_000_000, 0)}
	c := newLookupCache[string]("test", clk.now, time.Minute, slog.New(slog.DiscardHandler))
	entries := map[string]found[string]{
		"account of one":         {v: "a", organizationID: one},
		"account of two":         {v: "b", organizationID: two},
		"account of a tenant":    {v: "c", tenantID: tenantID},
		"account of no one's":    {v: "d"},
		"refusal of an identity": {reason: ReasonSubjectNotMapped},
	}
	keep := func() {
		_, epoch, _ := c.cached("none")
		for key, f := range entries {
			c.keep(key, f, epoch, clk.now())
		}
	}
	held := func() (keys []string) {
		for key := range entries {
			if _, _, ok := c.cached(key); ok {
				keys = append(keys, key)
			}
		}
		slices.Sort(keys)
		return keys
	}
	for payload, gone := range map[string]string{"organization:" + one: "account of one", "organization:" + two: "account of two", "tenant:" + tenantID: "account of a tenant"} {
		keep()
		c.invalidate(payload)
		if got := held(); len(got) != len(entries)-2 || slices.Contains(got, gone) || slices.Contains(got, "refusal of an identity") {
			t.Errorf("after %s: %q are held, want all but %q and the refusal", payload, got, gone)
		}
	}
	keep()
	_, epoch, _ := c.cached("none")
	c.invalidate("organization:" + one)
	c.keep("late", found[string]{v: "x", organizationID: one}, epoch, clk.now())
	if _, _, ok := c.cached("late"); ok {
		t.Error("a read that began before the payload is kept")
	}
	keep()
	c.invalidate("something-else")
	if got := held(); len(got) != 0 {
		t.Errorf("after a payload that nobody knows: %q are held", got)
	}
}
