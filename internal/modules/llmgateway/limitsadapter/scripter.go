// Package limitsadapter adapts the counter store client of internal/valkey to the interface
// internal/modules/llmgateway/limits declares for it. It is a package of its own so that internal/valkey, which the
// tests of internal/modules/llmgateway/limits use through test/valkeytest, does not import internal/modules/llmgateway/limits.
package limitsadapter

import (
	"context"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/valkey"
)

// Scripter adapts a Client to the interface internal/modules/llmgateway/limits declares for the counter store, which cannot
// name this package's types: scripts are made once per name and kept, and replies are converted.
func Scripter(c *valkey.Client) limits.Scripter { return &scripter{c: c} }

type scripter struct {
	c       *valkey.Client
	scripts sync.Map // name -> *Script
}

func (s *scripter) script(ls limits.Script) *valkey.Script {
	if v, ok := s.scripts.Load(ls.Name); ok {
		return v.(*valkey.Script)
	}
	v, _ := s.scripts.LoadOrStore(ls.Name, valkey.NewScript(ls.Name, ls.Body))
	return v.(*valkey.Script)
}

func (s *scripter) Run(ctx context.Context, ls limits.Script, keys, args []string) (limits.Reply, error) {
	r, err := s.c.Run(ctx, s.script(ls), keys, args)
	return convert(r), err
}

func (s *scripter) Do(ctx context.Context, cmd ...string) (limits.Reply, error) {
	r, err := s.c.Do(ctx, cmd...)
	return convert(r), err
}

// BlockingPop makes the adapter a limits.BlockingPopper: the worker's load server waits on the queue with it.
func (s *scripter) BlockingPop(ctx context.Context, wait time.Duration, keys ...string) (key, value string, ok bool, err error) {
	return s.c.BlockingPop(ctx, wait, keys...)
}

var _ limits.BlockingPopper = (*scripter)(nil)

func convert(r valkey.Reply) limits.Reply {
	out := limits.Reply{Int: r.Int, Str: r.Str}
	switch r.Kind {
	case valkey.KindInt:
		out.Kind = limits.ReplyInt
	case valkey.KindString:
		out.Kind = limits.ReplyString
	case valkey.KindArray:
		out.Kind = limits.ReplyArray
		out.Array = make([]limits.Reply, len(r.Array))
		for i := range r.Array {
			out.Array[i] = convert(r.Array[i])
		}
	}
	return out
}
