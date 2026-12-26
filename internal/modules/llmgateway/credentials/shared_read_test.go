package credentials

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

type openedOrNot struct {
	got Opened
	err error
}

// hold makes the next reads of the source wait until release; entered gets one value for each.
func (w *uworld) hold() (entered chan struct{}, release func()) {
	entered = make(chan struct{}, 100)
	gate := make(chan struct{})
	w.src.mu.Lock()
	defer w.src.mu.Unlock()
	w.src.onRead = func() {
		entered <- struct{}{}
		<-gate
	}
	return entered, func() {
		w.src.mu.Lock()
		w.src.onRead = nil
		w.src.mu.Unlock()
		close(gate)
	}
}

func (w *uworld) openAsync(ctx context.Context, tid tenant.ID, pin string) chan openedOrNot {
	out := make(chan openedOrNot, 1)
	go func() {
		got, err := w.o.Open(ctx, Use{Principal: principalOf(tid, pin), RequestID: "req-0001", Provider: "openai"})
		out <- openedOrNot{got, err}
	}()
	return out
}

func (w *uworld) waitForCallers(n int) {
	w.t.Helper()
	for deadline := time.Now().Add(4 * time.Second); w.o.reads.Waiting() != n; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			w.t.Fatalf("%d calls wait for a read, want %d", w.o.reads.Waiting(), n)
		}
	}
}

// Calls that need the same credential at once, when it is not cached, share one read of its row and one open.
func TestOpenIsShared(t *testing.T) {
	t.Parallel()
	a, b := uid(1), uid(2)
	bg := context.Background()
	world := func(t *testing.T) *uworld {
		w := newUWorld(t)
		for _, tid := range []tenant.ID{a, b} {
			w.addTenant(tid)
			w.addCredential(tid, cuid(1), "openai", "main", "active", "plaintext-of-"+tid.String(), true)
		}
		return w
	}

	for name, c := range map[string]struct{ pin, kind string }{"the default": {"", "def"}, "a pinned one": {cuid(1), "cred"}} {
		t.Run(name+": one read for each tenant", func(t *testing.T) {
			t.Parallel()
			w := world(t)
			_, release := w.hold()
			asked := map[tenant.ID][]chan openedOrNot{}
			for range 40 {
				for _, tid := range []tenant.ID{a, b} {
					asked[tid] = append(asked[tid], w.openAsync(bg, tid, c.pin))
				}
			}
			w.waitForCallers(80)
			release()
			for tid, list := range asked {
				for _, ch := range list {
					if r := <-ch; r.err != nil || r.got.Secret.Reveal() != "plaintext-of-"+tid.String() || r.got.Pinned != (c.pin != "") {
						t.Errorf("%v: pinned %v, %v", tid, r.got.Pinned, r.err)
					}
				}
				if n, keys := w.src.count(c.kind, tid), w.src.count("dek", tid); n != 1 || keys != 1 {
					t.Errorf("%d reads of the credential and %d of the data key, want 1 and 1", n, keys)
				}
			}
			reads := w.src.total()
			w.mustOpen(principalOf(a, c.pin), "openai", "plaintext-of-"+a.String())
			if w.src.total() != reads {
				t.Error("the shared answer was not cached")
			}
		})
	}

	t.Run("the call that began the read is cancelled", func(t *testing.T) {
		t.Parallel()
		w := world(t)
		entered, release := w.hold()
		ctx, cancel := context.WithCancel(bg)
		leaving := w.openAsync(ctx, a, "")
		<-entered
		staying := w.openAsync(bg, a, "")
		w.waitForCallers(2)
		cancel()
		if r := <-leaving; !errors.Is(r.err, vault.ErrUnavailable) || !errors.Is(r.err, context.Canceled) {
			t.Errorf("the call that left: %v", r.err)
		}
		release()
		if r := <-staying; r.err != nil {
			t.Errorf("the call that stayed: %v", r.err)
		}
		if n := w.src.count("def", a); n != 1 {
			t.Errorf("%d reads, want 1", n)
		}
	})

	t.Run("a failure is of every call and is not kept", func(t *testing.T) {
		t.Parallel()
		w := world(t)
		w.src.fail["def"] = errors.New("down")
		_, release := w.hold()
		asked := []chan openedOrNot{w.openAsync(bg, a, ""), w.openAsync(bg, a, "")}
		w.waitForCallers(2)
		release()
		for _, ch := range asked {
			if r := <-ch; !errors.Is(r.err, vault.ErrUnavailable) || errors.Is(r.err, ErrNoCredential) {
				t.Errorf("%v, want vault.ErrUnavailable", r.err)
			}
		}
		delete(w.src.fail, "def")
		w.mustOpen(principalOf(a, ""), "openai", "plaintext-of-"+a.String())
	})

	for name, invalidate := range map[string]func(o *Opener){
		"the notification of the vault":  func(o *Opener) { o.Invalidate("vault:" + a.String()) },
		"the notification of the tenant": func(o *Opener) { o.Invalidate("tenant:" + a.String()) },
		"a flush":                        func(o *Opener) { o.Flush() },
	} {
		t.Run("a credential replaced during the read: "+name, func(t *testing.T) {
			t.Parallel()
			w := world(t)
			w.o.src = &staleSource{fakeSource: w.src, taken: make(chan struct{}), release: make(chan struct{})}
			stale := w.o.src.(*staleSource)
			before := w.openAsync(bg, a, "")
			<-stale.taken // the old row has been read, and has not reached the opener
			w.src.mu.Lock()
			w.addCredential(a, cuid(2), "openai", "second", "active", "plaintext-replaced", true)
			w.src.mu.Unlock()
			invalidate(w.o)
			if r := <-w.openAsync(bg, a, ""); r.err != nil || r.got.ID != cuid(2) || r.got.Secret.Reveal() != "plaintext-replaced" {
				t.Errorf("the call after the invalidation: %+v, %v", r.got, r.err)
			}
			close(stale.release)
			if r := <-before; r.err != nil || r.got.ID != cuid(1) {
				t.Errorf("the call before it: %+v, %v", r.got, r.err)
			}
			if got := w.mustOpen(principalOf(a, ""), "openai", "plaintext-replaced"); got.ID != cuid(2) {
				t.Errorf("the cache: %+v", got)
			}
		})
	}

	// The load of the data key is not a read of the stage: a key service may take longer than lookup.Timeout.
	t.Run("a slow data key", func(t *testing.T) {
		// The clock is that of a synctest bubble: the stage passes without being waited for.
		synctest.Test(t, func(t *testing.T) {
			w := world(t)
			slow := slowProvider{KeyProvider: w.prov, entered: make(chan struct{}, 1), release: make(chan struct{})}
			o, err := newOpener(OpenerOptions{Keyring: vault.InstallationKeyring(slow), Logger: w.o.log, CredentialTTL: ttlCredential, DataKeyTTL: ttlDataKey}, w.src, w.src)
			if err != nil {
				t.Fatal(err)
			}
			w.o = o
			asked := []chan openedOrNot{w.openAsync(bg, a, "")}
			<-slow.entered
			asked = append(asked, w.openAsync(bg, a, ""))
			w.waitForCallers(2)
			time.Sleep(lookup.Timeout + 500*time.Millisecond)
			close(slow.release)
			for _, ch := range asked {
				if r := <-ch; r.err != nil {
					t.Errorf("%v", r.err)
				}
			}
			if n := w.src.count("def", a); n != 1 {
				t.Errorf("%d reads of the credential, want 1", n)
			}
		})
	})
}

// staleSource holds the first read of a default after it has taken the row.
type staleSource struct {
	*fakeSource
	held           atomic.Bool
	taken, release chan struct{}
}

func (s *staleSource) defaultCredential(ctx context.Context, id tenant.ID, provider string) (queries.GetDefaultCredentialForUseRow, error) {
	row, err := s.fakeSource.defaultCredential(ctx, id, provider)
	if s.held.CompareAndSwap(false, true) {
		close(s.taken)
		<-s.release
	}
	return row, err
}

// slowProvider is a key service that answers when it is released.
type slowProvider struct {
	vault.KeyProvider
	entered, release chan struct{}
}

func (p slowProvider) Unwrap(ctx context.Context, version string, wrapped, aad []byte) ([]byte, error) {
	p.entered <- struct{}{}
	<-p.release
	return p.KeyProvider.Unwrap(ctx, version, wrapped, aad)
}
