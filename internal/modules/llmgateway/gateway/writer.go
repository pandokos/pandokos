package gateway

import "net/http"

// statusWriter records the first status written to the caller.
type statusWriter struct {
	http.ResponseWriter
	code int
	own  http.Header // what the gateway set before the proxy ran
}

// keep notes the headers set until now: they are on the answer whatever the proxy does with the header map, which it
// clears after an informational response.
func (w *statusWriter) keep() { w.own = w.Header().Clone() }

// WriteHeader drops informational (1xx) responses: a provider must not get headers to the
// caller around the allow-list.
func (w *statusWriter) WriteHeader(code int) {
	if code < 200 {
		return
	}
	if w.code == 0 {
		w.code = code
		h := w.Header()
		for name, values := range w.own {
			if _, ok := h[name]; !ok {
				h[name] = values
			}
		}
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.code == 0 {
		w.WriteHeader(http.StatusOK)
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
