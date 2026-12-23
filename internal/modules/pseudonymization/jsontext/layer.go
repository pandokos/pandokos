package jsontext

import (
	"sort"
	"strings"
)

// layer is a decoded text and, for runs of its bytes, the part of the source they came from.
type layer struct {
	s    string
	runs []run
}

// run is n bytes of a layer from at. With escape 0 they are the n bytes of the source from src, one for one;
// otherwise they are what the escape bytes of the source from src stand for, taken together.
type run struct{ at, n, src, escape int }

func sourceLayer(s string) layer {
	return layer{s: s, runs: []run{{n: len(s), src: 0}}}
}

// find is the run of the byte i.
func (l layer) find(i int) int {
	return sort.Search(len(l.runs), func(j int) bool { return l.runs[j].at+l.runs[j].n > i })
}

// start is where in the source the byte i starts.
func (l layer) start(i int) int {
	r := l.runs[l.find(i)]
	if r.escape == 0 {
		return r.src + i - r.at
	}
	return r.src
}

// end is where in the source the byte i ends.
func (l layer) end(i int) int {
	r := l.runs[l.find(i)]
	if r.escape == 0 {
		return r.src + i - r.at + 1
	}
	return r.src + r.escape
}

// builder writes a layer.
type builder struct {
	s    strings.Builder
	runs []run
}

func (b *builder) len() int { return b.s.Len() }

func (b *builder) layer() layer { return layer{s: b.s.String(), runs: b.runs} }

// copy adds the bytes of in from from to to, each keeping its place in the source.
func (b *builder) copy(in layer, from, to int) {
	if from >= to {
		return
	}
	for i := in.find(from); from < to; i++ {
		r := in.runs[i]
		end := min(to, r.at+r.n)
		next := run{at: b.len(), n: end - from, src: r.src, escape: r.escape}
		if r.escape == 0 {
			next.src += from - r.at
		}
		b.add(next)
		b.s.WriteString(in.s[from:end])
		from = end
	}
}

// decoded adds what the bytes of the source from src to end stand for.
func (b *builder) decoded(s string, src, end int) {
	b.add(run{at: b.len(), n: len(s), src: src, escape: end - src})
	b.s.WriteString(s)
}

func (b *builder) add(r run) {
	if n := len(b.runs); n > 0 && r.escape == 0 {
		if last := &b.runs[n-1]; last.escape == 0 && last.src+last.n == r.src {
			last.n += r.n
			return
		}
	}
	b.runs = append(b.runs, r)
}
