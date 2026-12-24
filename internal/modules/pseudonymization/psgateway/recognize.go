package psgateway

import (
	"context"
	"time"
	"unicode/utf8"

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
	// connections, which hold the last texts sent. analyze is nil when there is none.
	analyze func(context.Context, []string, ...recognizer.AnalyzeOption) (recognizer.Answer, error)
	model   func() string // the digest of the model that the client saw last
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
		r.analyze, r.model = o.Client.Analyze, o.Client.Digest
	}
	return r
}

// Of is the recognizer of one tenant; nil when there is none. It answers each text from memory or asks for it, and
// on an error what was answered stays in memory. The end of ctx is a recognizer.ErrTimeout.
func (r *Recognizer) Of(id tenant.ID) detect.Analyzer {
	if r.analyze == nil {
		return nil
	}
	return tenantRecognizer{r: r, tenant: id}
}

type tenantRecognizer struct {
	r      *Recognizer
	tenant tenant.ID
}

// asking are the parts of the texts of one call of Analyze, each said once, and what is known of them.
type asking struct {
	texts   []string
	spans   [][]recognizer.Span
	model   string // the digest of the model of what was taken from memory
	changed bool   // an answer was of another model
	// perCharacter is the longest time that a batch of this call took, for each of its characters; 0 before the
	// first answer.
	perCharacter time.Duration
}

// Analyze answers as recognizer.Client's does, for texts of any length and number. The answer names the model by
// its digest alone.
func (a tenantRecognizer) Analyze(ctx context.Context, texts []string,
	options ...recognizer.AnalyzeOption) (recognizer.Answer, error) {
	r := a.r
	parts := make([][]textPart, len(texts))
	of := make([][]int, len(texts)) // of each part, which of the parts said once it is
	var q asking
	said := map[string]int{}
	for i, text := range texts {
		if text == "" {
			continue
		}
		parts[i] = cut(text)
		for _, p := range parts[i] {
			s := text[p.start:p.end]
			n, ok := said[s]
			if !ok {
				n = len(q.texts)
				said[s], q.texts = n, append(q.texts, s)
			}
			of[i] = append(of[i], n)
		}
	}
	r.memory.use(r.model()) // the probe of the recognizer may have learnt of another model
	q.model, q.spans = r.memory.digest(), make([][]recognizer.Span, len(q.texts))
	var hits, misses []int
	for n, s := range q.texts {
		if spans, ok := r.memory.get(a.tenant, q.model, s); ok {
			q.spans[n], hits = spans, append(hits, n)
		} else {
			misses = append(misses, n)
		}
	}
	if r.counted != nil {
		r.counted(len(hits), len(misses))
	}
	err := a.ask(ctx, &q, misses, options)
	// What one model found is not put beside what another did: what came from memory is asked for again.
	if err == nil && q.changed && len(hits) > 0 {
		err = a.ask(ctx, &q, hits, options)
	}
	if err != nil {
		return recognizer.Answer{}, err
	}
	answer := recognizer.Answer{Model: recognizer.Model{Digest: r.memory.digest()}, Results: make([]recognizer.Result, len(texts))}
	for i, text := range texts {
		if len(parts[i]) == 0 {
			continue
		}
		spans := make([][]recognizer.Span, len(of[i]))
		for k, n := range of[i] {
			spans[k] = q.spans[n]
		}
		answer.Results[i] = recognizer.Result{Spans: join(text, parts[i], spans)}
	}
	return answer, nil
}

// ask asks for these parts in batches, one after the other, and remembers each answer as it comes.
func (a tenantRecognizer) ask(ctx context.Context, q *asking, which []int, options []recognizer.AnalyzeOption) error {
	for len(which) > 0 {
		var texts []string
		characters := 0
		for _, n := range which[:min(len(which), batchTexts)] {
			c := utf8.RuneCountInString(q.texts[n])
			if len(texts) > 0 && characters+c > batchChars {
				break
			}
			texts, characters = append(texts, q.texts[n]), characters+c
		}
		// A batch that the end of the call would cut off is lost: after the first answer, none is started that may
		// not end in time. The first is always asked for, so that a call made again gets further.
		need := q.perCharacter * time.Duration(characters)
		answer, took, err := a.batch(ctx, texts, need+need/4, options)
		if err != nil {
			return err
		}
		q.perCharacter = max(q.perCharacter, took/time.Duration(max(characters, 1)))
		q.changed = q.changed || answer.Model.Digest != q.model
		for k, n := range which[:len(texts)] {
			q.spans[n] = answer.Results[k].Spans
			a.r.memory.put(a.tenant, answer.Model.Digest, texts[k], q.spans[n])
		}
		which = which[len(texts):]
	}
	return nil
}

// batch is one request, made in the turn of the tenant; it is not made when less than need is left once the turn
// has come. Its answer has spans inside each text, and took is how long the request took.
func (a tenantRecognizer) batch(ctx context.Context, texts []string, need time.Duration,
	options []recognizer.AnalyzeOption) (answer recognizer.Answer, took time.Duration, err error) {
	late := &recognizer.Error{Err: recognizer.ErrTimeout}
	if a.r.turns.take(ctx, a.tenant) != nil {
		return recognizer.Answer{}, 0, late
	}
	defer a.r.turns.give()
	if end, ok := ctx.Deadline(); ok && need > 0 && time.Until(end) < need {
		return recognizer.Answer{}, 0, late
	}
	start := time.Now()
	answer, err = a.r.analyze(ctx, texts, options...)
	if err != nil {
		return recognizer.Answer{}, 0, err
	}
	took = time.Since(start)
	invalid := &recognizer.Error{Err: recognizer.ErrInvalidResponse}
	if len(answer.Results) != len(texts) {
		return recognizer.Answer{}, 0, invalid
	}
	for i, result := range answer.Results {
		for _, s := range result.Spans {
			if s.Start < 0 || s.End <= s.Start || s.End > len(texts[i]) {
				return recognizer.Answer{}, 0, invalid
			}
		}
	}
	return answer, took, nil
}
