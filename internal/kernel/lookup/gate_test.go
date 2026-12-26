package lookup

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"
)

// enter is a call of the gate with a stage, and what gives its place back for good.
func enter(t *testing.T, g *Gate) (context.Context, func()) {
	t.Helper()
	ctx, leave := g.Enter(Start(context.Background()))
	t.Cleanup(leave)
	return ctx, leave
}

// waiting waits until so many calls wait for a place, the ones that had one before and the others.
func waiting(t *testing.T, g *Gate, again, first int) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; runtime.Gosched() {
		g.mu.Lock()
		a, f := len(g.again), len(g.first)
		g.mu.Unlock()
		if a == again && f == first {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d and %d calls wait for a place, want %d and %d", a, f, again, first)
		}
	}
}

// taking takes the place of ctx in a goroutine and returns where its answer arrives.
func taking(ctx context.Context) <-chan error {
	done := make(chan error, 1)
	go func() { done <- Admit(ctx) }()
	return done
}

func answer(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the call still waits for a place")
		return nil
	}
}

func TestGateGivesAsManyPlacesAsItHas(t *testing.T) {
	t.Parallel()
	g := NewGate(2)
	a, leaveA := enter(t, g)
	b, _ := enter(t, g)
	c, _ := enter(t, g)
	for _, ctx := range []context.Context{a, b, a} { // a call takes its place once
		if err := Admit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	third := taking(c)
	waiting(t, g, 0, 1)
	select {
	case err := <-third:
		t.Fatalf("a third call read beside two: %v", err)
	default:
	}
	leaveA()
	if err := answer(t, third); err != nil {
		t.Fatal(err)
	}
	if n := g.Refused(); n != 0 {
		t.Errorf("%d calls refused, want none", n)
	}
}

// A call that would wait for longer than half of what its stage has left is refused before it waits or reads.
func TestGateRefusesAtOnceACallThatWouldNotMakeIt(t *testing.T) {
	t.Parallel()
	g := NewGate(1)
	g.hold = Timeout // the calls before it each held their place for this long
	holder, leaveHolder := enter(t, g)
	if err := Admit(holder); err != nil {
		t.Fatal(err)
	}
	late, leaveLate := enter(t, g)
	begun := time.Now()
	if err := Admit(late); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the call was not refused: %v", err)
	}
	if waited := time.Since(begun); waited > Timeout/2 {
		t.Errorf("the refusal took %v: the call waited", waited)
	}
	waiting(t, g, 0, 0)
	if n := g.Refused(); n != 1 {
		t.Errorf("%d calls refused, want 1", n)
	}
	// It stays refused when a place is free again, and what it reads after it has answered is not held back.
	leaveHolder()
	if err := Admit(late); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a refused call read later: %v", err)
	}
	if n := g.Refused(); n != 1 {
		t.Errorf("%d calls refused, want 1: a call counts once", n)
	}
	leaveLate()
	if err := Admit(late); err != nil {
		t.Errorf("after the call left: %v", err)
	}
}

// With calls that are quick, a call waits; and the one that waits longest has the place first.
func TestGateServesInOrderOfArrival(t *testing.T) {
	t.Parallel()
	g := NewGate(1)
	holder, leaveHolder := enter(t, g)
	if err := Admit(holder); err != nil {
		t.Fatal(err)
	}
	first, leaveFirst := enter(t, g)
	second, _ := enter(t, g)
	one := taking(first)
	waiting(t, g, 0, 1)
	two := taking(second)
	waiting(t, g, 0, 2)
	leaveHolder()
	if err := answer(t, one); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-two:
		t.Fatalf("the second read beside the first: %v", err)
	default:
	}
	leaveFirst()
	if err := answer(t, two); err != nil {
		t.Fatal(err)
	}
}

// A call that gave its place back while it waited for something else has one again before the calls that have not
// read yet: what it has read is not lost.
func TestGateACallThatPausedGoesFirst(t *testing.T) {
	t.Parallel()
	g := NewGate(1)
	a, leaveA := enter(t, g)
	if err := Admit(a); err != nil {
		t.Fatal(err)
	}
	b, leaveB := enter(t, g)
	second := taking(b)
	waiting(t, g, 0, 1)
	Pause(a)
	if err := answer(t, second); err != nil {
		t.Fatal(err)
	}
	c, _ := enter(t, g)
	third := taking(c)
	waiting(t, g, 0, 1)
	back := taking(a)
	waiting(t, g, 1, 1)
	leaveB()
	if err := answer(t, back); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-third:
		t.Fatalf("a call that had not read went before one that had: %v", err)
	default:
	}
	leaveA()
	if err := answer(t, third); err != nil {
		t.Fatal(err)
	}
}

// A call whose context ends while it waits leaves the queue, counts as refused, and takes no place with it.
func TestGateACallThatEndsWhileItWaits(t *testing.T) {
	t.Parallel()
	g := NewGate(1)
	holder, leaveHolder := enter(t, g)
	if err := Admit(holder); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	gone, _ := g.Enter(Start(ctx))
	left := taking(gone)
	waiting(t, g, 0, 1)
	cancel()
	if err := answer(t, left); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want the error of the context", err)
	}
	waiting(t, g, 0, 0)
	if n := g.Refused(); n != 0 {
		t.Errorf("%d calls refused, want none: the caller went away, the gate refused nothing", n)
	}
	leaveHolder()
	next, _ := enter(t, g)
	if err := Admit(next); err != nil {
		t.Fatalf("the place was lost: %v", err)
	}
}

// The wait for a place is part of the stage: a call whose stage is spent does not wait at all.
func TestGateTheWaitIsWithinTheStage(t *testing.T) {
	t.Parallel()
	g := NewGate(1)
	holder, _ := enter(t, g)
	if err := Admit(holder); err != nil {
		t.Fatal(err)
	}
	ctx, _ := enter(t, g)
	ctx.Value(allowanceKey{}).(*allowance).spend(Timeout)
	if err := Admit(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	waiting(t, g, 0, 0)
	if n := g.Refused(); n != 1 {
		t.Errorf("%d calls refused, want 1", n)
	}
}

func TestGateNoPlaceIsNeeded(t *testing.T) {
	t.Parallel()
	g := NewGate(1)
	holder, leaveHolder := enter(t, g)
	if err := Admit(holder); err != nil {
		t.Fatal(err)
	}
	other, _ := enter(t, g)
	for name, ctx := range map[string]context.Context{
		"a context that entered no gate":    Start(context.Background()),
		"a read that calls share":           Start(WithoutPlace(context.WithoutCancel(other))),
		"a read of the call with the place": context.WithoutCancel(holder),
	} {
		if err := Admit(ctx); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	waiting(t, g, 0, 0)
	// After it left, a call reads without a place, and the place is another's.
	leaveHolder()
	if err := Admit(other); err != nil {
		t.Fatal(err)
	}
	if err := Admit(holder); err != nil {
		t.Errorf("a call that left: %v", err)
	}
	var none *Gate
	ctx, leave := none.Enter(context.Background())
	if err := Take(ctx); err != nil || none.Refused() != 0 || NewGate(0) != nil {
		t.Errorf("without a gate: %v", err)
	}
	leave()
}

// How long calls hold their places decides who is refused: the time of a call is counted once, when it leaves.
func TestGateLearnsHowLongCallsHoldAPlace(t *testing.T) {
	t.Parallel()
	g := NewGate(1)
	ctx, leave := enter(t, g)
	if err := Admit(ctx); err != nil {
		t.Fatal(err)
	}
	Pause(ctx)
	if g.hold != 0 {
		t.Error("a pause counted as a call")
	}
	if err := Admit(ctx); err != nil {
		t.Fatal(err)
	}
	leave()
	leave()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.hold <= 0 || g.held != 0 {
		t.Errorf("hold %v, %d places held", g.hold, g.held)
	}
}

// refused is the context of a call that the gate refuses.
func refused(t *testing.T, g *Gate) context.Context {
	t.Helper()
	g.hold = Timeout
	holder, _ := enter(t, g)
	if err := Admit(holder); err != nil {
		t.Fatal(err)
	}
	ctx, _ := enter(t, g)
	return ctx
}

// A call that is refused starts no read for itself, and joins none.
func TestSharedARefusedCallStartsNoRead(t *testing.T) {
	t.Parallel()
	ctx := refused(t, NewGate(1))
	var s Shared[string, int]
	_, err := s.Do(ctx, "k", func(context.Context) (int, error) {
		t.Error("the read was made")
		return 0, nil
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	if n := s.Waiting(); n != 0 {
		t.Errorf("%d callers wait", n)
	}
}

// The read that callers share needs no place: the caller that waits for it may hold the last one. And the caller
// gives its place back when the read has nothing more to read from the database.
func TestSharedTheReadNeedsNoPlace(t *testing.T) {
	t.Parallel()
	g := NewGate(1)
	caller, _ := enter(t, g)
	other, _ := enter(t, g)
	var s Shared[string, int]
	v, err := s.Do(caller, "k", func(ctx context.Context) (int, error) {
		if err := Admit(ctx); err != nil {
			return 0, err
		}
		g.mu.Lock()
		held := g.held
		g.mu.Unlock()
		if held != 1 {
			t.Errorf("%d places held while the read runs, want the one of its caller", held)
		}
		EndStage(ctx)
		select { // the place of the caller is free while a key service is asked
		case err := <-taking(other):
			return 1, err
		case <-time.After(10 * time.Second):
			return 0, errors.New("the caller kept its place")
		}
	})
	if v != 1 || err != nil {
		t.Fatalf("got %d, %v", v, err)
	}
}
