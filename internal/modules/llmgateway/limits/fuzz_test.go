package limits

import (
	"bytes"
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"
)

// fuzzReply builds a reply from the bytes the fuzzer produces: an array of integers and strings of any
// size, nested one level, as a hostile or broken server could send.
func fuzzReply(data []byte) Reply {
	r := Reply{Kind: ReplyArray}
	i := 0
	for i < len(data) {
		switch data[i] % 4 {
		case 0:
			var n int64
			for j := 1; j < 9 && i+j < len(data); j++ {
				n = n<<8 | int64(data[i+j])
			}
			if data[i]&0x10 != 0 {
				n = -n
			}
			r.Array = append(r.Array, Reply{Kind: ReplyInt, Int: n})
			i += 9
		case 1:
			end := min(len(data), i+1+int(data[i]>>2)%12)
			r.Array = append(r.Array, Reply{Kind: ReplyString, Str: string(data[i+1 : end])})
			i = end + 1
		case 2:
			r.Array = append(r.Array, Reply{Kind: ReplyArray, Array: []Reply{{Kind: ReplyInt, Int: int64(data[i])}}})
			i++
		default:
			r.Array = append(r.Array, Reply{Kind: ReplyNil})
			i++
		}
	}
	if len(data) > 0 && data[0]&0x80 != 0 {
		return Reply{Kind: ReplyKind(data[0] % 5), Int: int64(data[0]), Str: string(data)}
	}
	return r
}

// FuzzDecodeStoreReply is T-1151: the decoders take bytes that came over the network. They never panic
// and never return a negative amount or an index out of range, whatever the reply says.
func FuzzDecodeStoreReply(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0, 0, 0, 0, 0, 0, 0, 0, 0})
	f.Add([]byte{0x10, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff})
	f.Add([]byte("\x01hello\x02\x03"))
	f.Add([]byte{0x80, 1, 2, 3})
	day := Period{Start: time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)}
	ls := []Limit{lim(tid(1), SubjectTenant, "", ConcurrentRequests, 3), lim(tid(1), SubjectTenant, "", RequestsPerMinute, 30),
		perLimit(tid(1), SubjectTenant, "", RequestsPerDay, 100, day)}
	req := periodReq("r", day.Start.Add(time.Hour), time.Minute, 7, pricing.Cost{}, ls...)
	held := Reservation{ID: "r#i1#1", Limits: ls[:2], Amounts: Amounts{Tokens: 7}, At: time.Now(), Expires: time.Now().Add(time.Minute)}
	f.Fuzz(func(t *testing.T, data []byte) {
		fs := &fakeScripter{}
		l, _ := newLogger()
		s, err := NewShared(SharedOptions{Conn: fs, Prefix: "pk:1", Instance: "i1", Logger: l, Horizon: testHorizon, Timeout: time.Second})
		if err != nil {
			t.Fatalf("NewShared: %v", err)
		}
		reply := fuzzReply(data)
		fs.setHandle(func(fakeCall) (Reply, error) { return reply, nil })
		ctx := context.Background()
		res, ref, err := s.Reserve(ctx, req)
		if err == nil && ref != nil {
			if ref.Remaining < 0 || ref.RetryAfter < 0 || ref.Reset < 0 {
				t.Fatalf("a refusal with a negative amount: %+v", *ref)
			}
			found := false
			for _, l := range ls {
				if l.Metric == ref.Limit.Metric {
					found = true
				}
			}
			if !found {
				t.Fatalf("a refusal names a limit outside the request: %+v", ref.Limit)
			}
		}
		if err == nil && ref == nil && res.Expires.Before(res.At) {
			t.Fatalf("a reservation that expires before it starts: %+v", res)
		}
		_ = s.Settle(ctx, held, Amounts{Tokens: 1})
		_ = s.Release(ctx, held)
		_, _, _ = s.Counted(ctx, ls[2])
		_ = s.Missing(ls)
	})
}

// FuzzDecodeLoadRequest is T-1231: the load request is read from the counter store, which anyone who can write
// to it can fill. The decoder never panics, and what decodes encodes back to the same request.
func FuzzDecodeLoadRequest(f *testing.F) {
	valid, err := encodeLoadRequest(validLoadRequest(2))
	if err != nil {
		valid = nil // the stub: the check below fails the test
	}
	f.Add(valid)
	f.Add([]byte(`{"v":1,"t":"` + tid(1).String() + `","d":1,"c":[{"k":"t||||rd||5","e":6}]}`))
	f.Add([]byte(`{"v":1,"t":"` + tid(1).String() + `","d":1,"c":[{"k":"?t|%7C|||td||5","e":6}]}`))
	f.Add([]byte(`{"v":2}`))
	f.Add([]byte(`{"v":1,"t":"x","d":1,"c":[]}`))
	f.Add([]byte(`{"v":1,"t":"` + tid(1).String() + `","d":1,"c":[{"k":"t||||td||5","e":6}],"x":1}`))
	f.Add([]byte(`null`))
	f.Add([]byte(``))
	f.Fuzz(func(t *testing.T, data []byte) {
		req, err := decodeLoadRequest(data)
		if bytes.Equal(data, valid) && err != nil {
			t.Fatalf("a request the encoder wrote does not decode: %v", err)
		}
		if err != nil {
			return
		}
		if len(req.Counters) > maxLoadRequestCounters || len(data) > maxLoadRequestBytes {
			t.Fatalf("a request past the caps decoded: %d counters, %d bytes", len(req.Counters), len(data))
		}
		enc, err := encodeLoadRequest(req)
		if err != nil {
			t.Fatalf("a request that decoded does not encode: %v", err)
		}
		again, err := decodeLoadRequest(enc)
		if err != nil || !reflect.DeepEqual(again, req) {
			t.Fatalf("what decodes does not encode back to the same request: %+v, %v", again, err)
		}
	})
}
