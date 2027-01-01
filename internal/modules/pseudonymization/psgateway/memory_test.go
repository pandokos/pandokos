package psgateway

import (
	"bytes"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// planted is a result that holds characters of a value: its canonical forms. They are built here, at run time.
func planted() (recognizer.Result, []string) {
	whole := strings.ToUpper("qorvel" + strconv.Itoa(4815))
	word := strings.ToUpper("zanzibar" + strconv.Itoa(162342))
	return recognizer.Result{
		Findings: []recognizer.Finding{
			{Start: 0, End: 4, Kind: "person", Parts: []recognizer.Part{{Start: 0, End: 4, Role: recognizer.Family, Canonical: word}}},
			{Start: 5, End: 9, Kind: "phone", Canonical: whole},
		},
		Verdicts: []recognizer.Verdict{recognizer.VerdictNotAName, recognizer.VerdictName},
	}, []string{whole, word}
}

func baseQuestion() partQuestion {
	return partQuestion{text: "a text of a call", language: "it", country: "IT", kinds: []string{"person", "phone"},
		candidates: []recognizer.Candidate{{Start: 2, End: 6}, {Start: 10, End: 11}}}
}

// T-2750: two questions that differ in anything do not share an answer.
func TestMemory(t *testing.T) {
	now := time.Unix(0, 0)
	m := newMemory(1<<20, time.Hour, func() time.Time { return now })
	a, b := tenant.ID{1}, tenant.ID{2}
	result, _ := planted()
	m.put(a, "digest-1", baseQuestion(), result)
	got, ok := m.get(a, "digest-1", baseQuestion())
	if !ok || !reflect.DeepEqual(got, result) {
		t.Fatalf("not remembered: %v", ok)
	}
	got.Findings[0].Parts[0].Start, got.Verdicts[0] = 99, recognizer.VerdictName
	if again, _ := m.get(a, "digest-1", baseQuestion()); !reflect.DeepEqual(again, result) {
		t.Error("what is returned is the memory itself")
	}
	reordered := baseQuestion()
	reordered.kinds = []string{"phone", "person"}
	if _, ok := m.get(a, "digest-1", reordered); !ok {
		t.Error("the order of the kinds counts")
	}
	if !slices.Equal(reordered.kinds, []string{"phone", "person"}) {
		t.Error("the question was changed")
	}
	if _, ok := m.get(b, "digest-1", baseQuestion()); ok {
		t.Error("another tenant: answered")
	}
	if _, ok := m.get(a, "digest-2", baseQuestion()); ok {
		t.Error("another digest: answered")
	}
	for what, change := range map[string]func(*partQuestion){
		"another language":      func(q *partQuestion) { q.language = "en" },
		"no language":           func(q *partQuestion) { q.language = "" },
		"another country":       func(q *partQuestion) { q.country = "DE" },
		"no country":            func(q *partQuestion) { q.country = "" },
		"language as country":   func(q *partQuestion) { q.language, q.country = "", "it" },
		"one kind less":         func(q *partQuestion) { q.kinds = q.kinds[:1] },
		"one kind more":         func(q *partQuestion) { q.kinds = append(q.kinds, "email") },
		"no kind":               func(q *partQuestion) { q.kinds = nil },
		"two kinds as one":      func(q *partQuestion) { q.kinds = []string{"personphone"} },
		"one candidate less":    func(q *partQuestion) { q.candidates = q.candidates[:1] },
		"a candidate moved":     func(q *partQuestion) { q.candidates[1].Start, q.candidates[1].End = 11, 12 },
		"a longer candidate":    func(q *partQuestion) { q.candidates[0].End = 7 },
		"no candidate":          func(q *partQuestion) { q.candidates = nil },
		"one character more":    func(q *partQuestion) { q.text += "." },
		"one character changed": func(q *partQuestion) { q.text = "A text of a call" },
	} {
		q := baseQuestion()
		change(&q)
		if _, ok := m.get(a, "digest-1", q); ok {
			t.Errorf("%s: answered", what)
		}
	}
	m.put(a, "digest-1", partQuestion{text: "nothing found"}, recognizer.Result{})
	if got, ok := m.get(a, "digest-1", partQuestion{text: "nothing found"}); !ok || !reflect.DeepEqual(got, recognizer.Result{}) {
		t.Error("an answer with no finding is not remembered")
	}
	now = now.Add(time.Hour + time.Second)
	if _, ok := m.get(a, "digest-1", baseQuestion()); ok {
		t.Error("an answer over its age")
	}
	// An answer of another digest empties the memory.
	m.put(a, "digest-1", baseQuestion(), result)
	m.put(a, "digest-2", partQuestion{text: "another"}, recognizer.Result{})
	if m.digest() != "digest-2" || len(m.entries) != 1 {
		t.Errorf("%d entries after another digest", len(m.entries))
	}
	m.use("")
	if len(m.entries) != 1 {
		t.Error("no digest says nothing")
	}
	m.use("digest-3")
	if m.used != 0 || len(m.entries) != 0 {
		t.Error("not emptied")
	}
}

// T-2750: the canonical forms are characters of values; the memory holds none of them in clear, and an entry opens
// for its own question alone.
func TestMemoryHoldsNoCharacter(t *testing.T) {
	m := newMemory(1<<20, time.Hour, time.Now)
	id := tenant.ID{1}
	result, values := planted()
	other := baseQuestion()
	other.text = "another text of a call"
	m.put(id, "d", baseQuestion(), result)
	m.put(id, "d", other, result)
	if len(m.entries) != 2 {
		t.Fatalf("%d entries", len(m.entries))
	}
	var held []*remembered
	for e := m.order.Front(); e != nil; e = e.Next() {
		r := e.Value.(*remembered)
		held = append(held, r)
		for _, v := range values {
			if bytes.Contains(r.sealed, []byte(v)) || bytes.Contains(r.key[:], []byte(v)) {
				t.Error("a canonical form is in the bytes held")
			}
		}
		if bytes.Contains(r.sealed, []byte("person")) {
			t.Error("the result is held in clear")
		}
	}
	if n := reflect.TypeFor[remembered]().NumField(); n != 3 {
		t.Errorf("an entry has %d fields: the key, the time and the sealed result alone", n)
	}
	if bytes.Equal(held[0].sealed, held[1].sealed) {
		t.Error("one result sealed twice gives the same bytes")
	}
	held[0].sealed, held[1].sealed = held[1].sealed, held[0].sealed
	for _, q := range []partQuestion{baseQuestion(), other} {
		if _, ok := m.get(id, "d", q); ok {
			t.Error("the entry of one question opens for another")
		}
	}
}

// T-2750: the bound of the memory, as before.
func TestMemoryIsBounded(t *testing.T) {
	const limit = 10 * entryBytes
	m := newMemory(limit, time.Hour, time.Now)
	question := func(i int) partQuestion { return partQuestion{text: strconv.Itoa(i)} }
	result := func(n int) recognizer.Result {
		return recognizer.Result{Findings: make([]recognizer.Finding, n)}
	}
	for i := range 1000 {
		m.put(tenant.ID{1}, "d", question(i), result(i%4))
		if i > 0 {
			m.get(tenant.ID{1}, "d", question(0)) // used, so it stays
		}
		sum := 0
		for e := m.order.Front(); e != nil; e = e.Next() {
			sum += e.Value.(*remembered).size()
		}
		if m.used > limit || m.used != sum || len(m.entries) != m.order.Len() || len(m.entries) == 0 {
			t.Fatalf("%d bytes held, %d counted, %d entries", sum, m.used, len(m.entries))
		}
	}
	if _, ok := m.get(tenant.ID{1}, "d", question(0)); !ok {
		t.Error("what is used went first")
	}
	m.put(tenant.ID{1}, "d", question(-1), result(limit))
	if _, ok := m.get(tenant.ID{1}, "d", question(-1)); ok || m.used > limit || len(m.entries) == 0 {
		t.Error("an answer larger than the memory")
	}
	m.put(tenant.ID{1}, "d", question(0), result(0)) // the same question again
	if len(m.entries) != m.order.Len() || m.used > limit {
		t.Error("a question put twice is held twice")
	}
}

func TestMemoryRace(t *testing.T) {
	m := newMemory(20*(entryBytes+100), time.Millisecond*50, time.Now)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for n := range 500 {
				d, q := "d"+strconv.Itoa(n%97/50), partQuestion{text: strconv.Itoa(n % 30)}
				m.put(tenant.ID{byte(i)}, d, q, recognizer.Result{Findings: []recognizer.Finding{{Start: i, End: i + 1}}})
				if r, ok := m.get(tenant.ID{byte(i)}, d, q); ok && r.Findings[0].Start != i {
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
