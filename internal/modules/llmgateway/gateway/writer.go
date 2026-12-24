package gateway

import (
	"net/http"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
)

// statusWriter records the first status written to the caller.
type statusWriter struct {
	http.ResponseWriter
	requestID string
	code      int
	// protection is the value of the header of protection, "" for a call that no policy applies to.
	protection string
}

// protect sets the header of protection, also against the clearing that an informational response does.
func (w *statusWriter) protect(value string) {
	w.protection = value
	w.ResponseWriter.Header().Set(headerProtection, value)
}

// WriteHeader drops informational (1xx) responses: a provider must not get headers to the
// caller around the allow-list. The request ID is set again before the final status, because
// the proxy clears the header map after an informational response.
func (w *statusWriter) WriteHeader(code int) {
	if code < 200 {
		return
	}
	if w.code == 0 {
		w.code = code
		w.ResponseWriter.Header().Set(family.HeaderRequestID, w.requestID)
		if w.protection != "" {
			w.ResponseWriter.Header().Set(headerProtection, w.protection)
		}
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.code == 0 {
		w.code = http.StatusOK
		w.ResponseWriter.Header().Set(family.HeaderRequestID, w.requestID)
	}
	return w.ResponseWriter.Write(p)
}

// Flush delegates to the real writer.
func (w *statusWriter) Flush() {
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the real writer.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) wroteHeader() bool { return w.code != 0 }

func (w *statusWriter) status() int { return w.code }
