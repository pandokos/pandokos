package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testutil"
)

// providerAddress is a server at an address of its own that answers every chat completion and keeps the credentials it was
// sent.
type providerAddress struct {
	*httptest.Server
	mu   sync.Mutex
	seen []string
}

func newProviderAddress(t *testing.T) *providerAddress {
	t.Helper()
	d := &providerAddress{}
	d.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		d.seen = append(d.seen, r.Header.Get("Authorization"))
		d.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(fixtures.Read("chat_completion.json"))
	}))
	t.Cleanup(d.Close)
	return d
}

// addressed is what these tests read of a credential's metadata.
type addressed struct {
	ID      string `json:"id"`
	BaseURL string `json:"base_url"`
	Private bool   `json:"private"`
}

func decodeInto(t *testing.T, out string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(out), v); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func (d *providerAddress) received() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.seen)
}

// TestCredentialGoesToItsAddressOnly: a stored provider credential is sent to the address it was entered for. When the
// default endpoint of the provider is another one, by any of the ways the catalogue has, the calls of every tenant are
// refused and nothing is sent, until the tenant enters the credential for the new address or the address is back.
func TestCredentialGoesToItsAddressOnly(t *testing.T) {
	t.Parallel()
	up := fakeprovider.New(t)
	p := startBinary(t, opts{level: "info", up: up})
	a, b := p.newCaller(t, "address-one"), p.newCaller(t, "address-two")
	boot := p.bootstrap(t)
	other := newProviderAddress(t)

	// A key of the first tenant that is pinned to its credential.
	var mine struct{ Items []addressed }
	decodeInto(t, p.mustCLI(t, a.adminFile, "credential", "list", "-o", "json"), &mine)
	if len(mine.Items) != 1 {
		t.Fatalf("credentials %+v", mine.Items)
	}
	_, pinned := p.newInferenceKey(t, a.adminFile, a.id, "--credential", mine.Items[0].ID)

	refused := func(t *testing.T, what string) {
		t.Helper()
		p.waitStatus(t, pinned, http.StatusConflict)
		for _, c := range []callerTenant{a, b} {
			p.waitStatus(t, c.key, http.StatusConflict)
			status, text := p.chatCall(t, c.key, fakeprovider.ModelBasic, true)
			assertPandokosError(t, what, status, text, http.StatusConflict, "no_credential")
			if !strings.Contains(text, "was entered for another address") {
				t.Errorf("%s: the answer does not say why: %s", what, text)
			}
			got := p.capabilityOf(t, c.adminFile, c.id, "openai", fakeprovider.ModelBasic)
			if got.Callable || !slices.Equal(got.Reasons, []string{"credential_address"}) || got.Checks.Credential != adminapi.CredentialAvailabilityActive {
				t.Errorf("%s: the capability check says %+v", what, got)
			}
		}
		if got := other.received(); len(got) != 0 {
			t.Errorf("%s: the other address received %d requests", what, len(got))
		}
	}
	served := func(t *testing.T) {
		t.Helper()
		for _, c := range []callerTenant{a, b} {
			p.waitStatus(t, c.key, http.StatusOK)
		}
		p.waitStatus(t, pinned, http.StatusOK)
	}
	served(t)

	t.Run("the base URL changes and comes back", func(t *testing.T) {
		p.useEndpoint(t, boot, "openai", other.URL)
		refused(t, "after the change")
		p.useEndpoint(t, boot, "openai", up.URL())
		served(t)
	})
	t.Run("another endpoint is created as the default", func(t *testing.T) {
		p.mustCLI(t, boot, "endpoint", "create", "--base-url", other.URL, "--private", "--default", "openai", "second")
		refused(t, "after the creation")
		p.mustCLI(t, boot, "endpoint", "update", "--default", "openai", "default")
		served(t)
		p.mustCLI(t, boot, "endpoint", "update", "--default", "openai", "second")
		refused(t, "after the default moved")
	})
	t.Run("the endpoints are removed and one is created", func(t *testing.T) {
		p.mustCLI(t, boot, "endpoint", "delete", "openai", "default")
		p.mustCLI(t, boot, "endpoint", "delete", "openai", "second")
		p.waitStatus(t, a.key, http.StatusNotFound)
		p.mustCLI(t, boot, "endpoint", "create", "--base-url", other.URL, "--private", "openai", "default")
		refused(t, "after the new first endpoint")
	})
	t.Run("the credential is entered for the new address", func(t *testing.T) {
		var list struct{ Items []addressed }
		decodeInto(t, p.mustCLI(t, a.adminFile, "credential", "list", "-o", "json"), &list)
		if len(list.Items) != 1 || list.Items[0].BaseURL != up.URL() || !list.Items[0].Private {
			t.Fatalf("the credential before: %+v", list.Items)
		}
		dir := filepath.Join(t.TempDir(), "export")
		p.mustCLI(t, a.adminFile, "tenant-export", "--tenant", a.id, "--out", dir)
		exported := false
		files, _ := filepath.Glob(filepath.Join(dir, "*"))
		for _, f := range files {
			content, err := os.ReadFile(f)
			exported = exported || err == nil && strings.Contains(string(content), `"base_url":"`+up.URL()+`"`)
		}
		if !exported {
			t.Error("the export of the tenant does not say what address the credential is for")
		}
		const value = "synthetic-value-for-the-new-address"
		out := p.mustCLI(t, a.adminFile, "credential", "replace", "--secret-file", testutil.WriteSecret(t, "replacement", value), "-o", "json", list.Items[0].ID)
		var got addressed
		if decodeInto(t, out, &got); got.BaseURL != other.URL || !got.Private {
			t.Errorf("the credential after: %+v", got)
		}
		p.waitStatus(t, a.key, http.StatusOK)
		p.waitStatus(t, pinned, http.StatusOK)
		for _, h := range other.received() {
			if h != "Bearer "+value {
				t.Errorf("the new address received %q", h)
			}
		}
		if status, _ := p.chatCall(t, b.key, fakeprovider.ModelBasic, false); status != http.StatusConflict {
			t.Errorf("the other tenant, which entered nothing: %d", status)
		}
	})

	lines := 0
	for _, l := range completeLines(p.stdout, "request") {
		if l["credential_reason"] == "other_address" && l["error_code"] == "no_credential" && l["endpoint"] != nil {
			lines++
		}
	}
	if lines == 0 {
		t.Error("no request line has the reason of the refusal")
	}
	if strings.Contains(p.stdout.String()+p.stderr.String(), fixtures.CanaryCredential) {
		t.Error("the log holds a credential")
	}
}
