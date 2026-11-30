package testutil

import (
	"sync"
	"testing"
)

// Concurrently runs the jobs passes times: in every pass each job runs in a goroutine of its own, all
// released together behind a barrier, and the pass ends when every job has returned. It returns the errors
// of every job and pass (nil errors left out). Sprint 8.1 uses it to run two instances of a job of the worker
// against one database.
func Concurrently(tb testing.TB, passes int, jobs ...func(pass int) error) []error {
	tb.Helper()
	var out []error
	var mu sync.Mutex
	for pass := range passes {
		start := make(chan struct{})
		var wg sync.WaitGroup
		for _, job := range jobs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if err := job(pass); err != nil {
					mu.Lock()
					out = append(out, err)
					mu.Unlock()
				}
			}()
		}
		close(start)
		wg.Wait()
	}
	return out
}
