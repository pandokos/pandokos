package gateway

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
)

// maxRestoredBytes bounds a whole answer that is restored.
const maxRestoredBytes = 16 << 20

// errRestoration is returned by modifyResponse for an answer that cannot be restored.
var errRestoration = errors.New("gateway: the answer cannot be restored")

// restoredBody is a whole answer after its values were put back, with what was read of the provider's.
type restoredBody struct {
	out      *bytes.Reader
	sent     int64 // bytes the caller was given
	provided int64 // bytes the provider wrote
	usage    family.Usage
	parts    family.Parts
	unread   bool // the usage could not be read
}

func (b *restoredBody) Read(p []byte) (int, error) {
	n, err := b.out.Read(p)
	b.sent += int64(n)
	return n, err
}

func (b *restoredBody) Close() error { return nil }

// guarded runs a call into a family or the port while restoring. A panic is logged by its type alone: its value
// may hold anything.
func (h *Handler) guarded(st *reqState, call func()) (ok bool) {
	defer func() {
		if v := recover(); v != nil {
			h.logger.Error("restoration failed", "request_id", st.id, "panic_type", fmt.Sprintf("%T", v))
			ok = false
		}
	}()
	call()
	return true
}

// restoreAnswer reads a whole answer, puts the values back, records what was restored and only then lets the
// first byte out. An error leaves nothing of the answer to the caller.
func (h *Handler) restoreAnswer(st *reqState, resp *http.Response) error {
	answer := &restoredBody{out: bytes.NewReader(nil)}
	st.restored = answer
	src := &countBody{st: st, src: resp.Body, trailers: trailerGuard{resp}}
	body, err := io.ReadAll(io.LimitReader(src, maxRestoredBytes+1))
	_ = src.Close()
	resp.Trailer = nil
	answer.provided = src.bytes
	if err != nil {
		answer.unread = true
		return err
	}
	if len(body) > maxRestoredBytes {
		answer.unread = true
		return errRestoration
	}
	// The export takes the answer as the provider wrote it, before any value is put back.
	if texts := h.exportedAnswer(st); texts != nil {
		h.collect(st, func() { texts.Body(body) })
	}
	// The usage is read from the provider's bytes, which hold tokens.
	h.soft(st, func() {
		u, ok, err := st.adapter.ReadUsage(st.op, body)
		switch {
		case err != nil:
			answer.unread = true
		case ok:
			answer.usage, answer.parts = u, family.PartsAll
		}
	})
	var out []byte
	var left []string
	if !h.guarded(st, func() {
		out, err = st.adapter.RestoreBody(st.op, body, st.protection.NewText)
		left = st.protection.Report().NotRestored
	}) || err != nil {
		return errRestoration
	}
	if err := h.endProtection(st, true); err != nil {
		return errRestoration
	}
	// A token is written by the model: only what a header can hold is named in one, and nothing with the comma that
	// parts the items of the list.
	var named []string
	for _, token := range left {
		if printableASCII(token) && !strings.Contains(token, ",") {
			named = append(named, token)
		}
	}
	if len(named) > 0 {
		st.sw.Header().Set(headerNotRestored, strings.Join(named, ", "))
	}
	answer.out = bytes.NewReader(out)
	resp.Body = answer
	resp.ContentLength = int64(len(out))
	resp.Header.Set("Content-Length", strconv.Itoa(len(out)))
	return nil
}

// restoreStream makes the body of a protected stream: the restorer of the family, which reads the usage from
// the provider's bytes and writes the events with the values in them.
func (h *Handler) restoreStream(st *reqState, resp *http.Response) error {
	var restorer family.StreamRestorer
	if !h.guarded(st, func() {
		restorer = st.adapter.NewStreamRestorer(st.op, st.protection.NewText, st.adapter.NewStreamReader(st.op, st.strip))
		protection := st.protection
		restorer.Report(func() []string { return protection.Report().NotRestored })
	}) {
		_ = resp.Body.Close()
		return errRestoration
	}
	st.streamBody = newStreamBody(h, st, resp, restorer, true)
	st.streamBody.restorer = restorer
	st.streamBody.texts = h.exportedAnswer(st)
	resp.Body = st.streamBody
	resp.Header.Del("Content-Length")
	resp.ContentLength = -1
	return nil
}

// restore is Read for a protected stream.
func (b *streamBody) restore(p []byte) (int, error) {
	for len(b.pending) == 0 {
		if b.err != nil {
			return 0, b.err
		}
		n, err := b.src.Read(b.tmp)
		if n > 0 {
			b.st.noteFirstByte(n)
			b.provided += int64(n)
			if b.texts != nil {
				b.h.collect(b.st, func() { b.texts.Write(b.tmp[:n]) })
			}
			b.hold(b.pass(func() []byte { return b.restorer.Filter(b.tmp[:n]) }))
		}
		if err != nil {
			b.trailers.end(err)
			if !b.broken {
				b.err = err
				b.hold(b.pass(b.restorer.Flush))
			}
		}
	}
	n := copy(p, b.pending)
	b.pending = b.pending[n:]
	b.bytes += int64(n)
	return n, nil
}

// pass returns what the restorer gives. When it cannot go on, held text makes it impossible to forward the rest
// as it came: the stream ends with the error event of the family.
func (b *streamBody) pass(call func() []byte) []byte {
	var out []byte
	var failed error
	ok := b.h.guarded(b.st, func() {
		out = call()
		failed = b.restorer.Err()
	})
	if ok && failed == nil {
		return out
	}
	if !ok {
		out = nil
	}
	b.broken, b.err = true, io.EOF
	b.st.errCode = family.CodeRestorationFailed
	var event []byte
	b.h.guarded(b.st, func() {
		event = b.st.adapter.StreamError(b.st.op, family.CodeRestorationFailed, b.restorer.Sequence())
	})
	return append(append([]byte(nil), out...), event...)
}
