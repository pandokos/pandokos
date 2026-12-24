package psgateway

import (
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

func TestMemory(t *testing.T) {
	now := time.Unix(0, 0)
	m := newMemory(1<<20, time.Hour, func() time.Time { return now })
	a, b := tenant.ID{1}, tenant.ID{2}
	spans := []recognizer.Span{{Start: 1, End: 4, Kind: recognizer.Person, Score: .9}, {Start: 5, End: 9, Kind: recognizer.Address, Score: .15},
		{Start: 10, End: 11, Kind: recognizer.Other}}
	m.put(a, "model-1", "a text", spans)
	got, ok := m.get(a, "model-1", "a text")
	if !ok || !slices.Equal(got, spans) {
		t.Fatalf("%v %v", got, ok)
	}
	got[0].Start = 99
	if again, _ := m.get(a, "model-1", "a text"); again[0].Start != 1 {
		t.Error("what is returned is the memory itself")
	}
	for what, ok := range map[string]bool{
		"another tenant": second(m.get(b, "model-1", "a text")),
		"another text":   second(m.get(a, "model-1", "a text ")),
		"another model":  second(m.get(a, "model-2", "a text")),
	} {
		if ok {
			t.Errorf("%s: answered", what)
		}
	}
	m.put(a, "model-1", "nothing found", nil)
	if got, ok := m.get(a, "model-1", "nothing found"); !ok || len(got) != 0 {
		t.Error("an answer with no span is not remembered")
	}
	now = now.Add(time.Hour + time.Second)
	if _, ok := m.get(a, "model-1", "a text"); ok {
		t.Error("an answer over its age")
	}
	// An answer of another model empties the memory.
	m.put(a, "model-1", "a text", spans)
	m.put(a, "model-2", "another", nil)
	if m.digest() != "model-2" || m.used != entryBytes {
		t.Errorf("%d bytes after another model", m.used)
	}
	m.use("model-3")
	if m.used != 0 || len(m.entries) != 0 {
		t.Error("not emptied")
	}
}

func second(_ []recognizer.Span, ok bool) bool { return ok }

func TestMemoryIsBounded(t *testing.T) {
	const limit = 10 * entryBytes
	m := newMemory(limit, time.Hour, time.Now)
	for i := range 1000 {
		m.put(tenant.ID{1}, "d", strconv.Itoa(i), make([]recognizer.Span, i%4))
		if i > 0 {
			m.get(tenant.ID{1}, "d", "0") // used, so it stays
		}
		if m.used > limit || len(m.entries) != m.order.Len() {
			t.Fatalf("%d bytes held", m.used)
		}
	}
	if _, ok := m.get(tenant.ID{1}, "d", "0"); !ok {
		t.Error("what is used went first")
	}
	m.put(tenant.ID{1}, "d", "large", make([]recognizer.Span, limit))
	if _, ok := m.get(tenant.ID{1}, "d", "large"); ok || m.used > limit || len(m.entries) == 0 {
		t.Error("an answer larger than the memory")
	}
	m.put(tenant.ID{1}, "d", "0", nil) // the same text again
	if len(m.entries) != m.order.Len() || m.used > limit {
		t.Error("a text put twice is held twice")
	}
}

func TestMemoryRace(t *testing.T) {
	m := newMemory(20*entryBytes, time.Millisecond, time.Now)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for n := range 500 {
				d, text := "d"+strconv.Itoa(n%97/50), strconv.Itoa(n%30)
				m.put(tenant.ID{byte(i)}, d, text, []recognizer.Span{{Start: i, End: i + 1}})
				if s, ok := m.get(tenant.ID{byte(i)}, d, text); ok && s[0].Start != i {
					t.Error("the answer of another tenant")
					return
				}
				if n%101 == 0 {
					m.use("d0")
				}
			}
		})
	}
	wg.Wait()
}
