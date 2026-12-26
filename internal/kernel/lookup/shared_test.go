package lookup_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
)

type answer struct {
	val      string
	err      error
	panicked any
}

// gatedRead is a read that waits for release, or for the end of its context.
type gatedRead struct {
	shared  lookup.Shared[string, string]
	reads   atomic.Int64
	started chan context.Context // the context of each read that began
	release chan struct{}
	unstage bool // the read ends its stage when it begins
	result  func() (string, error)
}

func newGatedRead() *gatedRead {
	return &gatedRead{started: make(chan context.Context, 10), release: make(chan struct{}),
		result: func() (string, error) { return "the answer", nil }}
}

func (g *gatedRead) read(ctx context.Context) (string, error) {
	g.reads.Add(1)
	if g.unstage {
		lookup.EndStage(ctx)
		lookup.EndStage(ctx) // said twice, it is said once
	}
	g.started <- ctx
	select {
	case <-g.release:
		return g.result()
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (g *gatedRead) ask(ctx context.Context, key string) chan answer {
	out := make(chan answer, 1)
	go func() {
		var a answer
		defer func() {
			a.panicked = recover()
			out <- a
		}()
		a.val, a.err = g.shared.Do(ctx, key, g.read)
	}()
	return out
}

func (g *gatedRead) waitFor(t *testing.T, callers int) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); g.shared.Waiting() != callers; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d callers wait, want %d", g.shared.Waiting(), callers)
		}
	}
}

func TestSharedRead(t *testing.T) {
	t.Parallel()
	bg := context.Background()

	t.Run("callers at once make one read, and another key another one", func(t *testing.T) {
		t.Parallel()
		g := newGatedRead()
		var asked []chan answer
		for range 50 {
			asked = append(asked, g.ask(bg, "a"))
		}
		asked = append(asked, g.ask(bg, "b"))
		g.waitFor(t, 51)
		close(g.release)
		for _, c := range asked {
			if a := <-c; a.val != "the answer" || a.err != nil {
				t.Errorf("%+v", a)
			}
		}
		if n := g.reads.Load(); n != 2 {
			t.Errorf("%d reads, want 2", n)
		}
		if a := <-g.ask(bg, "a"); a.err != nil || g.reads.Load() != 3 {
			t.Errorf("an answer is kept: %d reads", g.reads.Load())
		}
	})

	t.Run("the caller that began the read leaves alone", func(t *testing.T) {
		t.Parallel()
		g := newGatedRead()
		ctx, cancel := context.WithCancel(bg)
		first := g.ask(ctx, "a")
		rctx := <-g.started
		second := g.ask(bg, "a")
		g.waitFor(t, 2)
		cancel()
		if a := <-first; !errors.Is(a.err, context.Canceled) {
			t.Errorf("the first: %+v", a)
		}
		if rctx.Err() != nil {
			t.Error("the read ended with the caller that began it")
		}
		close(g.release)
		if a := <-second; a.err != nil || a.val != "the answer" {
			t.Errorf("the second: %+v", a)
		}
		if n := g.reads.Load(); n != 1 {
			t.Errorf("%d reads", n)
		}
	})

	t.Run("a read that nobody waits for ends and is not joined", func(t *testing.T) {
		t.Parallel()
		g := newGatedRead()
		ctx, cancel := context.WithCancel(bg)
		first := g.ask(ctx, "a")
		rctx := <-g.started
		cancel()
		<-first
		select {
		case <-rctx.Done():
		case <-time.After(5 * time.Second):
			t.Fatal("the read goes on")
		}
		second := g.ask(bg, "a")
		<-g.started
		close(g.release)
		if a := <-second; a.err != nil || a.val != "the answer" {
			t.Errorf("the next caller: %+v", a)
		}
	})

	t.Run("a caller whose context has ended begins nothing", func(t *testing.T) {
		t.Parallel()
		g := newGatedRead()
		ctx, cancel := context.WithCancel(bg)
		cancel()
		if a := <-g.ask(ctx, "a"); !errors.Is(a.err, context.Canceled) || g.reads.Load() != 0 {
			t.Errorf("%+v, %d reads", a, g.reads.Load())
		}
	})

	t.Run("a failure and a panic are of every caller, and the next one reads again", func(t *testing.T) {
		t.Parallel()
		for name, result := range map[string]func() (string, error){
			"failure": func() (string, error) { return "", errors.New("down") },
			"panic":   func() (string, error) { panic("down") },
		} {
			g := newGatedRead()
			g.result = result
			a, b := g.ask(bg, "a"), g.ask(bg, "a")
			g.waitFor(t, 2)
			close(g.release)
			for _, c := range []chan answer{a, b} {
				if got := <-c; (got.err == nil) == (got.panicked == nil) || got.val != "" {
					t.Errorf("%s: %+v", name, got)
				}
			}
			g.result = func() (string, error) { return "up", nil }
			if got := <-g.ask(bg, "a"); got.val != "up" || g.reads.Load() != 2 {
				t.Errorf("%s, then %+v after %d reads", name, got, g.reads.Load())
			}
		}
	})
}

// A caller waits as long as its own stage lasts, however long the read may still take; once the read says that its
// stage is over, as long as its context.
func TestSharedReadAndTheStage(t *testing.T) {
	t.Parallel()
	// The clock is that of a synctest bubble: the seconds of a stage pass without being waited for.
	spent := func() context.Context { // a stage with half a second left
		ctx := lookup.Start(context.Background())
		_, done := lookup.Bound(ctx)
		time.Sleep(lookup.Timeout - 500*time.Millisecond)
		done()
		return ctx
	}
	t.Run("the stage", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			g := newGatedRead()
			ctx := spent()
			fresh := g.ask(lookup.Start(context.Background()), "a")
			<-g.started
			start := time.Now()
			if a := <-g.ask(ctx, "a"); !errors.Is(a.err, context.DeadlineExceeded) || time.Since(start) != 500*time.Millisecond {
				t.Errorf("%+v after %v, want the end of the stage after 500ms", a, time.Since(start))
			}
			close(g.release)
			if a := <-fresh; a.err != nil {
				t.Errorf("the other caller: %+v", a)
			}
		})
	})
	t.Run("after the stage", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			g := newGatedRead()
			g.unstage = true
			ctx := spent()
			asked := g.ask(ctx, "a")
			<-g.started
			time.Sleep(time.Second) // longer than what was left of the stage
			cctx, cancel := context.WithCancel(ctx)
			leaving := g.ask(cctx, "a")
			g.waitFor(t, 2)
			cancel()
			if a := <-leaving; !errors.Is(a.err, context.Canceled) {
				t.Errorf("a caller that is cancelled: %+v", a)
			}
			close(g.release)
			if a := <-asked; a.err != nil || a.val != "the answer" {
				t.Errorf("%+v", a)
			}
		})
	})
	t.Run("the read has a stage of its own", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			g := newGatedRead()
			ctx := spent()
			asked := g.ask(ctx, "a")
			lctx, done := lookup.Bound(<-g.started)
			defer done()
			if d, ok := lctx.Deadline(); !ok || time.Until(d) != lookup.Timeout {
				t.Errorf("deadline in %v, %v, want the whole stage", time.Until(d), ok)
			}
			close(g.release)
			<-asked
		})
	})
	lookup.EndStage(context.Background()) // outside a shared read it does nothing
}

// Nothing is left running after the callers have gone.
func TestSharedReadLeavesNoGoroutine(t *testing.T) {
	g := newGatedRead()
	before := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(context.Background())
	var asked []chan answer
	for i := range 20 {
		asked = append(asked, g.ask(ctx, fmt.Sprint(i%10)))
	}
	g.waitFor(t, 20)
	cancel()
	for _, c := range asked {
		<-c
	}
	for deadline := time.Now().Add(5 * time.Second); runtime.NumGoroutine() > before; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d goroutines, %d before", runtime.NumGoroutine(), before)
		}
	}
	if n := g.shared.Waiting(); n != 0 {
		t.Errorf("%d callers wait", n)
	}
}
