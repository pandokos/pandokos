package psgateway

import (
	"container/list"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// entryBytes is what an answer counts for in the bound of the memory besides its sealed bytes: the key, the places
// of the map and of the list and the entry itself.
const entryBytes = 200

// partQuestion is what is asked about one part of a text.
type partQuestion struct {
	text              string
	language, country string
	kinds             []string               // in any order
	candidates        []recognizer.Candidate // offsets of text
}

// memoryKey is a keyed hash of the tenant, the digest of the recognizer and a question.
type memoryKey [sha256.Size]byte

type remembered struct {
	key    memoryKey
	at     time.Time // when the recognizer answered
	sealed []byte    // the result, sealed under a key that only the question gives
}

// recognizedMemory keeps the answers of the recognizer by question. An answer can hold canonical forms, which are
// characters of personal values: it is held sealed, so that who reads the memory without the text opens nothing. It
// holds answers of one digest, is bounded in
// bytes, the least used going first, and forgets an answer over its age.
type recognizedMemory struct {
	secret []byte // the key of the hashes, drawn at start
	limit  int
	age    time.Duration
	now    func() time.Time

	mu      sync.Mutex
	model   string // the digest of the recognizer whose answers are held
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

// The uses of a hash of a question: to find its answer, and to seal it.
const (
	toFind byte = iota
	toSeal
)

// hash is a keyed hash of the tenant, the digest and a question, for one use. Each member of a variable length has
// it written before. A new hash is made each time: one that is used again would keep bytes of the last text.
func (m *recognizedMemory) hash(use byte, id tenant.ID, digest string, q partQuestion) (out [sha256.Size]byte) {
	h := hmac.New(sha256.New, m.secret)
	number := func(n int) { _, _ = h.Write(binary.BigEndian.AppendUint64(nil, uint64(n))) } // #nosec G115 -- a length, never negative
	word := func(s string) {
		number(len(s))
		_, _ = io.WriteString(h, s)
	}
	_, _ = h.Write([]byte{use})
	_, _ = h.Write(id[:])
	word(digest)
	word(q.language)
	word(q.country)
	number(len(q.kinds))
	for _, k := range slices.Sorted(slices.Values(q.kinds)) {
		word(k)
	}
	number(len(q.candidates))
	for _, c := range q.candidates {
		number(c.Start)
		number(c.End)
		number(int(c.Mark))
	}
	word(q.text)
	h.Sum(out[:0])
	return out
}

// sealer seals and opens the answer to a question, under the key that only this question gives.
func (m *recognizedMemory) sealer(id tenant.ID, digest string,
	q partQuestion) (seal func(plaintext, aad []byte) []byte, open func(sealed, aad []byte) ([]byte, error)) {
	key := m.hash(toSeal, id, digest, q)
	defer clear(key[:])
	seal, open, err := psstore.SealInMemory(key[:])
	if err != nil {
		panic(err) // the key has 32 bytes
	}
	return seal, open
}

// digest is that of the recognizer whose answers are held.
func (m *recognizedMemory) digest() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.model
}

// use empties the memory when the recognizer has another digest now. An empty digest says nothing.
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

// get gives the result that is held for the question of this tenant to the recognizer of this digest.
func (m *recognizedMemory) get(id tenant.ID, digest string, q partQuestion) (recognizer.Result, bool) {
	r := m.find(memoryKey(m.hash(toFind, id, digest, q)))
	if r == nil {
		return recognizer.Result{}, false
	}
	_, open := m.sealer(id, digest, q)
	data, err := open(r.sealed, r.key[:])
	var result recognizer.Result
	if err != nil || json.Unmarshal(data, &result) != nil {
		return recognizer.Result{}, false
	}
	return result, true
}

// find is the entry of a key that is not over its age, now the last used; nil when there is none. What an entry
// holds is never written again.
func (m *recognizedMemory) find(k memoryKey) *remembered {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[k]
	if !ok {
		return nil
	}
	r := e.Value.(*remembered)
	if m.now().Sub(r.at) > m.age {
		m.drop(e)
		return nil
	}
	m.order.MoveToFront(e)
	return r
}

// put holds the result of a question. An answer of another digest empties the memory first.
func (m *recognizedMemory) put(id tenant.ID, digest string, q partQuestion, result recognizer.Result) {
	data, err := json.Marshal(result)
	if err != nil {
		return // numbers and strings: it cannot happen
	}
	r := &remembered{key: memoryKey(m.hash(toFind, id, digest, q)), at: m.now()}
	seal, _ := m.sealer(id, digest, q)
	r.sealed = seal(data, r.key[:])
	m.mu.Lock()
	defer m.mu.Unlock()
	m.turn(digest)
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

func (r *remembered) size() int { return entryBytes + len(r.sealed) }

func (m *recognizedMemory) drop(e *list.Element) {
	r := m.order.Remove(e).(*remembered)
	delete(m.entries, r.key)
	m.used -= r.size()
}
