package call

import "sync"

// places are what may be in flight in this instance, the calls of tenants or the returns of organizations: a number
// for all of them and a share for each, so that the slow ones of one leave places to the others. Nothing waits for a
// place.
type places[K comparable] struct {
	max, share int

	mu    sync.Mutex
	taken int
	by    map[K]int // those with something in flight only
}

// place is what asking for one gave.
type place int

const (
	placeTaken   place = iota
	instanceFull       // every place is taken
	shareFull          // the one that asks holds its share
)

// newPlaces makes the share of one the whole when it is larger.
func newPlaces[K comparable](total, share int) *places[K] {
	return &places[K]{max: total, share: min(share, total), by: map[K]int{}}
}

// take takes a place for one, or says at once why there is none.
func (p *places[K]) take(of K) place {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.taken >= p.max:
		return instanceFull
	case p.by[of] >= p.share:
		return shareFull
	}
	p.taken++
	p.by[of]++
	return placeTaken
}

// giveBack returns a place that take gave.
func (p *places[K]) giveBack(of K) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.taken--
	if p.by[of]--; p.by[of] == 0 {
		delete(p.by, of)
	}
}
