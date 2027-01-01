package psgateway

import (
	"context"
	"fmt"
	"slices"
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
	// Counted, when not nil, is told for each call of Ask how many parts of texts were answered from memory and
	// how many were asked for.
	Counted func(hits, misses int)
	// Judged, when not nil, is told the verdict on each word that a call of Ask asked about, from memory or not.
	Judged func(recognizer.Mark, recognizer.Verdict)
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
	judged  func(recognizer.Mark, recognizer.Verdict)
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
		counted: o.Counted, judged: o.Judged}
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

// asking are the parts of the texts of one call of Ask, each said once, and what is known of them.
type asking struct {
	parts   []partQuestion
	results []recognizer.Result
	held    string // the digest of what was taken from memory
	digest  string // held, then that of the last answer
	changed bool   // an answer was of another digest than held
	// perCharacter is the longest time that a batch of this call took, for each of its characters; 0 before the
	// first answer.
	perCharacter time.Duration
}

// Ask answers as recognizer.Client's does, for texts of any length and number.
func (a tenantRecognizer) Ask(ctx context.Context, question recognizer.Question,
	options ...recognizer.AskOption) (recognizer.Answer, error) {
	r := a.r
	if len(question.Candidates) != 0 && len(question.Candidates) != len(question.Texts) {
		return recognizer.Answer{}, &recognizer.Error{Err: recognizer.ErrRefused, Class: "request"}
	}
	candidates := func(i int) []recognizer.Candidate {
		if len(question.Candidates) == 0 {
			return nil
		}
		return question.Candidates[i]
	}
	parts := make([][]textPart, len(question.Texts))
	of := make([][]int, len(question.Texts)) // of each part, which of the parts said once it is
	var q asking
	said := map[[2]string]int{} // by text and candidates
	for i, text := range question.Texts {
		if text == "" {
			continue
		}
		parts[i] = cut(text)
		for _, p := range parts[i] {
			x := partQuestion{text: text[p.start:p.end], language: question.Language, country: question.Country,
				kinds: question.Kinds, candidates: within(p, candidates(i))}
			key := [2]string{x.text, fmt.Sprint(x.candidates)}
			n, ok := said[key]
			if !ok {
				n = len(q.parts)
				said[key], q.parts = n, append(q.parts, x)
			}
			of[i] = append(of[i], n)
		}
	}
	r.memory.use(r.digest()) // the probe of the recognizer may have learnt of another digest
	q.held, q.results = r.memory.digest(), make([]recognizer.Result, len(q.parts))
	q.digest = q.held
	var hits, misses []int
	for n, x := range q.parts {
		if result, ok := r.memory.get(a.tenant, q.held, x); ok {
			q.results[n], hits = result, append(hits, n)
		} else {
			misses = append(misses, n)
		}
	}
	if r.counted != nil {
		r.counted(len(hits), len(misses))
	}
	err := a.ask(ctx, &q, misses, options)
	// What one recognizer found is not put beside what another did: what came from memory is asked for again.
	if err == nil && q.changed && len(hits) > 0 {
		err = a.ask(ctx, &q, hits, options)
	}
	if err != nil {
		return recognizer.Answer{}, err
	}
	answer := recognizer.Answer{Digest: q.digest, Results: make([]recognizer.Result, len(question.Texts))}
	for i, text := range question.Texts {
		if len(parts[i]) == 0 {
			continue
		}
		results := make([]recognizer.Result, len(of[i]))
		for k, n := range of[i] {
			results[k] = q.results[n]
		}
		answer.Results[i] = join(text, parts[i], candidates(i), results)
		if r.judged != nil {
			for n, c := range candidates(i) {
				r.judged(c.Mark, answer.Results[i].Verdicts[n])
			}
		}
	}
	return answer, nil
}

// ask asks for these parts in batches, one after the other, and remembers each answer as it comes.
func (a tenantRecognizer) ask(ctx context.Context, q *asking, which []int, options []recognizer.AskOption) error {
	for len(which) > 0 {
		var batch recognizer.Question
		var candidates [][]recognizer.Candidate
		characters, judged := 0, false
		for _, n := range which[:min(len(which), batchTexts)] {
			x := q.parts[n]
			c := utf8.RuneCountInString(x.text)
			if len(batch.Texts) > 0 && characters+c > batchChars {
				break
			}
			batch.Texts, characters = append(batch.Texts, x.text), characters+c
			batch.Kinds, batch.Language, batch.Country = x.kinds, x.language, x.country
			candidates, judged = append(candidates, x.candidates), judged || len(x.candidates) > 0
		}
		if judged {
			batch.Candidates = candidates
		}
		// A batch that the end of the call would cut off is lost: after the first answer, none is started that may
		// not end in time. The first is always asked for, so that a call made again gets further.
		need := q.perCharacter * time.Duration(characters)
		answer, took, err := a.batch(ctx, batch, need+need/4, options)
		if err != nil {
			return err
		}
		q.perCharacter = max(q.perCharacter, took/time.Duration(max(characters, 1)))
		q.changed = q.changed || answer.Digest != q.held
		q.digest = answer.Digest
		for k, n := range which[:len(batch.Texts)] {
			q.results[n] = answer.Results[k]
			a.r.memory.put(a.tenant, answer.Digest, q.parts[n], q.results[n])
		}
		which = which[len(batch.Texts):]
	}
	return nil
}

// batch is one request, made in the turn of the tenant; it is not made when less than need is left once the turn
// has come. Its answer fits the question, and took is how long the request took.
func (a tenantRecognizer) batch(ctx context.Context, q recognizer.Question, need time.Duration,
	options []recognizer.AskOption) (answer recognizer.Answer, took time.Duration, err error) {
	late := &recognizer.Error{Err: recognizer.ErrTimeout}
	if a.r.turns.take(ctx, a.tenant) != nil {
		return recognizer.Answer{}, 0, late
	}
	defer a.r.turns.give()
	if end, ok := ctx.Deadline(); ok && need > 0 && time.Until(end) < need {
		return recognizer.Answer{}, 0, late
	}
	start := time.Now()
	answer, err = a.r.ask(ctx, q, options...)
	if err != nil {
		return recognizer.Answer{}, 0, err
	}
	took = time.Since(start)
	if !fits(answer.Results, q) {
		return recognizer.Answer{}, 0, &recognizer.Error{Err: recognizer.ErrInvalidResponse}
	}
	return answer, took, nil
}

// fits reports whether there is one result for each text, with its findings inside the text, their parts inside
// them and one verdict for each candidate: what the cuts and their joining rely on.
func fits(results []recognizer.Result, q recognizer.Question) bool {
	if len(results) != len(q.Texts) {
		return false
	}
	for i, result := range results {
		candidates := 0
		if q.Candidates != nil {
			candidates = len(q.Candidates[i])
		}
		if len(result.Verdicts) != candidates || slices.ContainsFunc(result.Findings, func(f recognizer.Finding) bool {
			return f.Start < 0 || f.End <= f.Start || f.End > len(q.Texts[i]) ||
				slices.ContainsFunc(f.Parts, func(p recognizer.Part) bool {
					return p.Start < f.Start || p.End <= p.Start || p.End > f.End
				})
		}) {
			return false
		}
	}
	return true
}
