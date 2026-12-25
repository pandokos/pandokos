// Package mock is the provider of the load harness: the chat operations of the openai and anthropic families and a
// plain external API, answering after a fixed time or as a stream on a fixed schedule. It says in its answers how long
// it kept a call and when it sent each event, and it keeps nothing of a request. How it behaves is set when it starts,
// never by a request.
package mock

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Options is the behaviour of the mock.
type Options struct {
	AnswerDelay time.Duration // before an answer that is not streamed
	FirstEvent  time.Duration // from the request to the first event of a stream
	Period      time.Duration // between events
	Events      int           // events with text in a stream
	Size        int           // bytes of the text of an answer and of an event
}

// Stats is what GET /stats answers.
type Stats struct {
	Requests    int64 `json:"requests"`
	StreamsOpen int64 `json:"streams_open"`
	Events      int64 `json:"events"`
}

// Server is the mock; it is an http.Handler.
type Server struct {
	o                             Options
	requests, streamsOpen, events atomic.Int64
}

// New returns a mock that behaves as o says.
func New(o Options) *Server { return &Server{o: o} }

// Stats returns the counts.
func (s *Server) Stats() Stats {
	return Stats{Requests: s.requests.Load(), StreamsOpen: s.streamsOpen.Load(), Events: s.events.Load()}
}

// ServeHTTP serves the operations of the mock.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	arrived := Now()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/healthz":
		_, _ = io.WriteString(w, "ok\n")
	case r.Method == http.MethodGet && r.URL.Path == "/stats":
		writeJSON(w, s.Stats())
	case r.Method == http.MethodPost && (r.URL.Path == "/v1/chat/completions" || r.URL.Path == "/v1/messages" || r.URL.Path == "/api"):
		s.operation(w, r, arrived)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) operation(w http.ResponseWriter, r *http.Request, arrived int64) {
	var req struct {
		Model         string `json:"model"`
		Stream        bool   `json:"stream"`
		StreamOptions struct {
			IncludeUsage bool `json:"include_usage"`
		} `json:"stream_options"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
	if err != nil || (r.URL.Path != "/api" && json.Unmarshal(body, &req) != nil) {
		http.Error(w, "not a request", http.StatusBadRequest)
		return
	}
	s.requests.Add(1)
	if req.Stream && r.URL.Path != "/api" {
		s.stream(r.Context(), w, arrived, r.URL.Path == "/v1/messages", req.Model, req.StreamOptions.IncludeUsage)
		return
	}
	if !until(r.Context(), arrived+int64(s.o.AnswerDelay)) {
		return
	}
	text := s.text("kept=" + strconv.FormatInt(Now()-arrived, 10))
	switch r.URL.Path {
	case "/api":
		writeJSON(w, map[string]any{"text": text})
	case "/v1/messages":
		writeJSON(w, map[string]any{"id": "msg_load", "type": "message", "role": "assistant", "model": req.Model,
			"content": []any{map[string]any{"type": "text", "text": text}}, "stop_reason": "end_turn", "stop_sequence": nil,
			"usage": map[string]int{"input_tokens": 100, "output_tokens": 50}})
	default:
		writeJSON(w, map[string]any{"id": "chatcmpl-load", "object": "chat.completion", "created": 1700000000, "model": req.Model,
			"choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": text}}},
			"usage":   usage()})
	}
}

func usage() map[string]int {
	return map[string]int{"prompt_tokens": 100, "completion_tokens": 50, "total_tokens": 150}
}

// text is mark padded to the size of the options.
func (s *Server) text(mark string) string {
	if n := s.o.Size - len(mark) - 1; n > 0 {
		return mark + " " + strings.Repeat(".", n)
	}
	return mark + " "
}

// stream sends the events on a schedule fixed at the start: event i is due at the first one plus i periods, so an event
// that was late, or a reader that was slow, delays no later one.
func (s *Server) stream(ctx context.Context, w http.ResponseWriter, arrived int64, anthropic bool, model string, includeUsage bool) {
	s.streamsOpen.Add(1)
	defer s.streamsOpen.Add(-1)
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	send := func(event string, data any) bool {
		b, err := json.Marshal(data)
		if err != nil {
			return false
		}
		if anthropic {
			b = append([]byte("event: "+event+"\ndata: "), b...)
		} else {
			b = append([]byte("data: "), b...)
		}
		_, err = w.Write(append(b, '\n', '\n'))
		return err == nil
	}
	if rc.Flush() != nil {
		return
	}
	first := arrived + int64(s.o.FirstEvent)
	chunk := func(choices []any) map[string]any {
		return map[string]any{"id": "chatcmpl-load", "object": "chat.completion.chunk", "created": 1700000000, "model": model, "choices": choices}
	}
	for i := range s.o.Events {
		if !until(ctx, first+int64(i)*int64(s.o.Period)) {
			return
		}
		now := Now()
		mark := "at=" + strconv.FormatInt(now, 10)
		if i == 0 {
			mark = "kept=" + strconv.FormatInt(now-arrived, 10) + " " + mark
			if anthropic && (!send("message_start", map[string]any{"type": "message_start", "message": map[string]any{
				"id": "msg_load", "type": "message", "role": "assistant", "model": model, "content": []any{},
				"usage": map[string]int{"input_tokens": 100, "output_tokens": 1}}}) ||
				!send("content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]string{"type": "text", "text": ""}})) {
				return
			}
		}
		var ok bool
		if anthropic {
			ok = send("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]string{"type": "text_delta", "text": s.text(mark)}})
		} else {
			ok = send("", chunk([]any{map[string]any{"index": 0, "delta": map[string]string{"content": s.text(mark)}, "finish_reason": nil}}))
		}
		if !ok || rc.Flush() != nil {
			return
		}
		s.events.Add(1)
	}
	if anthropic {
		send("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
		send("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil},
			"usage": map[string]int{"output_tokens": 50}})
		send("message_stop", map[string]any{"type": "message_stop"})
	} else {
		send("", chunk([]any{map[string]any{"index": 0, "delta": map[string]string{}, "finish_reason": "stop"}}))
		if includeUsage {
			c := chunk([]any{})
			c["usage"] = usage()
			send("", c)
		}
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}
	_ = rc.Flush()
}

// until sleeps until the monotonic time at; false when the caller went away first.
func until(ctx context.Context, at int64) bool {
	d := time.Duration(at - Now())
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "cannot write", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	_, _ = w.Write(b)
}
