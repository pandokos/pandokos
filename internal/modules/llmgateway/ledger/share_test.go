package ledger

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
	"github.com/pandokos/pandokos/test/testutil"
)

// admitAll takes n slots for a tenant.
func (r *rig) admitAll(t *testing.T, tid tenant.ID, n int) {
	t.Helper()
	for i := range n {
		if err := r.w.Admit(tid); err != nil {
			t.Fatalf("admission %d of %d: %v", i+1, n, err)
		}
	}
}

// held is the number of tenants that hold a slot, and the slots they hold together.
func (w *Writer) held() (tenants, slots int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, n := range w.byTenant {
		slots += n
	}
	return len(w.byTenant), slots
}

// TestShareOf holds how much of a buffer one tenant can take.
func TestShareOf(t *testing.T) {
	for _, c := range []struct{ buffer, share int }{{1, 1}, {9, 9}, {10, 9}, {100, 90}, {105, 95}, {10000, 9000}, {1000000, 900000}} {
		if got := shareOf(c.buffer); got != c.share {
			t.Errorf("the share of one tenant in a buffer of %d is %d, want %d", c.buffer, got, c.share)
		}
	}
}

// TestTenantShare: a tenant whose requests are all in flight leaves slots to the others, and its refusal is not a state
// of the instance.
func TestTenantShare(t *testing.T) {
	r := start(t, 20, 10, time.Millisecond, &fakeStore{})
	a, b, c := tenantID(t), tenantID(t), tenantID(t)
	ready := func(when string, want bool) {
		t.Helper()
		if err := r.w.Ready(context.Background()); (err == nil) != want {
			t.Errorf("%s: Ready says %v", when, err)
		}
	}
	r.admitAll(t, a, 18)
	for range 3 {
		if err := r.w.Admit(a); !errors.Is(err, usage.ErrTenantShare) {
			t.Fatalf("a tenant beyond its share: %v, want ErrTenantShare", err)
		}
	}
	ready("after the refusals of one tenant", true)
	if s := r.w.Stats(); s.InUse != 18 || s.Refused != 3 {
		t.Errorf("stats %+v, want 18 in use and 3 refused", s)
	}
	r.admitAll(t, b, 2)
	ready("with every slot taken and nobody turned away for it", true)

	// The buffer is full: the tenant with its share is told of its share, any other of the buffer.
	if err := r.w.Admit(a); !errors.Is(err, usage.ErrTenantShare) {
		t.Errorf("the tenant with its share, in a full buffer: %v, want ErrTenantShare", err)
	}
	ready("after a refusal by the share in a full buffer", true)
	if err := r.w.Admit(c); !errors.Is(err, usage.ErrBufferFull) {
		t.Errorf("another tenant in a full buffer: %v, want ErrBufferFull", err)
	}
	ready("after a refusal by the full buffer", false)

	// A slot that comes back can be taken again, one for one.
	r.w.Record(testutil.ValidRecord(a))
	r.wait(t, "the slot is freed", func() bool { return r.w.Stats().InUse == 19 })
	r.admitAll(t, a, 1)
	if err := r.w.Admit(a); !errors.Is(err, usage.ErrTenantShare) {
		t.Errorf("after taking the freed slot again: %v, want ErrTenantShare", err)
	}
}

// TestTenantShareComesBack: every way a slot is freed gives it back to the share of its tenant.
func TestTenantShareComesBack(t *testing.T) {
	for name, c := range map[string]struct {
		refuse func(tenant.ID, []usage.Record) error
		mutate func(*usage.Record)
	}{
		"written":               {},
		"refused by the table":  {refuse: func(tenant.ID, []usage.Record) error { return errors.New("refused") }},
		"refused by the checks": {mutate: func(r *usage.Record) { r.RequestID = "not a request id" }},
	} {
		t.Run(name, func(t *testing.T) {
			r := start(t, 20, 7, time.Millisecond, &fakeStore{fail: c.refuse})
			a, b := tenantID(t), tenantID(t)
			for range 3 { // more turns than the share would allow without giving back
				r.admitAll(t, a, 18)
				r.admitAll(t, b, 2)
				for i := range 20 {
					rec := testutil.ValidRecord(a)
					if i%10 == 0 {
						rec = testutil.ValidRecord(b)
					}
					if c.mutate != nil {
						c.mutate(&rec)
					}
					r.w.Record(rec)
				}
				r.wait(t, "every slot is freed", func() bool { return r.w.Stats().InUse == 0 })
				if tenants, slots := r.w.held(); tenants != 0 || slots != 0 {
					t.Fatalf("%d tenants hold %d slots with none in use", tenants, slots)
				}
			}
		})
	}
	t.Run("recorded without admission", func(t *testing.T) {
		r := start(t, 20, 7, time.Millisecond, &fakeStore{})
		r.w.Record(testutil.ValidRecord(tenantID(t)))
		r.wait(t, "written", func() bool { return r.w.Stats().Written == 1 })
		if tenants, slots := r.w.held(); tenants != 0 || slots != 0 {
			t.Errorf("%d tenants hold %d slots", tenants, slots)
		}
	})
}

// TestTenantShareConcurrent: whatever the order of admissions and records, no tenant holds more than its share, the counts
// add up and end at nothing.
func TestTenantShareConcurrent(t *testing.T) {
	r := start(t, 40, 9, time.Millisecond, &fakeStore{})
	tids := []tenant.ID{tenantID(t), tenantID(t), tenantID(t)}
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Go(func() {
			tid := tids[min(i%8, 2)] // most callers are of one tenant
			for range 100 {
				if r.w.Admit(tid) == nil {
					r.w.Record(testutil.ValidRecord(tid))
				}
			}
		})
	}
	stop := make(chan struct{})
	var watch sync.WaitGroup
	watch.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			r.w.mu.Lock()
			sum := 0
			for _, n := range r.w.byTenant {
				sum += n
				if n > 36 || n < 1 {
					t.Errorf("a tenant holds %d slots of a share of 36", n)
				}
			}
			if sum != r.w.inUse {
				t.Errorf("the tenants hold %d slots and %d are in use", sum, r.w.inUse)
			}
			r.w.mu.Unlock()
			time.Sleep(time.Millisecond)
		}
	})
	wg.Wait()
	close(stop)
	watch.Wait()
	r.wait(t, "every slot is freed", func() bool { return r.w.Stats().InUse == 0 })
	if tenants, slots := r.w.held(); tenants != 0 || slots != 0 {
		t.Errorf("%d tenants hold %d slots at the end", tenants, slots)
	}
}

// BenchmarkAdmission is the cost of one admission with its record, without the database: a writer that is not running,
// whose queue is emptied by hand.
func BenchmarkAdmission(b *testing.B) {
	for name, tenants := range map[string]int{"one tenant": 1, "a thousand tenants": 1000} {
		b.Run(name, func(b *testing.B) {
			o, _ := opts(10000, 500, time.Second)
			w, err := newWriter(o, &fakeStore{})
			if err != nil {
				b.Fatal(err)
			}
			tids := make([]tenant.ID, tenants)
			for i := range tids {
				tids[i] = tenantID(b)
			}
			// Half of the buffer is in flight, as under load.
			for i := range 5000 {
				if err := w.Admit(tids[i%tenants]); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := range b.N {
				t := tids[i%tenants]
				if err := w.Admit(t); err != nil {
					b.Fatal(err)
				}
				w.mu.Lock()
				w.free(t)
				w.mu.Unlock()
			}
		})
	}
}
