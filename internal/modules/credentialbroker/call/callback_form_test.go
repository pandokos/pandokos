package call_test

// The dispatch of the return and the form of its request (sprint 15.3, section 5.6): T-1792 and T-1796.

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
)

// T-1792: exactly /-/oauth/callback, with and without a query, reaches the return without a Pandokos credential;
// any other target under /-/oauth is, to an authenticated caller, not found; without a return handler it is not found either.
func TestCallbackDispatch(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	var reached atomic.Int64
	b := newBroker(t, api, func(o *call.Options) {
		o.Callback = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reached.Add(1)
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			w.WriteHeader(http.StatusTeapot)
		})
	})
	send := func(b *broker, method, target string) answer {
		t.Helper()
		req := b.request(context.Background(), t, method, target, nil)
		req.Header.Del("Authorization")
		return b.send(t, req)
	}
	for _, c := range []struct {
		method, target string
		status         int
	}{
		{"GET", "/-/oauth/callback", 418}, {"GET", "/-/oauth/callback?state=s&code=c", 418}, {"POST", "/-/oauth/callback", 405},
	} {
		if a := send(b, c.method, c.target); a.Status != c.status {
			t.Errorf("%s %s: %d, want %d", c.method, c.target, a.Status, c.status)
		}
	}
	if reached.Load() != 3 {
		t.Errorf("the return was reached %d times, want 3", reached.Load())
	}
	for _, target := range []string{"/-/oauth/x", "/-/oauth/callback/x", "/-/oauth/callbackx", "/-/oauth/%63allback", "/-/oauth%2Fcallback"} {
		if a := b.do(t, "GET", target, ""); a.Status != 404 {
			t.Errorf("GET %s: %d, want 404", target, a.Status)
		}
	}
	bare := newBroker(t, api)
	if a := bare.do(t, "GET", "/-/oauth/callback", ""); a.Status != 404 {
		t.Errorf("without a return: %d, want 404", a.Status)
	}
	if reached.Load() != 3 {
		t.Error("another target reached the return")
	}
	apiAnswer(t, "a brokered call beside the return", b.get(t, "/x"), 200)
}

// T-1796: the form is checked before the database: with no database at all, anything outside it is 400 in the
// problem shape with the four headers, and nothing of the request is in the answer.
func TestCallbackForm(t *testing.T) {
	t.Parallel()
	m := &outcomes{}
	h := call.NewCallback(call.CallbackOptions{Logger: slog.New(slog.DiscardHandler), Metrics: m})
	state := strings.Repeat("s", 64)
	for what, query := range map[string]string{
		"nothing": "", "no state": "code=zzmark", "a short state": "state=" + state[1:] + "&code=zzmark", "a long state": "state=s" + state + "&code=zzmark",
		"an alphabet": "state=" + state[1:] + "%2B&code=zzmark", "state twice": "state=" + state + "&state=" + state + "&code=zzmark",
		"code twice": "state=" + state + "&code=zzmark&code=zzmark", "error twice": "state=" + state + "&error=zzmark&error=zzmark",
		"an empty code": "state=" + state + "&code=", "a control byte": "state=" + state + "&code=zzmark%0A", "a byte beyond ASCII": "state=" + state + "&code=%C3%A9",
		"a long code": "state=" + state + "&code=" + strings.Repeat("c", 2049), "a semicolon": "state=" + state + ";code=zzmark",
		"a broken escape": "state=" + state + "&code=%zz", "too long": "state=" + state + "&x=" + strings.Repeat("x", 4096),
	} {
		rec := func() (rec *httptest.ResponseRecorder) {
			rec = httptest.NewRecorder()
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("%s: the database was read", what)
				}
			}()
			r := httptest.NewRequest(http.MethodGet, "/-/oauth/callback", nil)
			r.URL.RawQuery, r.RequestURI = query, "/-/oauth/callback?"+query
			h.ServeHTTP(rec, r)
			return rec
		}()
		if rec.Code != 400 || rec.Header().Get("Location") != "" || !strings.Contains(rec.Body.String(), `"invalid_request"`) || strings.Contains(rec.Body.String(), "zzmark") {
			t.Errorf("%s: %d %s", what, rec.Code, rec.Body)
		}
		hardened(t, rec)
	}
	if m.last() != "invalid_request" {
		t.Errorf("counted as %q", m.last())
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/-/oauth/callback?state="+state+"&code=c", nil))
	if rec.Code != 405 {
		t.Errorf("POST: %d, want 405", rec.Code)
	}
}

// T-1796: a well-formed return with an unknown state is 400 and never a redirect; iss and other parameters change
// nothing.
func TestCallbackUnknownState(t *testing.T) {
	t.Parallel()
	w := newAppWorld(t)
	h := w.callback(t, &outcomes{})
	state := strings.Repeat("s", 64)
	for _, query := range []string{"state=" + state + "&code=c", "state=" + state + "&error=access_denied", "state=" + state} {
		rec := comeBack(h, query+"&iss=https%3A%2F%2Fzzmark.example.test")
		if rec.Code != 400 || rec.Header().Get("Location") != "" || !strings.Contains(rec.Body.String(), `"invalid_request"`) || strings.Contains(rec.Body.String(), "zzmark") {
			t.Errorf("%s: %d %s", query, rec.Code, rec.Body)
		}
		hardened(t, rec)
	}
	conn := w.consented(t, w.tid, "crm", w.app)
	s := w.start(t, w.tid, conn, returnAddress, 600)
	s.query.Set("iss", "https://zzmark.example.test")
	s.query.Set("error_uri", "https://zzmark.example.test")
	returned(t, "with an issuer and a parameter of its own", comeBack(h, s.query.Encode()), "")
}
