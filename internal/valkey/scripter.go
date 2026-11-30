package valkey

import (
	"context"
	"sync"

	"github.com/pandokos/pandokos/internal/limits"
)

// Scripter adapts a Client to the interface internal/limits declares for the counter store, which cannot
// name this package's types: scripts are made once per name and kept, and replies are converted.
func Scripter(c *Client) limits.Scripter { return &scripter{c: c} }

type scripter struct {
	c       *Client
	scripts sync.Map // name -> *Script
}

func (s *scripter) script(ls limits.Script) *Script {
	if v, ok := s.scripts.Load(ls.Name); ok {
		return v.(*Script)
	}
	v, _ := s.scripts.LoadOrStore(ls.Name, NewScript(ls.Name, ls.Body))
	return v.(*Script)
}

func (s *scripter) Run(ctx context.Context, ls limits.Script, keys, args []string) (limits.Reply, error) {
	r, err := s.c.Run(ctx, s.script(ls), keys, args)
	return convert(r), err
}

func (s *scripter) Do(ctx context.Context, cmd ...string) (limits.Reply, error) {
	r, err := s.c.Do(ctx, cmd...)
	return convert(r), err
}

func convert(r Reply) limits.Reply {
	out := limits.Reply{Int: r.Int, Str: r.Str}
	switch r.Kind {
	case KindInt:
		out.Kind = limits.ReplyInt
	case KindString:
		out.Kind = limits.ReplyString
	case KindArray:
		out.Kind = limits.ReplyArray
		out.Array = make([]limits.Reply, len(r.Array))
		for i := range r.Array {
			out.Array[i] = convert(r.Array[i])
		}
	}
	return out
}
