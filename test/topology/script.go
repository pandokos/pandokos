package topology

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// Call is one step of a Script (sprint 8.2, section 7, T-1243): the HTTP method and path, the JSON body (nil:
// none) and the name of the key to send. The inference paths (/openai/, /anthropic/) go to a gateway
// process, every other path to the admin process.
type Call struct {
	Method, Path string
	Body         any
	Key          string
}

// Script is the calls of the differential test, in order.
type Script []Call

// Entry is what one call left in a Transcript: the method, the path, the status, the problem's code and the
// normalized shape of the body.
type Entry struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Status int    `json:"status"`
	Code   string `json:"code,omitempty"`
	Shape  any    `json:"shape,omitempty"`
}

// Transcript is what a Script did to one installation, comparable with another's.
type Transcript []Entry

var (
	reUUID    = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	reInstant = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})`)
	reKey     = regexp.MustCompile(`pdk_[A-Za-z0-9_]+`)
	reKeyID   = regexp.MustCompile(`\b[top][a-z2-7]{16}\b`)
	reKEKID   = regexp.MustCompile(`\blocal-[0-9a-f]{16}\b`)
	reSecret  = regexp.MustCompile(`whsec_[A-Za-z0-9+/=_-]+`)
	rePort    = regexp.MustCompile(`(localhost|127\.0\.0\.1):\d+`)
	reHash    = regexp.MustCompile(`\b[0-9a-f]{64}\b`)
	reReqID   = regexp.MustCompile(`\b[0-9a-f]{32}\b`)
)

// normalizeString replaces what differs between two runs by its kind. The order matters: longer patterns
// first.
func normalizeString(s string) string {
	s = reUUID.ReplaceAllString(s, "<uuid>")
	s = reInstant.ReplaceAllString(s, "<instant>")
	s = reKey.ReplaceAllString(s, "<key>")
	s = reHash.ReplaceAllString(s, "<hash>")
	s = reReqID.ReplaceAllString(s, "<request-id>")
	s = reSecret.ReplaceAllString(s, "<secret>")
	s = rePort.ReplaceAllString(s, "$1:<port>")
	s = reKEKID.ReplaceAllString(s, "<kek-id>")
	return reKeyID.ReplaceAllString(s, "<key-id>")
}

func normalizeValue(v any) any {
	switch x := v.(type) {
	case map[string]any: // encoding/json writes the keys of a map sorted
		out := make(map[string]any, len(x))
		for k, e := range x {
			if _, num := e.(float64); num && strings.HasSuffix(k, "_ms") { // a duration differs between runs
				out[k] = "<ms>"
				continue
			}
			out[normalizeString(k)] = normalizeValue(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = normalizeValue(e)
		}
		return out
	case string:
		return normalizeString(x)
	}
	return v
}

// Normalize returns the shape of a JSON body: identifiers, instants, request IDs, keys and hashes replaced by
// their kind, object keys sorted (by the encoding). A body that is not JSON is returned as its normalized text.
func Normalize(body []byte) any {
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return normalizeString(strings.TrimSpace(string(body)))
	}
	return normalizeValue(v)
}

// Run sends each call of the script and records what came back. keys maps a Call's Key to the bearer value.
func (w *World) Run(s Script, keys map[string]string) Transcript {
	w.tb.Helper()
	return w.run(s, keys, "", "")
}

// RunVia is Run through an edge: every call goes to the base URL edge with the Host header host, whatever its
// path, and the edge decides which cell and which listener answers (sprint 8.3, section 5.3). The World is
// only the owner of the HTTP client and of the test.
func (w *World) RunVia(edge, host string, s Script, keys map[string]string) Transcript {
	w.tb.Helper()
	return w.run(s, keys, edge, host)
}

func (w *World) run(s Script, keys map[string]string, edge, host string) Transcript {
	w.tb.Helper()
	var out Transcript
	gw := 0
	for _, c := range s {
		var base string
		if edge != "" {
			base = edge
		} else if strings.HasPrefix(c.Path, "/openai/") || strings.HasPrefix(c.Path, "/anthropic/") {
			gws := w.Gateways()
			if len(gws) == 0 {
				w.tb.Fatal("no process with the gateway role is running")
			}
			p := gws[gw%len(gws)]
			gw++
			base = p.Scheme + "://" + p.Inference
		} else {
			p := w.Admin()
			base = p.Scheme + "://" + p.Admin
		}
		var rd io.Reader
		if c.Body != nil {
			b, err := json.Marshal(c.Body)
			if err != nil {
				w.tb.Fatal(err)
			}
			rd = bytes.NewReader(b)
		}
		req, err := http.NewRequest(c.Method, base+c.Path, rd)
		if err != nil {
			w.tb.Fatal(err)
		}
		if host != "" {
			req.Host = host
		}
		if rd != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if k := keys[c.Key]; k != "" {
			req.Header.Set("Authorization", "Bearer "+k)
		}
		resp, err := w.client.Do(req)
		if err != nil {
			w.tb.Fatalf("%s %s: %v", c.Method, c.Path, err)
		}
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			// A body cut short is a failure of the transport, not a different answer: say so, instead of
			// leaving a truncated shape for the comparison.
			w.tb.Fatalf("%s %s: status %d, reading the body: %v (%d bytes read)", c.Method, c.Path, resp.StatusCode, err, len(b))
		}
		e := Entry{Method: c.Method, Path: normalizeString(c.Path), Status: resp.StatusCode}
		if len(b) > 0 {
			e.Shape = Normalize(b)
			if m, ok := e.Shape.(map[string]any); ok {
				e.Code, _ = m["code"].(string)
			}
		}
		out = append(out, e)
	}
	return out
}
