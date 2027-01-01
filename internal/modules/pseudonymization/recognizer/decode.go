package recognizer

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

var errRefused = errors.New("refused")

// document reads data as exactly one JSON value into v.
func document(data []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if err := d.Decode(v); err != nil {
		return errRefused
	}
	if _, err := d.Token(); err != io.EOF {
		return errRefused
	}
	return nil
}

func modelOf(m wireModel) (Model, bool) {
	return Model(m), reModelName.MatchString(m.Name) && reDigest.MatchString(m.Digest)
}

// decodeInfo checks an answer of /v1/info. The contract is read first: another major version may have another
// shape.
func decodeInfo(data []byte) (SpanInfo, error) {
	var head struct {
		Contract string `json:"contract"`
	}
	if document(data, &head) != nil {
		return SpanInfo{}, ErrInvalidResponse
	}
	if !sameMajor(head.Contract) {
		return SpanInfo{}, ErrContract
	}
	var a infoAnswer
	if document(data, &a) != nil {
		return SpanInfo{}, ErrInvalidResponse
	}
	model, ok := modelOf(a.Model)
	if !ok {
		return SpanInfo{}, ErrInvalidResponse
	}
	return SpanInfo{
		Contract:  a.Contract,
		Engine:    Engine(a.Engine),
		Model:     model,
		Languages: a.Languages,
		Kinds:     a.Kinds,
		Parameters: Parameters{PartChars: a.Parameters.PartChars, PartOverlap: a.Parameters.PartOverlap,
			PartTokens: a.Parameters.PartTokens, Floor: a.Parameters.Floor},
		Limits: SpanLimits(a.Limits),
	}, nil
}

// decodeAnswer checks an answer of /v1/analyze against the texts that were sent and turns its positions, which
// count code points, into byte offsets. One failed check refuses the whole answer.
func decodeAnswer(data []byte, texts []string) (SpanAnswer, error) {
	var a analyzeAnswer
	if document(data, &a) != nil || a.Results == nil || len(a.Results) != len(texts) {
		return SpanAnswer{}, ErrInvalidResponse
	}
	model, ok := modelOf(a.Model)
	if !ok {
		return SpanAnswer{}, ErrInvalidResponse
	}
	out := SpanAnswer{Model: model, Results: make([]SpanResult, len(texts))}
	for i, r := range a.Results {
		spans, ok := spansOf(r.Spans, texts[i])
		if !ok {
			return SpanAnswer{}, ErrInvalidResponse
		}
		out.Results[i] = SpanResult{Spans: spans}
	}
	return out, nil
}

// spansOf converts the spans of one text in one pass over it: they must be sorted, not overlap and end inside
// the text.
func spansOf(wire []wireSpan, text string) ([]Span, bool) {
	if wire == nil {
		return nil, false
	}
	var out []Span
	at, offset, previous := 0, 0, 0 // a position in code points, the same in bytes, the end of the last span
	// seek moves to the code point n, which is never before at.
	seek := func(n int) bool {
		for ; at < n; at++ {
			if offset >= len(text) {
				return false
			}
			_, size := utf8.DecodeRuneInString(text[offset:])
			offset += size
		}
		return true
	}
	for _, w := range wire {
		if w.Start == nil || w.End == nil || w.Kind == nil || w.Score == nil ||
			*w.Start < previous || *w.End <= *w.Start || !(*w.Score >= 0 && *w.Score <= 1) {
			return nil, false
		}
		span := Span{Kind: *w.Kind, Score: *w.Score}
		if span.Kind != Person && span.Kind != Address {
			span.Kind = Other
		}
		if !seek(*w.Start) {
			return nil, false
		}
		span.Start = offset
		if !seek(*w.End) {
			return nil, false
		}
		span.End, previous = offset, *w.End
		out = append(out, span)
	}
	return out, true
}

// errorCode reads an error answer up to its code; "" when there is none.
func errorCode(r io.Reader) string {
	d := json.NewDecoder(r)
	// member moves to the value of the member name of the object that starts here.
	member := func(name string) bool {
		if t, err := d.Token(); err != nil || t != json.Delim('{') {
			return false
		}
		for d.More() {
			t, err := d.Token()
			if err != nil {
				return false
			}
			if t == name {
				return true
			}
			var skipped json.RawMessage
			if d.Decode(&skipped) != nil {
				return false
			}
		}
		return false
	}
	if !member("error") || !member("code") {
		return ""
	}
	t, err := d.Token()
	if err != nil {
		return ""
	}
	code, _ := t.(string)
	return code
}
