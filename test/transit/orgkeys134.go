//go:build sprint134

package transit

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/testutil"
)

const orgPrefix = "pandokos-org-"

// orgPolicy is a policy file of deploy/transit for a mount: the file as it is, with the mount transit replaced.
func orgPolicy(tb testing.TB, file, mount string) string {
	tb.Helper()
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(tb), "deploy", "transit", file))
	if err != nil {
		tb.Fatalf("the policy file of the repository: %v", err)
	}
	return strings.ReplaceAll(string(b), "transit/", mount+"/")
}

// orgToken is a token that has the policy of the installation's key (the file of ADR 0073) and the policy file of the
// organizations' keys given, and no other.
func orgToken(tb testing.TB, t Target, mount, key, file string) string {
	tb.Helper()
	text := PolicyText(tb, mount, key) + orgPolicy(tb, file, mount)
	return tokenOf(tb, t, text)
}

// orgProvider is a provider with the organizations' keys on, under the token.
func orgProvider(tb testing.TB, t Target, mount, key, token string) (*vault.TransitProvider, vault.OrganizationKeyService) {
	tb.Helper()
	p := Started(tb, t, &Options{Mount: mount, Key: key, Token: token, Adjust: func(o *vault.TransitOptions) { o.OrganizationKeyPrefix = orgPrefix }})
	svc := p.OrganizationKeys()
	if svc == nil {
		tb.Fatal("the provider has no service for the keys of organizations although the prefix is set")
	}
	return p, svc
}

func newOrgID(tb testing.TB) organization.ID {
	tb.Helper()
	id, err := organization.ParseID("0a0000" + randomName("")[1:7] + "-0000-4000-8000-000000000001")
	if err != nil {
		tb.Fatal(err)
	}
	return id
}

// RunOrganizationKeys is T-1612 and T-1613 (sprint 13.4): the named keys of the organizations through the provider,
// and the policy files held to what the provider sends, on the double, OpenBao and HashiCorp Vault alike.
func RunOrganizationKeys(t *testing.T, target Target) {
	aad := []byte("pandokos/organization-key/v1 conformance")
	setup := func(t *testing.T) (mount, key string, p *vault.TransitProvider, svc vault.OrganizationKeyService) {
		t.Helper()
		mount, key = NewKey(t, target)
		p, svc = orgProvider(t, target, mount, key, orgToken(t, target, mount, key, "pandokos-organization-keys-policy.hcl"))
		return mount, key, p, svc
	}

	t.Run("T-1612 create is idempotent and the key meets the requirements of ADR 0073 point 3", func(t *testing.T) {
		mount, _, _, svc := setup(t)
		name := svc.KeyName(newOrgID(t))
		if !strings.HasPrefix(name, orgPrefix) {
			t.Fatalf("the name %q does not start with the prefix", name)
		}
		if created, err := svc.EnsureKey(ctx(t), name); err != nil || !created {
			t.Fatalf("first EnsureKey: %v %v", created, err)
		}
		if created, err := svc.EnsureKey(ctx(t), name); err != nil || created {
			t.Fatalf("second EnsureKey: %v %v, want no creation", created, err)
		}
		_, out := target.Admin(t, http.MethodGet, mount+"/keys/"+name, nil)
		d := keyData(out)
		if d["type"] != "aes256-gcm96" || d["exportable"] != false || d["derived"] != false || d["allow_plaintext_backup"] != false {
			t.Errorf("the key made: %v, want aes256-gcm96, not exportable, not derived, no plaintext backup", d)
		}
	})

	t.Run("T-1612 a key of another type or an exportable one under the name is refused and kept", func(t *testing.T) {
		mount, _, _, svc := setup(t)
		other := svc.KeyName(newOrgID(t))
		admin(t, target, http.MethodPost, mount+"/keys/"+other, map[string]any{"type": "chacha20-poly1305"})
		if _, err := svc.EnsureKey(ctx(t), other); err == nil {
			t.Error("EnsureKey accepted a key that is not aes256-gcm96")
		}
		exportable := svc.KeyName(newOrgID(t))
		admin(t, target, http.MethodPost, mount+"/keys/"+exportable, map[string]any{"type": "aes256-gcm96", "exportable": true})
		if _, err := svc.EnsureKey(ctx(t), exportable); err == nil {
			t.Error("EnsureKey accepted an exportable key")
		}
		for _, n := range []string{other, exportable} {
			if status, _ := target.Admin(t, http.MethodGet, mount+"/keys/"+n, nil); status != http.StatusOK {
				t.Errorf("the key %s was replaced or removed: status %d", n, status)
			}
		}
	})

	t.Run("T-1612 encrypt and decrypt bind the associated data", func(t *testing.T) {
		_, _, _, svc := setup(t)
		name := svc.KeyName(newOrgID(t))
		if _, err := svc.EnsureKey(ctx(t), name); err != nil {
			t.Fatal(err)
		}
		plain := bytes.Repeat([]byte{0x2a}, 32)
		wrapped, err := svc.WrapWith(ctx(t), name, plain, aad)
		if err != nil || len(wrapped) <= 5 || wrapped[0] != 0x05 {
			t.Fatalf("WrapWith: %x %v", wrapped, err)
		}
		if back, err := svc.UnwrapWith(ctx(t), name, wrapped, aad); err != nil || !bytes.Equal(back, plain) {
			t.Fatalf("UnwrapWith: %v", err)
		}
		for what, other := range map[string][]byte{"other data": []byte("other"), "none": nil} {
			if got, err := svc.UnwrapWith(ctx(t), name, wrapped, other); !errors.Is(err, vault.ErrUnwrap) || got != nil {
				t.Errorf("%s: %x %v, want ErrUnwrap", what, got, err)
			}
		}
	})

	t.Run("T-1612 destroy, then decrypt fails; destroy of a missing key is success", func(t *testing.T) {
		mount, _, _, svc := setup(t)
		name := svc.KeyName(newOrgID(t))
		if _, err := svc.EnsureKey(ctx(t), name); err != nil {
			t.Fatal(err)
		}
		wrapped, err := svc.WrapWith(ctx(t), name, bytes.Repeat([]byte{7}, 32), aad)
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.DestroyKey(ctx(t), name); err != nil {
			t.Fatalf("DestroyKey: %v", err)
		}
		if status, _ := target.Admin(t, http.MethodGet, mount+"/keys/"+name, nil); status != http.StatusNotFound {
			t.Errorf("the key after the destroy: status %d, want 404", status)
		}
		if got, err := svc.UnwrapWith(ctx(t), name, wrapped, aad); err == nil || got != nil {
			t.Errorf("decrypt after the destroy: %x %v, want an error", got, err)
		}
		if err := svc.DestroyKey(ctx(t), name); err != nil {
			t.Errorf("DestroyKey of a missing key: %v, want success", err)
		}
		if err := svc.DestroyKey(ctx(t), svc.KeyName(newOrgID(t))); err != nil {
			t.Errorf("DestroyKey of a name never made: %v, want success", err)
		}
		if _, err := svc.EnsureKey(ctx(t), name); err != nil {
			t.Fatal(err)
		}
		if got, err := svc.UnwrapWith(ctx(t), name, wrapped, aad); err == nil || got != nil {
			t.Errorf("a key made again under the name opened the old value: %x %v", got, err)
		}
	})

	t.Run("T-1613 the file of the administration and the worker grants what the provider sends", func(t *testing.T) {
		mount, key, p, svc := setup(t)
		name := svc.KeyName(newOrgID(t))
		if _, err := svc.EnsureKey(ctx(t), name); err != nil {
			t.Fatalf("create: %v", err)
		}
		wrapped, err := svc.WrapWith(ctx(t), name, bytes.Repeat([]byte{9}, 32), aad)
		if err != nil {
			t.Fatalf("encrypt: %v", err)
		}
		if _, err := svc.UnwrapWith(ctx(t), name, wrapped, aad); err != nil {
			t.Fatalf("decrypt: %v", err)
		}
		if err := svc.DestroyKey(ctx(t), name); err != nil {
			t.Fatalf("destroy: %v", err)
		}
		if _, err := vault.Probe(ctx(t), p); err != nil {
			t.Errorf("the installation's key under the same token: %v", err)
		}
		token := orgToken(t, target, mount, key, "pandokos-organization-keys-policy.hcl")
		forbidden := map[string][3]any{
			"the installation key's config":  {http.MethodPost, "/keys/" + key + "/config", map[string]any{"deletion_allowed": true}},
			"delete the installation key":    {http.MethodDelete, "/keys/" + key, nil},
			"a name outside the prefix":      {http.MethodPost, "/keys/pandokos-other", map[string]any{"type": "aes256-gcm96"}},
			"the prefix without its dash":    {http.MethodPost, "/keys/pandokos-org", map[string]any{"type": "aes256-gcm96"}},
			"encrypt outside the prefix":     {http.MethodPost, "/encrypt/pandokos-other", map[string]any{"plaintext": "aGk="}},
			"export":                         {http.MethodGet, "/export/encryption-key/" + orgPrefix + "a", nil},
			"backup":                         {http.MethodGet, "/backup/" + orgPrefix + "a", nil},
			"list the keys":                  {http.MethodGet, "/keys", nil},
			"hmac with a name of the prefix": {http.MethodPost, "/hmac/" + orgPrefix + "a/sha2-256", map[string]any{"input": "aGk="}},
		}
		for what, c := range forbidden {
			if status, out := Raw(t, target, token, c[0].(string), mount+c[1].(string), c[2]); status != http.StatusForbidden {
				t.Errorf("%s: %d %v, want 403", what, status, out)
			}
		}
		if status, out := Raw(t, target, token, http.MethodPost, mount+"/encrypt/"+orgPrefix+"ghost", map[string]any{"plaintext": "aGk="}); status != http.StatusForbidden {
			t.Errorf("an encrypt on a key that does not exist: %d %v, want 403 (the file gives no create)", status, out)
		}
	})

	t.Run("T-1613 the file of the gateway only decrypts", func(t *testing.T) {
		mount, key, _, svc := setup(t)
		name := svc.KeyName(newOrgID(t))
		if _, err := svc.EnsureKey(ctx(t), name); err != nil {
			t.Fatal(err)
		}
		wrapped, err := svc.WrapWith(ctx(t), name, bytes.Repeat([]byte{5}, 32), aad)
		if err != nil {
			t.Fatal(err)
		}
		token := orgToken(t, target, mount, key, "pandokos-organization-keys-gateway-policy.hcl")
		_, gsvc := orgProvider(t, target, mount, key, token)
		if back, err := gsvc.UnwrapWith(ctx(t), name, wrapped, aad); err != nil || len(back) != 32 {
			t.Fatalf("the gateway's token does not decrypt: %v", err)
		}
		if _, err := gsvc.UnwrapWith(ctx(t), name, wrapped, []byte("other")); !errors.Is(err, vault.ErrUnwrap) {
			t.Errorf("other associated data: %v, want ErrUnwrap", err)
		}
		if _, err := gsvc.WrapWith(ctx(t), name, bytes.Repeat([]byte{5}, 32), aad); err == nil {
			t.Error("the gateway's token encrypts")
		}
		if _, err := gsvc.EnsureKey(ctx(t), gsvc.KeyName(newOrgID(t))); err == nil {
			t.Error("the gateway's token makes a key")
		}
		if err := gsvc.DestroyKey(ctx(t), name); err == nil {
			t.Error("the gateway's token destroys a key")
		}
		if status, _ := target.Admin(t, http.MethodGet, mount+"/keys/"+name, nil); status != http.StatusOK {
			t.Errorf("the key after the refused destroy: %d, want 200", status)
		}
		for what, c := range map[string][3]any{
			"describe":                   {http.MethodGet, "/keys/" + name, nil},
			"config":                     {http.MethodPost, "/keys/" + name + "/config", map[string]any{"deletion_allowed": true}},
			"delete":                     {http.MethodDelete, "/keys/" + name, nil},
			"encrypt":                    {http.MethodPost, "/encrypt/" + name, map[string]any{"plaintext": "aGk="}},
			"create":                     {http.MethodPost, "/keys/" + orgPrefix + "new", map[string]any{"type": "aes256-gcm96"}},
			"decrypt outside the prefix": {http.MethodPost, "/decrypt/pandokos-other", map[string]any{"ciphertext": "vault:v1:AAAA"}},
		} {
			if status, out := Raw(t, target, token, c[0].(string), mount+c[1].(string), c[2]); status != http.StatusForbidden {
				t.Errorf("gateway token, %s: %d %v, want 403", what, status, out)
			}
		}
	})
}
