package adminapi_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// both is the union of the owners' servers, as NewHandler takes it.
type both struct {
	adminapi.KernelServer
	adminapi.LlmGatewayServer
	adminapi.CredentialBrokerServer
	adminapi.PseudonymizationServer
}

func hooks() adminapi.Hooks {
	return adminapi.Hooks{
		Before: func(ctx context.Context, _ *http.Request, _ *adminapi.Operation, _ map[string]string) (context.Context, error) {
			return ctx, nil
		},
		Error:        errorHook,
		MaxBodyBytes: 1 << 20,
	}
}

// panicOf runs f and returns what it panicked with, "" when it did not.
func panicOf(f func()) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint(r)
		}
	}()
	f()
	return ""
}

// requestFor builds a request for an operation: path parameters take the first candidate their pattern
// accepts, a body is the empty object.
func requestFor(t *testing.T, op *adminapi.Operation) *http.Request {
	t.Helper()
	candidates := []string{tid, vk, pk, "acme", "openai", "inference", "default", "usd", "1", "oaaaaaaaaaaaaaaaa"}
	path := op.Path
	for _, p := range op.PathParams {
		v := ""
		for _, c := range candidates {
			if p.Pattern.MatchString(c) {
				v = c
				break
			}
		}
		if v == "" {
			t.Fatalf("%s: no candidate matches the pattern of {%s}", op.ID, p.Name)
		}
		path = strings.Replace(path, "{"+p.Name+"}", v, 1)
	}
	var body *strings.Reader
	if op.HasBody {
		body = strings.NewReader("{}")
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(op.Method, path, body)
	if op.HasBody {
		req.Header.Set("Content-Type", "application/json")
	}
	if op.Idempotent {
		req.Header.Set("Idempotency-Key", "k-1")
	}
	return req
}

// TestRoutesPerOwner is T-1387: every operation has an owner (170 of the kernel and 76 of llm-gateway);
// KernelRoutes and LlmGatewayRoutes together hold every operation once; NewRouter panics for a missing and
// for a doubled operation and names it; a request for each operation reaches the server that owns it and
// no other; the responses of NewRouter over two servers and of NewHandler over their union are equal.
func TestRoutesPerOwner(t *testing.T) {
	t.Parallel()
	count := map[string]int{}
	first := map[string]string{}
	for _, op := range adminapi.Operations {
		if op.Owner != "kernel" && op.Owner != "llm-gateway" && op.Owner != "credential-broker" && op.Owner != "pseudonymization" {
			t.Errorf("%s: owner %q", op.ID, op.Owner)
		}
		count[op.Owner]++
		if _, ok := first[op.Owner]; !ok {
			first[op.Owner] = op.ID
		}
	}
	if count["kernel"] != 178 || count["llm-gateway"] != 91 || count["credential-broker"] != 24 || count["pseudonymization"] != 25 {
		t.Fatalf("owners = %v, want kernel 178, llm-gateway 91, credential-broker 24 and pseudonymization 25", count)
	}

	k, g := &fake{got: map[string]any{}}, &fake{got: map[string]any{}}
	b := &fake{got: map[string]any{}}
	v := &fake{got: map[string]any{}}
	kr, gr, br := adminapi.KernelRoutes(k), adminapi.LlmGatewayRoutes(g), adminapi.CredentialBrokerRoutes(b)
	vr := adminapi.PseudonymizationRoutes(v)

	t.Run("a missing operation is named", func(t *testing.T) {
		t.Parallel()
		if msg := panicOf(func() { adminapi.NewRouter(hooks(), kr) }); !strings.Contains(msg, first["llm-gateway"]) {
			t.Errorf("without the gateway's routes the panic says %q, want it to name %s", msg, first["llm-gateway"])
		}
		if msg := panicOf(func() { adminapi.NewRouter(hooks(), gr) }); !strings.Contains(msg, first["kernel"]) {
			t.Errorf("without the kernel's routes the panic says %q, want it to name %s", msg, first["kernel"])
		}
		if msg := panicOf(func() { adminapi.NewRouter(hooks()) }); msg == "" {
			t.Error("a router with no routes was built")
		}
	})
	t.Run("a doubled operation is named", func(t *testing.T) {
		t.Parallel()
		if msg := panicOf(func() { adminapi.NewRouter(hooks(), kr, gr, kr) }); !strings.Contains(msg, first["kernel"]) {
			t.Errorf("with the kernel's routes twice the panic says %q, want it to name %s", msg, first["kernel"])
		}
		if msg := panicOf(func() { adminapi.NewRouter(hooks(), kr, gr, gr) }); !strings.Contains(msg, first["llm-gateway"]) {
			t.Errorf("with the gateway's routes twice the panic says %q, want it to name %s", msg, first["llm-gateway"])
		}
	})
	t.Run("the owners together hold every operation once", func(t *testing.T) {
		t.Parallel()
		if msg := panicOf(func() { adminapi.NewRouter(hooks(), kr, gr, br, vr) }); msg != "" {
			t.Fatalf("the routes of the owners were refused: %s", msg)
		}
	})
	t.Run("a request reaches the server that owns it and no other", func(t *testing.T) {
		reached := map[string]int{}
		h := adminapi.NewRouter(hooks(), kr, gr, br, vr)
		for i := range adminapi.Operations {
			op := &adminapi.Operations[i]
			k.reset()
			g.reset()
			b.reset()
			v.reset()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, requestFor(t, op))
			if rec.Code == http.StatusNotFound && strings.Contains(rec.Body.String(), `"not_found"`) {
				t.Errorf("%s: the router has no route for its own operation", op.ID)
			}
			servers := map[string]*fake{"kernel": k, "llm-gateway": g, "credential-broker": b, "pseudonymization": v}
			own := servers[op.Owner]
			for name, other := range servers {
				if name != op.Owner && other.last(op.ID) != nil {
					t.Errorf("%s (owner %s): the server of %s was called", op.ID, op.Owner, name)
				}
			}
			if own.last(op.ID) != nil {
				reached[op.Owner]++
			}
		}
		for _, o := range []string{"kernel", "llm-gateway"} {
			if reached[o] < 20 {
				t.Errorf("only %d operations of %s reached their server with an empty request: the test proves too little", reached[o], o)
			}
		}
	})
	t.Run("the router over two servers answers as the handler over the union", func(t *testing.T) {
		split := adminapi.NewRouter(hooks(), adminapi.KernelRoutes(k), adminapi.LlmGatewayRoutes(g), adminapi.CredentialBrokerRoutes(b),
			adminapi.PseudonymizationRoutes(v))
		union := adminapi.NewHandler(&both{k, g, b, v}, hooks())
		same := func(name string, mk func() *http.Request) {
			a, b := httptest.NewRecorder(), httptest.NewRecorder()
			split.ServeHTTP(a, mk())
			union.ServeHTTP(b, mk())
			if a.Code != b.Code || a.Body.String() != b.Body.String() || a.Header().Get("Content-Type") != b.Header().Get("Content-Type") {
				t.Errorf("%s: router %d %q, handler %d %q", name, a.Code, a.Body.String(), b.Code, b.Body.String())
			}
		}
		for i := range adminapi.Operations {
			op := &adminapi.Operations[i]
			same(op.ID, func() *http.Request { return requestFor(t, op) })
		}
		same("unknown route", func() *http.Request { return httptest.NewRequest("GET", "/v1/no/such/route", nil) })
		same("malformed identifier", func() *http.Request { return httptest.NewRequest("GET", "/v1/tenants/not-an-id", nil) })
		same("wrong media type", func() *http.Request {
			r := httptest.NewRequest("POST", "/v1/tenants", strings.NewReader("{}"))
			r.Header.Set("Content-Type", "text/plain")
			return r
		})
	})
}
