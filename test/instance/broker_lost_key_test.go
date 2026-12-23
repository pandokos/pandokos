package instance_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testutil"
)

// TestBrokerLostKeyRecovery is finding F-40: after the loss of the key-encryption key and the recovery script, every
// connection says what it misses, and writing it again is enough for its calls to work: no stored token that nothing
// can open is in the way, whatever its expiry.
func TestBrokerLostKeyRecovery(t *testing.T) {
	t.Parallel()
	b := newConsentBench(t)
	o := b.organization("a")
	_, key := b.account(o, "adapter", "connection-user")
	value := "upstream-" + random()
	b.inst.Canaries.Add(value)
	b.connection(o, "static", value, "--base-url", b.api.srv.URL, "--private", "--scheme", "bearer", "--all-service-accounts")
	b.application(o, "crm-app", b.idp.ClientID(), "read")
	b.connect(o, "person", "crm-app")
	b.connect(o, "started", "crm-app")
	b.consent(o, "person")
	b.start(o, "started")
	// A token with no expiry is never due, so nothing but its removal makes Pandokos ask for another.
	b.idp.SetExpiresIn(nil)
	b.clientCredentials(o, "machine", b.idp.LoopbackTokenURL(), true, b.api.srv.URL, "read")
	names := []string{"static", "machine", "person"}
	for _, name := range names {
		expect(t, name+" before the loss", b.get("/-/connections/"+name+"/x", key), 200, "")
	}

	// The loss: the installation stops, the script runs for the version, and serve starts with a new key.
	b.proc.Stop(t)
	script, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "deploy", "postgres", "recover-lost-kek.sql"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := b.db.Super(t).Exec(ctx, strings.ReplaceAll(string(script), ":'kek_version'", "'"+b.db.KEKVersion(t)+"'")); err != nil {
		t.Fatalf("the recovery script: %v", err)
	}
	b.proc = b.serve(append(b.extra, "PANDOKOS_VAULT_KEK_LOCAL_KEY_FILE="+testutil.WriteKEK(t))...)

	for _, name := range names {
		if status, _ := b.status(o, name); status != "no_credential" {
			t.Errorf("%s after the script: status %q, want no_credential", name, status)
		}
		expect(t, name+" after the script", b.get("/-/connections/"+name+"/x", key), 409, "no_credential")
	}

	// What the guide tells the tenant and the organization to do, and nothing else.
	fresh := "upstream-again-" + random()
	b.inst.Canaries.Add(fresh)
	for name, secret := range map[string]string{"static": fresh, "machine": b.idp.ClientSecret()} {
		b.cli(o.admin, "connection", "set-credential", "--tenant", o.tenant, "--secret-file", writeFile(t, "again", []byte(secret)), name)
		expect(t, name+" with its credential written again", b.get("/-/connections/"+name+"/x", key), 200, "")
		want := fresh
		if name == "machine" {
			issued := b.idp.Issued()
			want = issued[len(issued)-1]
		}
		if b.api.last(t).Get("Authorization") != "Bearer "+want {
			t.Errorf("%s: the external API did not get what was written or obtained after the recovery", name)
		}
	}
	b.application(o, "crm-app", b.idp.ClientID(), "read")
	if status, _ := b.status(o, "person"); status != "consent_required" {
		t.Errorf("person with the application's secret written again: status %q, want consent_required", status)
	}
	expect(t, "person with the application's secret written again", b.get("/-/connections/person/x", key), 409, "consent_required")
	for _, name := range []string{"person", "started"} {
		b.consent(o, name)
		expect(t, name+" after a new consent", b.get("/-/connections/"+name+"/x", key), 200, "")
	}
}
