package limits

import (
	"context"
	"encoding/json"
	"strconv"
	"time"
)

// sweepBatch is how many expired reservations one sweep reads; sweepLease is how long the sweeper's lease lasts
// (sprint 8.1, section 5.11).
const (
	sweepBatch = 256
	sweepLease = 10 * time.Second
)

// recordLimit is what a reservation's record keeps of one limit (the field L, written by reserve): enough for
// the sweeper to run settle without the caller's limits.
type recordLimit struct {
	Key    string `json:"k"`
	Kind   string `json:"t"`
	Amount string `json:"a"`
	Rem    string `json:"r"`
	Start  string `json:"s"`
	End    string `json:"e"`
}

// background is the wait of a call that no request waits for: max(1 s, 10 x Timeout).
func (s *Shared) background() time.Duration { return max(time.Second, 10*s.o.Timeout) }

// do sends one plain command within the wait of a background call: a read of the state of a tenant or a
// counter, which the metrics count as a load.
func (s *Shared) do(ctx context.Context, cmd ...string) (Reply, error) {
	return s.doOp(ctx, "load", cmd...)
}

// doSweep is do for the commands of the sweep.
func (s *Shared) doSweep(ctx context.Context, cmd ...string) (Reply, error) {
	return s.doOp(ctx, "sweep", cmd...)
}

func (s *Shared) doOp(ctx context.Context, op string, cmd ...string) (Reply, error) {
	return s.call(ctx, s.background(), false, op, cmd[0], func(ctx context.Context) (Reply, error) {
		return s.o.Conn.Do(ctx, cmd...)
	})
}

// Outstanding returns the number of reservations in the store that are not settled, released or expired:
// the entries of exp of this prefix.
func (s *Shared) Outstanding(ctx context.Context) (int, error) {
	r, err := s.doSweep(ctx, "ZCARD", s.keys.exp())
	if err != nil {
		return 0, err
	}
	if r.Kind != ReplyInt || r.Int < 0 {
		return 0, malformed("zcard", "not a count")
	}
	return int(r.Int), nil
}

// Sweep releases the reservations that expired before now and returns how many it released. One instance
// sweeps at a time (a lease of 10 s); a reservation another instance already ended is not counted, so that
// the settle is idempotent whoever asks (sprint 8.1, section 5.11).
func (s *Shared) Sweep(ctx context.Context, now time.Time) (int, error) {
	if ok, err := s.takeSweepLease(ctx); err != nil || !ok {
		return 0, err
	}
	r, err := s.doSweep(ctx, "ZRANGEBYSCORE", s.keys.exp(), "-inf", strconv.FormatInt(now.UnixMilli(), 10), "LIMIT", "0", strconv.Itoa(sweepBatch))
	if err != nil {
		return 0, err
	}
	if r.Kind != ReplyArray {
		return 0, malformed("zrangebyscore", "not an array")
	}
	released := 0
	for _, e := range r.Array {
		if e.Kind != ReplyString {
			return released, malformed("zrangebyscore", "not a string")
		}
		ok, err := s.expire(ctx, e.Str)
		if err != nil {
			s.noteExpired(released)
			return released, err
		}
		if ok {
			released++
		}
	}
	s.noteExpired(released)
	return released, nil
}

func (s *Shared) noteExpired(n int) {
	if n == 0 {
		return
	}
	s.expired.Add(int64(n))
	s.o.Logger.Warn("limit reservations expired", "count", n)
}

// takeSweepLease takes the sweeper's lease for this instance, or finds that it holds it already.
func (s *Shared) takeSweepLease(ctx context.Context) (bool, error) {
	lk, ms := s.keys.sweepLock(), strconv.FormatInt(sweepLease.Milliseconds(), 10)
	r, err := s.doSweep(ctx, "SET", lk, s.o.Instance, "NX", "PX", ms)
	if err != nil {
		return false, err
	}
	if r.Kind == ReplyString {
		return true, nil
	}
	r, err = s.doSweep(ctx, "GET", lk)
	if err != nil {
		return false, err
	}
	if r.Kind != ReplyString || r.Str != s.o.Instance {
		return false, nil
	}
	if _, err := s.doSweep(ctx, "PEXPIRE", lk, ms); err != nil {
		return false, err
	}
	return true, nil
}

// expire releases the reservation of the entry of exp: it reads the record, rebuilds the call of settle from
// the limits it keeps and runs it in mode x. It reports whether this call released it; an entry without a
// record is removed.
func (s *Shared) expire(ctx context.Context, entry string) (bool, error) {
	tn, id, ok := splitEntry(entry)
	if !ok {
		_, err := s.doSweep(ctx, "ZREM", s.keys.exp(), entry) // not an entry of this layout: nobody could settle it
		return false, err
	}
	rec := s.keys.record(tn, id)
	r, err := s.doSweep(ctx, "HMGET", rec, "d", "L")
	if err != nil {
		return false, err
	}
	if r.Kind != ReplyArray || len(r.Array) != 2 {
		return false, malformed("hmget", "not two fields")
	}
	if r.Array[0].Kind != ReplyString || r.Array[1].Kind != ReplyString {
		_, err := s.doSweep(ctx, "ZREM", s.keys.exp(), entry)
		return false, err
	}
	var ls []recordLimit
	if err := json.Unmarshal([]byte(r.Array[1].Str), &ls); err != nil || len(ls) == 0 {
		return false, malformed("record", "limits that cannot be read")
	}
	keys := make([]string, 0, 4+len(ls))
	keys = append(keys, s.keys.gen(), s.keys.exp(), s.keys.state(tn), rec)
	args := make([]string, 0, 6+settleFields*len(ls))
	args = append(args, s.clockArg(), "x", entry, r.Array[0].Str, "0", strconv.Itoa(len(ls)))
	for _, l := range ls {
		keys = append(keys, l.Key)
		args = append(args, l.Kind, l.Start, l.End, "0", "0")
	}
	rep, err := s.runOp(ctx, s.o.Timeout, "sweep", "settle", keys, args)
	if err != nil {
		return false, err
	}
	d, st, err := newReader("settle", rep)
	if err != nil {
		return false, err
	}
	switch st {
	case statusDone:
		return true, nil
	case statusNotOutstanding:
		// Somebody ended it first, or it was taken in another generation of the store and nobody can
		// settle it: either way the entry and the record are of no use any more.
		if err := d.end(); err != nil {
			return false, err
		}
		if _, err := s.doSweep(ctx, "ZREM", s.keys.exp(), entry); err != nil {
			return false, err
		}
		_, err = s.doSweep(ctx, "DEL", rec)
		return false, err
	}
	return false, malformed("settle", "a status the script does not answer")
}
