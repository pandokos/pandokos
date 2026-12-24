package personal

import (
	"fmt"
	"maps"
	"slices"
	"sync"
)

// Output is a row of the outputs searched (see Outputs).
type Output int

// The rows of the outputs searched.
const (
	OutLogs Output = iota + 1
	OutTelemetry
	OutUsage
	OutAudit
	OutEvents
	OutCounters
	OutTenantExport
	OutDeclarative
	OutTextExport
	OutProvider
	OutErrors
	OutColumns
	OutDumps
	OutStatements
	OutRecognizer
	OutMove
	OutHealth
	OutKeyService
	OutGoroutines
	OutVaultExport
)

// Canary holds what a suite planted and what it collected from each output, and judges each row: it must hold its
// control and its leak, and no planted value.
type Canary struct {
	mu      sync.Mutex
	planted []Value
	allowed map[int][]Output // the rows that a restricted value may be in, by its index
	rows    map[Output]*row
}

type row struct {
	parts    []part
	controls []string
	leaks    []Value
}

type part struct {
	source string
	data   []byte
}

// NewCanary is a canary with nothing planted.
func NewCanary() *Canary { return &Canary{rows: map[Output]*row{}} }

// Plant adds values that no output may hold.
func (c *Canary) Plant(values ...Value) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.planted = append(c.planted, values...)
}

// Restrict plants a value that may be in the outputs named and in no other, as the name of a scope may be in the
// database.
func (c *Canary) Restrict(v Value, in ...Output) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.allowed == nil {
		c.allowed = map[int][]Output{}
	}
	c.allowed[len(c.planted)] = in
	c.planted = append(c.planted, v)
}

// Planted are the values planted.
func (c *Canary) Planted() []Value {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.planted)
}

func (c *Canary) row(o Output) *row {
	r := c.rows[o]
	if r == nil {
		r = &row{}
		c.rows[o] = r
	}
	return r
}

// Collect keeps what the output gave; source names it in a failure.
func (c *Canary) Collect(o Output, source string, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(data) > 0 {
		c.row(o).parts = append(c.row(o).parts, part{source, slices.Clone(data)})
	}
}

// Control names something that the product itself writes to the output in this run.
func (c *Canary) Control(o Output, control string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.row(o).controls = append(c.row(o).controls, control)
}

// Leak names a value, of the shape of a personal one, that was sent on a way allowed to reach the output.
func (c *Canary) Leak(o Output, v Value) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.row(o).leaks = append(c.row(o).leaks, v)
}

// Largest gives the size and the source of the largest collected part.
func (c *Canary) Largest() (size int, source string, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, r := range c.rows {
		for _, p := range r.parts {
			if len(p.data) > size {
				size, source, data = len(p.data), p.source, p.data
			}
		}
	}
	return size, source, data
}

// WriteLeak is Leak for an output that no allowed way reaches: the test writes the value into the collected bytes,
// encoded as the output encodes.
func (c *Canary) WriteLeak(o Output, v Value, encoded []byte) {
	c.Collect(o, "the leak of the test", encoded)
	c.Leak(o, v)
}

// Verify judges the rows and returns what is wrong. No value is quoted.
func (c *Canary) Verify(rows ...Output) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var problems []string
	for _, o := range rows {
		r := c.row(o)
		if len(r.parts) == 0 {
			problems = append(problems, fmt.Sprintf("output %d: nothing was collected", o))
			continue
		}
		if len(r.controls) == 0 {
			problems = append(problems, fmt.Sprintf("output %d: it has no control", o))
		}
		if len(r.leaks) == 0 {
			problems = append(problems, fmt.Sprintf("output %d: it has no planted leak", o))
		}
		var want []Value
		var whats []string
		judged := func(what string, v Value) {
			// An empty one, or a few bytes, is in every output and proves nothing.
			if len(Needles(v)[0]) < shortestNeedle {
				problems = append(problems, fmt.Sprintf("output %d: %s is too short to prove anything", o, what))
				return
			}
			want, whats = append(want, v), append(whats, what)
		}
		for i, s := range r.controls {
			judged(fmt.Sprintf("control %d", i), Value{Kind: "control", Text: s})
		}
		for i, v := range r.leaks {
			judged(fmt.Sprintf("planted leak %d", i), v)
		}
		values := append(slices.Clone(c.planted), want...)
		got := map[int]bool{}
		for _, p := range r.parts {
			for _, h := range Search(p.data, values) {
				got[h.Value] = true
				if h.Value < len(c.planted) && !slices.Contains(c.allowed[h.Value], o) {
					problems = append(problems, fmt.Sprintf("output %d: planted value %d (%s) is in %s, read as %q",
						o, h.Value, c.planted[h.Value].Kind, p.source, h.Path))
				}
			}
		}
		for i, what := range whats {
			if !got[len(c.planted)+i] {
				problems = append(problems, fmt.Sprintf("output %d: %s is not found", o, what))
			}
		}
	}
	return problems
}

// Find describes the planted values that are in data, for a harness that scans an output as it comes. It quotes
// none, and leaves the restricted values to Verify, which knows the row.
func (c *Canary) Find(data []byte) []string {
	c.mu.Lock()
	planted, allowed := slices.Clone(c.planted), maps.Clone(c.allowed)
	c.mu.Unlock()
	var out []string
	for _, h := range Search(data, planted) {
		if _, restricted := allowed[h.Value]; restricted {
			continue
		}
		out = append(out, fmt.Sprintf("personal value %d (%s), read as %q", h.Value, planted[h.Value].Kind, h.Path))
	}
	return out
}
