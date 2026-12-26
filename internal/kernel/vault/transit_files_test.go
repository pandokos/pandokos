package vault_test

import (
	"net/http"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/kernel/vault/transittest"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

func strictFiles(o *vault.TransitOptions) { o.StrictSecretFiles = true }

func setMode(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// The files of the login are read again while the process runs. Asked to refuse a file that others can access,
// the provider refuses it at every reading, sends nothing of it, and keeps the token it has.
func TestLoginFilesOpenToOthers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not checked on Windows")
	}
	dek, aad := make([]byte, 32), []byte("aad")
	const failing = "key provider authentication failing"
	wantClass := func(t *testing.T, r *transitRig) {
		t.Helper()
		testutil.Eventually(t, 2*time.Second, "the line "+failing, func() bool { return len(r.logs.Find(t, failing)) >= 1 })
		if l := r.logs.Find(t, failing)[0]; l["error_class"] != "open_to_others" {
			t.Errorf("the line is %v", l)
		}
	}

	t.Run("at the start", func(t *testing.T) {
		for _, c := range []struct {
			method, operation string
			file              func(vaulttest.TransitFiles) string
		}{
			{"token", "lookup", func(f vaulttest.TransitFiles) string { return f.TokenFile }},
			{"approle", "login", func(f vaulttest.TransitFiles) string { return f.RoleIDFile }},
			{"approle", "login", func(f vaulttest.TransitFiles) string { return f.SecretIDFile }},
		} {
			r := newTransitRig(t, vaulttest.TransitSetup{Method: c.method, TTL: time.Hour}, strictFiles)
			setMode(t, c.file(r.f), 0o604)
			err := r.p.Start(ctx(t))
			if te, ok := transitErr(err); !ok || te.Class != "open_to_others" || te.Operation != c.operation {
				t.Errorf("%s: Start = %v", c.method, err)
			}
			if n := len(r.s.Requests()); n != 0 {
				t.Errorf("%s: %d requests", c.method, n)
			}
			setMode(t, c.file(r.f), 0o640)
			if err := r.p.Start(ctx(t)); err != nil {
				t.Errorf("%s: with the mode 0640: %v", c.method, err)
			}
			r.build(t)
			setMode(t, c.file(r.f), 0o604)
			if err := r.p.Start(ctx(t)); err != nil {
				t.Errorf("%s: not asked to refuse: %v", c.method, err)
			}
		}
	})

	t.Run("a new token at two thirds of the lifetime", func(t *testing.T) {
		c := newClock()
		r := newTransitRig(t, vaulttest.TransitSetup{TTL: 30 * time.Second, Renewable: true}, withClock(c), strictFiles)
		r.start(t, true)
		second := r.s.Namespace("").Token(transittest.TokenOptions{TTL: time.Minute, Renewable: true})
		writeFile(t, r.f.TokenFile, second+"\n")
		setMode(t, r.f.TokenFile, 0o644)
		r.advance(21 * time.Second)
		wantClass(t, r)
		if _, _, err := r.p.Wrap(ctx(t), dek, aad); err != nil || lastWrapToken(r.s) != r.f.Token {
			t.Errorf("a call with the token it had: %v", err)
		}
		for _, req := range r.s.Requests() {
			if req.Header.Get("X-Vault-Token") == second {
				t.Error("the token of the open file was sent")
			}
		}
		// Closed again, the file is taken at the next attempt.
		setMode(t, r.f.TokenFile, 0o600)
		r.advance(2 * time.Second)
		testutil.Eventually(t, 2*time.Second, "the new token to be adopted", func() bool {
			_, _, err := r.p.Wrap(ctx(t), dek, aad)
			return err == nil && lastWrapToken(r.s) == second
		})
	})

	t.Run("a new token after a refusal of the service", func(t *testing.T) {
		r := newTransitRig(t, vaulttest.TransitSetup{TTL: time.Hour, Renewable: true}, strictFiles)
		r.start(t, false)
		sc := r.s.Namespace("")
		sc.RevokeToken(r.f.Token)
		second := sc.Token(transittest.TokenOptions{TTL: time.Hour, Renewable: true})
		writeFile(t, r.f.TokenFile, second+"\n")
		setMode(t, r.f.TokenFile, 0o644)
		_, _, err := r.p.Wrap(ctx(t), dek, aad)
		if te, ok := transitErr(err); !ok || te.Class != "denied" {
			t.Errorf("Wrap = %v, want the refusal of the service", err)
		}
		wantClass(t, r)
	})

	t.Run("a login again", func(t *testing.T) {
		r := newTransitRig(t, vaulttest.TransitSetup{Method: "approle", TTL: 9 * time.Second, MaxTTL: 12 * time.Second}, withClock(newClock()), strictFiles)
		r.start(t, true)
		logins := func() int { return len(requestsOf(r.s, http.MethodPost, "/login")) }
		before := logins()
		r.advance(6 * time.Second)
		testutil.Eventually(t, 2*time.Second, "the renewal", func() bool { return r.s.Count(transittest.OpRenew) == 1 })
		renewalApplied(t, r, 6*time.Second)
		setMode(t, r.f.SecretIDFile, 0o644)
		r.advance(4 * time.Second) // a third of the first lifetime or less is left: the provider logs in again
		wantClass(t, r)
		if n := logins(); n != before {
			t.Errorf("%d logins with a file that others can access", n-before)
		}
		if _, _, err := r.p.Wrap(ctx(t), dek, aad); err != nil {
			t.Errorf("a call while the token is valid: %v", err)
		}
	})
}
