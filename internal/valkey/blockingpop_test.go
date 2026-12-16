package valkey

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestBlockingPop: the value is the second element of the reply and the list it came from the first, a nil reply
// is "nothing within the wait", the keys in their order and the wait in seconds reach the server, and a refusal is
// a classified error.
func TestBlockingPop(t *testing.T) {
	var answer string
	f := newFake(t, nil, func(cmd []string) string {
		if strings.EqualFold(cmd[0], "BLPOP") {
			return answer
		}
		return pong(cmd)
	})
	c, err := New(Options{Addresses: []string{f.addr()}, Timeout: 2 * time.Second, ConnectTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()

	answer = "*2\r\n$4\r\nP:lq\r\n$5\r\nhello\r\n"
	k, v, ok, err := c.BlockingPop(ctx, time.Second, "P:lq")
	if err != nil || !ok || v != "hello" || k != "P:lq" {
		t.Fatalf("got %q %q %v %v", k, v, ok, err)
	}
	got := f.saw("BLPOP")
	if len(got) != 1 || got[0][1] != "P:lq" || got[0][2] != "1" {
		t.Fatalf("sent %v", got)
	}

	answer = "*2\r\n$4\r\nP:lo\r\n$5\r\nworld\r\n"
	if k, v, ok, err = c.BlockingPop(ctx, time.Second, "P:lq", "P:lo"); err != nil || !ok || v != "world" || k != "P:lo" {
		t.Fatalf("two lists: got %q %q %v %v", k, v, ok, err)
	}
	if got = f.saw("BLPOP"); len(got) != 2 || len(got[1]) != 4 || got[1][1] != "P:lq" || got[1][2] != "P:lo" || got[1][3] != "1" {
		t.Fatalf("two lists: sent %v", got)
	}

	answer = "_\r\n"
	if k, v, ok, err = c.BlockingPop(ctx, time.Second, "P:lq"); err != nil || ok || v != "" || k != "" {
		t.Fatalf("empty: %q %q %v %v", k, v, ok, err)
	}

	answer = "-NOPERM no\r\n"
	if _, _, _, err = c.BlockingPop(ctx, time.Second, "P:lq"); err == nil || Class(err) != ClassAuth {
		t.Fatalf("refusal: %v", err)
	}
}
