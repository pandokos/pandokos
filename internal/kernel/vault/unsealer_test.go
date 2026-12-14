package vault

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// This file is in package vault, as the file of the flight test: it reaches the lock and the flights of the
// Unsealer. It must not use anything of the tests of the opener, which move to another package in sprint 14.2
// (plan, C1): its helpers are prefixed uk.

const ukTTL = 5 * time.Minute

// ukClock is the clock of the unit test.
type ukClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *ukClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *ukClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// ukSource is the database of the unit test: data key rows by tenant and version, a count of every read,
// a switch that makes the read fail and a hook called by every read, outside the lock.
type ukSource struct {
	mu     sync.Mutex
	rows   map[string]DataKeyRow
	err    error
	reads  map[tenant.ID]int
	onRead func()
}

func newUKSource() *ukSource {
	return &ukSource{rows: map[string]DataKeyRow{}, reads: map[tenant.ID]int{}}
}

func (s *ukSource) DataKey(_ context.Context, id tenant.ID, version int32) (DataKeyRow, error) {
	s.mu.Lock()
	hook := s.onRead
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads[id]++
	if s.err != nil {
		return DataKeyRow{}, s.err
	}
	r, ok := s.rows[fmt.Sprintf("%s/%d", id, version)]
	if !ok {
		return DataKeyRow{}, store.ErrNoRows
	}
	return r, nil
}

func (s *ukSource) count(id tenant.ID) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads[id]
}

func (s *ukSource) setErr(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = err
}

func (s *ukSource) setHook(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onRead = f
}

// ukProvider counts the unwraps that reach the key provider and can make them fail or answer a short key.
type ukProvider struct {
	KeyProvider
	unwraps atomic.Int32
	mu      sync.Mutex
	err     error
	short   bool
}

func (p *ukProvider) Unwrap(ctx context.Context, version string, wrapped, aad []byte) ([]byte, error) {
	p.unwraps.Add(1)
	p.mu.Lock()
	err, short := p.err, p.short
	p.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if short {
		return make([]byte, 16), nil
	}
	return p.KeyProvider.Unwrap(ctx, version, wrapped, aad)
}

func (p *ukProvider) set(err error, short bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err, p.short = err, short
}

// ukWorld is one Unsealer over a fake source, with a real local provider and real sealing.
type ukWorld struct {
	t    *testing.T
	prov *ukProvider
	src  *ukSource
	clk  *ukClock
	logs *bytes.Buffer
	u    *Unsealer
	deks map[tenant.ID][]byte // the raw data key of each tenant, to seal with
}

func newUKWorld(t *testing.T) *ukWorld {
	t.Helper()
	key, err := GenerateLocalKey()
	if err != nil {
		t.Fatal(err)
	}
	local, err := NewLocalProvider(key)
	if err != nil {
		t.Fatal(err)
	}
	w := &ukWorld{t: t, prov: &ukProvider{KeyProvider: local}, src: newUKSource(),
		clk: &ukClock{t: time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)}, logs: &bytes.Buffer{}, deks: map[tenant.ID][]byte{}}
	w.u, err = NewUnsealer(UnsealerOptions{Domain: gatewayDomain(t), Source: w.src, Keyring: InstallationKeyring(w.prov), Logger: telemetry.NewLogger(w.logs, "debug"), Now: w.clk.now, DataKeyTTL: ukTTL})
	if err != nil {
		t.Fatalf("NewUnsealer: %v", err)
	}
	return w
}

func ukTenant(n int) tenant.ID {
	id, err := tenant.ParseID(fmt.Sprintf("0192f0f0-0000-7000-8000-%012x", n))
	if err != nil {
		panic(err)
	}
	return id
}

func ukCred(n int) string { return fmt.Sprintf("0192f0f0-1111-7000-8000-%012x", n) }

// addTenant creates the data key of a tenant, wrapped under the provider.
func (w *ukWorld) addTenant(tid tenant.ID) {
	w.t.Helper()
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		w.t.Fatal(err)
	}
	version, wrapped, err := w.prov.Wrap(context.Background(), raw, DataAAD(tid, 1))
	if err != nil {
		w.t.Fatal(err)
	}
	w.deks[tid] = raw
	w.src.rows[fmt.Sprintf("%s/%d", tid, 1)] = DataKeyRow{Version: 1, KEKVersion: version, Wrapped: wrapped}
}

func (w *ukWorld) seal(tid tenant.ID, credentialID, plaintext string) []byte {
	w.t.Helper()
	dk, err := NewDataKey(w.deks[tid], gatewayDomain(w.t), tid, 1)
	if err != nil {
		w.t.Fatal(err)
	}
	sealed, err := dk.Seal(credentialID, []byte(plaintext))
	if err != nil {
		w.t.Fatal(err)
	}
	return sealed
}

func (w *ukWorld) unseal(tid tenant.ID, credentialID string, sealed []byte) (string, error) {
	w.t.Helper()
	s, err := w.u.Unseal(context.Background(), tid, credentialID, 1, sealed)
	return s.Reveal(), err
}

func (w *ukWorld) mustUnseal(tid tenant.ID, credentialID string, sealed []byte, want string) {
	w.t.Helper()
	got, err := w.unseal(tid, credentialID, sealed)
	if err != nil {
		w.t.Fatalf("Unseal: %v", err)
	}
	if got != want {
		w.t.Fatalf("Unseal returned another value (%d bytes, want %d)", len(got), len(want))
	}
}

func ukLogLines(t *testing.T, buf *bytes.Buffer, msg string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(buf.String(), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("a log line is not JSON: %q", line)
		}
		if m["msg"] == msg {
			out = append(out, m)
		}
	}
	return out
}

// TestUnsealer is T-1375: the contract of the Unsealer over a fake source of data keys and a real local
// provider.
func TestUnsealer(t *testing.T) {
	t.Parallel()
	a, b := ukTenant(1), ukTenant(2)

	t.Run("opens a value, and a second call reads no row and unwraps nothing", func(t *testing.T) {
		w := newUKWorld(t)
		w.addTenant(a)
		sealed := w.seal(a, ukCred(1), "plaintext-one-0001")
		w.mustUnseal(a, ukCred(1), sealed, "plaintext-one-0001")
		w.mustUnseal(a, ukCred(1), sealed, "plaintext-one-0001")
		if n := w.src.count(a); n != 1 {
			t.Errorf("%d reads of the row for two calls, want 1", n)
		}
		if n := w.prov.unwraps.Load(); n != 1 {
			t.Errorf("%d unwraps for two calls, want 1", n)
		}
		other := w.seal(a, ukCred(2), "plaintext-two-0002")
		w.mustUnseal(a, ukCred(2), other, "plaintext-two-0002") // another value of the same tenant: the same cached key
		if n := w.src.count(a); n != 1 {
			t.Errorf("%d reads of the row after a second value, want 1", n)
		}
	})

	t.Run("a key is served until the start of the loading call plus the lifetime and read again after", func(t *testing.T) {
		w := newUKWorld(t)
		w.addTenant(a)
		sealed := w.seal(a, ukCred(1), "plaintext-one-0001")
		w.mustUnseal(a, ukCred(1), sealed, "plaintext-one-0001")
		w.clk.advance(ukTTL - time.Nanosecond)
		w.mustUnseal(a, ukCred(1), sealed, "plaintext-one-0001")
		if n := w.src.count(a); n != 1 {
			t.Fatalf("read again %d times within the lifetime", n-1)
		}
		w.clk.advance(time.Nanosecond) // exactly the lifetime: use does not extend it
		w.mustUnseal(a, ukCred(1), sealed, "plaintext-one-0001")
		if n := w.src.count(a); n != 2 {
			t.Errorf("%d reads, want 2: the key outlived its lifetime", n)
		}
		if n := w.prov.unwraps.Load(); n != 2 {
			t.Errorf("%d unwraps, want 2", n)
		}
	})

	t.Run("the lifetime counts from the start of Unseal, not from the end of the read", func(t *testing.T) {
		w := newUKWorld(t)
		w.addTenant(a)
		sealed := w.seal(a, ukCred(1), "plaintext-one-0001")
		const latency = 10 * time.Second
		w.src.setHook(func() { w.clk.advance(latency) })
		w.mustUnseal(a, ukCred(1), sealed, "plaintext-one-0001")
		w.src.setHook(nil)
		// The read took 10s; the key was stamped at the start of the call, so it dies ukTTL - latency from now.
		w.clk.advance(ukTTL - latency - time.Nanosecond)
		w.mustUnseal(a, ukCred(1), sealed, "plaintext-one-0001")
		if n := w.src.count(a); n != 1 {
			t.Fatalf("read again %d times before the lifetime from the start", n-1)
		}
		w.clk.advance(time.Nanosecond)
		w.mustUnseal(a, ukCred(1), sealed, "plaintext-one-0001")
		if n := w.src.count(a); n != 2 {
			t.Errorf("%d reads, want 2: the lifetime counted from the end of the read", n)
		}
	})

	t.Run("each failure of the key material has its cause, key version and sentinel", func(t *testing.T) {
		for _, c := range []struct {
			name      string
			setup     func(w *ukWorld)
			cause     string
			kekRead   bool // the data key row was read, so the version of the key-encryption key is known
			sentinel  error
			text      string
			credID    string // the credential the value is opened as; the one it was sealed for when empty
			mangle    func(sealed []byte) []byte
			wantCache bool // the key is cached, so a second call reads no row
		}{
			{name: "no row", setup: func(w *ukWorld) { w.src.rows = map[string]DataKeyRow{} },
				cause: "data_key_missing", sentinel: ErrUndecryptable, text: ErrUndecryptable.Error() + ": the data key of the tenant is missing"},
			{name: "the provider cannot unwrap", setup: func(w *ukWorld) { w.prov.set(ErrUnwrap, false) },
				cause: "data_key_unwrap", kekRead: true, sentinel: ErrUndecryptable, text: ErrUndecryptable.Error() + ": the data key does not unwrap"},
			{name: "the provider is out of reach", setup: func(w *ukWorld) { w.prov.set(ErrProviderUnavailable, false) },
				cause: "kek_provider_unavailable", kekRead: true, sentinel: ErrUnavailable, text: ErrUnavailable.Error() + ": the key provider is not available"},
			{name: "another provider error", setup: func(w *ukWorld) { w.prov.set(errors.New("a path /etc/kek that must not be kept"), false) },
				cause: "kek_unavailable", kekRead: true, sentinel: ErrUnavailable, text: ErrUnavailable.Error() + ": the key-encryption key is not available"},
			{name: "a data key that is not usable", setup: func(w *ukWorld) { w.prov.set(nil, true) },
				cause: "data_key_unwrap", kekRead: true, sentinel: ErrUndecryptable, text: ErrUndecryptable.Error() + ": the data key is not usable"},
			{name: "damaged bytes", setup: func(*ukWorld) {}, cause: "authentication", kekRead: true, sentinel: ErrUndecryptable, text: ErrUndecryptable.Error(), wantCache: true,
				mangle: func(s []byte) []byte { s = append([]byte(nil), s...); s[len(s)-1] ^= 1; return s }},
			{name: "a wrong credential ID", setup: func(*ukWorld) {}, cause: "authentication", kekRead: true, sentinel: ErrUndecryptable, text: ErrUndecryptable.Error(), wantCache: true,
				credID: ukCred(9)},
			{name: "an unknown format byte", setup: func(*ukWorld) {}, cause: "authentication", kekRead: true, sentinel: ErrUndecryptable, text: ErrUndecryptable.Error(), wantCache: true,
				mangle: func(s []byte) []byte { s = append([]byte(nil), s...); s[0] = 0x02; return s }},
			{name: "an empty value", setup: func(*ukWorld) {}, cause: "authentication", kekRead: true, sentinel: ErrUndecryptable, text: ErrUndecryptable.Error(), wantCache: true,
				mangle: func([]byte) []byte { return nil }},
		} {
			t.Run(c.name, func(t *testing.T) {
				w := newUKWorld(t)
				w.addTenant(a)
				sealed := w.seal(a, ukCred(1), "plaintext-one-0001")
				c.setup(w)
				if c.mangle != nil {
					sealed = c.mangle(sealed)
				}
				credID := ukCred(1)
				if c.credID != "" {
					credID = c.credID
				}
				_, err := w.unseal(a, credID, sealed)
				var ue *UnsealError
				if !errors.As(err, &ue) {
					t.Fatalf("%v is not an *UnsealError", err)
				}
				if ue.Cause != c.cause {
					t.Errorf("cause %q, want %q", ue.Cause, c.cause)
				}
				if !errors.Is(err, c.sentinel) || !errors.Is(ue, c.sentinel) {
					t.Errorf("%v does not wrap %v", err, c.sentinel)
				}
				other := ErrUnavailable
				if errors.Is(c.sentinel, ErrUnavailable) {
					other = ErrUndecryptable
				}
				if errors.Is(err, other) {
					t.Errorf("%v wraps the other sentinel too", err)
				}
				if err.Error() != c.text || ue.Err == nil || ue.Error() != c.text || !errors.Is(ue.Unwrap(), ue.Err) {
					t.Errorf("text %q, want %q", err.Error(), c.text)
				}
				wantKEK := ""
				if c.kekRead {
					wantKEK = w.src.rows[fmt.Sprintf("%s/%d", a, 1)].KEKVersion
				}
				if ue.KEKVersion != wantKEK {
					t.Errorf("key-encryption key version %q, want %q", ue.KEKVersion, wantKEK)
				}
				if strings.Contains(err.Error(), "/etc/kek") {
					t.Error("the text of the provider's error is kept")
				}
				// A failure of the key material is not cached; a key that unwrapped is, whatever the value.
				reads := w.src.count(a)
				_, _ = w.unseal(a, credID, sealed)
				wantReads := reads + 1
				if c.wantCache {
					wantReads = reads
				}
				if got := w.src.count(a); got != wantReads {
					t.Errorf("%d reads after a second call, want %d", got, wantReads)
				}
			})
		}
	})

	t.Run("a source error and an ended context are ErrUnavailable and not an UnsealError", func(t *testing.T) {
		w := newUKWorld(t)
		w.addTenant(a)
		sealed := w.seal(a, ukCred(1), "plaintext-one-0001")
		boom := errors.New("the database is gone")
		w.src.setErr(boom)
		_, err := w.unseal(a, ukCred(1), sealed)
		var ue *UnsealError
		if !errors.Is(err, ErrUnavailable) || !errors.Is(err, boom) || errors.As(err, &ue) {
			t.Errorf("a source error: %v (UnsealError %v)", err, errors.As(err, &ue))
		}
		w.src.setErr(nil)
		w.mustUnseal(a, ukCred(1), sealed, "plaintext-one-0001") // nothing was cached

		w2 := newUKWorld(t)
		w2.addTenant(a)
		sealed2 := w2.seal(a, ukCred(1), "plaintext-one-0001")
		entered, release := make(chan struct{}), make(chan struct{})
		var once sync.Once
		w2.src.setHook(func() { once.Do(func() { close(entered) }); <-release })
		ctx, cancel := context.WithCancel(context.Background())
		res := make(chan error, 1)
		go func() {
			_, err := w2.u.Unseal(ctx, a, ukCred(1), 1, sealed2)
			res <- err
		}()
		<-entered
		cancel()
		err = <-res
		close(release)
		if !errors.Is(err, ErrUnavailable) || !errors.Is(err, context.Canceled) || errors.As(err, &ue) {
			t.Errorf("an ended context: %v", err)
		}
		w2.src.setHook(nil)
		w2.mustUnseal(a, ukCred(1), sealed2, "plaintext-one-0001")
	})

	t.Run("no failure is cached", func(t *testing.T) {
		w := newUKWorld(t)
		w.addTenant(a)
		sealed := w.seal(a, ukCred(1), "plaintext-one-0001")
		rows := w.src.rows
		w.src.rows = map[string]DataKeyRow{}
		if _, err := w.unseal(a, ukCred(1), sealed); err == nil {
			t.Fatal("no error for a missing row")
		}
		w.src.rows = rows
		w.mustUnseal(a, ukCred(1), sealed, "plaintext-one-0001") // the cause went away: no waiting for any lifetime
		w.u.Invalidate(a)
		w.prov.set(ErrProviderUnavailable, false)
		if _, err := w.unseal(a, ukCred(1), sealed); err == nil {
			t.Fatal("no error for a provider out of reach")
		}
		w.prov.set(nil, false)
		w.mustUnseal(a, ukCred(1), sealed, "plaintext-one-0001")
	})

	t.Run("Invalidate drops one tenant and not another, Flush drops all", func(t *testing.T) {
		w := newUKWorld(t)
		w.addTenant(a)
		w.addTenant(b)
		sa, sb := w.seal(a, ukCred(1), "plaintext-a-0001"), w.seal(b, ukCred(1), "plaintext-b-0001")
		w.mustUnseal(a, ukCred(1), sa, "plaintext-a-0001")
		w.mustUnseal(b, ukCred(1), sb, "plaintext-b-0001")
		w.u.Invalidate(a)
		w.mustUnseal(a, ukCred(1), sa, "plaintext-a-0001")
		w.mustUnseal(b, ukCred(1), sb, "plaintext-b-0001")
		if w.src.count(a) != 2 || w.src.count(b) != 1 {
			t.Errorf("reads after Invalidate(a): a %d, b %d, want 2 and 1", w.src.count(a), w.src.count(b))
		}
		w.u.Flush()
		w.mustUnseal(a, ukCred(1), sa, "plaintext-a-0001")
		w.mustUnseal(b, ukCred(1), sb, "plaintext-b-0001")
		if w.src.count(a) != 3 || w.src.count(b) != 2 {
			t.Errorf("reads after Flush: a %d, b %d, want 3 and 2", w.src.count(a), w.src.count(b))
		}
		if len(ukLogLines(t, w.logs, "vault cache flushed")) != 0 || w.logs.Len() != 0 {
			t.Errorf("Invalidate and Flush write to the log: %q", w.logs.String())
		}
	})

	t.Run("a load that started before an invalidation is not cached", func(t *testing.T) {
		for _, c := range []struct {
			name string
			do   func(u *Unsealer)
		}{
			{"Invalidate of the tenant", func(u *Unsealer) { u.Invalidate(a) }},
			{"Flush", func(u *Unsealer) { u.Flush() }},
		} {
			t.Run(c.name, func(t *testing.T) {
				w := newUKWorld(t)
				w.addTenant(a)
				sealed := w.seal(a, ukCred(1), "plaintext-one-0001")
				var once sync.Once
				w.src.setHook(func() { once.Do(func() { c.do(w.u) }) }) // the invalidation arrives while the row is read
				w.mustUnseal(a, ukCred(1), sealed, "plaintext-one-0001")
				w.mustUnseal(a, ukCred(1), sealed, "plaintext-one-0001")
				if n := w.src.count(a); n != 2 {
					t.Errorf("%d reads, want 2: the load that raced the invalidation was cached", n)
				}
			})
		}
	})

	t.Run("a full map is emptied and the new key is cached", func(t *testing.T) {
		w := newUKWorld(t)
		for i := 0; i < MaxDataKeys; i++ {
			w.addTenant(ukTenant(i + 10))
		}
		sealed := make([][]byte, MaxDataKeys+1)
		for i := 0; i < MaxDataKeys; i++ {
			tid := ukTenant(i + 10)
			sealed[i] = w.seal(tid, ukCred(1), "plaintext-0001")
			w.mustUnseal(tid, ukCred(1), sealed[i], "plaintext-0001")
		}
		if len(ukLogLines(t, w.logs, "vault cache flushed")) != 0 {
			t.Fatal("the cache was flushed before it was full")
		}
		first, last := ukTenant(10), ukTenant(MaxDataKeys+9)
		w.mustUnseal(last, ukCred(1), sealed[MaxDataKeys-1], "plaintext-0001") // still cached: a full map holds MaxDataKeys keys
		if w.src.count(last) != 1 {
			t.Fatalf("a key of a map that is just full was read again")
		}
		extra := ukTenant(MaxDataKeys + 10)
		w.addTenant(extra)
		sealed[MaxDataKeys] = w.seal(extra, ukCred(1), "plaintext-0001")
		w.mustUnseal(extra, ukCred(1), sealed[MaxDataKeys], "plaintext-0001")
		ls := ukLogLines(t, w.logs, "vault cache flushed")
		if len(ls) != 1 || ls[0]["reason"] != "full" || ls[0]["level"] != "DEBUG" {
			t.Fatalf("log lines %v, want one debug line with reason full", ls)
		}
		w.mustUnseal(extra, ukCred(1), sealed[MaxDataKeys], "plaintext-0001")
		if w.src.count(extra) != 1 {
			t.Errorf("the new key was not cached: %d reads", w.src.count(extra))
		}
		w.mustUnseal(first, ukCred(1), sealed[0], "plaintext-0001")
		if w.src.count(first) != 2 {
			t.Errorf("an old key survived the emptying: %d reads", w.src.count(first))
		}
	})

	t.Run("the options", func(t *testing.T) {
		key, _ := GenerateLocalKey()
		prov, _ := NewLocalProvider(key)
		logger := telemetry.NewLogger(&bytes.Buffer{}, "debug")
		src := newUKSource()
		good := UnsealerOptions{Domain: gatewayDomain(t), Source: src, Keyring: InstallationKeyring(prov), Logger: logger, DataKeyTTL: time.Minute}
		with := func(f func(o *UnsealerOptions)) UnsealerOptions { o := good; f(&o); return o }
		for _, c := range []struct {
			name string
			o    UnsealerOptions
			want string // the text of the error; empty when the options are accepted
		}{
			{"a source", good, ""},
			{"a database", with(func(o *UnsealerOptions) { o.Source, o.DB = nil, &store.DB{} }), ""},
			{"neither a database nor a source", with(func(o *UnsealerOptions) { o.Source = nil }), "vault: an unsealer needs a database or a source, not both"},
			{"both a database and a source", with(func(o *UnsealerOptions) { o.DB = &store.DB{} }), "vault: an unsealer needs a database or a source, not both"},
			{"no keyring", with(func(o *UnsealerOptions) { o.Keyring = nil }), "vault: an unsealer needs a keyring"},
			{"no logger", with(func(o *UnsealerOptions) { o.Logger = nil }), "vault: an unsealer needs a logger"},
			{"a lifetime of zero", with(func(o *UnsealerOptions) { o.DataKeyTTL = 0 }), "vault: the data key lifetime must be between 1s and 15m"},
			{"a lifetime under a second", with(func(o *UnsealerOptions) { o.DataKeyTTL = time.Second - 1 }), "vault: the data key lifetime must be between 1s and 15m"},
			{"a lifetime of a second", with(func(o *UnsealerOptions) { o.DataKeyTTL = time.Second }), ""},
			{"a lifetime of fifteen minutes", with(func(o *UnsealerOptions) { o.DataKeyTTL = 15 * time.Minute }), ""},
			{"a lifetime over fifteen minutes", with(func(o *UnsealerOptions) { o.DataKeyTTL = 15*time.Minute + 1 }), "vault: the data key lifetime must be between 1s and 15m"},
			{"a negative lifetime", with(func(o *UnsealerOptions) { o.DataKeyTTL = -time.Minute }), "vault: the data key lifetime must be between 1s and 15m"},
		} {
			u, err := NewUnsealer(c.o)
			switch {
			case c.want == "" && (err != nil || u == nil):
				t.Errorf("%s: %v", c.name, err)
			case c.want != "" && (err == nil || err.Error() != c.want || u != nil):
				t.Errorf("%s: %v, want %q", c.name, err, c.want)
			}
		}
	})

	t.Run("a nil clock is the real one", func(t *testing.T) {
		w := newUKWorld(t)
		w.addTenant(a)
		sealed := w.seal(a, ukCred(1), "plaintext-one-0001")
		u, err := NewUnsealer(UnsealerOptions{Domain: gatewayDomain(t), Source: w.src, Keyring: InstallationKeyring(w.prov), Logger: telemetry.NewLogger(w.logs, "debug"), DataKeyTTL: time.Minute})
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			s, err := u.Unseal(context.Background(), a, ukCred(1), 1, sealed)
			if err != nil || s.Reveal() != "plaintext-one-0001" {
				t.Fatalf("Unseal: %v", err)
			}
		}
		if n := w.src.count(a); n != 1 {
			t.Errorf("%d reads for two calls within a minute of the real clock, want 1", n)
		}
	})

	t.Run("concurrent use is safe", func(t *testing.T) {
		w := newUKWorld(t)
		const tenants = 8
		sealed := map[tenant.ID][]byte{}
		for i := 0; i < tenants; i++ {
			tid := ukTenant(100 + i)
			w.addTenant(tid)
			sealed[tid] = w.seal(tid, ukCred(1), fmt.Sprintf("plaintext-%04d", i))
		}
		var wg sync.WaitGroup
		errs := make(chan error, 1000)
		for g := 0; g < 16; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < 50; i++ {
					n := (g + i) % tenants
					tid := ukTenant(100 + n)
					switch i % 10 {
					case 3:
						w.u.Invalidate(tid)
					case 7:
						w.u.Flush()
					}
					s, err := w.u.Unseal(context.Background(), tid, ukCred(1), 1, sealed[tid])
					if err != nil || s.Reveal() != fmt.Sprintf("plaintext-%04d", n) {
						errs <- fmt.Errorf("tenant %d: %w", n, err)
						return
					}
					w.clk.advance(time.Millisecond)
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}
	})
}
