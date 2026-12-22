package cbadmin_test

import (
	"slices"
	"strings"
	"testing"
)

// T-1668: write, replace and revoke a credential; no answer of any operation holds the secret.
func TestCredentialLifecycle(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.create(t, body("crm"))
	first, second := "first-value-of-the-crm-api-A1b2", "second-value-of-the-crm-api-C3d4"
	var answers strings.Builder
	do := func(method, path string, b any) connectionJSON {
		t.Helper()
		r := w.do(t, method, path, b)
		answers.Write(r.Body)
		return ok(t, r, 200)
	}

	one := do("PUT", w.path("crm", "credential"), obj{"secret": first})
	if one.Status != "ready" || one.Credential == nil || len(one.Credential.Fingerprint) != 32 || one.Credential.Hint != "A1b2" || one.Credential.WrittenAt.IsZero() || one.Credential.KeyVersion != 1 {
		t.Fatalf("written: status %q, credential %+v", one.Status, one.Credential)
	}
	var id1 string
	read := func() (id string) {
		t.Helper()
		if err := w.api.Super(t).QueryRow(t.Context(), `SELECT id::text FROM pandokos.connection_credential WHERE tenant_id = $1::uuid`, w.tid).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	id1 = read()
	two := do("PUT", w.path("crm", "credential"), obj{"secret": second})
	if two.Credential == nil || two.Credential.Fingerprint == one.Credential.Fingerprint || two.Credential.Hint != "C3d4" {
		t.Errorf("replaced: %+v", two.Credential)
	}
	if _, stored := w.rows(t); stored != 1 || read() == id1 {
		t.Errorf("after a replacement: %d rows, new record %v", stored, read() != id1)
	}
	do("GET", w.path("crm"), nil)
	r := w.do(t, "GET", w.path(), nil)
	answers.Write(r.Body)

	three := do("DELETE", w.path("crm", "credential"), nil)
	if three.Status != "no_credential" || three.Credential != nil {
		t.Errorf("revoked: status %q, credential %+v", three.Status, three.Credential)
	}
	if _, stored := w.rows(t); stored != 0 {
		t.Errorf("%d rows after the revocation", stored)
	}
	refused(t, "a second revocation", w.do(t, "DELETE", w.path("crm", "credential"), nil), 409, "invalid_state")
	short := do("PUT", w.path("crm", "credential"), obj{"secret": "short-value"})
	if short.Credential == nil || short.Credential.Hint != "" {
		t.Errorf("a short secret has a hint: %+v", short.Credential)
	}
	do("DELETE", w.path("crm"), nil)
	if c, stored := w.rows(t); c != 0 || stored != 0 {
		t.Errorf("after the deletion: %d connections, %d credentials", c, stored)
	}
	for _, v := range []string{first, second, "short-value"} {
		if strings.Contains(answers.String(), v) {
			t.Errorf("an answer holds a secret")
		}
	}
	refused(t, "writing to an unknown connection", w.do(t, "PUT", w.path("absent", "credential"), obj{"secret": first}), 404, "not_found")
}

// T-1669: a change of base_url, private, scheme.type, header_name or username removes the stored credential and
// says so in the answer and in the audit; the same value in another spelling removes nothing.
func TestChangeOfDestinationDiscards(t *testing.T) {
	t.Parallel()
	w := newWorld(t, privateNetworks(t, "10.0.0.0/8"))
	header := obj{"type": "api_key_header", "header_name": "x-api-key"}
	basic := obj{"type": "basic", "username": "alice"}
	cases := []struct {
		name                string
		start, same, change obj
		back                obj // the change back, without a credential
	}{
		{"base-url", obj{}, obj{"base_url": "https://API.EXAMPLE.TEST/v1/"}, obj{"base_url": "https://api.example.test/v2"}, obj{"base_url": "https://api.example.test/v1"}},
		{"private", obj{}, obj{"private": false}, obj{"private": true}, obj{"private": false}},
		{"scheme-type", obj{}, obj{"scheme": obj{"type": "bearer"}}, obj{"scheme": header}, obj{"scheme": obj{"type": "bearer"}}},
		{"header-name", obj{"scheme": header}, obj{"scheme": obj{"type": "api_key_header", "header_name": "X-API-Key"}}, obj{"scheme": obj{"type": "api_key_header", "header_name": "x-other"}}, obj{"scheme": header}},
		{"username", obj{"scheme": basic}, obj{"scheme": basic}, obj{"scheme": obj{"type": "basic", "username": "bob"}}, obj{"scheme": basic}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w.create(t, body(c.name, c.start))
			w.write(t, c.name, "value-kept-while-nothing-changes-01")
			if got := w.patch(t, c.name, c.same); got.Credential == nil {
				t.Fatal("the same value in another spelling removed the credential")
			}
			n := len(w.audit(t))
			got := w.patch(t, c.name, c.change)
			if got.Credential != nil || got.Status != "no_credential" {
				t.Errorf("after the change: status %q, credential %+v", got.Status, got.Credential)
			}
			if stored := w.count(t, `SELECT count(*)::int FROM pandokos.connection_credential WHERE connection_id = $1::uuid`, got.ID); stored != 0 {
				t.Errorf("%d rows stored", stored)
			}
			rows := w.audit(t)[n:]
			if !slices.Equal(actions(rows), []string{"connection.update"}) || rows[0].Detail["credential_discarded"] != true {
				t.Errorf("audit: %v %v", actions(rows), rows)
			}
			// Without a credential, a change of destination says nothing about one.
			n = len(w.audit(t))
			w.patch(t, c.name, c.back)
			if rows := w.audit(t)[n:]; len(rows) == 1 && rows[0].Detail["credential_discarded"] == true {
				t.Errorf("nothing was stored and the audit says it was discarded: %v", rows[0].Detail)
			}
		})
	}
}

// T-1670: the private mark is bounded by the operator's networks.
func TestPrivateMark(t *testing.T) {
	t.Parallel()
	t.Run("no listed network", func(t *testing.T) {
		w := newWorld(t)
		refused(t, "private", w.do(t, "POST", w.path(), body("inner", obj{"private": true, "base_url": "https://inner.example.test"})), 400, "invalid_request")
		if n, _ := w.rows(t); n != 0 {
			t.Errorf("%d connections stored", n)
		}
	})
	t.Run("listed networks", func(t *testing.T) {
		w := newWorld(t, privateNetworks(t, "10.1.0.0/16", "fd00:1::/32"))
		for i, c := range []struct {
			url     string
			private bool
			want    int
		}{
			{"https://inner.example.test", true, 201},
			{"https://10.1.2.3:8443/api", true, 201},
			{"https://[fd00:1::5]", true, 201},
			{"http://inner.example.test", true, 201},
			{"http://inner.example.test", false, 400},
			{"https://10.2.0.1", true, 400},
			{"https://192.168.0.1", true, 400},
			{"https://169.254.169.254", true, 400},
			{"https://0.0.0.0", true, 400},
			{"https://10.1.2.3", false, 400},
			{"https://public.example.test", false, 201},
		} {
			r := w.do(t, "POST", w.path(), body("p-"+string(rune('a'+i)), obj{"base_url": c.url, "private": c.private}))
			if r.Status != c.want {
				t.Errorf("%s private=%v: %d, want %d\n%s", c.url, c.private, r.Status, c.want, r.Body)
			} else if c.want == 201 && ok(t, r, 201).Private != c.private {
				t.Errorf("%s: the mark of the answer", c.url)
			}
		}
	})
}
