package apitest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
)

// The helpers below make the identities of sprint 13.2 (service accounts of the platform and of an organization,
// issuers of an organization, the mapping of an identity onto an account, users of an organization). Until part C3
// they call what the API of v0.4 and 13.1 has (a key with roles, a tenant's registration); the switch is on the
// operation that C3 removes or adds, so that no caller changes: C3 and C5 replace the bodies marked below.

// StrictEnv names the variable that, when set, makes Need run the test instead of skipping it, so that the tests of a part that has not
// landed can be seen to fail.
const StrictEnv = "PANDOKOS_STRICT_13_2"

// Need skips the test while one of the operations is not in the document of this build, naming the part of
// sprint 13.2 that adds it. A part that landed makes it run; PANDOKOS_STRICT_13_2=1 runs it before.
func Need(tb testing.TB, part string, operationIDs ...string) {
	tb.Helper()
	if os.Getenv(StrictEnv) != "" {
		return
	}
	for _, id := range operationIDs {
		if !Has(id) {
			tb.Skipf("13.2 part %s: the operation %s is not in the document yet", part, id)
		}
	}
}

// Gone fails the test unless the operation has been removed from the document, as sprint 13.2 removes it; it skips
// before part C3 in the same way as Need.
func Gone(tb testing.TB, operationID string) {
	tb.Helper()
	if Has(operationID) {
		if os.Getenv(StrictEnv) != "" {
			tb.Fatalf("the operation %s is still in the document", operationID)
		}
		tb.Skipf("13.2 part C3: the operation %s is not removed yet", operationID)
	}
}

// Account is a service account of the platform or of an organization.
type Account struct {
	ID    string
	Name  string
	Roles []string
}

// Ref reads an identifier from a member of a response that is a string or an object with an "id" (the reference
// to an issuer or an account as the document of 13.2 shows it).
func Ref(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var o struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &o)
	return o.ID
}

// ---- Platform and organization service accounts ----------------------------------------------------------------

// NewPlatformServiceAccount makes a service account of the platform that holds the roles (platform-admin when none)
// and one key of it, as the bootstrap key's holder does, and returns the account with a caller that holds the key.
func (a *API) NewPlatformServiceAccount(tb testing.TB, roles ...string) (Account, *Caller) {
	tb.Helper()
	if len(roles) == 0 {
		roles = []string{"platform-admin"}
	}
	if Has("createPlatformServiceAccount") { // C3 and C4: replace this body with the account and its key by the new routes
		var acct struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		created(tb, a.Do(tb, http.MethodPost, "/v1/platform-service-accounts", a.platformKey, map[string]any{"name": UniqueName("pa"), "roles": roles}, nil), 201, &acct)
		var key struct {
			Secret string `json:"secret"`
		}
		created(tb, a.Do(tb, http.MethodPost, "/v1/platform-keys", a.platformKey, map[string]any{"service_account": acct.ID, "description": "helper"}, nil), 201, &key)
		a.track(key.Secret)
		return Account{ID: acct.ID, Name: acct.Name, Roles: roles}, &Caller{API: a, Key: key.Secret, Name: roles[0]}
	}
	var key struct {
		Key struct {
			ID string `json:"id"`
		} `json:"key"`
		Secret string `json:"secret"`
	}
	created(tb, a.Do(tb, http.MethodPost, "/v1/platform-keys", a.platformKey, map[string]any{"description": UniqueName("helper"), "role": roles[0]}, nil), 201, &key)
	a.track(key.Secret)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn := a.Super(tb)
	tx, err := conn.Begin(ctx)
	if err != nil {
		tb.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.scope', 'platform', true)`); err != nil {
		tb.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT pandokos.platform_keys_adopt()`); err != nil {
		tb.Fatalf("adopt the platform keys: %v", err)
	}
	acct := Account{Roles: roles}
	if err := tx.QueryRow(ctx, `SELECT a.id::text, a.name FROM pandokos.platform_key k
		JOIN pandokos.platform_key_account l ON l.key_id = k.id
		JOIN pandokos.platform_service_account a ON a.id = l.service_account_id WHERE k.key_id = $1`, key.Key.ID).Scan(&acct.ID, &acct.Name); err != nil {
		tb.Fatalf("the account of the platform key: %v", err)
	}
	if len(roles) > 1 {
		if _, err := tx.Exec(ctx, `UPDATE pandokos.platform_service_account SET roles = $2::text[] WHERE id = $1::uuid`, acct.ID, roles); err != nil {
			tb.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		tb.Fatal(err)
	}
	return acct, &Caller{API: a, Key: key.Secret, Name: roles[0]}
}

// NewOrganizationServiceAccount makes a service account of the organization that holds the roles
// (organization-admin when none) and one key of it, made by the organization's administrator, and returns the account
// with a caller that holds the key.
func NewOrganizationServiceAccount(tb testing.TB, org *Organization, roles ...string) (Account, *Caller) {
	tb.Helper()
	if len(roles) == 0 {
		roles = []string{"organization-admin"}
	}
	if Has("createOrganizationServiceAccount") { // C3 and C5: replace this body with the account and its key by the new routes
		var acct struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		created(tb, org.Do(tb, http.MethodPost, "/service-accounts", map[string]any{"name": UniqueName("oa"), "roles": roles}, orgIdempotent()), 201, &acct)
		var key struct {
			Key string `json:"key"`
		}
		created(tb, org.Do(tb, http.MethodPost, "/keys", map[string]any{"service_account": acct.ID, "description": "helper"}, orgIdempotent()), 201, &key)
		org.API.track(key.Key)
		return Account{ID: acct.ID, Name: acct.Name, Roles: roles}, &Caller{API: org.API, Key: key.Key, Name: roles[0]}
	}
	c := org.CallerWith(tb, roles...)
	acct := Account{Roles: roles}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := org.API.Super(tb).QueryRow(ctx, `SELECT a.id::text, a.name FROM pandokos.organization_key k
		JOIN pandokos.organization_service_account a ON a.id = k.service_account_id
		WHERE k.key_id = $1`, keyIDOf(c.Key)).Scan(&acct.ID, &acct.Name); err != nil {
		tb.Fatalf("the account of the organization key: %v", err)
	}
	return acct, c
}

// keyIDOf is the key ID of a key (pdk_ followed by the 17 characters of the ID, then the secret).
func keyIDOf(key string) string { return key[len("pdk_") : len("pdk_")+17] }

func orgIdempotent() http.Header { return http.Header{"Idempotency-Key": {UniqueName("idem")}} }

// ---- Issuers and mappings ------------------------------------------------------------------------------------------

// IssuerOptions changes what NewOrganizationIssuer registers.
type IssuerOptions struct {
	Issuer   string         // the URL; unique in the process when empty
	Audience string         // unique in the process when empty
	Body     map[string]any // other members of the request (binding, claims); a nil value removes a member
	// Tenant is the tenant whose registration of v0.4 stands in for the organization's issuer until part C5, which
	// ignores it; the first tenant of the organization when empty (one is made when it has none).
	Tenant string
}

// Issuer is a registered issuer.
type Issuer struct {
	API      *API
	Org      *Organization
	ID       string
	Name     string
	Issuer   string
	Audience string
}

// NewOrganizationIssuer registers an issuer for the organization, as its administrator does, and returns it.
func NewOrganizationIssuer(tb testing.TB, org *Organization, o IssuerOptions) Issuer {
	tb.Helper()
	n := UniqueName("idp")
	iss := Issuer{API: org.API, Org: org, Name: n, Issuer: orDefault(o.Issuer, "https://"+n+".example.test"), Audience: orDefault(o.Audience, "aud-"+n)}
	body := map[string]any{"name": iss.Name, "issuer": iss.Issuer, "audience": iss.Audience}
	for k, v := range o.Body {
		if v == nil {
			delete(body, k)
		} else {
			body[k] = v
		}
	}
	var r *Response
	if Has("createTokenIssuer") { // C5: replace this body with POST /token-issuers of the organization
		tid := o.Tenant
		if tid == "" {
			org.API.mu.Lock()
			if len(org.tenants) > 0 {
				tid = org.tenants[0]
			}
			org.API.mu.Unlock()
		}
		if tid == "" {
			tid, _ = org.Tenant(tb, UniqueName("issuer-tenant"))
		}
		r = org.API.Do(tb, http.MethodPost, "/v1/tenants/"+tid+"/token-issuers", org.API.OwnerKey(tb, tid), body, nil)
	} else {
		r = org.Do(tb, http.MethodPost, "/token-issuers", body, orgIdempotent())
	}
	var out struct {
		ID string `json:"id"`
	}
	created(tb, r, 201, &out)
	iss.ID = out.ID
	return iss
}

// Mapping is the mapping of an identity onto a service account.
type Mapping struct {
	ID      string
	Subject string
}

// NewSubjectMapping maps the subject of the issuer onto the service account of the tenant, as the tenant's owner
// does, and returns the mapping.
func NewSubjectMapping(tb testing.TB, tenantID string, issuer Issuer, subject, serviceAccountID string) Mapping {
	tb.Helper()
	var body map[string]any
	if Has("createTokenIssuer") { // C3: the body of the mapping names the account by "service_account"
		body = map[string]any{"issuer": map[string]any{"scope": "tenant", "id": issuer.ID}, "subject": subject, "service_account_id": serviceAccountID}
	} else {
		body = map[string]any{"issuer": issuer.ID, "subject": subject, "service_account": serviceAccountID}
	}
	r := issuer.API.Do(tb, http.MethodPost, "/v1/tenants/"+tenantID+"/subject-mappings", issuer.API.OwnerKey(tb, tenantID), body, nil)
	var out struct {
		ID string `json:"id"`
	}
	created(tb, r, 201, &out)
	return Mapping{ID: out.ID, Subject: subject}
}

// ---- Users of an organization ----------------------------------------------------------------------------------------

// User is a user of an organization.
type User struct {
	ID       string
	Username string
	Password string // the password in force after the first change
}

// NewOrganizationUser makes a user of the organization that holds the organization roles (organization-admin when
// none), signs it in naming the organization, changes the generated password and returns the user with the browser
// of the session.
func NewOrganizationUser(tb testing.TB, org *Organization, roles ...string) (User, *Browser) {
	tb.Helper()
	if len(roles) == 0 {
		roles = []string{"organization-admin"}
	}
	u := User{Username: UniqueName("person")}
	var out struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
		InitialPassword string `json:"initial_password"`
	}
	created(tb, org.Do(tb, http.MethodPost, "/users", map[string]any{"username": u.Username, "display_name": "Helper", "roles": roles}, orgIdempotent()), 201, &out)
	u.ID = out.User.ID
	b := org.API.NewBrowser()
	if r := b.Do(tb, http.MethodPost, "/v1/auth/sign-in", map[string]any{"organization": org.Name, "username": u.Username, "password": out.InitialPassword}, nil); r.Status != 200 {
		tb.Fatalf("sign-in of %s in %s: %d %s", u.Username, org.Name, r.Status, r.Body)
	}
	u.Password = dbtest.NewPassword(tb)
	if r := b.Do(tb, http.MethodPost, "/v1/auth/password", map[string]any{"current_password": out.InitialPassword, "new_password": u.Password}, nil); r.Status != 200 {
		tb.Fatalf("the first password change of %s: %d %s", u.Username, r.Status, r.Body)
	}
	return u, b
}

// Describe is a one-line description of an account, for messages.
func (a Account) Describe() string { return fmt.Sprintf("%s (%s) %v", a.Name, a.ID, a.Roles) }

// Track records a secret the API showed once, so that the checks of the API's output look for it.
func (a *API) Track(secret string) { a.track(secret) }
