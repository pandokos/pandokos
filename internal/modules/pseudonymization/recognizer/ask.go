package recognizer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"
	"unicode/utf8"
)

const pathAnalyze = "/v2/analyze"

// markWords are the marks as sent.
var markWords = []string{Known: "known", Similar: "similar"}

// String is the mark as the contract names it.
func (m Mark) String() string { return markWords[m] }

type askRequest struct {
	Texts      []string          `json:"texts"`
	Kinds      []string          `json:"kinds"`
	Language   string            `json:"language,omitempty"`
	Country    string            `json:"country,omitempty"`
	Candidates [][]wireCandidate `json:"candidates,omitempty"`
	TimeoutMS  int64             `json:"timeout_ms"`
}

type wireCandidate struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Mark  string `json:"mark"`
}

type askAnswer struct {
	Digest  string `json:"digest"`
	Results []struct {
		Findings []wireFinding `json:"findings"`
		Verdicts []string      `json:"verdicts"`
	} `json:"results"`
}

// wireFinding and wirePart are as sent, with positions in code points. A member that is absent stays nil.
type wireFinding struct {
	Start     *int       `json:"start"`
	End       *int       `json:"end"`
	Kind      string     `json:"kind"`
	Canonical *string    `json:"canonical"`
	Parts     []wirePart `json:"parts"`
}

type wirePart struct {
	Start     *int    `json:"start"`
	End       *int    `json:"end"`
	Role      Role    `json:"role"`
	Canonical *string `json:"canonical"`
}

// Ask sends one question and returns its answer, checked whole: one failed check refuses all of it. It sends one
// request about the texts at most: nothing is retried or divided. After a refusal, or an answer of a recognizer other
// than the one of the catalogue held, the catalogue is read again before Ask returns.
func (c *Client) Ask(ctx context.Context, q Question, options ...AskOption) (Answer, error) {
	var call askCall
	for _, o := range options {
		o(&call)
	}
	start := time.Now()
	reply, err := c.ask(ctx, q, call)
	outcome := Outcome(err)
	if c.o.Observe != nil {
		c.o.Observe(outcome, time.Since(start))
	}
	if err != nil {
		var status int
		var e *Error
		if errors.As(err, &e) {
			status = e.Status
		}
		if c.o.Logger != nil {
			c.o.Logger.WarnContext(ctx, "recognizer request failed", "request_id", call.requestID, "outcome", outcome, "status", status)
		}
		// A refusal that was sent back: the recognizer is not the one the question was made for.
		if errors.Is(err, ErrRefused) && status != 0 {
			c.drop()
			_, _ = c.Info(ctx) // the next probe reads it when this fails
		}
		return Answer{}, err
	}
	if held, ok := c.Catalogue(); ok && held.Digest != reply.Digest {
		_, _ = c.Info(ctx)
	}
	return reply, nil
}

func (c *Client) ask(ctx context.Context, q Question, call askCall) (Answer, error) {
	ctx, cancel := context.WithTimeout(ctx, c.o.RequestTimeout)
	defer cancel()
	request := askRequest{Texts: q.Texts, Kinds: q.Kinds, Language: q.Language, Country: q.Country}
	if request.Texts == nil {
		request.Texts = []string{}
	}
	if request.Kinds == nil {
		request.Kinds = []string{}
	}
	var ok bool
	if request.Candidates, ok = wireCandidates(q); !ok || !c.judgesSimilar(q) {
		return Answer{}, &Error{Err: ErrRefused, Class: "request"}
	}
	deadline, _ := ctx.Deadline()
	request.TimeoutMS = min(max((time.Until(deadline)-timeMargin).Milliseconds(), 1), maxTimeoutMS)
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(request); err != nil {
		return Answer{}, &Error{Err: ErrInvalidResponse, Class: "request"} // strings and numbers: it cannot happen
	}
	encoded := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	if len(encoded) > c.o.MaxRequestBytes {
		return Answer{}, &Error{Err: ErrTooLarge}
	}
	data, err := c.do(ctx, http.MethodPost, pathAnalyze, encoded, call.requestID)
	if err != nil {
		return Answer{}, ofContract(err)
	}
	reply, err := decodeAsked(data, q, request.Candidates != nil)
	if err != nil {
		return Answer{}, &Error{Err: err, Status: http.StatusOK}
	}
	if err := c.acceptDigest(reply.Digest); err != nil {
		return Answer{}, err
	}
	return reply, nil
}

// judgesSimilar reports whether the question asks about no similar word, or the catalogue held says that those of its
// language can be judged. With none held nothing says so.
func (c *Client) judgesSimilar(q Question) bool {
	asks := slices.ContainsFunc(q.Candidates, func(words []Candidate) bool {
		return slices.ContainsFunc(words, func(w Candidate) bool { return w.Mark == Similar })
	})
	if !asks {
		return true
	}
	held, _ := c.Catalogue()
	return held.Languages[q.Language].Similar
}

// wireCandidates turns the candidates of a question into code points; nil when no text has one. It reports false
// for candidates that are not sorted places of their texts, or that have no mark of the contract.
func wireCandidates(q Question) ([][]wireCandidate, bool) {
	if len(q.Candidates) != 0 && len(q.Candidates) != len(q.Texts) {
		return nil, false
	}
	if !slices.ContainsFunc(q.Candidates, func(c []Candidate) bool { return len(c) > 0 }) {
		return nil, true
	}
	out := make([][]wireCandidate, len(q.Texts))
	for i, text := range q.Texts {
		out[i] = []wireCandidate{}
		offset, at := 0, 0 // the same position in bytes and in code points
		// to moves to the byte offset n, which is never before offset.
		to := func(n int) int {
			at += utf8.RuneCountInString(text[offset:n])
			offset = n
			return at
		}
		for _, c := range q.Candidates[i] {
			if c.Start < offset || c.End <= c.Start || c.End > len(text) || !utf8.RuneStart(text[c.Start]) ||
				c.End < len(text) && !utf8.RuneStart(text[c.End]) || int(c.Mark) >= len(markWords) {
				return nil, false
			}
			start := to(c.Start)
			out[i] = append(out[i], wireCandidate{Start: start, End: to(c.End), Mark: markWords[c.Mark]})
		}
	}
	return out, true
}

// ofContract reads a failed status as this contract means it: a request that was refused, and a path that is not there
// because the recognizer speaks another version.
func ofContract(err error) error {
	var e *Error
	if errors.As(err, &e) {
		switch {
		case e.refused:
			e.Err = ErrRefused
		case e.Status == http.StatusNotFound:
			e.Err = ErrContract
		}
	}
	return err
}

// decodeAsked checks an answer of /v2/analyze against the question.
func decodeAsked(data []byte, q Question, judged bool) (Answer, error) {
	var a askAnswer
	if document(data, &a) != nil || a.Results == nil || len(a.Results) != len(q.Texts) || !reDigest.MatchString(a.Digest) {
		return Answer{}, ErrInvalidResponse
	}
	out := Answer{Digest: a.Digest, Results: make([]Result, len(q.Texts))}
	for i, r := range a.Results {
		findings, ok := findingsOf(r.Findings, q.Texts[i], q.Kinds)
		if !ok {
			return Answer{}, ErrInvalidResponse
		}
		var candidates int
		if judged {
			candidates = len(q.Candidates[i])
		}
		verdicts, ok := verdictsOf(r.Verdicts, judged, candidates)
		if !ok {
			return Answer{}, ErrInvalidResponse
		}
		out.Results[i] = Result{Findings: findings, Verdicts: verdicts}
	}
	return out, nil
}

// verdictWords are the verdicts as sent.
var verdictWords = []string{VerdictName: "name", VerdictMisspelled: "misspelled", VerdictNotAName: "not_a_name"}

// String is the verdict as the contract names it.
func (v Verdict) String() string { return verdictWords[v] }

// verdictsOf reads the verdicts of one text: one for each candidate when candidates were sent, and none when not.
func verdictsOf(wire []string, judged bool, candidates int) ([]Verdict, bool) {
	if !judged {
		return nil, wire == nil
	}
	if wire == nil || len(wire) != candidates {
		return nil, false
	}
	var out []Verdict
	for _, w := range wire {
		v := slices.Index(verdictWords, w)
		if v < 0 {
			return nil, false
		}
		out = append(out, Verdict(v)) // #nosec G115 -- an index of a list of three
	}
	return out, true
}

// places turns positions of one text from code points into byte offsets, in one pass: each is asked at or after the
// one before.
type places struct {
	text       string
	at, offset int // a position in code points and the same in bytes
}

func (p *places) of(n int) (int, bool) {
	for ; p.at < n; p.at++ {
		if p.offset >= len(p.text) {
			return 0, false
		}
		_, size := utf8.DecodeRuneInString(p.text[p.offset:])
		p.offset += size
	}
	return p.offset, true
}

// findingsOf reads the findings of one text: sorted, not overlapping, inside the text and of a kind asked. A person,
// and nothing else, has parts.
func findingsOf(wire []wireFinding, text string, kinds []string) ([]Finding, bool) {
	if wire == nil {
		return nil, false
	}
	var out []Finding
	p := &places{text: text}
	previous := 0 // the end of the last finding, in code points
	for _, w := range wire {
		if w.Start == nil || w.End == nil || *w.Start < previous || *w.End <= *w.Start ||
			!slices.Contains(kinds, w.Kind) || w.Canonical != nil && *w.Canonical == "" ||
			w.Kind != KindPerson && w.Parts != nil {
			return nil, false
		}
		f := Finding{Kind: w.Kind, Canonical: value(w.Canonical)}
		var ok bool
		if f.Start, ok = p.of(*w.Start); !ok {
			return nil, false
		}
		if w.Kind == KindPerson {
			if f.Parts, ok = partsOf(w.Parts, p, *w.Start, *w.End); !ok {
				return nil, false
			}
		}
		if f.End, ok = p.of(*w.End); !ok {
			return nil, false
		}
		previous = *w.End
		out = append(out, f)
	}
	return out, true
}

// KindPerson is the one kind that has parts.
const KindPerson = "person"

// partsOf reads the parts of a person that goes from start to end. A person without a word that is not a title would
// leave the name in the text, so it is refused.
func partsOf(wire []wirePart, p *places, start, end int) ([]Part, bool) {
	var out []Part
	previous, named := start, false
	for _, w := range wire {
		if w.Start == nil || w.End == nil || *w.Start < previous || *w.End <= *w.Start || *w.End > end ||
			w.Canonical != nil && *w.Canonical == "" {
			return nil, false
		}
		switch w.Role {
		case Given, Family, Name:
			named = true
		case Title:
		default:
			return nil, false
		}
		part := Part{Role: w.Role, Canonical: value(w.Canonical)}
		var ok bool
		if part.Start, ok = p.of(*w.Start); !ok {
			return nil, false
		}
		if part.End, ok = p.of(*w.End); !ok {
			return nil, false
		}
		previous = *w.End
		out = append(out, part)
	}
	return out, named
}

// value is what s points at, "" when it is nil.
func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
