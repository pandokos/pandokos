package limits

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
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
	if err != nil {
		return time.Time{}, false, err
	}
	if !v.valid {
		s.forgetTenant(t)
		return time.Time{}, false, nil
	}
	s.noteCut(t, v.cut)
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

// Install gives the tenant its cut and creates the counters of every load. The counters of an organization (limits
// of level platform) put their owner in the index of organizations, which a worker of v0.4 does not fold.
func (s *Shared) Install(ctx context.Context, t tenant.ID, cut time.Time, loads []PeriodLoad) error {
	type counter struct {
		l    Limit
		base amt
		mins []liveMin
	}
	var cs []counter
	seen := map[counterKey]struct{}{}
	org := false
	for _, ld := range loads {
		org = org || organizationOwned(ld.Limits)
	}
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
	keys := make([]string, 0, 3+len(cs))
	keys = append(keys, s.keys.gen(), s.keys.state(t), s.keys.periodIndex(org))
	args := make([]string, 0, 5+7*len(cs))
	args = append(args, s.clockArg(), s.o.Instance, strconv.FormatInt(cut.Unix(), 10), strconv.Itoa(len(cs)), t.String())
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
	if res.stale {
		// The tenant's cut is past the one the rows were read up to: what this instance believed of the tenant's
		// state (none, or an older cut) is forgotten, and the caller reads the ledger again up to the cut in force.
		s.mu.Lock()
		delete(s.noState, t)
		s.mu.Unlock()
		s.noteCut(t, res.cut.Unix())
		return errCutMoved
	}
	loaded := make([]Limit, len(cs))
	for i, c := range cs {
		loaded[i] = c.l
	}
	s.noteLoaded(loaded)
	if org {
		s.noteOrganization(t)
	}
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

// periodKept is how long after its end a period counter stays in the index: as long as the store keeps the
// counter itself (period end + 24 h, section 5.3). Until then a fold may still have a piece to add to it, however
// long the instance was without a pass; Memory keeps such a counter until its sweep.
const periodKept = 24 * time.Hour

// Periods returns the distinct periods of the period counters of t, earliest first. A counter whose period
// ended more than periodKept ago is gone from the store; it is dropped from the list.
func (s *Shared) Periods(ctx context.Context, t tenant.ID) ([]Period, error) {
	v, err := s.readState(ctx, t)
	if err != nil || !v.valid {
		return nil, err
	}
	now := s.clock()
	var out []Period
	var stale []string
	for id, p := range periodsOf(v) {
		if !now.Before(time.Unix(p[1], 0).Add(periodKept)) {
			stale = append(stale, "x:"+id)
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

// foldLease is how long the fold lease of a tenant is held without being renewed.
const foldLease = 60 * time.Second

// foldChunk is how many counters one foldapply or rebase call carries.
const foldChunk = 64

// limitOfCounter rebuilds what identifies a period counter from its ID and its period: enough for amtOfSum to
// say which rows of the ledger the counter counts. False for an ID this layout did not write.
func limitOfCounter(t tenant.ID, id string, per [2]int64) (Limit, bool) {
	f := strings.Split(id, "|")
	if len(f) != 7 {
		return Limit{}, false
	}
	var l Limit
	l.Tenant = t
	found := false
	for k, code := range subjectCodes {
		if code == f[0] {
			l.Subject, found = k, true
		}
	}
	m, ok := codeMetrics[f[4]]
	if !found || !ok || !isPeriod(m) {
		return Limit{}, false
	}
	var oks [4]bool
	l.ID, oks[0] = unescapeField(f[1])
	l.ProviderID, oks[1] = unescapeField(f[2])
	l.ModelID, oks[2] = unescapeField(f[3])
	l.Currency, oks[3] = unescapeField(f[5])
	if !oks[0] || !oks[1] || !oks[2] || !oks[3] {
		return Limit{}, false
	}
	if start, err := strconv.ParseInt(f[6], 10, 64); err != nil || start != per[0] {
		return Limit{}, false
	}
	l.Metric = m
	l.Period = Period{Start: time.Unix(per[0], 0).UTC(), End: time.Unix(per[1], 0).UTC()}
	return l, true
}

// foldCounter is a period counter of the tenant's current epoch, as a fold sees it.
type foldCounter struct {
	key string
	lim Limit
	cut int64 // Unix s
}

// foldCounters reads the period counters of t that belong to the epoch of its state.
func (s *Shared) foldCounters(ctx context.Context, t tenant.ID, v stateView) ([]foldCounter, error) {
	ids := make([]string, 0, len(v.index))
	for id := range v.index {
		ids = append(ids, id)
	}
	slices.Sort(ids) // a fixed order: two instances send the same chunks
	per := periodsOf(v)
	var out []foldCounter
	for _, id := range ids {
		p, ok := per[id]
		if !ok {
			continue
		}
		l, ok := limitOfCounter(t, id, p)
		if !ok {
			continue
		}
		key := s.keys.period(t, id)
		r, err := s.do(ctx, "HMGET", key, "e", "c")
		if err != nil {
			return nil, err
		}
		if r.Kind != ReplyArray || len(r.Array) != 2 || r.Array[0].Kind != ReplyString || r.Array[0].Str != v.epoch {
			continue // another epoch, or gone: not counted, loaded again when it is needed
		}
		c, err := strconv.ParseInt(r.Array[1].Str, 10, 64)
		if err != nil || c < 0 {
			return nil, malformed("counter", "a cut that cannot be read")
		}
		out = append(out, foldCounter{key, l, c})
	}
	return out, nil
}

// beginFold takes the tenant's lease. held is true when another instance has it; none when the tenant has no
// state in this generation: either way there is nothing for this instance to do.
func (s *Shared) beginFold(ctx context.Context, t tenant.ID) (b foldBeginResult, skip bool, err error) {
	rep, err := s.runWithin(ctx, s.background(), "foldbegin", []string{s.keys.gen(), s.keys.state(t), s.keys.lease(t), s.keys.periodIndex(s.isOrganization(t))},
		[]string{s.clockArg(), s.o.Instance, strconv.FormatInt(foldLease.Milliseconds(), 10), t.String()})
	if err != nil {
		return foldBeginResult{}, false, err
	}
	b, err = decodeFoldBegin(rep)
	if err != nil {
		return foldBeginResult{}, false, err
	}
	return b, b.status != statusDone, nil
}

// leaseFold takes the fold lease of the tenant before the ledger is read, so that of the workers that meet the
// same tenant in the same interval one reads the ledger and the others make one round trip (sprint 8.2, section
// 5.6). proceed is false when another worker holds the lease, or when the tenant has no state of this
// generation, in which case the script has removed it from the index. release gives the lease back; the fold
// that follows renews it, and a lease that was lost or already given back is left alone by the script.
func (s *Shared) leaseFold(ctx context.Context, t tenant.ID) (release func(), proceed bool, err error) {
	if !s.worker { // a store without the worker role never folds; whoever folds for it takes the lease in Fold
		return func() {}, true, nil
	}
	b, skip, err := s.beginFold(ctx, t)
	if err != nil || skip {
		return nil, false, err
	}
	return func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_, _ = s.endFold(ctx, t, b.cut) // the lease expires by itself when this fails
	}, true, nil
}

// endFold moves the tenant's cut to cut (it never goes back) and gives the lease back.
func (s *Shared) endFold(ctx context.Context, t tenant.ID, cut time.Time) (time.Time, error) {
	rep, err := s.runWithin(ctx, s.background(), "foldend", []string{s.keys.gen(), s.keys.state(t), s.keys.lease(t)},
		[]string{s.clockArg(), s.o.Instance, strconv.FormatInt(cut.Unix(), 10)})
	if err != nil {
		return time.Time{}, err
	}
	return decodeFoldEnd(rep)
}

// Fold adds the pieces to the counters of t under the tenant's lease and moves the cut. A counter takes the
// pieces that start at or after its own cut, only if its cut is still the one they were computed from (the
// script compares and sets in one step), so an interval is never counted twice whatever happens to leases,
// clocks and processes. It answers done false, changing nothing more, when a counter has a period boundary or
// a cut strictly inside a piece, or a cut before the first piece: the reconciler reads again with those points,
// from the earliest cut. A counter behind the tenant's cut (created at the cut in force while another instance
// folded the tenant) is brought to the new cut from its own cut, never dropped: its live minutes count requests
// in flight.
func (s *Shared) Fold(ctx context.Context, t tenant.ID, pieces []Piece, cut time.Time) (bool, error) {
	b, skip, err := s.beginFold(ctx, t)
	if err != nil {
		return false, err
	}
	if skip {
		return true, nil // another instance folds this tenant, or nobody has anything of it to fold
	}
	if !cut.After(b.cut) {
		_, err := s.endFold(ctx, t, b.cut)
		return err == nil, err
	}
	done, err := s.foldLocked(ctx, t, b, pieces, cut)
	if err != nil || !done {
		// The lease is given back, the cut left where it was: the next pass completes what is left.
		if _, e := s.endFold(ctx, t, b.cut); e != nil && err == nil {
			err = e
		}
		return false, err
	}
	reached, err := s.endFold(ctx, t, cut)
	if err != nil {
		return false, err
	}
	s.noteCut(t, reached.Unix())
	return true, nil
}

// foldLocked applies the pieces to every counter; it reports false when the pieces do not fit the counters.
func (s *Shared) foldLocked(ctx context.Context, t tenant.ID, b foldBeginResult, pieces []Piece, cut time.Time) (bool, error) {
	v, err := s.readState(ctx, t)
	if err != nil {
		return false, err
	}
	if !v.valid || v.epoch != strconv.FormatInt(b.epoch, 10) {
		return true, nil
	}
	cs, err := s.foldCounters(ctx, t, v)
	if err != nil {
		return false, err
	}
	type applied struct {
		c      foldCounter
		cut    int64
		ba, br string
	}
	var todo []applied
	cutS := cut.Unix()
	for _, c := range cs {
		p := c.lim.Period
		for _, pi := range pieces {
			if (pi.From.Before(p.Start) && p.Start.Before(pi.To)) || (pi.From.Before(p.End) && p.End.Before(pi.To)) {
				return false, nil
			}
			if pi.From.Unix() < c.cut && c.cut < pi.To.Unix() {
				return false, nil // the counter's own cut lies inside a piece
			}
		}
		if c.cut >= cutS {
			continue // already there: another fold of this interval was interrupted after it
		}
		if len(pieces) == 0 || c.cut < pieces[0].From.Unix() {
			// The counter is behind the first piece (it was created at the tenant's cut while another fold moved
			// it): the pieces do not cover its interval. The reconciler reads again from the earliest counter cut.
			return false, nil
		}
		var delta amt
		for _, pi := range pieces {
			if pi.From.Before(p.Start) || pi.To.After(p.End) || pi.From.Unix() < c.cut {
				continue
			}
			delta = addAmt(c.lim.Metric.Cost(), delta, amtOfSum(c.lim, pi.Rows))
		}
		ba, br, err := installAmount(c.lim, delta)
		if err != nil {
			return false, err
		}
		todo = append(todo, applied{c: c, cut: c.cut, ba: ba, br: br})
	}
	stale := false
	for from := 0; from < len(todo); from += foldChunk {
		chunk := todo[from:min(from+foldChunk, len(todo))]
		keys := make([]string, 0, 3+len(chunk))
		keys = append(keys, s.keys.gen(), s.keys.state(t), s.keys.lease(t))
		args := make([]string, 0, 4+3*len(chunk))
		args = append(args, s.clockArg(), s.o.Instance, strconv.FormatInt(b.epoch, 10), strconv.FormatInt(cutS, 10))
		for _, a := range chunk {
			keys = append(keys, a.c.key)
			args = append(args, strconv.FormatInt(a.cut, 10), a.ba, a.br)
		}
		rep, err := s.runWithin(ctx, s.background(), "foldapply", keys, args)
		if err != nil {
			return false, err
		}
		st, held, err := decodeFoldApply(rep, len(chunk))
		if err != nil {
			return false, err
		}
		if held {
			return true, errLeaseLost
		}
		for _, x := range st {
			stale = stale || x == statusStale
		}
	}
	return !stale, nil
}

// errLeaseLost is the answer of a fold whose lease expired and was taken by another instance: what it applied
// was applied once (the script compares the cut), and the instance that holds the lease completes the fold.
var errLeaseLost = errors.New("limits: the fold lease was lost")

// Rebase replaces the base of every counter of t with period p by the sum of rows, under the lease and only for
// counters whose cut is still the one the rows were read up to: the cut this instance last read or reached.
func (s *Shared) Rebase(ctx context.Context, t tenant.ID, p Period, rows []UsageGroup) error {
	b, skip, err := s.beginFold(ctx, t)
	if err != nil || skip {
		return err // held by another instance: it rebases, or the next hour does
	}
	s.mu.Lock()
	expected, ok := s.cutSeen[t]
	s.mu.Unlock()
	if !ok {
		expected = b.cut.Unix()
	}
	err = s.rebaseLocked(ctx, t, b, p, rows, expected)
	if _, e := s.endFold(ctx, t, b.cut); e != nil && err == nil {
		err = e
	}
	return err
}

func (s *Shared) rebaseLocked(ctx context.Context, t tenant.ID, b foldBeginResult, p Period, rows []UsageGroup, expected int64) error {
	v, err := s.readState(ctx, t)
	if err != nil {
		return err
	}
	if !v.valid || v.epoch != strconv.FormatInt(b.epoch, 10) {
		return nil
	}
	cs, err := s.foldCounters(ctx, t, v)
	if err != nil {
		return err
	}
	type target struct {
		key    string
		ba, br string
	}
	var todo []target
	for _, c := range cs {
		if !samePeriod(c.lim.Period, p) {
			continue
		}
		ba, br, err := installAmount(c.lim, amtOfSum(c.lim, rows))
		if err != nil {
			return err
		}
		todo = append(todo, target{c.key, ba, br})
	}
	for from := 0; from < len(todo); from += foldChunk {
		chunk := todo[from:min(from+foldChunk, len(todo))]
		keys := make([]string, 0, 3+len(chunk))
		keys = append(keys, s.keys.gen(), s.keys.state(t), s.keys.lease(t))
		args := make([]string, 0, 3+3*len(chunk))
		args = append(args, s.clockArg(), s.o.Instance, strconv.FormatInt(b.epoch, 10))
		for _, x := range chunk {
			keys = append(keys, x.key)
			args = append(args, strconv.FormatInt(expected, 10), x.ba, x.br)
		}
		rep, err := s.runWithin(ctx, s.background(), "rebase", keys, args)
		if err != nil {
			return err
		}
		if _, held, err := decodeRebase(rep, len(chunk)); err != nil {
			return err
		} else if held {
			return errLeaseLost
		}
	}
	return nil
}
