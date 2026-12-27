package gateway_test

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testutil"
)

// echoing builds the gateway with both families in front of a handler that is every provider.
func echoing(t *testing.T, handler http.HandlerFunc) *harness {
	t.Helper()
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	base, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	targets := map[string]gateway.Target{}
	for _, provider := range []string{"openai", "anthropic"} {
		targets[provider+"/fake-basic"] = gateway.Target{Provider: provider, Endpoint: "synthetic-endpoint", ModelID: "synthetic-model",
			Model: "fake-basic", UpstreamModel: "fake-basic", BaseURL: base, Private: true}
	}
	cat := testutil.StaticCatalogue(map[string]string{"openai": "openai", "anthropic": "anthropic"}, targets)
	creds := testutil.StaticCredentials(map[string]string{"openai": fixtures.CanaryProviderKey, "anthropic": fixtures.CanaryProviderKey})
	return build(t, targets, testutil.TestGuard(t), func(o *gateway.Options) {
		o.Families, o.Catalogue, o.Credentials = gateway.Families(), cat, creds
	})
}

// credentialOf is the credential a provider received, by the header of its family.
func credentialOf(r *http.Request) string {
	if v := r.Header.Get("X-Api-Key"); v != "" {
		return v
	}
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

type echoFamily struct {
	name, path string
	body       func(model string, stream bool) []byte
	header     func() http.Header
	allowed    []string // names of the family's list that a provider can fill
}

func echoFamilies() []echoFamily {
	return []echoFamily{
		{"openai", route, chat, authed, []string{"Openai-Echo", "X-Ratelimit-Echo", "X-Request-Id", "Retry-After"}},
		{"anthropic", anthropicRoute, messages, anthropicHdr, []string{"Anthropic-Echo", "Request-Id", "X-Should-Retry", "Retry-After"}},
	}
}

// TestTheAnswerNeverHoldsTheCredential: a header of the answer whose name or value holds the provider credential is
// dropped, and each occurrence in the body is as many asterisks, for every kind of answer of both families.
func TestTheAnswerNeverHoldsTheCredential(t *testing.T) {
	t.Parallel()
	stars := strings.Repeat("*", len(fixtures.CanaryProviderKey))
	for _, f := range echoFamilies() {
		for _, c := range []struct {
			name, contentType, format string
			status                    int
			stream                    bool
		}{
			{"an answer", "application/json", `{"id":"x","text":"%[1]s and %[1]s%[1]s"}`, 200, false},
			{"an error", "application/json", `{"error":{"message":"Incorrect API key provided: %[1]s"}}`, 401, false},
			{"another type", "text/plain", "%[1]s", 502, false},
			{"a stream", "text/event-stream", "event: a\ndata: {\"text\":\"%[1]s\"}\n\ndata: {\"text\":\"end %[1]s\"}\n\n", 200, true},
		} {
			t.Run(f.name+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				h := echoing(t, func(w http.ResponseWriter, r *http.Request) {
					got := credentialOf(r)
					for _, n := range f.allowed {
						w.Header().Set(n, "Bearer "+got)
					}
					w.Header().Set(f.allowed[0]+"-"+got, "named")
					w.Header().Set(f.allowed[0]+"-Kept", "kept")
					w.Header().Set("Content-Type", c.contentType)
					w.WriteHeader(c.status)
					_, _ = fmt.Fprintf(w, c.format, got)
				})
				got := h.send(t, http.MethodPost, f.path, f.body("fake-basic", c.stream), f.header())
				if got.status != c.status {
					t.Fatalf("status %d: %s", got.status, got.body)
				}
				if want := fmt.Sprintf(c.format, stars); string(got.body) != want {
					t.Errorf("the body is %q, want %q", got.body, want)
				}
				for n, v := range got.header {
					if strings.Contains(strings.ToLower(n+strings.Join(v, ",")), fixtures.CanaryProviderKey) {
						t.Errorf("the caller received the credential in the header %s", n)
					}
				}
				if got.header.Get(f.allowed[0]+"-Kept") != "kept" {
					t.Error("a header without the credential was dropped")
				}
				if l := got.header.Get("Content-Length"); l != "" && l != strconv.Itoa(len(got.body)) {
					t.Errorf("Content-Length %s for %d bytes", l, len(got.body))
				}
				if strings.Contains(h.logs.String(), fixtures.CanaryProviderKey) {
					t.Error("the log holds the credential")
				}
			})
		}
	}
}

// TestCredentialInPiecesOfAStream: the credential is recognised when the provider writes it in pieces, and what cannot
// begin it is given at once.
func TestCredentialInPiecesOfAStream(t *testing.T) {
	t.Parallel()
	for _, f := range echoFamilies() {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			next := make(chan struct{})
			h := echoing(t, func(w http.ResponseWriter, r *http.Request) {
				got := credentialOf(r)
				w.Header().Set("Content-Type", "text/event-stream")
				for _, piece := range []string{"data: {\"n\":1}\n\n", "data: " + got[:7], got[7:20], got[20:] + "\n\n", "data: " + got[:9] + "\n\n"} {
					_, _ = io.WriteString(w, piece)
					_ = http.NewResponseController(w).Flush()
					select {
					case <-next:
					case <-r.Context().Done():
						return
					}
				}
			})
			resp, err := h.request(ctx5(t), t, http.MethodPost, f.path, f.body("fake-basic", true), f.header())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			br := bufio.NewReader(resp.Body)
			if g := readEventWithin(t, br, 3*time.Second); g != "data: {\"n\":1}\n\n" {
				t.Fatalf("the first event is %q", g)
			}
			for range 3 {
				next <- struct{}{}
			}
			if g := readEventWithin(t, br, 3*time.Second); g != "data: "+strings.Repeat("*", len(fixtures.CanaryProviderKey))+"\n\n" {
				t.Fatalf("the second event is %q", g)
			}
			next <- struct{}{}
			if g := readEventWithin(t, br, 3*time.Second); g != "data: "+fixtures.CanaryProviderKey[:9]+"\n\n" {
				t.Fatalf("the third event is %q", g)
			}
			next <- struct{}{}
			if rest, err := io.ReadAll(br); err != nil || len(rest) != 0 {
				t.Errorf("after the last event: %q %v", rest, err)
			}
		})
	}
}

// piecemeal gives a text in pieces of random lengths, then the error.
type piecemeal struct {
	rest string
	rnd  *rand.Rand
	err  error
}

func (p *piecemeal) Read(b []byte) (int, error) {
	n := min(p.rnd.IntN(9), len(p.rest), len(b))
	copy(b, p.rest[:n])
	p.rest = p.rest[n:]
	if p.rest == "" && p.rnd.IntN(2) == 0 {
		return n, p.err
	}
	return n, nil
}

func (p *piecemeal) Close() error { return nil }

// TestMaskedReads: whatever the lengths of the reads on both sides, what comes out is the text with every occurrence
// of the credential as many asterisks, and the end of the source is the end of the body.
func TestMaskedReads(t *testing.T) {
	t.Parallel()
	rnd := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // the lengths of a test
	broken := errors.New("synthetic")
	for _, credential := range []string{"abacab", "aaaab", "********", "*a*a*b", "abcabcabd"} {
		for range 2000 {
			var text strings.Builder
			for text.Len() < 60 {
				if rnd.IntN(4) == 0 {
					text.WriteString(credential[:1+rnd.IntN(len(credential))])
				} else {
					text.WriteByte("abcd*"[rnd.IntN(5)])
				}
			}
			end := []error{io.EOF, broken}[rnd.IntN(2)]
			body := gateway.MaskBody(&piecemeal{rest: text.String(), rnd: rnd, err: end}, credential)
			var got strings.Builder
			var err error
			for err == nil {
				b := make([]byte, 1+rnd.IntN(30))
				var n int
				n, err = body.Read(b)
				got.Write(b[:n])
			}
			if want := strings.ReplaceAll(text.String(), credential, strings.Repeat("*", len(credential))); got.String() != want || !errors.Is(err, end) {
				t.Fatalf("%q in %q:\n got %q %v\nwant %q %v", credential, text.String(), got.String(), err, want, end)
			}
		}
	}
}

// BenchmarkMaskedBody is the cost of the search alone, for the answer of a plain call and for one of 1 MiB.
func BenchmarkMaskedBody(b *testing.B) {
	plain := string(fixtures.Read("chat_completion.json"))
	for name, text := range map[string]string{"plain": plain, "1MiB": strings.Repeat(plain, 1<<20/len(plain))} {
		b.Run(name, func(b *testing.B) {
			buf := make([]byte, 32<<10)
			b.SetBytes(int64(len(text)))
			b.ReportAllocs()
			for b.Loop() {
				body := gateway.MaskBody(io.NopCloser(strings.NewReader(text)), fixtures.CanaryProviderKey)
				for {
					if _, err := body.Read(buf); err != nil {
						break
					}
				}
			}
		})
	}
}
