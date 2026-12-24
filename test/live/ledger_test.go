package live

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// At these prices a byte of a body is one dollar and a token of output is one dollar, so figures are exact.
var dollarEach = Price{In: 2e6, Out: 1e6}

func open(t *testing.T, path string, cap float64) *Ledger {
	t.Helper()
	l, err := OpenLedger(path, Anthropic, cap, dollarEach)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func ledgerFile(t *testing.T) string { return filepath.Join(t.TempDir(), "live", "spend.jsonl") }

func TestCaps(t *testing.T) {
	if CapAnthropic != 5.00 || CapOpenAI != 3.00 {
		t.Errorf("caps %v and %v", CapAnthropic, CapOpenAI)
	}
}

// T-2096, first half: the ledger stops at its cap, also with calls under way.
func TestLedgerAtItsCap(t *testing.T) {
	l := open(t, ledgerFile(t), 10)
	a, err := l.Reserve(Planned{BodyBytes: 2, OutputLimit: 4}) // 6 dollars
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Reserve(Planned{OutputLimit: 5}); !errors.Is(err, ErrOverCap) {
		t.Fatalf("a call under way does not count: %v", err)
	}
	b, err := l.Reserve(Planned{OutputLimit: 4}) // exactly to the cap
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Settle(a, Usage{In: 1, Out: 1}); err != nil { // 3 dollars of the 6
		t.Fatal(err)
	}
	if err := l.Release(b); err != nil {
		t.Fatal(err)
	}
	if got := l.Spent(); got != 3 {
		t.Fatalf("spent %v", got)
	}
	if _, err := l.Reserve(Planned{OutputLimit: 8}); !errors.Is(err, ErrOverCap) {
		t.Fatalf("over what is left: %v", err)
	}
	if _, err := l.Reserve(Planned{OutputLimit: 7}); err != nil {
		t.Fatalf("what is left: %v", err)
	}
	if err := l.Settle(a, Usage{In: 1, Out: 1}); err == nil {
		t.Error("a reservation was settled twice")
	}
	if err := l.Release(b); err == nil {
		t.Error("a reservation was released twice")
	}
}

// fake bills what it is told to for each call, and adds it up.
type fake struct {
	mu     sync.Mutex
	billed float64
	calls  int
	usage  func(Planned) Usage
}

func (f *fake) call(p Planned) Usage {
	u := f.usage(p)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.billed += float64(u.In)*2 + float64(u.Out)
	f.calls++
	return u
}

// drive makes many calls at once through the guard, as a run does.
func drive(t *testing.T, l *Ledger, f *fake, n int, p Planned) {
	t.Helper()
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range n {
		wg.Go(func() {
			<-start
			r, err := l.Reserve(p)
			if err != nil {
				if !errors.Is(err, ErrOverCap) && !errors.Is(err, ErrEstimate) {
					t.Error(err)
				}
				return
			}
			if err := l.Settle(r, f.call(p)); err != nil && !errors.Is(err, ErrEstimate) {
				t.Error(err)
			}
		})
	}
	close(start)
	wg.Wait()
}

// A provider that bills the most every call allows would take 1,000 calls to 7,000 dollars; the guard keeps it
// under the cap.
func TestLedgerAgainstAProviderThatWouldOverspend(t *testing.T) {
	p := Planned{BodyBytes: 4, OutputLimit: 3} // 7 dollars
	f := &fake{usage: func(p Planned) Usage { return Usage{In: p.BodyBytes / 2, Out: p.OutputLimit} }}
	path := ledgerFile(t)
	l := open(t, path, 100)
	drive(t, l, f, 1000, p)
	drive(t, l, f, 1000, p)
	if f.calls != 14 || f.billed != 98 || l.Spent() != 98 {
		t.Errorf("%d calls, %v billed, %v recorded", f.calls, f.billed, l.Spent())
	}
	// A later run on the same ledger has only what is left.
	drive(t, open(t, path, 100), f, 1000, p)
	if f.billed != 98 {
		t.Errorf("a second run billed up to %v", f.billed)
	}
}

// A provider that counts more than was reserved shows that the estimate is wrong: nothing more starts.
func TestLedgerStopsWhenACallCostsMoreThanReserved(t *testing.T) {
	p := Planned{OutputLimit: 1}
	f := &fake{usage: func(Planned) Usage { return Usage{Out: 40} }}
	path := ledgerFile(t)
	l := open(t, path, 100)
	r, err := l.Reserve(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Settle(r, f.call(p)); !errors.Is(err, ErrEstimate) {
		t.Fatalf("settle: %v", err)
	}
	drive(t, l, f, 100, p)
	if f.calls != 1 || l.Spent() != 40 {
		t.Errorf("%d calls, %v recorded", f.calls, l.Spent())
	}
}

// A call whose cost nobody knows is counted at what was reserved, and so is one of a run that was killed.
func TestLedgerCountsWhatItDoesNotKnow(t *testing.T) {
	path := ledgerFile(t)
	l := open(t, path, 100)
	r, err := l.Reserve(Planned{OutputLimit: 30})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Settle(r, Usage{}); err != nil || l.Spent() != 30 {
		t.Fatalf("no usage: %v, spent %v", err, l.Spent())
	}
	if _, err := l.Reserve(Planned{OutputLimit: 50}); err != nil { // never settled
		t.Fatal(err)
	}
	if got := open(t, path, 100).Spent(); got != 80 {
		t.Errorf("after a killed run: %v", got)
	}
	other, err := OpenLedger(path, OpenAI, 100, dollarEach)
	if err != nil || other.Spent() != 0 {
		t.Errorf("the other provider: %v %v", other.Spent(), err)
	}
}

// Before the first call the reservations of the whole corpus are added up.
func TestLedgerRefusesACorpusOverItsCap(t *testing.T) {
	path := ledgerFile(t)
	l := open(t, path, 10)
	calls := []Planned{{OutputLimit: 4}, {BodyBytes: 2, OutputLimit: 3}, {OutputLimit: 1}}
	if err := l.Fits(calls); err != nil {
		t.Errorf("exactly the cap: %v", err)
	}
	if err := l.Fits(append(calls, Planned{OutputLimit: 1})); !errors.Is(err, ErrOverCap) {
		t.Errorf("over the cap: %v", err)
	}
	r, err := l.Reserve(Planned{OutputLimit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Settle(r, Usage{Out: 1}); err != nil {
		t.Fatal(err)
	}
	if err := l.Fits(calls); !errors.Is(err, ErrOverCap) {
		t.Errorf("over what is left: %v", err)
	}
}

// A guard that cannot know what a call costs or what was spent does not open.
func TestLedgerRefusesToOpen(t *testing.T) {
	for _, p := range []Price{{}, {In: 1}, {Out: 1}, {In: -1, Out: 1}} {
		if _, err := OpenLedger(ledgerFile(t), Anthropic, 5, p); err == nil {
			t.Errorf("price %+v", p)
		}
	}
	for _, cap := range []float64{0, -1} {
		if _, err := OpenLedger(ledgerFile(t), Anthropic, cap, dollarEach); err == nil {
			t.Errorf("cap %v", cap)
		}
	}
	for _, content := range []string{"{\"provider\":\"anthropic\",\"dol", "nothing\n", "{}\n"} {
		path := filepath.Join(t.TempDir(), "spend.jsonl")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenLedger(path, Anthropic, 5, dollarEach); err == nil || strings.TrimSpace(err.Error()) == "" {
			t.Errorf("ledger %q: %v", content, err)
		}
	}
	l := open(t, ledgerFile(t), 10)
	for _, p := range []Planned{{OutputLimit: 0}, {OutputLimit: -1}, {BodyBytes: -10, OutputLimit: 1}} {
		if _, err := l.Reserve(p); err == nil {
			t.Errorf("call %+v", p)
		}
		if err := l.Fits([]Planned{p}); err == nil {
			t.Errorf("planned call %+v", p)
		}
	}
}
