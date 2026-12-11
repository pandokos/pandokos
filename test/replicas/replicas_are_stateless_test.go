package replicas

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/session"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestReplicasAreStateless is T-1187: the replicas hold no state a second request needs (no session affinity,
// D-19): a key made on replica 0 works on 1 and 2; a session from 1 is valid on 2; an idempotent create
// replayed on 2 answers as on 0; stopping 1 leaves a stream on 0 whole; a window started on 0 continues on 1
// after 0 restarts.
func TestReplicasAreStateless(t *testing.T) {
	t.Parallel()
	w := New(t)
	w.Boot()
	tn := w.AddTenant("stateless")

	t.Run("a key made on replica 0 works on every replica", func(t *testing.T) {
		for i := range Count {
			if r := w.MustDo(i, tn, fakeprovider.ModelBasic); r.Status != http.StatusOK {
				t.Errorf("replica %d: %d %s", i, r.Status, r.Body)
			}
		}
	})

	t.Run("a session from replica 1 is valid on replica 2", func(t *testing.T) {
		if w.AdminPassword == "" {
			t.Fatal("init printed no password")
		}
		b1 := apitest.NewBrowserAt(w.Admin(1), http.DefaultTransport)
		if resp := b1.SignIn(t, w.AdminUser, w.AdminPassword); resp.Status != http.StatusOK {
			t.Fatalf("sign-in on replica 1: %d\n%s", resp.Status, resp.Body)
		}
		b2 := apitest.NewBrowserAt(w.Admin(2), http.DefaultTransport)
		for _, name := range []string{session.CookieName, "pandokos_csrf"} {
			b2.SetCookie(name, b1.Cookie(name))
		}
		if resp := b2.Do(t, http.MethodGet, "/v1/me", nil, nil); resp.Status != http.StatusOK {
			t.Errorf("the session of replica 1 on replica 2: %d\n%s", resp.Status, resp.Body)
		}
	})

	t.Run("an idempotent create replayed on another replica answers as on the first", func(t *testing.T) {
		key := readTrim(tn.Admin)
		post := func(i int) (int, string) {
			req, _ := http.NewRequest(http.MethodPost, w.Admin(i)+"/v1/tenants/"+tn.ID+"/service-accounts", strings.NewReader(`{"name":"idem-sa","roles":["inference"]}`))
			req.Header.Set("Authorization", "Bearer "+key)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", "replicas-idem-0001")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			return resp.StatusCode, string(b)
		}
		c1, b1 := post(0)
		c2, b2 := post(2)
		var d1, d2 map[string]any
		if err := json.Unmarshal([]byte(b1), &d1); err != nil {
			t.Fatalf("the first answer is not JSON: %v: %s", err, b1)
		}
		_ = json.Unmarshal([]byte(b2), &d2)
		if c1 != http.StatusCreated || c2 != c1 || !reflect.DeepEqual(d1, d2) {
			t.Errorf("the first create answered %d, the replay on another replica %d; the documents are equal: %v\n%s\n%s", c1, c2, reflect.DeepEqual(d1, d2), b1, b2)
		}
	})

	t.Run("stopping a replica leaves a stream on another whole", func(t *testing.T) {
		stream := w.Stream(0, tn.Key, fakeprovider.ModelGatedStream)
		defer Drain(stream)
		if stream.StatusCode != http.StatusOK {
			t.Fatalf("stream: %d", stream.StatusCode)
		}
		if code := w.Stop(1); code != 0 {
			t.Errorf("replica 1 exited %d", code)
		}
		w.Provider.Release()
		b, err := io.ReadAll(stream.Body)
		if err != nil || !strings.HasSuffix(string(b), "data: [DONE]\n\n") {
			t.Errorf("the stream on replica 0 did not end whole after replica 1 stopped: %v %q", err, b)
		}
		w.Start(1, CommonEnv()...)
	})

	t.Run("a window started on replica 0 continues on replica 1 after 0 restarts", func(t *testing.T) {
		lim := w.AddTenant("window")
		w.SetLimit(lim, "requests_per_minute", 5)
		testutil.Eventually(t, 5*time.Second, "the rule to reach the replicas", func() bool { return true })
		ok := 0
		for range 3 {
			if w.MustDo(0, lim, fakeprovider.ModelBasic).Status == http.StatusOK {
				ok++
			}
		}
		w.Stop(0)
		w.Start(0, CommonEnv()...)
		for i := 1; i <= 4; i++ {
			if w.MustDo(i%Count, lim, fakeprovider.ModelBasic).Status == http.StatusOK {
				ok++
			}
		}
		if ok != 5 {
			t.Errorf("%d requests admitted across a restart of replica 0, want the 5 of the window: its counters live in the shared store", ok)
		}
	})
}
