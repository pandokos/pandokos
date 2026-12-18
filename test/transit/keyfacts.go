package transit

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// KeyFactsPolicy returns the policy text of a token for the paths and capabilities given as "path=cap,cap" under the mount.
func keyFactsPolicy(mount string, stanzas ...string) string {
	var b strings.Builder
	for _, s := range stanzas {
		path, caps, _ := strings.Cut(s, "=")
		var list []string
		for _, c := range strings.Split(caps, ",") {
			list = append(list, fmt.Sprintf("%q", c))
		}
		fmt.Fprintf(&b, "path %q { capabilities = [%s] }\n", mount+"/"+path, strings.Join(list, ", "))
	}
	return b.String()
}

func tokenOf(tb testing.TB, t Target, policy string) string {
	tb.Helper()
	name := randomName("pdk-facts")
	admin(tb, t, http.MethodPut, "sys/policies/acl/"+name, map[string]any{"policy": policy})
	data := admin(tb, t, http.MethodPost, "auth/token/create", map[string]any{"policies": []string{name}, "no_default_policy": true})
	auth, _ := data["auth"].(map[string]any)
	tok, _ := auth["client_token"].(string)
	if tok == "" {
		tb.Fatalf("no token in the answer: %v", data)
	}
	return tok
}

func keyData(m map[string]any) map[string]any {
	d, _ := m["data"].(map[string]any)
	return d
}

func firstError(m map[string]any) string {
	list, _ := m["errors"].([]any)
	if len(list) == 0 {
		return ""
	}
	s, _ := list[0].(string)
	return s
}

// RunKeyFacts is T-1612 and T-1613 at the level of the requests (sprint 13.4, R-6): what the key service does with the
// requests the provider sends to make, configure and delete a key under a prefix, held on the double, OpenBao and
// HashiCorp Vault alike. The part that makes the provider send them is C2; these are the facts it builds on.
func RunKeyFacts(t *testing.T, target Target) {
	newMount := func(t *testing.T) string {
		t.Helper()
		mount := randomName("pdk")
		admin(t, target, http.MethodPost, "sys/mounts/"+mount, map[string]any{"type": "transit"})
		return mount
	}
	prefixPolicy := func(mount string, caps string) string {
		return keyFactsPolicy(mount, "keys/pdk-org-*="+caps, "keys/pdk-org-*/config=update",
			"encrypt/pdk-org-*=update", "decrypt/pdk-org-*=update")
	}
	create := func(t *testing.T, token, mount, name string) (int, map[string]any) {
		t.Helper()
		return Raw(t, target, token, http.MethodPost, mount+"/keys/"+name, map[string]any{"type": "aes256-gcm96"})
	}

	t.Run("a key is created with POST keys/NAME and the update capability; create alone does not do it", func(t *testing.T) {
		mount := newMount(t)
		updater := tokenOf(t, target, keyFactsPolicy(mount, "keys/pdk-org-*=update,read"))
		creator := tokenOf(t, target, keyFactsPolicy(mount, "keys/pdk-org-*=create,read"))
		if status, out := create(t, creator, mount, "pdk-org-a"); status != http.StatusForbidden {
			t.Errorf("a token with create and no update makes a key: %d %v, want 403", status, out)
		}
		status, out := create(t, updater, mount, "pdk-org-a")
		if status != http.StatusOK {
			t.Fatalf("a token with update makes a key: %d %v", status, out)
		}
		if d := keyData(out); d["type"] != "aes256-gcm96" || d["deletion_allowed"] != false || d["exportable"] != false || d["derived"] != false {
			t.Errorf("the key as the creation describes it: %v", d)
		}
	})

	t.Run("creating an existing key answers 200 with the key as it is, whatever type is asked", func(t *testing.T) {
		mount := newMount(t)
		updater := tokenOf(t, target, keyFactsPolicy(mount, "keys/pdk-org-*=update,read"))
		if status, out := Raw(t, target, updater, http.MethodPost, mount+"/keys/pdk-org-a", map[string]any{"type": "chacha20-poly1305"}); status != http.StatusOK {
			t.Fatalf("first create: %d %v", status, out)
		}
		status, out := create(t, updater, mount, "pdk-org-a")
		if status != http.StatusOK || keyData(out)["type"] != "chacha20-poly1305" {
			t.Errorf("a second create with another type: %d %v, want 200 and the type the key has (the provider must describe and check it)", status, keyData(out)["type"])
		}
	})

	t.Run("reading a key needs read, and the description tells what the requirements of ADR 0073 need", func(t *testing.T) {
		mount := newMount(t)
		updater := tokenOf(t, target, keyFactsPolicy(mount, "keys/pdk-org-*=update"))
		reader := tokenOf(t, target, keyFactsPolicy(mount, "keys/pdk-org-*=read"))
		create(t, updater, mount, "pdk-org-a")
		if status, _ := Raw(t, target, updater, http.MethodGet, mount+"/keys/pdk-org-a", nil); status != http.StatusForbidden {
			t.Errorf("describe without read: %d, want 403", status)
		}
		status, out := Raw(t, target, reader, http.MethodGet, mount+"/keys/pdk-org-a", nil)
		d := keyData(out)
		for _, k := range []string{"type", "exportable", "allow_plaintext_backup", "derived", "deletion_allowed", "latest_version", "min_decryption_version", "supports_encryption", "supports_decryption", "keys"} {
			if _, ok := d[k]; !ok {
				t.Errorf("the description has no %q: %d %v", k, status, d)
			}
		}
	})

	t.Run("a delete needs deletion_allowed through keys/NAME/config; a missing key answers 400, not 404", func(t *testing.T) {
		mount := newMount(t)
		full := tokenOf(t, target, prefixPolicy(mount, "update,read,delete"))
		create(t, full, mount, "pdk-org-a")
		status, out := Raw(t, target, full, http.MethodDelete, mount+"/keys/pdk-org-a", nil)
		if status != http.StatusBadRequest || !strings.Contains(firstError(out), "deletion is not allowed") {
			t.Errorf("a delete before deletion_allowed: %d %v, want 400 and a message that says deletion is not allowed", status, out)
		}
		if status, out := Raw(t, target, full, http.MethodPost, mount+"/keys/pdk-org-a/config", map[string]any{"deletion_allowed": true}); status != http.StatusOK || keyData(out)["deletion_allowed"] != true {
			t.Fatalf("config deletion_allowed: %d %v", status, out)
		}
		if status, out := Raw(t, target, full, http.MethodDelete, mount+"/keys/pdk-org-a", nil); status != http.StatusNoContent {
			t.Errorf("the delete: %d %v, want 204", status, out)
		}
		if status, _ := Raw(t, target, full, http.MethodGet, mount+"/keys/pdk-org-a", nil); status != http.StatusNotFound {
			t.Errorf("describe after the delete: %d, want 404", status)
		}
		status, out = Raw(t, target, full, http.MethodDelete, mount+"/keys/pdk-org-a", nil)
		if status != http.StatusBadRequest || !strings.Contains(firstError(out), "not found") {
			t.Errorf("a delete of a missing key: %d %v, want 400 and a message that says not found (so the provider describes first: 404 is the proof that it is gone)", status, out)
		}
		if status, out := Raw(t, target, full, http.MethodPost, mount+"/keys/pdk-org-missing/config", map[string]any{"deletion_allowed": true}); status != http.StatusBadRequest {
			t.Errorf("config of a missing key: %d %v, want 400", status, out)
		}
	})

	t.Run("a decrypt after the delete fails and a recreated key does not open it", func(t *testing.T) {
		mount := newMount(t)
		full := tokenOf(t, target, prefixPolicy(mount, "update,read,delete"))
		create(t, full, mount, "pdk-org-a")
		status, out := Raw(t, target, full, http.MethodPost, mount+"/encrypt/pdk-org-a", map[string]any{"plaintext": "aGk=", "associated_data": "YWQ="})
		ct, _ := keyData(out)["ciphertext"].(string)
		if status != http.StatusOK || !strings.HasPrefix(ct, "vault:v1:") {
			t.Fatalf("encrypt: %d %v", status, out)
		}
		Raw(t, target, full, http.MethodPost, mount+"/keys/pdk-org-a/config", map[string]any{"deletion_allowed": true})
		Raw(t, target, full, http.MethodDelete, mount+"/keys/pdk-org-a", nil)
		body := map[string]any{"ciphertext": ct, "associated_data": "YWQ="}
		if status, out := Raw(t, target, full, http.MethodPost, mount+"/decrypt/pdk-org-a", body); status != http.StatusBadRequest {
			t.Errorf("decrypt after the delete: %d %v, want 400", status, out)
		}
		create(t, full, mount, "pdk-org-a")
		if status, out := Raw(t, target, full, http.MethodPost, mount+"/decrypt/pdk-org-a", body); status != http.StatusBadRequest {
			t.Errorf("decrypt with a key made again under the name: %d %v, want 400", status, out)
		}
	})

	t.Run("a path with a trailing star bounds every request to the prefix", func(t *testing.T) {
		mount := newMount(t)
		full := tokenOf(t, target, prefixPolicy(mount, "update,read,delete"))
		admin(t, target, http.MethodPost, mount+"/keys/pdk-installation", map[string]any{"type": "aes256-gcm96"})
		for name, c := range map[string][3]any{
			"the installation's key": {http.MethodPost, "/keys/pdk-installation/config", map[string]any{"deletion_allowed": true}},
			"encrypt with it":        {http.MethodPost, "/encrypt/pdk-installation", map[string]any{"plaintext": "aGk="}},
			"decrypt with it":        {http.MethodPost, "/decrypt/pdk-installation", map[string]any{"ciphertext": "vault:v1:AAAA"}},
			"delete it":              {http.MethodDelete, "/keys/pdk-installation", nil},
			"a name that continues the prefix without the dash": {http.MethodPost, "/keys/pdk-orgs", map[string]any{"type": "aes256-gcm96"}},
			"a name that is the prefix without its dash":        {http.MethodPost, "/keys/pdk-org", map[string]any{"type": "aes256-gcm96"}},
			"hmac with a name of the prefix":                    {http.MethodPost, "/hmac/pdk-org-a/sha2-256", map[string]any{"input": "aGk="}},
			"export":                                            {http.MethodGet, "/export/encryption-key/pdk-org-a", nil},
			"backup":                                            {http.MethodGet, "/backup/pdk-org-a", nil},
			"list the keys":                                     {http.MethodGet, "/keys", nil},
		} {
			if status, out := Raw(t, target, full, c[0].(string), mount+c[1].(string), c[2]); status != http.StatusForbidden {
				t.Errorf("%s: %d %v, want 403", name, status, out)
			}
		}
		if status, out := Raw(t, target, full, http.MethodPost, mount+"/keys/pdk-org-"+randomName("n"), map[string]any{"type": "aes256-gcm96"}); status != http.StatusOK {
			t.Errorf("a name under the prefix: %d %v, want 200", status, out)
		}
	})

	t.Run("the policy of the prefix also covers rotate, so the files name what the provider sends and no more", func(t *testing.T) {
		mount := newMount(t)
		full := tokenOf(t, target, prefixPolicy(mount, "update,read,delete"))
		create(t, full, mount, "pdk-org-a")
		if status, out := Raw(t, target, full, http.MethodPost, mount+"/keys/pdk-org-a/rotate", nil); status != http.StatusOK {
			t.Errorf("rotate under the star: %d %v, want 200: the star is a prefix of every path below it", status, out)
		}
	})

	t.Run("an encrypt with update only does not create a key; the root token's does", func(t *testing.T) {
		mount := newMount(t)
		full := tokenOf(t, target, prefixPolicy(mount, "update,read,delete"))
		if status, out := Raw(t, target, full, http.MethodPost, mount+"/encrypt/pdk-org-ghost", map[string]any{"plaintext": "aGk="}); status != http.StatusForbidden {
			t.Errorf("encrypt on a missing key with update only: %d %v, want 403", status, out)
		}
		if status, _ := target.Admin(t, http.MethodGet, mount+"/keys/pdk-org-ghost", nil); status != http.StatusNotFound {
			t.Errorf("the key exists after the refused encrypt: %d", status)
		}
	})

	t.Run("the gateway's policy decrypts under the prefix and does nothing else", func(t *testing.T) {
		mount := newMount(t)
		full := tokenOf(t, target, prefixPolicy(mount, "update,read,delete"))
		gateway := tokenOf(t, target, keyFactsPolicy(mount, "decrypt/pdk-org-*=update"))
		create(t, full, mount, "pdk-org-a")
		_, out := Raw(t, target, full, http.MethodPost, mount+"/encrypt/pdk-org-a", map[string]any{"plaintext": "aGk=", "associated_data": "YWQ="})
		ct, _ := keyData(out)["ciphertext"].(string)
		status, out := Raw(t, target, gateway, http.MethodPost, mount+"/decrypt/pdk-org-a", map[string]any{"ciphertext": ct, "associated_data": "YWQ="})
		if status != http.StatusOK || keyData(out)["plaintext"] != "aGk=" {
			t.Errorf("the gateway decrypts: %d %v", status, out)
		}
		if status, _ := Raw(t, target, gateway, http.MethodPost, mount+"/decrypt/pdk-org-a", map[string]any{"ciphertext": ct, "associated_data": "eHg="}); status != http.StatusBadRequest {
			t.Errorf("the gateway decrypts with other associated data: %d, want 400", status)
		}
		for name, c := range map[string][3]any{
			"encrypt":  {http.MethodPost, "/encrypt/pdk-org-a", map[string]any{"plaintext": "aGk="}},
			"create":   {http.MethodPost, "/keys/pdk-org-b", map[string]any{"type": "aes256-gcm96"}},
			"describe": {http.MethodGet, "/keys/pdk-org-a", nil},
			"config":   {http.MethodPost, "/keys/pdk-org-a/config", map[string]any{"deletion_allowed": true}},
			"delete":   {http.MethodDelete, "/keys/pdk-org-a", nil},
		} {
			if status, out := Raw(t, target, gateway, c[0].(string), mount+c[1].(string), c[2]); status != http.StatusForbidden {
				t.Errorf("the gateway's %s: %d %v, want 403", name, status, out)
			}
		}
	})
}
