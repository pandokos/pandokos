package admin_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/testcert"
)

// bindingKind is one of the two kinds of registration that carry the binding members.
type bindingKind struct {
	name     string
	base     string // the collection
	platform bool
	create   map[string]any // members the kind needs besides the unique ones
	audit    string         // the prefix of the audit actions
}

func (w *iw) kinds() []bindingKind {
	return []bindingKind{
		{name: "tenant-bound", base: "/v1/tenants/" + w.a.ID + "/token-issuers", audit: "token_issuer"},
		{name: "platform-level", base: "/v1/platform-issuers", platform: true, create: map[string]any{"tenant_claim": "org"}, audit: "platform_issuer"},
	}
}

func (k bindingKind) writer(w *iw) string {
	if k.platform {
		return w.plat
	}
	return w.ka
}

func newCA(t testing.TB, d time.Duration) string {
	t.Helper()
	ca, err := testcert.NewCA(d)
	if err != nil {
		t.Fatal(err)
	}
	return string(ca.CertPEM())
}

func selfSigned(t testing.TB, name string, pub, priv any, change func(*x509.Certificate)) string {
	t.Helper()
	now := time.Now()
	sn, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	tmpl := &x509.Certificate{
		SerialNumber: sn, Subject: pkix.Name{CommonName: name}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	if change != nil {
		change(tmpl)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func fingerprint(t testing.TB, certPEM string) string {
	t.Helper()
	b, _ := pem.Decode([]byte(certPEM))
	sum := sha256.Sum256(b.Bytes)
	return hex.EncodeToString(sum[:])
}

type bound struct {
	Require     bool              `json:"require_certificate_binding"`
	Authorities *string           `json:"client_certificate_authorities"`
	Info        []json.RawMessage `json:"client_certificate_authority_info"`
	ID          string            `json:"id"`
}

func readBound(t testing.TB, r *apitest.Response, status int) (bound, map[string]json.RawMessage) {
	t.Helper()
	if r.Status != status {
		t.Fatalf("status %d, want %d\n%s", r.Status, status, r.Body)
	}
	var b bound
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(r.Body, &b); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(r.Body, &raw); err != nil {
		t.Fatal(err)
	}
	return b, raw
}

// fieldMessages returns the (field, message) pairs of a 400.
func fieldMessages(t testing.TB, r *apitest.Response) map[string]string {
	t.Helper()
	p := problem(t, r)
	out := map[string]string{}
	for _, e := range p.Errors {
		out[e.Field] = e.Message
	}
	return out
}

// TestIssuerCertificateBinding is T-1350: both kinds of registration take, return and audit the two members of
// section 5.3: create, update, get and list with the three members; every row of the validation table with its
// field and message; the canonical form and an idempotent second write without an audit row; the flag without an
// authority refused in create, in update and when the bundle is emptied, and both in one request accepted; the
// audit detail with fingerprints and no PEM; idempotency keys; the reader roles read and only the write
// permission writes.
func TestIssuerCertificateBinding(t *testing.T) {
	t.Parallel()
	w := newIW(t)
	caA, caB := newCA(t, 24*time.Hour), newCA(t, 24*time.Hour)

	for _, k := range w.kinds() {
		t.Run(k.name, func(t *testing.T) {
			key := k.writer(w)
			body := func(extra map[string]any) map[string]any {
				m := uniqueIssuer(k.create)
				for n, v := range extra {
					m[n] = v
				}
				return m
			}
			mk := func(extra map[string]any) bound {
				t.Helper()
				b, _ := readBound(t, w.do(t, key, "POST", k.base, body(extra)), 201)
				return b
			}
			get := func(id string) (bound, map[string]json.RawMessage) {
				return readBound(t, w.do(t, key, "GET", k.base+"/"+id, nil), 200)
			}
			patch := func(id string, m map[string]any) *apitest.Response { return w.do(t, key, "PATCH", k.base+"/"+id, m) }

			t.Run("the defaults", func(t *testing.T) {
				b := mk(nil)
				if b.Require || b.Authorities == nil || *b.Authorities != "" || b.Info == nil || len(b.Info) != 0 {
					t.Errorf("a registration made without the members: %+v", b)
				}
			})
			t.Run("create, get and list return the three members", func(t *testing.T) {
				b := mk(map[string]any{"require_certificate_binding": true, "client_certificate_authorities": caA + caB})
				if !b.Require || b.Authorities == nil || *b.Authorities != caA+caB || len(b.Info) != 2 {
					t.Fatalf("created: %+v", b)
				}
				var info []struct {
					Subject   string `json:"subject"`
					SHA256    string `json:"sha256"`
					NotBefore string `json:"not_before"`
					NotAfter  string `json:"not_after"`
				}
				_, raw := get(b.ID)
				if err := json.Unmarshal(raw["client_certificate_authority_info"], &info); err != nil || len(info) != 2 {
					t.Fatalf("info: %v %s", err, raw["client_certificate_authority_info"])
				}
				if info[0].SHA256 != fingerprint(t, caA) || info[1].SHA256 != fingerprint(t, caB) || info[0].Subject == "" {
					t.Errorf("the description is not of the bundle, in order: %+v", info)
				}
				for _, i := range info {
					if _, err := time.Parse(time.RFC3339, i.NotBefore); err != nil {
						t.Errorf("not_before %q", i.NotBefore)
					}
					if _, err := time.Parse(time.RFC3339, i.NotAfter); err != nil {
						t.Errorf("not_after %q", i.NotAfter)
					}
				}
				var list struct {
					Items []bound `json:"items"`
				}
				ok(t, w.do(t, key, "GET", k.base+"?limit=200", nil), 200, &list)
				found := false
				for _, it := range list.Items {
					if it.ID == b.ID {
						found = it.Require && it.Authorities != nil && *it.Authorities == caA+caB && len(it.Info) == 2
					}
				}
				if !found {
					t.Error("the list does not show the three members of the registration")
				}
			})
			t.Run("update replaces what is sent and keeps the rest", func(t *testing.T) {
				b := mk(map[string]any{"client_certificate_authorities": caA})
				if r := patch(b.ID, map[string]any{"require_certificate_binding": true}); r.Status != 200 {
					t.Fatalf("flag: %d %s", r.Status, r.Body)
				}
				if got, _ := get(b.ID); !got.Require || *got.Authorities != caA {
					t.Errorf("after the flag: %+v", got)
				}
				if r := patch(b.ID, map[string]any{"client_certificate_authorities": caB}); r.Status != 200 {
					t.Fatalf("bundle: %d %s", r.Status, r.Body)
				}
				if got, _ := get(b.ID); !got.Require || *got.Authorities != caB || len(got.Info) != 1 {
					t.Errorf("after the bundle: %+v", got)
				}
				if r := patch(b.ID, map[string]any{"require_certificate_binding": false, "client_certificate_authorities": ""}); r.Status != 200 {
					t.Fatalf("clear: %d %s", r.Status, r.Body)
				}
				if got, _ := get(b.ID); got.Require || *got.Authorities != "" || len(got.Info) != 0 {
					t.Errorf("after the clear: %+v", got)
				}
			})

			t.Run("each rule of the validation table, with its field and message", func(t *testing.T) {
				rsa1024, _ := rsa.GenerateKey(rand.Reader, 1024)
				p224, _ := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
				k256, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
				leaf, _, _ := func() ([]byte, []byte, error) {
					ca, _ := testcert.NewCA(time.Hour)
					return ca.IssueClient(nil, []string{"x.example.test"})
				}()
				expired := selfSigned(t, "expired", &k256.PublicKey, k256, func(c *x509.Certificate) {
					c.NotBefore, c.NotAfter = time.Now().Add(-48*time.Hour), time.Now().Add(-time.Hour)
				})
				var nine strings.Builder
				for i := 0; i < 9; i++ {
					nine.WriteString(newCA(t, time.Hour))
				}
				badDER := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("not DER")}))
				const field = "client_certificate_authorities"
				for _, c := range []struct{ what, bundle, message string }{
					{"text", "these are my authorities", "must be a PEM bundle of certificates and nothing else"},
					{"a private key block", caA + "----" + "-BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n", "must be a PEM bundle of certificates and nothing else"},
					{"text between the blocks", caA + "# second\n" + caB, "must be a PEM bundle of certificates and nothing else"},
					{"trailing data", caA + "tail", "must be a PEM bundle of certificates and nothing else"},
					{"larger than 65536 bytes", caA + strings.Repeat(" ", 65536), "must be a PEM bundle of certificates and nothing else"},
					{"nine certificates", nine.String(), "must hold at most 8 certificates"},
					{"a block that is not a certificate", caA + badDER, "certificate 2 does not parse"},
					{"a client certificate", caA + caB + string(leaf), "certificate 3 is not a certificate authority"},
					{"a key too small", caA + selfSigned(t, "rsa1024", &rsa1024.PublicKey, rsa1024, nil), "certificate 2 has a key that is not accepted"},
					{"a curve that is not accepted", selfSigned(t, "p224", &p224.PublicKey, p224, nil), "certificate 1 has a key that is not accepted"},
					{"an expired authority", caA + expired, "certificate 2 has expired"},
					{"a duplicate", caA + caB + caA, "certificate 3 is a duplicate"},
				} {
					for _, op := range []string{"create", "update"} {
						var r *apitest.Response
						if op == "create" {
							r = w.do(t, key, "POST", k.base, body(map[string]any{field: c.bundle}))
						} else {
							r = patch(mk(nil).ID, map[string]any{field: c.bundle})
						}
						if r.Status != 400 {
							t.Errorf("%s, %s: status %d, want 400\n%s", c.what, op, r.Status, r.Body)
							continue
						}
						p := problem(t, r)
						if p.Code != adminapi.ProblemCodeInvalidRequest {
							t.Errorf("%s, %s: code %q", c.what, op, p.Code)
						}
						got := fieldMessages(t, r)
						if got[field] != c.message {
							t.Errorf("%s, %s: message %q on %s, want %q (all: %v)", c.what, op, got[field], field, c.message, got)
						}
						if strings.Contains(string(r.Body), "BEGIN CERTIFICATE") || strings.Contains(string(r.Body), "these are my authorities") {
							t.Errorf("%s, %s: the message repeats the value", c.what, op)
						}
					}
				}
				// accepted: one not yet valid, for a prepared rotation
				future := selfSigned(t, "future", &k256.PublicKey, k256, func(c *x509.Certificate) {
					c.NotBefore, c.NotAfter = time.Now().Add(24*time.Hour), time.Now().Add(48*time.Hour)
				})
				if r := w.do(t, key, "POST", k.base, body(map[string]any{field: caA + future})); r.Status != 201 {
					t.Errorf("a certificate that is not yet valid: %d %s", r.Status, r.Body)
				}
			})

			t.Run("the flag needs an authority", func(t *testing.T) {
				const field = "require_certificate_binding"
				const message = "needs at least one client certificate authority"
				check := func(what string, r *apitest.Response) {
					t.Helper()
					if r.Status != 400 {
						t.Errorf("%s: status %d, want 400\n%s", what, r.Status, r.Body)
						return
					}
					if got := fieldMessages(t, r)[field]; got != message {
						t.Errorf("%s: message %q on %s, want %q", what, got, field, message)
					}
				}
				check("create with the flag and no bundle", w.do(t, key, "POST", k.base, body(map[string]any{field: true})))
				check("create with the flag and an empty bundle", w.do(t, key, "POST", k.base, body(map[string]any{field: true, "client_certificate_authorities": ""})))
				plain := mk(nil)
				check("update: the flag on a registration with no authority", patch(plain.ID, map[string]any{field: true}))
				withCA := mk(map[string]any{field: true, "client_certificate_authorities": caA})
				check("update: the bundle emptied while the flag is set", patch(withCA.ID, map[string]any{"client_certificate_authorities": ""}))
				if got, _ := get(withCA.ID); !got.Require || *got.Authorities != caA {
					t.Errorf("a refused update changed the registration: %+v", got)
				}
				// both in one request are judged together
				if r := patch(plain.ID, map[string]any{field: true, "client_certificate_authorities": caA}); r.Status != 200 {
					t.Errorf("the flag and the bundle in one request: %d %s", r.Status, r.Body)
				}
				if r := patch(withCA.ID, map[string]any{field: false, "client_certificate_authorities": ""}); r.Status != 200 {
					t.Errorf("the flag cleared and the bundle emptied in one request: %d %s", r.Status, r.Body)
				}
			})

			t.Run("the canonical form and the idempotent write", func(t *testing.T) {
				b := mk(nil)
				crlf := strings.ReplaceAll(caA, "\n", "\r\n") + "\r\n\r\n" + strings.ReplaceAll(caB, "\n", "\r\n")
				seen := seenIDs(t, w.api)
				if r := patch(b.ID, map[string]any{"client_certificate_authorities": crlf}); r.Status != 200 {
					t.Fatalf("a bundle with CRLF: %d %s", r.Status, r.Body)
				}
				if got, _ := get(b.ID); *got.Authorities != caA+caB {
					t.Errorf("the stored form is not canonical: %q", *got.Authorities)
				}
				if rows := newRows(t, w.api, seen); len(rows) != 1 || rows[0].Action != k.audit+".update" {
					t.Fatalf("the first write: %+v", rows)
				}
				// the same bundle again, in another spelling and in the canonical one: nothing changes, nothing is audited
				for _, again := range []string{crlf, caA + caB, "\n" + caA + "\n\n" + caB + "\n"} {
					if r := patch(b.ID, map[string]any{"client_certificate_authorities": again}); r.Status != 200 {
						t.Fatalf("a second write: %d %s", r.Status, r.Body)
					}
				}
				if rows := newRows(t, w.api, seen); len(rows) != 0 {
					t.Errorf("an idempotent write left %d audit rows: %+v", len(rows), rows)
				}
				// and the flag sent as it is
				if r := patch(b.ID, map[string]any{"require_certificate_binding": false}); r.Status != 200 {
					t.Fatal(r.Status)
				}
				if rows := newRows(t, w.api, seen); len(rows) != 0 {
					t.Errorf("a flag sent unchanged left %d audit rows", len(rows))
				}
			})

			t.Run("the audit detail has the fingerprints and never the PEM", func(t *testing.T) {
				seen := seenIDs(t, w.api)
				b := mk(map[string]any{"require_certificate_binding": true, "client_certificate_authorities": caA + caB})
				rows := newRows(t, w.api, seen)
				if len(rows) != 1 || rows[0].Action != k.audit+".create" || rows[0].ResourceID != b.ID {
					t.Fatalf("create rows: %+v", rows)
				}
				want := []any{fingerprint(t, caA), fingerprint(t, caB)}
				check := func(step string, d map[string]any, require bool, fps []any) {
					t.Helper()
					if got, ok := d["require_certificate_binding"].(bool); !ok || got != require {
						t.Errorf("%s: require_certificate_binding = %v in %v", step, d["require_certificate_binding"], d)
					}
					list, ok := d["client_certificate_authorities"].([]any)
					if !ok || fmt.Sprint(list) != fmt.Sprint(fps) {
						t.Errorf("%s: client_certificate_authorities = %v, want the fingerprints %v", step, d["client_certificate_authorities"], fps)
					}
					raw, _ := json.Marshal(d)
					if strings.Contains(string(raw), "BEGIN CERTIFICATE") || strings.Contains(string(raw), strings.SplitN(caA, "\n", 3)[1]) {
						t.Errorf("%s: the detail holds the PEM", step)
					}
				}
				check("create", rows[0].Detail, true, want)
				seen = seenIDs(t, w.api)
				if r := patch(b.ID, map[string]any{"require_certificate_binding": false, "client_certificate_authorities": caB}); r.Status != 200 {
					t.Fatal(r.Status, string(r.Body))
				}
				rows = newRows(t, w.api, seen)
				if len(rows) != 1 || rows[0].Action != k.audit+".update" {
					t.Fatalf("update rows: %+v", rows)
				}
				check("update", rows[0].Detail, false, []any{fingerprint(t, caB)})
				// the log of the write is the tenant's, or the platform's
				if (rows[0].Log == "platform") != k.platform {
					t.Errorf("the row is in the %s log", rows[0].Log)
				}
			})

			t.Run("the reader roles read, only the write permission writes", func(t *testing.T) {
				b := mk(map[string]any{"require_certificate_binding": true, "client_certificate_authorities": caA})
				var reader, noAccess *apitest.Caller
				if k.platform {
					reader, _ = w.api.PlatformAs(t, "platform-auditor")
				} else {
					reader = w.api.AsRole(t, w.a.ID, "auditor")
					noAccess = w.api.AsRole(t, w.a.ID, "usage-viewer")
				}
				got, _ := readBound(t, w.do(t, reader.Key, "GET", k.base+"/"+b.ID, nil), 200)
				if !got.Require || got.Authorities == nil || *got.Authorities != caA || len(got.Info) != 1 {
					t.Errorf("a reader sees %+v", got)
				}
				if r := w.do(t, reader.Key, "GET", k.base, nil); r.Status != 200 {
					t.Errorf("a reader lists: %d", r.Status)
				}
				expect(t, w.do(t, reader.Key, "PATCH", k.base+"/"+b.ID, map[string]any{"require_certificate_binding": false}), 403, adminapi.ProblemCodeForbidden)
				expect(t, w.do(t, reader.Key, "POST", k.base, body(map[string]any{"client_certificate_authorities": caA})), 403, adminapi.ProblemCodeForbidden)
				if after, _ := get(b.ID); !after.Require {
					t.Error("a reader changed the registration")
				}
				if noAccess != nil {
					expect(t, w.do(t, noAccess.Key, "GET", k.base+"/"+b.ID, nil), 403, adminapi.ProblemCodeForbidden)
				}
				if r := patch(b.ID, map[string]any{"require_certificate_binding": false}); r.Status != 200 {
					t.Errorf("the writer: %d", r.Status)
				}
			})
		})
	}

	t.Run("idempotency keys", func(t *testing.T) {
		api := apitest.NewPeople(t, apitest.PeopleConfig{})
		plat := api.PlatformKey()
		ten, tkey := api.Tenant(t, "binding-idem")
		for _, k := range []bindingKind{
			{name: "tenant-bound", base: "/v1/tenants/" + ten.ID + "/token-issuers"},
			{name: "platform-level", base: "/v1/platform-issuers", platform: true, create: map[string]any{"tenant_claim": "org"}},
		} {
			key := tkey
			if k.platform {
				key = plat
			}
			m := uniqueIssuer(k.create)
			m["require_certificate_binding"], m["client_certificate_authorities"] = true, caA
			h := http.Header{"Idempotency-Key": {"binding-" + k.name}}
			first, second := api.Do(t, "POST", k.base, key, m, h), api.Do(t, "POST", k.base, key, m, h)
			if first.Status != 201 || second.Status != 201 || second.Header.Get("Idempotency-Replayed") == "" {
				t.Fatalf("%s: first %d, second %d (replayed %q)\n%s", k.name, first.Status, second.Status, second.Header.Get("Idempotency-Replayed"), first.Body)
			}
			a, _ := readBound(t, first, 201)
			b, _ := readBound(t, second, 201)
			if a.ID != b.ID || !b.Require || b.Authorities == nil || *b.Authorities != caA {
				t.Errorf("%s: the replay differs: %+v / %+v", k.name, a, b)
			}
			other := uniqueIssuer(k.create)
			other["client_certificate_authorities"] = caB
			if r := api.Do(t, "POST", k.base, key, other, h); r.Status == 201 {
				t.Errorf("%s: the key was reused for another body", k.name)
			}
		}
	})
}

// TestTenantViewOfPlatformIssuer is T-1351: the tenant's view of the platform-level registrations that list it
// shows the flag and never the authorities.
func TestTenantViewOfPlatformIssuer(t *testing.T) {
	t.Parallel()
	w := newIW(t)
	ca := newCA(t, 24*time.Hour)
	create := func(extra map[string]any) string {
		t.Helper()
		m := uniqueIssuer(map[string]any{"tenant_claim": "org"})
		for n, v := range extra {
			m[n] = v
		}
		b, _ := readBound(t, w.do(t, w.plat, "POST", "/v1/platform-issuers", m), 201)
		for _, tn := range []string{w.a.ID} {
			if r := w.do(t, w.plat, "PUT", "/v1/platform-issuers/"+b.ID+"/tenants/"+tn, map[string]any{}); r.Status/100 != 2 {
				t.Fatalf("list the tenant: %d %s", r.Status, r.Body)
			}
		}
		return b.ID
	}
	bound := create(map[string]any{"require_certificate_binding": true, "client_certificate_authorities": ca})
	plain := create(nil)

	r := w.do(t, w.ka, "GET", "/v1/tenants/"+w.a.ID+"/platform-issuers", nil)
	if r.Status != 200 {
		t.Fatalf("status %d\n%s", r.Status, r.Body)
	}
	var list struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(r.Body, &list); err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, it := range list.Items {
		var id string
		_ = json.Unmarshal(it["id"], &id)
		flag, has := it["require_certificate_binding"]
		seen[id] = string(flag)
		if !has {
			t.Errorf("the tenant's view of %s has no require_certificate_binding", id)
		}
		for _, hidden := range []string{"client_certificate_authorities", "client_certificate_authority_info"} {
			if _, has := it[hidden]; has {
				t.Errorf("the tenant's view shows %s", hidden)
			}
		}
	}
	if seen[bound] != "true" || seen[plain] != "false" {
		t.Errorf("the flags the tenant sees: %v (want true for %s and false for %s)", seen, bound, plain)
	}
	if strings.Contains(string(r.Body), "BEGIN CERTIFICATE") || strings.Contains(string(r.Body), strings.SplitN(ca, "\n", 3)[1]) {
		t.Error("the body holds a certificate")
	}
	// the other tenant, which the registrations do not list, sees neither
	if other := w.do(t, w.kb, "GET", "/v1/tenants/"+w.b.ID+"/platform-issuers", nil); strings.Contains(string(other.Body), bound) {
		t.Error("a tenant that is not listed sees the registration")
	}
}
