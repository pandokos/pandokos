package valkey

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestBlockingPop: the value is the second element of the reply, a nil reply is "nothing within the wait",
// the key and the wait in seconds reach the server, and a refusal is a classified error.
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
	v, ok, err := c.BlockingPop(ctx, "P:lq", time.Second)
	if err != nil || !ok || v != "hello" {
		t.Fatalf("got %q %v %v", v, ok, err)
	}
	got := f.saw("BLPOP")
	if len(got) != 1 || got[0][1] != "P:lq" || got[0][2] != "1" {
		t.Fatalf("sent %v", got)
	}

	answer = "_\r\n"
	if v, ok, err = c.BlockingPop(ctx, "P:lq", time.Second); err != nil || ok || v != "" {
		t.Fatalf("empty: %q %v %v", v, ok, err)
	}

	answer = "-NOPERM no\r\n"
	if _, _, err = c.BlockingPop(ctx, "P:lq", time.Second); err == nil || Class(err) != ClassAuth {
		t.Fatalf("refusal: %v", err)
	}
}
