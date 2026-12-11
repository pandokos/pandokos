package limits

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"
)

func hasArg(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

// TestCostEncoding is T-1149: a decimal crosses the boundary as two integers (micro, whole millionths,
// and rem, the rest in units of 10^-18 below 10^12); 18 digits are exact; more than 18, or 2^53 millionths,
// is an error that sends nothing; the largest price scale times the largest token count encodes.
func TestCostEncoding(t *testing.T) {
	t.Parallel()
	day := Period{Start: time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)}
	start := day.Start.Add(time.Hour)
	try := func(t *testing.T, amount string) (fakeCall, int, error) {
		t.Helper()
		clk := newClock()
		s, f, _ := newFakeShared(t, clk, nil)
		f.setHandle(before5)
		d, err := pricing.ParseDecimal(amount)
		if err != nil {
			// A decimal the type itself cannot hold is an error before the store is reached.
			return fakeCall{}, 0, err
		}
		l := costLimit(tid(1), CostPerDay, "EUR", 5_000_000_000, day)
		_, _, rerr := s.Reserve(context.Background(), periodReq("r", start, time.Minute, 1, known("EUR", d), l))
		calls := f.named("reserve")
		if len(calls) == 0 {
			return fakeCall{}, 0, rerr
		}
		return calls[0], len(calls), rerr
	}
	cases := []struct {
		name, amount, micro, rem string
	}{
		{"zero", "0", "0", "0"},
		{"one millionth", "0.000001", "1", "0"},
		{"eighteen digits, exact", "0.123456789012345678", "123456", "789012345678"},
		{"only the remainder", "0.000000000000000001", "0", "1"},
		{"the largest remainder", "0.000000999999999999", "0", "999999999999"},
		{"a whole amount", "12.5", "12500000", "0"},
		{"2^53 - 1 millionths", "9007199254.740991", "9007199254740991", "0"},
		{"the largest price scale times the largest token count", "0.000000123456789000", "0", "123456789000"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			call, n, err := try(t, c.amount)
			if n != 1 {
				t.Fatalf("the amount %s was not sent (error %v)", c.amount, err)
			}
			if !hasArg(call.args, c.micro) || !hasArg(call.args, c.rem) {
				t.Errorf("amount %s: want micro %s and rem %s among the arguments, got %q", c.amount, c.micro, c.rem, call.args)
			}
		})
	}
	// The price tables accept 12 fraction digits per million tokens; the amount of one request is at most
	// 18 (12 + 6): the product with a token count is exact.
	t.Run("a price of 12 digits times a token count", func(t *testing.T) {
		price := dec(t, "0.000000000001")
		for _, tokens := range []int64{1, 999, 1_000_000, 123_456_789, 2_000_000_000, 1_000_000_000_000} {
			amount := price.MulInt(tokens).DivPow10(6)
			if got := len(amount.String()) - strings.Index(amount.String(), ".") - 1; strings.Contains(amount.String(), ".") && got > 18 {
				t.Fatalf("the test's own amount has %d digits", got)
			}
			_, n, err := try(t, amount.String())
			// The fake answers "before the cut", a valid answer that is an error of the request, not of the amount.
			if n != 1 || (err != nil && !errors.Is(err, errBeforeCut)) {
				t.Errorf("%d tokens at the largest price scale (%s): sent %d calls, error %v", tokens, amount, n, err)
			}
		}
	})
	for _, c := range []struct{ name, amount string }{
		{"nineteen fraction digits", "0.0000000000000000001"},
		{"2^53 millionths", "9007199254.740992"},
		{"far above 2^53 millionths", "90071992547409.92"},
	} {
		t.Run("refused: "+c.name, func(t *testing.T) {
			_, n, err := try(t, c.amount)
			if err == nil {
				t.Errorf("%s was accepted", c.amount)
			}
			if n != 0 {
				t.Errorf("%s was sent to the store (%d calls): a request whose limits cannot be verified is not sent", c.amount, n)
			}
		})
	}
}

func replyOf(vals ...any) Reply {
	r := Reply{Kind: ReplyArray}
	for _, v := range vals {
		switch x := v.(type) {
		case int:
			r.Array = append(r.Array, Reply{Kind: ReplyInt, Int: int64(x)})
		case int64:
			r.Array = append(r.Array, Reply{Kind: ReplyInt, Int: x})
		case string:
			r.Array = append(r.Array, Reply{Kind: ReplyString, Str: x})
		case Reply:
			r.Array = append(r.Array, x)
		}
	}
	return r
}

// TestDecodeReplies is T-1150: every status of every script decodes to the Go result of section 5.4, and a
// malformed reply is an error, never a panic or a silent zero. The indexes of a refusal and of a "not
// loaded" answer are positions in the request's limits, counted from zero.
func TestDecodeReplies(t *testing.T) {
	t.Parallel()
	a := tid(1)
	day := Period{Start: time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)}
	ls := []Limit{
		lim(a, SubjectTenant, "", ConcurrentRequests, 3),
		lim(a, SubjectTenant, "", RequestsPerMinute, 30),
		perLimit(a, SubjectTenant, "", RequestsPerDay, 100, day),
	}
	req := periodReq("req", day.Start.Add(time.Hour), time.Minute, 7, pricing.Cost{}, ls...)
	const at, exp = 1_800_000_000_123, 1_800_000_060_123
	newStore := func(t *testing.T, answer Reply) (*Shared, error) {
		t.Helper()
		s, f, _ := newFakeShared(t, newClock(), nil)
		f.setHandle(func(fakeCall) (Reply, error) { return answer, nil })
		return s, nil
	}

	t.Run("reserve taken", func(t *testing.T) {
		s, _ := newStore(t, replyOf(0, at, exp, 4))
		res, ref, err := s.Reserve(context.Background(), req)
		if err != nil || ref != nil {
			t.Fatalf("taken: refusal %v, error %v", ref, err)
		}
		if !res.At.Equal(time.UnixMilli(at)) || !res.Expires.Equal(time.UnixMilli(exp)) {
			t.Errorf("at %v expires %v, want the server's %d and %d ms", res.At, res.Expires, at, exp)
		}
		if !strings.HasPrefix(res.ID, "req#i1#") {
			t.Errorf("reservation ID %q, want <request ID>#<instance>#<sequence>", res.ID)
		}
		if len(res.Limits) != len(ls) || res.Amounts.Tokens != 7 {
			t.Errorf("the reservation keeps %d limits and %d tokens, want %d and 7", len(res.Limits), res.Amounts.Tokens, len(ls))
		}
	})

	t.Run("reserve taken that expires before it starts", func(t *testing.T) {
		s, _ := newStore(t, replyOf(0, exp, at, 4))
		res, ref, err := s.Reserve(context.Background(), req)
		if err == nil || ref != nil || res.ID != "" {
			t.Errorf("expiry %d before start %d: reservation %q, refusal %v, error %v: want an error and nothing admitted", at, exp, res.ID, ref, err)
		}
	})

	t.Run("reserve refused", func(t *testing.T) {
		s, _ := newStore(t, replyOf(1, at, 1, 5, 4_500, 61_000, 1, 1, 1))
		_, ref, err := s.Reserve(context.Background(), req)
		if err != nil || ref == nil {
			t.Fatalf("refused: refusal %v, error %v", ref, err)
		}
		if ref.Limit.Metric != RequestsPerMinute || ref.Remaining != 5 || ref.RetryAfter != 4500*time.Millisecond ||
			ref.Reset != 61*time.Second || !ref.OverLimit {
			t.Errorf("refusal %+v: want limit 1 (requests per minute), 5 remaining, retry 4.5 s, reset 61 s, over", *ref)
		}
	})

	t.Run("reserve not loaded", func(t *testing.T) {
		s, _ := newStore(t, replyOf(2, 1, 2))
		_, _, err := s.Reserve(context.Background(), req)
		if !errors.Is(err, ErrNotLoaded) {
			t.Fatalf("error %v, want ErrNotLoaded", err)
		}
		miss := s.Missing(ls)
		if len(miss) != 1 || miss[0].Metric != RequestsPerDay {
			t.Errorf("missing %v, want the period limit", miss)
		}
	})

	t.Run("reserve before the cut", func(t *testing.T) {
		s, _ := newStore(t, replyOf(5))
		res, ref, err := s.Reserve(context.Background(), req)
		if err == nil || ref != nil || res.ID != "" {
			t.Errorf("status 5: reservation %q, refusal %v, error %v: want an error and nothing admitted", res.ID, ref, err)
		}
	})

	t.Run("install behind the tenant's cut", func(t *testing.T) {
		const cut = 1_795_000_020
		got, err := decodeInstall(replyOf(4, cut, 9), 1)
		if err != nil || !got.stale || got.cut.Unix() != cut || len(got.created) != 0 {
			t.Errorf("install [4, cut, epoch]: %+v, %v: want stale with the cut in force and nothing created", got, err)
		}
		if _, err := decodeInstall(replyOf(4, cut, 9, 0), 1); err == nil {
			t.Error("install [4, cut, epoch, created]: accepted; a stale install creates nothing")
		}
		s, _ := newStore(t, replyOf(4, cut, 9))
		if err := s.Install(context.Background(), a, time.Unix(cut-60, 0), []PeriodLoad{{Period: day, Limits: ls[2:]}}); !errors.Is(err, errCutMoved) {
			t.Errorf("install answered 4: %v, want errCutMoved", err)
		}
	})

	t.Run("settle", func(t *testing.T) {
		held := Reservation{ID: "req#i1#1", Limits: ls[:2], Amounts: Amounts{Tokens: 7}, At: time.UnixMilli(at), Expires: time.UnixMilli(exp)}
		s, _ := newStore(t, replyOf(0, at))
		if err := s.Settle(context.Background(), held, Amounts{Tokens: 3}); err != nil {
			t.Errorf("settle [0]: %v", err)
		}
		s, _ = newStore(t, replyOf(3))
		if err := s.Settle(context.Background(), held, Amounts{Tokens: 3}); !errors.Is(err, ErrNotOutstanding) {
			t.Errorf("settle [3]: %v, want ErrNotOutstanding", err)
		}
		s, _ = newStore(t, replyOf(3))
		if err := s.Release(context.Background(), held); !errors.Is(err, ErrNotOutstanding) {
			t.Errorf("release [3]: %v, want ErrNotOutstanding", err)
		}
		s, _ = newStore(t, replyOf(0, at))
		if err := s.Release(context.Background(), held); err != nil {
			t.Errorf("release [0]: %v", err)
		}
	})

	t.Run("fold, lease held", func(t *testing.T) {
		s, f, _ := newFakeShared(t, newClock(), nil)
		f.setHandle(func(c fakeCall) (Reply, error) {
			if c.script == "foldbegin" {
				return replyOf(6), nil
			}
			return replyOf(0), nil
		})
		done, err := s.Fold(context.Background(), a, []Piece{{From: day.Start, To: day.Start.Add(time.Hour)}}, day.Start.Add(time.Hour))
		if err != nil || !done {
			t.Errorf("a lease held by another: done %v, error %v, want done and no error", done, err)
		}
		if n := len(f.named("foldapply")); n != 0 {
			t.Errorf("%d foldapply calls without the lease", n)
		}
	})

	t.Run("malformed", func(t *testing.T) {
		bad := map[string]Reply{
			"nil":                   {Kind: ReplyNil},
			"an integer":            {Kind: ReplyInt, Int: 0},
			"a string":              {Kind: ReplyString, Str: "OK"},
			"an empty array":        {Kind: ReplyArray},
			"a status that is text": replyOf("done"),
			"an unknown status":     replyOf(99),
			"a negative status":     replyOf(-1),
			"taken, no times":       replyOf(0),
			"taken, one time":       replyOf(0, at),
			"taken, negative time":  replyOf(0, -5, exp),
			"taken, text time":      replyOf(0, "x", exp),
			"taken, nested":         replyOf(0, replyOf(1), exp),
			"refused, too short":    replyOf(1, at, 0),
			"refused, bad index":    replyOf(1, at, 9, 0, 1000, 1000, 0, 0),
			"refused, negative":     replyOf(1, at, 0, -4, 1000, 1000, 0, 0),
			"refused, negative n":   replyOf(1, at, 0, 0, 1000, 1000, 0, -1),
			"refused, n too large":  replyOf(1, at, 0, 0, 1000, 1000, 0, 5, 0),
			"not loaded, bad index": replyOf(2, 1, 77),
			"not loaded, short":     replyOf(2, 3, 0),
		}
		for name, answer := range bad {
			t.Run(name, func(t *testing.T) {
				s, _ := newStore(t, answer)
				res, ref, err := s.Reserve(context.Background(), req)
				if err == nil && ref == nil && (res.ID != "" || !res.At.IsZero()) {
					t.Errorf("a malformed reply was taken as an admission: %+v", res)
				}
				if err == nil && ref != nil && (ref.Remaining < 0 || ref.RetryAfter < 0 || ref.Reset < 0) {
					t.Errorf("a malformed reply gave a negative amount: %+v", *ref)
				}
				if err == nil && ref == nil {
					t.Errorf("a malformed reply (%s) is not an error", name)
				}
			})
		}
		held := Reservation{ID: "req#i1#1", Limits: ls[:2], Amounts: Amounts{Tokens: 7}, At: time.UnixMilli(at), Expires: time.UnixMilli(exp)}
		for name, answer := range map[string]Reply{
			"nil": {Kind: ReplyNil}, "empty": {Kind: ReplyArray}, "unknown": replyOf(42), "text": replyOf("0"),
			"done with no time": replyOf(0), "negative time": replyOf(0, -1),
		} {
			t.Run("settle "+name, func(t *testing.T) {
				s, _ := newStore(t, answer)
				if err := s.Settle(context.Background(), held, Amounts{Tokens: 1}); err == nil {
					t.Errorf("a malformed answer (%s) settled without an error", name)
				}
			})
		}
	})

	t.Run("an error reply of a script", func(t *testing.T) {
		s, f, _ := newFakeShared(t, newClock(), nil)
		f.setHandle(func(fakeCall) (Reply, error) { return Reply{}, fmt.Errorf("PKERR digest") })
		if _, _, err := s.Reserve(context.Background(), req); err == nil {
			t.Error("a script error was swallowed")
		}
		if n := len(f.named("reserve")); n != 1 {
			t.Errorf("a script error was retried: %d calls", n)
		}
	})
}
