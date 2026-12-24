package live

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sync"
)

// The providers, each with a cap of its own.
const (
	// outputLimit is the most tokens an answer may have, as in the trials that called the providers directly.
	outputLimit = 4000
	Anthropic   = "anthropic"
	OpenAI      = "openai"
)

// The caps in dollars, over every run that uses the same ledger.
const (
	CapAnthropic = 5.00
	CapOpenAI    = 3.00
)

// The refusals of the ledger.
var (
	ErrOverCap  = errors.New("the call could pass the cap")
	ErrEstimate = errors.New("a call cost more than was reserved for it: no further call starts")
)

// Price is in dollars for a million tokens.
type Price struct{ In, Out float64 }

// Usage is what a provider says it counted. The zero value means that nobody knows.
type Usage struct{ In, Out int }

// Planned is a call that is expected: the size of its body and its limit of tokens of output.
type Planned struct {
	BodyBytes, OutputLimit int
}

// Reservation is the money held for one call.
type Reservation struct {
	most float64
	done bool
}

// line is one line of the ledger. The dollars of the lines of a provider add up to what it has cost: a call is
// written when it is reserved, at the most it can cost, and corrected when its cost is known. So a run that is
// killed leaves its calls under way counted.
type line struct {
	Provider  string   `json:"provider"`
	Dollars   *float64 `json:"dollars"`
	TokensIn  int      `json:"tokens_in,omitempty"`
	TokensOut int      `json:"tokens_out,omitempty"`
}

// Ledger guards the money of one provider: no call starts that could take what was spent, with the calls under
// way, past the cap.
type Ledger struct {
	path, provider string
	cap            float64
	price          Price

	mu             sync.Mutex
	spent, pending float64
	stopped        bool
	used           bool // a call was made in this run or an earlier one
}

// OpenLedger reads what a provider has already cost in the file at path, which may not exist yet.
func OpenLedger(path, provider string, cap float64, price Price) (*Ledger, error) {
	for _, f := range []float64{cap, price.In, price.Out} {
		if !(f > 0) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("the cap and both prices must be over zero: cap %v, price %v", cap, price)
		}
	}
	l := &Ledger{path: path, provider: provider, cap: cap, price: price}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return l, l.read(path)
}

// CountToo adds to what was spent what the ledger at another path holds for the provider, so that one cap covers
// both. The file may not exist.
func (l *Ledger) CountToo(path string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.read(path)
}

// read adds the lines of the provider in the file at path.
func (l *Ledger) read(path string) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	n := 0
	for text := range bytes.Lines(b) {
		n++
		var e line
		if err := json.Unmarshal(text, &e); err != nil || e.Provider == "" || e.Dollars == nil || !bytes.HasSuffix(text, []byte("\n")) {
			return fmt.Errorf("%s: line %d is not a line of the ledger: what was spent is not known", path, n)
		}
		if e.Provider == l.provider {
			l.used = true
			l.spent += *e.Dollars
		}
	}
	return nil
}

func (l *Ledger) cost(in, out int) float64 {
	return (float64(in)*l.price.In + float64(out)*l.price.Out) / 1e6
}

// Used says that the file held a call of the provider when it was opened.
func (l *Ledger) Used() bool { return l.used }

// sizes adds up the tokens that the reservations of a list of calls count.
func (l *Ledger) sizes(calls []Planned) (in, out int) {
	for _, p := range calls {
		in, out = in+(p.BodyBytes+1)/2, out+p.OutputLimit
	}
	return in, out
}

// most is the most a call can cost: two bytes a token are fewer than any text of the corpus has.
func (l *Ledger) most(p Planned) (float64, error) {
	if p.BodyBytes < 0 || p.OutputLimit <= 0 {
		return 0, fmt.Errorf("a call needs a size of body and a limit of output: %+v", p)
	}
	return l.cost((p.BodyBytes+1)/2, p.OutputLimit), nil
}

// Worst is what the reservations of a list of calls add up to.
func (l *Ledger) Worst(calls []Planned) (float64, error) {
	sum := 0.0
	for _, p := range calls {
		m, err := l.most(p)
		if err != nil {
			return 0, err
		}
		sum += m
	}
	return sum, nil
}

// Fits refuses a list of calls whose reservations together could pass the cap. A run asks it for its whole corpus
// before its first call.
func (l *Ledger) Fits(calls []Planned) error {
	sum, err := l.Worst(calls)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.spent+l.pending+sum > l.cap {
		return fmt.Errorf("%w: %d calls of %s can cost $%.4f, and $%.4f of $%.2f are left",
			ErrOverCap, len(calls), l.provider, sum, l.cap-l.spent-l.pending, l.cap)
	}
	return nil
}

// Reserve holds the most a call can cost, and refuses the call if that could pass the cap. A call starts only with
// a reservation, and each attempt of a call that is made again takes its own.
func (l *Ledger) Reserve(p Planned) (*Reservation, error) {
	m, err := l.most(p)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped {
		return nil, ErrEstimate
	}
	if l.spent+l.pending+m > l.cap {
		return nil, ErrOverCap
	}
	if err := l.write(m, Usage{}); err != nil {
		return nil, err
	}
	l.pending += m
	return &Reservation{most: m}, nil
}

// Settle records what a call cost. With no usage the call is counted at what was reserved. A cost over the
// reservation shows that the estimate is wrong: it is recorded, and no further call starts.
func (l *Ledger) Settle(r *Reservation, u Usage) error {
	if u.In < 0 || u.Out < 0 {
		u = Usage{}
	}
	if u == (Usage{}) {
		return l.close(r, r.most, u)
	}
	return l.close(r, l.cost(u.In, u.Out), u)
}

// Release gives back the reservation of a call that the provider did not take, so that it cost nothing: the product
// refused it, or the provider answered that it did not serve it.
func (l *Ledger) Release(r *Reservation) error { return l.close(r, 0, Usage{}) }

func (l *Ledger) close(r *Reservation, dollars float64, u Usage) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if r.done {
		return errors.New("the reservation is already closed")
	}
	r.done = true
	l.pending -= r.most
	l.spent += dollars
	if dollars > r.most {
		l.stopped = true
	}
	if dollars != r.most || u != (Usage{}) {
		if err := l.write(dollars-r.most, u); err != nil {
			l.stopped = true
			return err
		}
	}
	if dollars > r.most {
		return ErrEstimate
	}
	return nil
}

// write adds a line to the file. The caller holds the lock.
func (l *Ledger) write(dollars float64, u Usage) error {
	b, err := json.Marshal(line{Provider: l.provider, Dollars: &dollars, TokensIn: u.In, TokensOut: u.Out})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return errors.Join(err, f.Close())
}

// Spent is what the closed calls have cost, the calls of earlier runs included.
func (l *Ledger) Spent() float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.spent
}
