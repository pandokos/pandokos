package limits_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"
)

// TestSharedInstallAtTheCutInForce: a load installs its counters at the cut the ledger rows were read up to.
// When the tenant's cut is already past it (another instance folded between the read of the cut and the
// install, or the instance chose a cut of its own because every counter of the request was missing while the
// tenant had a state), the counter would be born behind the tenant's cut; the next fold drops it with its live
// minutes, and the reservations in flight stop being counted: a limit admits more than its maximum. The load
// must install at the cut in force instead.
func TestSharedInstallAtTheCutInForce(t *testing.T) {
	t.Parallel()
	for _, route := range []string{"a fold between the read of the cut and the install", "every counter of the request missing while the tenant has a state"} {
		t.Run(route, func(t *testing.T) {
			t.Parallel()
			w := newInstances(t, 2, worldOpts{})
			ctx := context.Background()
			tn := modelTenant{id: w.d.SeedTenant(t, "behind"), cal: limits.TenantCalendar{Current: mustCal(t, "UTC")}}
			day := tn.at(w.now()).Of(limits.PerDay, w.now())
			lim := func(sa int, max int64) limits.Limit {
				return limits.Limit{Tenant: tn.id, Subject: limits.SubjectServiceAccount, ID: saID(sa), Metric: limits.RequestsPerDay, Max: max,
					Level: limits.LevelTenant, RuleID: "00000000-0000-4000-8000-000000000001", Period: day}
			}
			other, capped := lim(0, 100), lim(1, 2)
			reserve := func(in *instance, id string, l limits.Limit) (limits.Reservation, bool) {
				t.Helper()
				req := limits.Request{ID: id, Limits: []limits.Limit{l}, Start: in.now(), Estimate: limits.Amounts{Cost: pricing.Cost{}}, TTL: time.Hour}
				for range 3 {
					res, ref, err := in.reserve(ctx, req)
					if errors.Is(err, limits.ErrNotLoaded) {
						continue // the retry path of the resolver: load, reserve again
					}
					if err != nil {
						t.Fatalf("reserve %s on instance %d: %v", id, in.idx, err)
					}
					return res, ref == nil
				}
				t.Fatalf("reserve %s on instance %d: still not loaded", id, in.idx)
				return limits.Reservation{}, false
			}

			// The tenant gets its state from instance 1; both instances beat.
			if _, ok := reserve(w.inst[1], "first", other); !ok {
				t.Fatal("the first request was refused")
			}
			w.tickAll()
			switch route {
			case "a fold between the read of the cut and the install":
				w.clk.advance(10 * time.Minute)
				w.tickAll()
				w.clk.advance(10 * time.Minute)
				if err := w.inst[0].sh.Beat(ctx); err != nil {
					t.Fatal(err)
				}
				// Instance 0 reads the cut, reads the ledger, and before its install instance 1 folds the tenant.
				fired := false
				w.inst[0].spy.setBefore(func(script string, _, _ []string) error {
					if script == "install" && !fired {
						fired = true
						w.tick(1)
					}
					return nil
				})
				defer w.inst[0].spy.setBefore(nil)
			default:
				// Instance 0 has the capped counter loaded; it last heard of instance 1 when instance 1's safe point was
				// older, and instance 1 has since folded to instance 0's newer one. Then the counter's key is lost (an
				// eviction): the reserve names every counter of the request, and instance 0 loads with a cut of its own.
				res, ok := reserve(w.inst[0], "loads", capped)
				if !ok {
					t.Fatal("the request that loads the capped counter was refused")
				}
				if err := w.inst[0].sh.Release(ctx, res); err != nil {
					t.Fatal(err)
				}
				w.tickAll()
				w.clk.advance(10 * time.Minute)
				if err := w.inst[0].sh.Beat(ctx); err != nil {
					t.Fatal(err)
				}
				w.clk.advance(10 * time.Minute)
				w.tick(1)
				if _, err := w.inst[0].spy.Do(ctx, "DEL", limits.CounterKey(w.inst[0].sh, capped)); err != nil {
					t.Fatal(err)
				}
			}

			// A long request in flight on the capped limit, then a fold.
			inflight, ok := reserve(w.inst[0], "in-flight", capped)
			if !ok {
				t.Fatal("the request in flight was refused")
			}
			stateCut, _, err := w.inst[1].sh.Cut(ctx, tn.id)
			if err != nil {
				t.Fatal(err)
			}
			if cuts, err := w.inst[0].sh.CutPoints(ctx, tn.id); err != nil {
				t.Fatal(err)
			} else {
				for _, c := range cuts {
					if c.Before(stateCut) {
						t.Errorf("a counter was installed at %v, behind the tenant's cut %v", c, stateCut)
					}
				}
			}
			w.clk.advance(5 * time.Minute)
			if err := w.inst[0].sh.Beat(ctx); err != nil {
				t.Fatal(err)
			}
			w.tick(1)
			if got, ok, err := w.inst[0].sh.Counted(ctx, capped); err != nil || !ok || got.N < 1 {
				t.Errorf("after the fold the counter counts %d (held %v, %v); the request in flight is not counted", got.N, ok, err)
			}
			admitted := 1
			for i := range 2 {
				if _, ok := reserve(w.inst[0], "more-"+strconv.Itoa(i), capped); ok {
					admitted++
				}
			}
			if admitted > int(capped.Max) {
				t.Errorf("%d requests admitted against a limit of %d", admitted, capped.Max)
			}
			if err := w.inst[0].sh.Release(ctx, inflight); err != nil && !errors.Is(err, limits.ErrNotOutstanding) {
				t.Fatal(err)
			}
		})
	}
}

// TestSharedCounterBornDuringFold: a counter created while another instance folds the tenant (after the fold
// read the tenant's counters, before it moved the tenant's cut) keeps the cut in force when it was created,
// which the fold then moves past. The counter is consistent by itself (it holds its live minutes from its own
// cut on): the next fold must bring it to the new cut from its own cut, not drop it with its live minutes and
// the reservations in flight they count.
func TestSharedCounterBornDuringFold(t *testing.T) {
	t.Parallel()
	w := newInstances(t, 2, worldOpts{})
	ctx := context.Background()
	tn := modelTenant{id: w.d.SeedTenant(t, "born"), cal: limits.TenantCalendar{Current: mustCal(t, "UTC")}}
	day := tn.at(w.now()).Of(limits.PerDay, w.now())
	lim := func(sa int, max int64) limits.Limit {
		return limits.Limit{Tenant: tn.id, Subject: limits.SubjectServiceAccount, ID: saID(sa), Metric: limits.RequestsPerDay, Max: max,
			Level: limits.LevelTenant, RuleID: "00000000-0000-4000-8000-000000000001", Period: day}
	}
	other, capped := lim(0, 100), lim(1, 2)
	reserve := func(in *instance, id string, l limits.Limit) (limits.Reservation, bool) {
		t.Helper()
		req := limits.Request{ID: id, Limits: []limits.Limit{l}, Start: in.now(), Estimate: limits.Amounts{Cost: pricing.Cost{}}, TTL: time.Hour}
		for range 3 {
			res, ref, err := in.reserve(ctx, req)
			if errors.Is(err, limits.ErrNotLoaded) {
				continue // the retry path of the resolver: load, reserve again
			}
			if err != nil {
				t.Fatalf("reserve %s on instance %d: %v", id, in.idx, err)
			}
			return res, ref == nil
		}
		t.Fatalf("reserve %s on instance %d: still not loaded", id, in.idx)
		return limits.Reservation{}, false
	}

	// The tenant gets its state from instance 1; its cut moves with two passes.
	if _, ok := reserve(w.inst[1], "first", other); !ok {
		t.Fatal("the first request was refused")
	}
	w.tickAll()
	w.clk.advance(10 * time.Minute)
	w.tickAll()
	w.clk.advance(10 * time.Minute)
	if err := w.inst[0].sh.Beat(ctx); err != nil {
		t.Fatal(err)
	}

	// Instance 1 folds; just before its foldend, instance 0 takes a long request on the capped limit, whose
	// counter is created then, at the cut the fold is about to move.
	fired := false
	var inflight limits.Reservation
	w.inst[1].spy.setBefore(func(script string, _, _ []string) error {
		if script == "foldend" && !fired {
			fired = true
			var ok bool
			if inflight, ok = reserve(w.inst[0], "in-flight", capped); !ok {
				t.Error("the request in flight was refused")
			}
		}
		return nil
	})
	w.tick(1)
	w.inst[1].spy.setBefore(nil)
	if !fired {
		t.Fatal("the fold of instance 1 never reached foldend")
	}
	stateCut, ok, err := w.inst[1].sh.Cut(ctx, tn.id)
	if err != nil || !ok {
		t.Fatalf("cut: %v %v", ok, err)
	}
	cuts, err := w.inst[0].sh.CutPoints(ctx, tn.id)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(cuts, func(c time.Time) bool { return c.Before(stateCut) }) {
		t.Fatalf("no counter behind the tenant's cut %v (counter cuts %v): the race this test is about did not happen", stateCut, cuts)
	}

	// The next fold.
	w.clk.advance(5 * time.Minute)
	if err := w.inst[0].sh.Beat(ctx); err != nil {
		t.Fatal(err)
	}
	w.tick(1)
	if got, ok, err := w.inst[0].sh.Counted(ctx, capped); err != nil || !ok || got.N != 1 {
		t.Errorf("after the next fold the capped counter counts %d (held %v, %v), want the 1 request in flight", got.N, ok, err)
	}
	if cuts, err := w.inst[0].sh.CutPoints(ctx, tn.id); err != nil {
		t.Fatal(err)
	} else if len(cuts) > 0 {
		t.Errorf("after the next fold counters still have cuts %v that differ from the tenant's", cuts)
	}
	admitted := 1
	for i := range 2 {
		if _, ok := reserve(w.inst[0], "more-"+strconv.Itoa(i), capped); ok {
			admitted++
		}
	}
	if admitted > int(capped.Max) {
		t.Errorf("%d requests admitted in flight against a limit of %d", admitted, capped.Max)
	}
	if err := w.inst[0].sh.Release(ctx, inflight); err != nil {
		t.Errorf("release of the request in flight: %v", err)
	}
	if got, ok, err := w.inst[0].sh.Counted(ctx, capped); err != nil || !ok || got.N != 1 {
		t.Errorf("after the release the capped counter counts %d (held %v, %v), want the 1 other request in flight", got.N, ok, err)
	}
}
