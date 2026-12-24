package detect_test

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
)

// costly is a policy whose one expression says it has this many instructions.
func costly(instructions int) *policy.Compiled {
	r := policy.Baseline()
	r.Patterns = []policy.Expression{{Label: "ticket", Re: regexp.MustCompile(`TK-[0-9]+`)}}
	r.Instructions = instructions
	return r
}

func TestScanEachBoundsEachText(t *testing.T) {
	p := &detect.Pipeline{Lists: names.Load()}
	r := costly(400) // 90,000 characters in all for Scan
	text := strings.Repeat("a ", 30000) + "TK-12"
	vs := views(t, text, text)
	if _, err := p.Scan(vs, r); !errors.Is(err, detect.ErrTooMuch) {
		t.Fatalf("Scan: %v", err)
	}
	got, err := p.ScanEach(context.Background(), vs, r)
	if err != nil {
		t.Fatalf("two texts, each under the bound: %v", err)
	}
	one, err := p.Scan(vs[:1], r)
	if err != nil {
		t.Fatal(err)
	}
	both, _, _ := p.Find(vs, detect.Spans{}, got, holding().state.Known(), near)
	alone, _, _ := p.Find(vs[:1], detect.Spans{}, one, holding().state.Known(), near)
	if len(alone[0]) != 1 || !reflect.DeepEqual(both[0], alone[0]) || !reflect.DeepEqual(both[1], alone[0]) {
		t.Errorf("found %d and %d, alone %d", len(both[0]), len(both[1]), len(alone[0]))
	}
	long := views(t, "short", strings.Repeat("a ", 50000))
	if _, err := p.ScanEach(context.Background(), long, r); !errors.Is(err, detect.ErrTooMuch) {
		t.Errorf("one text over the bound: %v", err)
	}
}

// endsAfter is a context that ends after it was read a number of times.
type endsAfter struct {
	context.Context
	left int
}

func (c *endsAfter) Err() error {
	if c.left--; c.left < 0 {
		return context.DeadlineExceeded
	}
	return nil
}

func TestScanEachEndsWithTheContext(t *testing.T) {
	p := &detect.Pipeline{Lists: names.Load()}
	c := &endsAfter{Context: context.Background(), left: 2}
	_, err := p.ScanEach(c, views(t, "uno", "due", "tre", "quattro"), costly(400))
	if !errors.Is(err, context.DeadlineExceeded) || c.left != -1 {
		t.Errorf("%v after %d more readings of the context", err, -c.left)
	}
}
