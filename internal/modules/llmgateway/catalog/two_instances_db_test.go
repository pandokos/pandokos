package catalog_test

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/catalog"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestRefreshTwoInstances is T-1201: two refreshes, and two imports at start, on one database leave one
// dataset in force and no duplicate version: the same rows one instance leaves.
func TestRefreshTwoInstances(t *testing.T) {
	t.Parallel()
	quiet := slog.New(slog.NewJSONHandler(io.Discard, nil))
	tables := func(e *env) [3]int {
		return [3]int{
			e.count(t, `SELECT count(*) FROM pandokos.price_version`),
			e.count(t, `SELECT count(*) FROM pandokos.price_import`),
			e.count(t, `SELECT count(DISTINCT digest) FROM pandokos.price_import`),
		}
	}

	t.Run("two refreshes", func(t *testing.T) {
		t.Parallel()
		data := fixtureFile(t, "base.json")
		refresh := func(e *env, n int) {
			ctx, cancel := context.WithCancel(context.Background())
			var wg sync.WaitGroup
			for range n {
				r := &catalog.Refresher{DB: e.worker, Logger: quiet, URL: "https://prices.example.test/data.json", Interval: time.Hour, FirstDelay: time.Millisecond,
					Fetch: func(context.Context, string) ([]byte, error) { return data, nil }}
				wg.Add(1)
				go func() { defer wg.Done(); r.Run(ctx) }()
			}
			testutil.Eventually(t, 60*time.Second, "an import", func() bool { return e.count(t, `SELECT count(*) FROM pandokos.price_import`) >= 1 })
			time.Sleep(time.Second)
			cancel()
			wg.Wait()
		}
		one, two := newEnv(t), newEnv(t)
		refresh(one, 1)
		refresh(two, 2)
		if want, got := tables(one), tables(two); want != got {
			t.Errorf("two refreshes left %v (versions, imports, digests), one leaves %v", got, want)
		}
		if tables(two)[1] != 1 {
			t.Errorf("%d import rows after two refreshes of one dataset, want 1", tables(two)[1])
		}
	})

	t.Run("two imports at start", func(t *testing.T) {
		t.Parallel()
		one, two := newEnv(t), newEnv(t)
		catalog.ImportAtStart(ctx(t), one.worker, quiet)
		var wg sync.WaitGroup
		for range 2 {
			wg.Add(1)
			go func() { defer wg.Done(); catalog.ImportAtStart(ctx(t), two.worker, quiet) }()
		}
		wg.Wait()
		if want, got := tables(one), tables(two); want != got {
			t.Errorf("two imports at start left %v (versions, imports, digests), one leaves %v", got, want)
		}
		if got := tables(two); got[0] != 17 || got[1] != 1 {
			t.Errorf("%d versions and %d imports, want the 17 of the snapshot imported once", got[0], got[1])
		}
	})
}
