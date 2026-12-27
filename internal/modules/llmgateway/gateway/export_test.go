package gateway

import (
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
)

// SeeState gives a test the state of each request as it ends, before what protection restored is recorded.
func SeeState(h *Handler, see func(state any)) { h.ended = func(st *reqState) { see(st) } }

// MaskBody is a body without the credential, for the tests of its reads.
func MaskBody(src io.ReadCloser, credential string) io.ReadCloser { return maskBody(src, credential) }

// RestoringBody is the body the caller of a protected stream reads, over a provider's body that a test gives.
func RestoringBody(a family.Adapter, op family.Operation, r family.StreamRestorer, src io.ReadCloser) io.Reader {
	st := &reqState{now: time.Now, adapter: a, op: op}
	b := newStreamBody(&Handler{logger: slog.Default()}, st, &http.Response{Body: src}, r, true)
	b.restorer = r
	return b
}
