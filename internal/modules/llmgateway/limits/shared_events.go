package limits

import "github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"

// maxOffered bounds the instance's memory of the events it offered; past it the memory is forgotten. An event
// offered again is one row anyway: limit_event has a unique key, and the insert does nothing on a conflict.
const maxOffered = 10_000

// offerKey is what an instance remembers of an event it offered: the counter, the rule, the kind and the
// percent (sprint 8.1, section 5.8).
type offerKey struct {
	counter counterKey
	rule    string
	kind    string
	percent int
}

// limitEvent builds the event of a limit; the caller fills nothing else.
func limitEvent(l Limit, kind string, percent int, value int64, observed pricing.Decimal) Event {
	return Event{Tenant: l.Tenant, Kind: kind, Level: l.Level, RuleID: l.RuleID, Subject: l.Subject, SubjectID: l.ID,
		Provider: l.Provider, Model: l.Model, Metric: l.Metric, Currency: l.Currency, Period: l.Period,
		Percent: percent, Value: value, Observed: observed}
}

func observedOf(l Limit, a amt) pricing.Decimal {
	if l.Metric.Cost() {
		return a.c
	}
	return decInt(a.n)
}

// offer offers the event unless this instance offered it before, and remembers it when the sink took it.
func (s *Shared) offer(k offerKey, ev Event) {
	s.mu.Lock()
	_, seen := s.offered[k]
	s.mu.Unlock()
	if seen || !s.o.Events.Offer(ev) {
		return
	}
	s.mu.Lock()
	if len(s.offered) >= maxOffered {
		clear(s.offered)
	}
	s.offered[k] = struct{}{}
	s.mu.Unlock()
}

// testMarks offers the event of every mark that the period counters of ls reached: used is what each period
// counter counts minus what is reserved, in the order of the period limits of ls.
func (s *Shared) testMarks(ls []Limit, used []amt) {
	if s.o.Events == nil {
		return
	}
	i := 0
	for _, l := range ls {
		if !isPeriod(l.Metric) {
			continue
		}
		if i >= len(used) {
			return
		}
		u := used[i]
		i++
		s.testLimitMarks(l, u)
	}
}

func (s *Shared) testLimitMarks(l Limit, u amt) {
	for _, mk := range l.Marks {
		reached := u.n >= mk.At
		if l.Metric.Cost() {
			reached = u.c.Cmp(microDec(mk.At)) >= 0
		}
		if !reached {
			continue
		}
		ev := limitEvent(l, EventThresholdReached, mk.Percent, mk.Value, observedOf(l, u))
		ev.RuleID, ev.Level = mk.RuleID, mk.Level
		s.offer(offerKey{keyOf(l), mk.RuleID, EventThresholdReached, mk.Percent}, ev)
	}
}

// offerExhausted offers, once per period, the event of every period limit that refused the request. What the
// counter held is known for the first limit without room (its maximum minus the room left); for the others the
// maximum stands for it: they are without room.
func (s *Shared) offerExhausted(ls []Limit, r reserveResult) {
	if s.o.Events == nil {
		return
	}
	for _, i := range r.exhausted {
		l := ls[i]
		observed := a1(l, l.Max)
		if i == r.first {
			observed = a1(l, max(l.Max-r.remaining, 0))
		}
		s.offer(offerKey{keyOf(l), l.RuleID, EventExhausted, 0}, limitEvent(l, EventExhausted, 0, l.Max, observed))
	}
}

// a1 is n in the unit of the metric of l, as a decimal: millionths of a unit for a cost.
func a1(l Limit, n int64) pricing.Decimal {
	if l.Metric.Cost() {
		return microDec(n)
	}
	return decInt(n)
}
