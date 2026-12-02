package topology

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testutil"
)

// parseScript reads testdata/contract.script: one call a line, "METHOD PATH KEY [JSON]", "WAIT d" between
// the segments (the pause before each segment is the duration given); the placeholders are replaced by vars.
func parseScript(tb testing.TB, vars map[string]string) (segs []Script, waits []time.Duration) {
	tb.Helper()
	b, err := os.ReadFile("testdata/contract.script")
	if err != nil {
		tb.Fatal(err)
	}
	waits = []time.Duration{0}
	var cur Script
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		for k, v := range vars {
			line = strings.ReplaceAll(line, "{"+k+"}", v)
		}
		if strings.HasPrefix(line, "WAIT ") {
			d, err := time.ParseDuration(strings.TrimSpace(strings.TrimPrefix(line, "WAIT ")))
			if err != nil {
				tb.Fatalf("the script line %q: %v", line, err)
			}
			segs, cur = append(segs, cur), nil
			waits = append(waits, d)
			continue
		}
		f := strings.SplitN(line, " ", 4)
		if len(f) < 3 {
			tb.Fatalf("the script line %q has fewer than three fields", line)
		}
		c := Call{Method: f[0], Path: f[1], Key: f[2]}
		if c.Key == "-" {
			c.Key = ""
		}
		if len(f) == 4 {
			var body any
			if err := json.Unmarshal([]byte(f[3]), &body); err != nil {
				tb.Fatalf("the body of %q: %v", line, err)
			}
			c.Body = body
		}
		cur = append(cur, c)
	}
	return append(segs, cur), waits
}

// webhook starts a destination of events and returns its URL and the number of bodies it received.
func webhook(tb testing.TB) (url string, received func() int) {
	tb.Helper()
	var mu sync.Mutex
	n := 0
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		n++
		mu.Unlock()
		rw.WriteHeader(http.StatusNoContent)
	}))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		tb.Fatal(err)
	}
	srv.Listener = ln
	srv.Start()
	tb.Cleanup(srv.Close)
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	return "http://localhost:" + port + "/hook", func() int { mu.Lock(); defer mu.Unlock(); return n }
}

// The principal cache of the gateway lives 2 s (the minimum of the key is 1 s), so a WAIT of 3 s after a
// revocation is past the bound of ADR 0030 whatever the topology and the load.
var jobEnv = []string{"PANDOKOS_CACHE_PRINCIPAL_TTL=2s", "PANDOKOS_REPORTS_ROLLUP_INTERVAL=10s", "PANDOKOS_TENANT_DELETION_INTERVAL=10s", "PANDOKOS_TENANT_DELETION_GRACE_PERIOD=0s", "PANDOKOS_EVENTS_RETENTION_INTERVAL=10s"}

// runContract runs the script against a world built by build and returns the transcript and the events the
// destination received.
func runContract(t *testing.T, build func(w *World)) (Transcript, int) {
	w := New(t)
	build(w)
	w.Catalogue()
	tn := w.AddTenant("contract")
	hook, received := webhook(t)
	keys := map[string]string{"platform": fileValue(t, w.Inst.PlatformKey), "admin": fileValue(t, tn.Admin), "inference": tn.Key}
	segs, waits := parseScript(t, map[string]string{"tenant": tn.ID, "sa": tn.SA, "keyid": tn.KeyID, "cred": tn.CredentialID,
		"month": time.Now().UTC().Format("2006-01"), "admin_user": w.AdminUser, "admin_password": w.AdminPassword, "hook": hook})
	var out Transcript
	for i, s := range segs {
		if i > 0 {
			time.Sleep(waits[i])
		}
		out = append(out, w.Run(s, keys)...)
	}
	// An event of the usage the script made, delivered by the relay of the worker.
	testutil.Eventually(t, 90*time.Second, "an event to reach the destination", func() bool { return received() > 0 })
	return out, received()
}

func fileValue(tb testing.TB, path string) string {
	tb.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

// TestContractIsTopologyIndependent is T-1243, the differential test of OPS-05 ("the API contract does not
// depend on the topology"): one script of about sixty calls runs against one process with every role and
// against a gateway, an admin and a worker process, each on its own database and store prefix, and the two
// transcripts (method, path, status, the problem's code, the normalized shape of the body) are equal.
func TestContractIsTopologyIndependent(t *testing.T) {
	t.Parallel()
	var one, three Transcript
	var eventsOne, eventsThree int
	t.Run("one process", func(t *testing.T) {
		t.Parallel()
		one, eventsOne = runContract(t, func(w *World) { w.Start("gateway,admin,worker", jobEnv...) })
	})
	t.Run("three processes", func(t *testing.T) {
		t.Parallel()
		three, eventsThree = runContract(t, func(w *World) {
			w.Start("admin", jobEnv...)
			w.Start("worker", jobEnv...)
			w.Start("gateway", jobEnv...)
		})
	})
	t.Cleanup(func() {
		if t.Failed() {
			return
		}
		if len(one) < 55 {
			t.Errorf("the script made %d calls, want about sixty", len(one))
		}
		if len(one) != len(three) {
			t.Fatalf("the transcripts differ in length: %d and %d", len(one), len(three))
		}
		for i := range one {
			a, _ := json.Marshal(one[i])
			b, _ := json.Marshal(three[i])
			if string(a) != string(b) {
				t.Errorf("call %d differs\n one process:    %s\n three processes: %s", i, a, b)
			}
		}
		if eventsOne == 0 || eventsThree == 0 {
			t.Errorf("events delivered: %d with one process, %d with three", eventsOne, eventsThree)
		}
	})
}
