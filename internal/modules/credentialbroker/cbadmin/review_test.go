package cbadmin_test

// What the review of the consent asked of the administration (sprint 15.3, sections 5.3 and 5.5).

import (
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/test/apitest"
)

// A started consent ends on the database's clock, on which it is read: a process whose clock is wrong changes nothing.
func TestConsentExpiresOnTheDatabaseClock(t *testing.T) {
	t.Parallel()
	w := newOrgWorld(t, true, apitest.WithBase(func(o *admin.BaseOptions) {
		o.Now = func() time.Time { return time.Now().Add(3 * time.Hour) }
	}))
	w.put(t, "crm-app", appBody())
	w.connect(t, "crm", "crm-app")
	r := w.do(t, "POST", w.path("crm", "consent"), nil)
	if r.Status != 200 {
		t.Fatalf("start: %d %s", r.Status, r.Body)
	}
	var s startJSON
	r.JSON(t, &s)
	if left := time.Until(s.ExpiresAt); left < 9*time.Minute || left > 10*time.Minute+10*time.Second {
		t.Errorf("expires in %v", left)
	}
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.connection_consent WHERE expires_at = $1`, s.ExpiresAt); n != 1 {
		t.Error("the answer does not say when the row ends")
	}
}

// The serial of an application's client secret grows with every write of the secret and with nothing else: a result
// obtained with a secret that was replaced is told apart from one obtained with the stored one.
func TestSecretSerial(t *testing.T) {
	t.Parallel()
	w := newOrgWorld(t, true)
	serial := func(what string, want int) {
		t.Helper()
		if n := w.count(t, `SELECT secret_version FROM pandokos.organization_oauth_application`); n != want {
			t.Errorf("%s: serial %d, want %d", what, n, want)
		}
	}
	w.put(t, "crm-app", appBody())
	serial("created", 1)
	w.put(t, "crm-app", appBody(obj{"client_secret": nil, "description": "another"}))
	serial("replaced without the secret", 1)
	w.put(t, "crm-app", appBody())
	serial("replaced with the secret", 2)
}
