package credentials

import (
	"context"
	"testing"
	"time"
)

// TestInvalidationReachesTheDataKeysFirst is T-1376: an invalidation drops the data keys of the
// unsealer before the credentials of the opener, so that a call that runs between the two steps
// cannot cache a credential opened with a data key the notification was about.
//
// The test freezes the second step: it holds the lock of the opener, so that the invalidation
// completes its first step and waits for the second. It then reads the data key through the
// unsealer. A read of the source proves that the data keys are already gone, and the credential
// must still be in the cache of the opener at that moment. With the two steps swapped the
// invalidation waits for the lock before it touches the data keys, no read happens, and the test
// fails when its time is up.
func TestInvalidationReachesTheDataKeysFirst(t *testing.T) {
	t.Parallel()
	a := uid(1)

	cases := []struct {
		name string
		do   func(w *uworld)
	}{
		{"the payload tenant:", func(w *uworld) { w.o.Invalidate("tenant:" + a.String()) }},
		{"the payload vault:", func(w *uworld) { w.o.Invalidate("vault:" + a.String()) }},
		{"a payload that is not known", func(w *uworld) { w.o.Invalidate("something-else") }},
		{"Flush", func(w *uworld) { w.o.Flush() }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := newUWorld(t)
			w.addTenant(a)
			w.addCredential(a, cuid(1), "openai", "main", "active", "plaintext-one-0001", true)
			p := principalOf(a, "")
			w.mustOpen(p, "openai", "plaintext-one-0001") // caches the credential and its data key
			if n := w.src.count("dek", a); n != 1 {
				t.Fatalf("%d reads of the data key before the invalidation, want 1", n)
			}
			sealed := w.src.creds[a.String()+"/"+cuid(1)].Secret

			w.o.mu.Lock() // the second step of the invalidation waits here
			locked := true
			unlock := func() {
				if locked {
					locked = false
					w.o.mu.Unlock()
				}
			}
			defer unlock()

			done := make(chan struct{})
			go func() {
				defer close(done)
				c.do(w)
			}()

			// The data key of the unsealer is read again as soon as the first step has run.
			deadline := time.Now().Add(3 * time.Second)
			for w.src.count("dek", a) == 1 {
				if time.Now().After(deadline) {
					unlock()
					<-done
					t.Fatal("the data keys were not dropped before the credentials: the invalidation waited for the cache of the opener first")
				}
				if _, err := w.o.keys.Unseal(context.Background(), a, cuid(1), 1, sealed); err != nil {
					unlock()
					<-done
					t.Fatalf("Unseal: %v", err)
				}
				time.Sleep(time.Millisecond)
			}
			// The data keys are gone; the opener has not been reached yet, so it still holds the credential.
			if _, ok := w.o.tenants[a].creds[cuid(1)]; !ok {
				t.Error("the credential left the cache of the opener before the data keys left the unsealer's")
			}

			unlock()
			<-done

			// After the call returned the opener holds nothing made before it, and the next call reads again.
			w.o.mu.Lock()
			held := len(w.o.tenants)
			w.o.mu.Unlock()
			if held != 0 {
				t.Errorf("the opener still holds %d tenants after the invalidation", held)
			}
			reads := w.src.count("def", a)
			w.mustOpen(p, "openai", "plaintext-one-0001")
			if n := w.src.count("def", a); n != reads+1 {
				t.Errorf("the credential was not read again after the invalidation: %d reads, want %d", n, reads+1)
			}
		})
	}
}
