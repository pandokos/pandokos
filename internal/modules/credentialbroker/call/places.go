package call

import (
	"sync"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// places are the calls that may be in flight in this instance: a number for all tenants and a share for each, so
// that the slow calls of one tenant leave places to the others. Nothing waits for a place.
type places struct {
	max, share int

	mu    sync.Mutex
	taken int
	by    map[tenant.ID]int // tenants with a call in flight only
}

// place is what asking for one gave.
type place int

const (
	placeTaken   place = iota
	instanceFull       // every place is taken
	shareFull          // the tenant holds its share
)

// newPlaces makes the share of a tenant the whole when it is larger.
func newPlaces(total, share int) *places {
	return &places{max: total, share: min(share, total), by: map[tenant.ID]int{}}
}

// take takes a place for a call of the tenant, or says at once why there is none.
func (p *places) take(tid tenant.ID) place {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.taken >= p.max:
		return instanceFull
	case p.by[tid] >= p.share:
		return shareFull
	}
	p.taken++
	p.by[tid]++
	return placeTaken
}

// giveBack returns a place that take gave to the tenant.
func (p *places) giveBack(tid tenant.ID) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.taken--
	if p.by[tid]--; p.by[tid] == 0 {
		delete(p.by, tid)
	}
}
