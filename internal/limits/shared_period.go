package limits

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/tenant"
)

// stateView is the tenant's period state as the store holds it: its generation and epoch, its cut, the
// instant it was made (server seconds), and the period of every counter it lists.
type stateView struct {
	valid bool // the state exists and is of the store's current generation
	epoch string
	cut   int64 // Unix s
	since int64 // Unix s
	index map[string]string
}

// readState reads the store's generation and the tenant's state: two commands.
func (s *Shared) readState(ctx context.Context, t tenant.ID) (stateView, error) {
	g, err := s.do(ctx, "GET", s.keys.gen())
	if err != nil {
		return stateView{}, err
	}
	m, err := s.do(ctx, "HGETALL", s.keys.state(t))
	if err != nil {
		return stateView{}, err
	}
	if g.Kind != ReplyString || m.Kind != ReplyArray {
		return stateView{}, nil
	}
	h := map[string]string{}
	for i := 0; i+1 < len(m.Array); i += 2 {
		h[m.Array[i].Str] = m.Array[i+1].Str
	}
	if h["g"] != g.Str {
		return stateView{}, nil
	}
	cut, err1 := strconv.ParseInt(h["c"], 10, 64)
	since, err2 := strconv.ParseInt(h["s"], 10, 64)
	if err1 != nil || err2 != nil || h["e"] == "" {
		return stateView{}, malformed("state", "a state that cannot be read")
	}
	v := stateView{valid: true, epoch: h["e"], cut: cut, since: since, index: map[string]string{}}
	for f, x := range h {
		if id, ok := strings.CutPrefix(f, "x:"); ok {
			v.index[id] = x
		}
	}
	return v, nil
}

// Cut returns the tenant's cut.
func (s *Shared) Cut(ctx context.Context, t tenant.ID) (time.Time, bool, error) {
	s.mu.Lock()
	_, none := s.noState[t]
	s.mu.Unlock()
	if none {
		return time.Time{}, false, nil // the last reserve found no state: the first load makes it, with its own cut
	}
	v, err := s.readState(ctx, t)
	if err != nil || !v.valid {
		return time.Time{}, false, err
	}
	return time.Unix(v.cut, 0).UTC(), true, nil
}

// NeedsLoad returns the period limits of ls whose counters this instance has not seen in this generation and
// that the store does not hold either: the ledger may have requests of their period that no counter counted.
// What the last reserve said is not loaded, and what an earlier install or reserve showed loaded, answer
// without a round trip; any other counter is looked for in the store (sprint 8.1, section 5.1).
func (s *Shared) NeedsLoad(ctx context.Context, ls []Limit) ([]Limit, error) {
	var out, unknown []Limit
	s.mu.Lock()
	for _, l := range ls {
		if !isPeriod(l.Metric) {
			continue
		}
		k := keyOf(l)
		switch _, loaded := s.loaded[k]; {
		case loaded:
		default:
			if _, missing := s.missing[k]; missing {
				out = append(out, l)
			} else {
				unknown = append(unknown, l)
			}
		}
	}
	s.mu.Unlock()
	if len(unknown) == 0 {
		return out, nil
	}
	views := map[tenant.ID]stateView{}
	var found []Limit
	for _, l := range unknown {
		v, ok := views[l.Tenant]
		if !ok {
			var err error
			if v, err = s.readState(ctx, l.Tenant); err != nil {
				return nil, err
			}
			views[l.Tenant] = v
		}
		if !v.valid {
			out = append(out, l)
			continue
		}
		e, err := s.do(ctx, "HGET", s.keys.limitKey(l), "e")
		if err != nil {
			return nil, err
		}
		switch {
		case e.Kind == ReplyString && e.Str == v.epoch:
			found = append(found, l)
		case l.Period.Start.Unix() < v.cut || l.Period.Start.Unix() < v.since:
			out = append(out, l)
		}
	}
	if len(found) > 0 {
		s.noteLoaded(found)
	}
	return out, nil
}

// Install gives the tenant its cut and creates the counters of every load.
func (s *Shared) Install(ctx context.Context, t tenant.ID, cut time.Time, loads []PeriodLoad) error {
	type counter struct {
		l    Limit
		base amt
		mins []liveMin
	}
	var cs []counter
	seen := map[counterKey]struct{}{}
	for _, ld := range loads {
		for _, l := range ld.Limits {
			if l.Tenant != t || !isPeriod(l.Metric) || !l.Period.Start.Equal(ld.Period.Start) {
				continue
			}
			k := keyOf(l)
			if _, dup := seen[k]; dup {
				continue
			}
			seen[k] = struct{}{}
			base, mins := seed(l, ld.Rows)
			cs = append(cs, counter{l, base, mins})
		}
	}
	keys := make([]string, 0, 2+len(cs))
	keys = append(keys, s.keys.gen(), s.keys.state(t))
	args := make([]string, 0, 4+7*len(cs))
	args = append(args, s.clockArg(), s.o.Instance, strconv.FormatInt(cut.Unix(), 10), strconv.Itoa(len(cs)))
	for _, c := range cs {
		l := c.l
		keys = append(keys, s.keys.limitKey(l))
		ba, br, err := installAmount(l, c.base)
		if err != nil {
			return err
		}
		args = append(args, counterID(keyOf(l)), strconv.FormatInt(l.Period.Start.Unix(), 10), strconv.FormatInt(l.Period.End.Unix(), 10), ba, br, strconv.Itoa(len(c.mins)))
		for _, m := range c.mins {
			a, r, err := installAmount(l, m.v)
			if err != nil {
				return err
			}
			args = append(args, strconv.FormatInt(m.minute, 10), a, r)
		}
	}
	rep, err := s.runWithin(ctx, s.background(), "install", keys, args)
	if err != nil {
		return err
	}
	res, err := decodeInstall(rep, len(cs))
	if err != nil {
		return err
	}
	loaded := make([]Limit, len(cs))
	for i, c := range cs {
		loaded[i] = c.l
	}
	s.noteLoaded(loaded)
	s.mu.Lock()
	delete(s.noState, t)
	s.mu.Unlock()
	for _, i := range res.created {
		c := cs[i]
		s.testLimitMarks(c.l, installTotal(c.l, c.base, c.mins))
	}
	return nil
}

// installAmount writes an amount of the ledger for install: micro and rem for a cost, the count and 0 otherwise.
func installAmount(l Limit, a amt) (string, string, error) {
	if l.Metric.Cost() {
		return encodeCost(a.c)
	}
	return strconv.FormatInt(max(a.n, 0), 10), "0", nil
}

// installTotal is what a counter just loaded counts: its base and its live minutes.
func installTotal(l Limit, base amt, mins []liveMin) amt {
	cost := l.Metric.Cost()
	for _, m := range mins {
		base = addAmt(cost, base, m.v)
	}
	return base
}

// periodsOf lists the counters of a view: their period start and end, from the index.
func periodsOf(v stateView) map[string][2]int64 {
	out := make(map[string][2]int64, len(v.index))
	for id, x := range v.index {
		a, b, ok := strings.Cut(x, " ")
		if !ok {
			continue
		}
		ps, err1 := strconv.ParseInt(a, 10, 64)
		pe, err2 := strconv.ParseInt(b, 10, 64)
		if err1 == nil && err2 == nil {
			out[id] = [2]int64{ps, pe}
		}
	}
	return out
}

// Periods returns the distinct periods of the period counters of t, earliest first. A counter whose period
// ended more than the horizon ago is not counted (and is dropped from the list): Memory drops it as well.
func (s *Shared) Periods(ctx context.Context, t tenant.ID) ([]Period, error) {
	v, err := s.readState(ctx, t)
	if err != nil || !v.valid {
		return nil, err
	}
	now := s.clock()
	var out []Period
	var stale []string
	for id, p := range periodsOf(v) {
		if !now.Before(time.Unix(p[1], 0).Add(s.o.Horizon).Add(time.Hour)) {
			stale = append(stale, "x:"+id)
			continue
		}
		if !now.Before(time.Unix(p[1], 0).Add(s.o.Horizon)) {
			continue
		}
		per := Period{Start: time.Unix(p[0], 0).UTC(), End: time.Unix(p[1], 0).UTC()}
		if !slices.ContainsFunc(out, func(o Period) bool { return samePeriod(o, per) }) {
			out = append(out, per)
		}
	}
	if len(stale) > 0 {
		_, _ = s.do(ctx, append([]string{"HDEL", s.keys.state(t)}, stale...)...) // housekeeping: a failure is no one's problem
	}
	slices.SortFunc(out, func(a, b Period) int {
		if c := a.Start.Compare(b.Start); c != 0 {
			return c
		}
		return a.End.Compare(b.End)
	})
	return out, nil
}

// CutPoints returns the cuts of the counters of t that differ from the tenant's, earliest first.
func (s *Shared) CutPoints(ctx context.Context, t tenant.ID) ([]time.Time, error) {
	v, err := s.readState(ctx, t)
	if err != nil || !v.valid {
		return nil, err
	}
	var out []time.Time
	for id := range v.index {
		r, err := s.do(ctx, "HMGET", s.keys.period(t, id), "e", "c")
		if err != nil {
			return nil, err
		}
		if r.Kind != ReplyArray || len(r.Array) != 2 || r.Array[0].Kind != ReplyString || r.Array[0].Str != v.epoch {
			continue
		}
		c, err := strconv.ParseInt(r.Array[1].Str, 10, 64)
		if err != nil || c == v.cut {
			continue
		}
		if at := time.Unix(c, 0); !slices.ContainsFunc(out, at.Equal) {
			out = append(out, at)
		}
	}
	slices.SortFunc(out, func(a, b time.Time) int { return a.Compare(b) })
	return out, nil
}

// Counted returns what the period counter of l counts (base plus live): false when the store has no such
// counter in the current epoch of its tenant.
func (s *Shared) Counted(ctx context.Context, l Limit) (Amount, bool, error) {
	if !isPeriod(l.Metric) {
		return Amount{}, false, nil
	}
	v, err := s.readState(ctx, l.Tenant)
	if err != nil || !v.valid {
		return Amount{}, false, err
	}
	r, err := s.do(ctx, "HGETALL", s.keys.limitKey(l))
	if err != nil {
		return Amount{}, false, err
	}
	if r.Kind != ReplyArray || len(r.Array) == 0 {
		return Amount{}, false, nil
	}
	h := map[string]string{}
	for i := 0; i+1 < len(r.Array); i += 2 {
		h[r.Array[i].Str] = r.Array[i+1].Str
	}
	if h["e"] != v.epoch {
		return Amount{}, false, nil
	}
	var whole, rem int64
	for f, x := range h {
		switch {
		case f == "b" || f == "br" || strings.HasPrefix(f, "l:") || strings.HasPrefix(f, "lr:"):
			n, err := strconv.ParseInt(x, 10, 64)
			if err != nil {
				return Amount{}, false, malformed("counter", "a value that is not an integer")
			}
			if f == "br" || strings.HasPrefix(f, "lr:") {
				rem += n
			} else {
				whole += n
			}
		}
	}
	if l.Metric.Cost() {
		return Amount{Cost: decodeCost(whole, rem)}, true, nil
	}
	return Amount{N: whole}, true, nil
}
