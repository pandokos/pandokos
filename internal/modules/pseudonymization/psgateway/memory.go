package psgateway

import (
	"container/list"
	"crypto/rand"
	"crypto/sha256"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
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

// recognizedMemory keeps the answers of the recognizer by question. It holds answers of one digest, is bounded in
// bytes, the least used going first, and forgets an answer over its age.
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

// get gives the result that is held for the question of this tenant to the recognizer of this digest.
func (m *recognizedMemory) get(id tenant.ID, digest string, q partQuestion) (recognizer.Result, bool) {
	return recognizer.Result{}, false // to be written
}

// put holds the result of a question. An answer of another digest empties the memory first.
func (m *recognizedMemory) put(id tenant.ID, digest string, q partQuestion, result recognizer.Result) {
	// to be written
}

func (r *remembered) size() int { return entryBytes + len(r.sealed) }

func (m *recognizedMemory) drop(e *list.Element) {
	r := m.order.Remove(e).(*remembered)
	delete(m.entries, r.key)
	m.used -= r.size()
}
