package psgateway

import (
	"container/list"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// entryBytes and spanBytes are what an answer counts for in the bound of the memory: the key, the places of the
// map and of the list and the entry itself; and one span.
const (
	entryBytes = 200
	spanBytes  = 32
)

// The kinds of the recognizer, and the numbers an entry holds them as.
const (
	kindPerson uint8 = iota
	kindAddress
	kindOther
)

var spanKinds = map[uint8]recognizer.Kind{
	kindPerson: recognizer.Person, kindAddress: recognizer.Address, kindOther: recognizer.Other,
}

// memoryKey is a keyed hash of the tenant, the model of the recognizer and a text.
type memoryKey [sha256.Size]byte

type rememberedSpan struct {
	start, end int
	score      float64
	kind       uint8
}

type remembered struct {
	key   memoryKey
	at    time.Time // when the recognizer answered
	spans []rememberedSpan
}

// recognizedMemory keeps the answers of the recognizer by text: places, kinds and scores, never a character. It
// holds answers of one model, is bounded in bytes, the least used going first, and forgets an answer over its age.
// Nothing of a policy is in a key: what the recognizer finds does not depend on it.
type recognizedMemory struct {
	secret []byte // the key of the hashes, drawn at start
	limit  int
	age    time.Duration
	now    func() time.Time

	mu      sync.Mutex
	model   string // the digest of the model of the answers that are held
	used    int
	entries map[memoryKey]*list.Element // of *remembered
	order   *list.List                  // the last used first
}

func newMemory(limit int, age time.Duration, now func() time.Time) *recognizedMemory {
	secret := make([]byte, sha256.Size)
	_, _ = rand.Read(secret) // it never fails
	return &recognizedMemory{secret: secret, limit: limit, age: age, now: now,
		entries: map[memoryKey]*list.Element{}, order: list.New()}
}

// key makes a new hash each time: one that is used again would keep bytes of the last text.
func (m *recognizedMemory) key(id tenant.ID, model, text string) (k memoryKey) {
	h := hmac.New(sha256.New, m.secret)
	_, _ = h.Write(id[:])
	_, _ = h.Write(binary.BigEndian.AppendUint64(nil, uint64(len(model))))
	_, _ = io.WriteString(h, model)
	_, _ = io.WriteString(h, text)
	h.Sum(k[:0])
	return k
}

// digest is that of the model of the answers that are held.
func (m *recognizedMemory) digest() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.model
}

// use empties the memory when the recognizer has another model now. An empty digest says nothing.
func (m *recognizedMemory) use(model string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if model != "" {
		m.turn(model)
	}
}

// turn is use with the lock held.
func (m *recognizedMemory) turn(model string) {
	if model == m.model {
		return
	}
	m.model, m.used = model, 0
	clear(m.entries)
	m.order.Init()
}

func (m *recognizedMemory) get(id tenant.ID, model, text string) ([]recognizer.Span, bool) {
	k := m.key(id, model, text)
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[k]
	if !ok {
		return nil, false
	}
	r := e.Value.(*remembered)
	if m.now().Sub(r.at) > m.age {
		m.drop(e)
		return nil, false
	}
	m.order.MoveToFront(e)
	var spans []recognizer.Span // nil for none, as the client gives it
	for _, s := range r.spans {
		spans = append(spans, recognizer.Span{Start: s.start, End: s.end, Kind: spanKinds[s.kind], Score: s.score})
	}
	return spans, true
}

func (m *recognizedMemory) put(id tenant.ID, model, text string, spans []recognizer.Span) {
	r := &remembered{key: m.key(id, model, text), at: m.now(), spans: make([]rememberedSpan, len(spans))}
	for i, s := range spans {
		x := rememberedSpan{start: s.Start, end: s.End, score: s.Score, kind: kindOther}
		for n, k := range spanKinds {
			if s.Kind == k {
				x.kind = n
			}
		}
		r.spans[i] = x
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.turn(model)
	if e, ok := m.entries[r.key]; ok {
		m.drop(e)
	}
	if r.size() > m.limit {
		return
	}
	m.entries[r.key] = m.order.PushFront(r)
	for m.used += r.size(); m.used > m.limit; {
		m.drop(m.order.Back())
	}
}

func (r *remembered) size() int { return entryBytes + spanBytes*len(r.spans) }

func (m *recognizedMemory) drop(e *list.Element) {
	r := m.order.Remove(e).(*remembered)
	delete(m.entries, r.key)
	m.used -= r.size()
}
