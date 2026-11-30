package replicas

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// TestKeyRotationStepZero is T-1192: the rotation of the vault guide, step 0 included, on three replicas
// restarted one by one under traffic: step 0 gives every replica the new key as an unwrap key, step 1 makes it
// the key file with the old one as an unwrap key, and when the old version is retired the unwrap key is dropped.
// At no moment does a credential fail to open.
func TestKeyRotationStepZero(t *testing.T) {
	t.Parallel()
	w := New(t)
	w.Boot("PANDOKOS_SHUTDOWN_READINESS_DELAY=1s")
	old := w.DB.KEKFile(t)
	next := vaulttest.Keys(t, 1)[0]
	w.Inst.Canaries.Add(string(next.Secret.Reveal()))
	a, b := w.AddTenant("rot-a"), w.AddTenant("rot-b")

	var mu sync.Mutex
	up := [Count]bool{true, true, true}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var calls, bad atomic.Int64
	var first sync.Once
	var firstBad string
	for n := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := 0; ; k++ {
				select {
				case <-stop:
					return
				default:
				}
				mu.Lock()
				var ready []int
				for i, ok := range up {
					if ok {
						ready = append(ready, i)
					}
				}
				mu.Unlock()
				if len(ready) == 0 {
					time.Sleep(20 * time.Millisecond)
					continue
				}
				tn := []*Tenant{a, b}[(n+k)%2]
				r, err := w.Do(ready[(n+k)%len(ready)], tn, fakeprovider.ModelBasic)
				calls.Add(1)
				if err != nil || r.Status != http.StatusOK {
					bad.Add(1)
					first.Do(func() { firstBad = "error or status: " + errString(err) + " " + r.Body })
				}
				time.Sleep(30 * time.Millisecond)
			}
		}()
	}

	restartAll := func(env ...string) {
		for i := range Count {
			mu.Lock()
			up[i] = false
			mu.Unlock()
			time.Sleep(1500 * time.Millisecond) // the readiness delay and a check: the clients have moved away
			w.Stop(i)
			w.Start(i, CommonEnv(env...)...)
			mu.Lock()
			up[i] = true
			mu.Unlock()
		}
	}
	// Step 0: the new key is known to every replica as an unwrap key; the old key still wraps.
	restartAll("PANDOKOS_VAULT_KEK_LOCAL_KEY_FILE="+old, "PANDOKOS_VAULT_KEK_LOCAL_UNWRAP_KEY_FILES="+next.File)
	// Step 1: the new key wraps; the old key unwraps what is not re-wrapped yet.
	restartAll("PANDOKOS_VAULT_KEK_LOCAL_KEY_FILE="+next.File, "PANDOKOS_VAULT_KEK_LOCAL_UNWRAP_KEY_FILES="+old)
	testutil.Eventually(t, 3*time.Minute, "the old key version to be retired", func() bool {
		out := w.CLI(0, w.Inst.PlatformKey, "kek-version", "list", "-o", "json")
		return strings.Contains(out, "retired")
	})
	// The old key is dropped.
	restartAll("PANDOKOS_VAULT_KEK_LOCAL_KEY_FILE=" + next.File)
	time.Sleep(2 * time.Second)
	close(stop)
	wg.Wait()
	if n := bad.Load(); n != 0 {
		t.Errorf("%d of %d calls failed during the rotation (first: %s): a credential must open at every moment", n, calls.Load(), firstBad)
	}
	if calls.Load() < 100 {
		t.Errorf("only %d calls: the traffic did not run throughout", calls.Load())
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
