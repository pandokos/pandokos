package jsontext

import (
	"slices"
	"sort"
	"strings"
)

// layer is a decoded text and where in the source its bytes came from. Only what was decoded is recorded: every
// other byte follows the one before it in the source, one for one, and base is where the first one is.
type layer struct {
	s    string
	base int
	runs []run
}

// run is n bytes of a layer from at, decoded from the source from src: each size bytes of them stand for the next
// escape bytes of the source. Escapes of one shape that follow each other are one run.
type run struct {
	at, n, src int
	escape     uint32
	size       uint8
}

// after is the place in the source that follows what the run came from.
func (r run) after() int { return r.src + r.n/int(r.size)*int(r.escape) }

// runFrom is the first run that ends after the byte i.
func (l layer) runFrom(i int) int {
	return sort.Search(len(l.runs), func(j int) bool { return l.runs[j].at+l.runs[j].n > i })
}

// start is where in the source the byte i starts.
func (l layer) start(i int) int {
	j := l.runFrom(i)
	if j < len(l.runs) && i >= l.runs[j].at {
		r := l.runs[j]
		return r.src + (i-r.at)/int(r.size)*int(r.escape)
	}
	if j == 0 {
		return l.base + i
	}
	r := l.runs[j-1]
	return r.after() + i - r.at - r.n
}

// end is where in the source the byte i ends.
func (l layer) end(i int) int {
	if j := l.runFrom(i); j < len(l.runs) && i >= l.runs[j].at {
		return l.start(i) + int(l.runs[j].escape)
	}
	return l.start(i) + 1
}

// sub is the part of the layer from from to to, sharing its text. It does not cut in through what one escape
// stands for.
func (l layer) sub(from, to int) layer {
	if from == 0 && to == len(l.s) {
		return l
	}
	out := layer{s: l.s[from:to]}
	if from == to {
		return out
	}
	out.base = l.start(from)
	if within := l.within(from, to); len(within) > 0 {
		out.runs = make([]run, len(within))
		for i, r := range within {
			out.runs[i] = r.cut(from, to)
			out.runs[i].at -= from
		}
	}
	return out
}

// within are the runs that hold bytes between from and to, the first and the last perhaps only in part.
func (l layer) within(from, to int) []run {
	first, last := l.runFrom(from), l.runFrom(to)
	if last < len(l.runs) && l.runs[last].at < to {
		last++
	}
	return l.runs[first:last]
}

// cut is the part of the run between from and to.
func (r run) cut(from, to int) run {
	low, high := max(from, r.at), min(to, r.at+r.n)
	r.src += (low - r.at) / int(r.size) * int(r.escape)
	r.at, r.n = low, high-low
	return r
}

// builder writes a layer. When counting it writes no text and only counts the runs the layer will have.
type builder struct {
	s        strings.Builder
	n        int
	base     int
	runs     []run
	counting bool
	count    int
	last     run
}

func (b *builder) len() int { return b.n }

func (b *builder) write(s string) {
	b.n += len(s)
	if !b.counting {
		b.s.WriteString(s)
	}
}

func (b *builder) layer() layer { return layer{s: b.s.String(), base: b.base, runs: b.runs} }

// copy adds the bytes of in from from to to, each keeping its place in the source. It does not cut in through
// what one escape stands for.
func (b *builder) copy(in layer, from, to int) {
	if from >= to {
		return
	}
	if b.len() == 0 {
		b.base = in.start(from)
	}
	at := b.len() - from
	within := in.within(from, to)
	if !b.counting {
		b.runs = slices.Grow(b.runs, len(within))
	}
	for _, r := range within {
		r = r.cut(from, to)
		r.at += at
		b.add(r)
	}
	b.write(in.s[from:to])
}

// add records a run, as part of the one before it when it goes on from there.
func (b *builder) add(r run) {
	last := &b.last
	if b.counting {
		if b.count == 0 || !last.takes(r) {
			b.count++
			b.last = r
			return
		}
	} else if n := len(b.runs); n == 0 || !b.runs[n-1].takes(r) {
		b.runs = append(b.runs, r)
		return
	} else {
		last = &b.runs[n-1]
	}
	last.n += r.n
}

// takes says whether next goes on where r ends.
func (r run) takes(next run) bool {
	return r.at+r.n == next.at && r.after() == next.src && r.escape == next.escape && r.size == next.size
}
