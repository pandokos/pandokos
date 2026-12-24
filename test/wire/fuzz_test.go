package wire_test

import (
	"testing"

	"github.com/pandokos/pandokos/test/wire"
	"github.com/pandokos/pandokos/test/wire/families"
)

// FuzzStreamRestorers is T-R189: random chunks of random events through each restorer do not panic, and a
// stream whose events are JSON gives events that are JSON.
func FuzzStreamRestorers(f *testing.F) {
	recs, err := wire.Recordings()
	if err != nil {
		f.Fatal(err)
	}
	for i, r := range recs {
		events := wire.EventsOf(r.Body)
		var seed []byte
		for j, ev := range events {
			if j%(1+len(events)/8) == 0 {
				seed = append(seed, ev...)
			}
		}
		f.Add(uint8(i), seed, uint16(17))
	}
	f.Fuzz(func(t *testing.T, which uint8, body []byte, chunk uint16) {
		protocol := protocols[int(which)%len(protocols)]
		r := restorer(t, protocol, &families.Restorers{Values: values}, which&4 != 0)
		var out []byte
		n := int(chunk%512) + 1
		for at := 0; at < len(body); at += n {
			out = append(out, r.Filter(body[at:min(at+n, len(body))])...)
		}
		out = append(out, r.Flush()...)
		if _, err := wire.ReadStream(protocol, body); err != nil {
			return
		}
		// A last event with no empty line after it is one that was cut.
		if len(body) < 2 || string(body[len(body)-2:]) != "\n\n" {
			return
		}
		if _, err := wire.ReadStream(protocol, out); err != nil {
			t.Fatalf("%s: valid events in, %v", protocol, err)
		}
	})
}
