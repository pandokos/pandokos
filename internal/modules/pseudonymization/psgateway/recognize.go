package psgateway

import (
	"context"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// The values of RecognizerOptions that are zero.
const (
	defaultConcurrency = 2        // the cores that the recognizer was measured on
	defaultCacheBytes  = 64 << 20 // of answers that are remembered
	defaultMaxAge      = time.Hour
)

// RecognizerOptions configure a Recognizer.
type RecognizerOptions struct {
	Client      *recognizer.Client // nil: none is configured
	Concurrency int                // the most requests at the recognizer at once
	CacheBytes  int                // the most bytes of remembered answers
	MaxAge      time.Duration      // how long an answer is remembered
	// Counted, when not nil, is told for each call of Analyze how many parts of texts were answered from memory and
	// how many were asked for.
	Counted func(hits, misses int)
}

// Recognizer is how the calls of the gateway ask the recognizer: long texts cut, in batches, with one limit for the
// process and fair turns between tenants, and each answer remembered. A process has one.
type Recognizer struct {
	// The client is held as its functions, so that no value that can be read from here leads to the buffers of its
	// connections, which hold the last texts sent. ask is nil when there is none.
	ask     func(context.Context, recognizer.Question, ...recognizer.AskOption) (recognizer.Answer, error)
	digest  func() string // the digest of the recognizer that the client saw last
	turns   *turnQueue
	memory  *recognizedMemory
	counted func(hits, misses int)
}

// NewRecognizer returns a Recognizer.
func NewRecognizer(o RecognizerOptions) *Recognizer {
	if o.Concurrency <= 0 {
		o.Concurrency = defaultConcurrency
	}
	if o.CacheBytes <= 0 {
		o.CacheBytes = defaultCacheBytes
	}
	if o.MaxAge <= 0 {
		o.MaxAge = defaultMaxAge
	}
	r := &Recognizer{turns: newTurnQueue(o.Concurrency), memory: newMemory(o.CacheBytes, o.MaxAge, time.Now),
		counted: o.Counted}
	if o.Client != nil {
		r.ask, r.digest = o.Client.Ask, o.Client.Digest
	}
	return r
}

// Of is the recognizer of one tenant; nil when there is none. It answers each text from memory or asks for it, and
// on an error what was answered stays in memory. The end of ctx is a recognizer.ErrTimeout.
func (r *Recognizer) Of(id tenant.ID) detect.Analyzer {
	if r.ask == nil {
		return nil
	}
	return tenantRecognizer{r: r, tenant: id}
}

type tenantRecognizer struct {
	r      *Recognizer
	tenant tenant.ID
}

// Ask answers as recognizer.Client's does, for texts of any length and number.
func (a tenantRecognizer) Ask(ctx context.Context, q recognizer.Question,
	options ...recognizer.AskOption) (recognizer.Answer, error) {
	// To be written: cuts, batches, turns and memory. Until then a question goes as it is.
	return a.r.ask(ctx, q, options...)
}
