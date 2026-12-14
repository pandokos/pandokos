package admin_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

// T-1512 is the canaries of identity: the secret of a key, a password a person types, the password the service
// generates, a password hash and a token are planted through the operations of an organization and of the platform,
// accepted and refused, with the log at debug, and appear in no log line, error, problem body, audit detail, notification
// or export; a secret shows in the one response that creates it and nowhere else.
func TestIdentityCanary(t *testing.T) {
	apitest.Need(t, "C5", "createOrganizationServiceAccount", "createOrganizationUser", "createPlatformServiceAccount")
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	org := api.Organization(t, apitest.UniqueName("org"), 5)

	type output struct{ name, text string }
	var responses []output
	record := func(name string, r *apitest.Response) *apitest.Response {
		var h strings.Builder
		for k, v := range r.Header {
			fmt.Fprintf(&h, "%s: %s\n", k, strings.Join(v, ","))
		}
		responses = append(responses, output{name, h.String() + string(r.Body)})
		return r
	}
	secrets := map[string]string{}
	plant := func(value, shownBy string) string { secrets[value] = shownBy; return value }

	typedPassword := plant(apitest.Canary("password"), "")
	username := apitest.UniqueName("canary")
	api.DB.CompleteUpgrade(t) // an organization user is made once the upgrade is complete
	created := object(t, "create user", record("create user", org.Do(t, http.MethodPost, "/users", map[string]any{"username": username, "display_name": "Canary", "roles": []string{"organization-auditor"}}, newIdem())), http.StatusCreated)
	generated := plant(text(created, "initial_password"), "create user")
	if generated == "" {
		t.Fatalf("no generated password: %v", created)
	}
	userID := text(member(created, "user"), "id")

	// Refused and accepted sign-ins, a change of password, a reset.
	record("unknown user", api.NewBrowser().Do(t, http.MethodPost, "/v1/auth/sign-in", map[string]any{"organization": org.Name, "username": apitest.Canary("user"), "password": typedPassword}, nil))
	record("wrong password", api.NewBrowser().Do(t, http.MethodPost, "/v1/auth/sign-in", map[string]any{"organization": org.Name, "username": username, "password": typedPassword}, nil))
	b := api.NewBrowser()
	in := record("sign-in", b.Do(t, http.MethodPost, "/v1/auth/sign-in", map[string]any{"organization": org.Name, "username": username, "password": generated}, nil))
	status(t, "sign-in", in, http.StatusOK)
	plant(b.Token(), "sign-in")
	next := plant(dbtest.NewPassword(t), "")
	record("change", b.Do(t, http.MethodPost, "/v1/auth/password", map[string]any{"current_password": generated, "new_password": next}, nil))
	var hash string
	api.DB.SuperQueryRow(t, `SELECT password_hash FROM pandokos.organization_local_account WHERE user_id = $1::uuid`, &hash, userID)
	plant(hash, "")
	reset := object(t, "reset", record("reset", org.Do(t, http.MethodPost, "/users/"+userID+"/reset-password", map[string]any{}, newIdem())), http.StatusOK)
	plant(text(reset, "initial_password"), "reset")

	// Keys of an account, of both levels; a token presented where it is not accepted.
	acct := object(t, "account", record("account", org.Do(t, http.MethodPost, "/service-accounts", map[string]any{"name": apitest.UniqueName("oa"), "roles": []string{"organization-auditor"}}, newIdem())), http.StatusCreated)
	key := object(t, "key", record("key", org.Do(t, http.MethodPost, "/keys", map[string]any{"service_account": text(acct, "id")}, newIdem())), http.StatusCreated)
	plant(text(key, "key"), "key")
	api.Track(text(key, "key"))
	pacct := object(t, "platform account", record("platform account", api.PlatformCaller().Do(t, http.MethodPost, accounts, map[string]any{"name": apitest.UniqueName("pa"), "roles": []string{"platform-auditor"}}, newIdem())), http.StatusCreated)
	pkey := object(t, "platform key", record("platform key", api.PlatformCaller().Do(t, http.MethodPost, "/v1/platform-keys", map[string]any{"service_account": text(pacct, "id")}, newIdem())), http.StatusCreated)
	plant(text(pkey, "secret"), "platform key")
	api.Track(text(pkey, "secret"))
	record("a token that nothing registers", api.Do(t, http.MethodGet, "/v1/me", "eyJhbGciOiJFUzI1NiJ9."+apitest.Canary("token")+".c2ln", nil, nil))
	plant("eyJhbGciOiJFUzI1NiJ9."+apitest.Canary("token")+".c2ln", "")

	logs := api.Logs.String()
	rows := api.DB.AllAuditText(t)
	for value, shownBy := range secrets {
		if value == "" {
			continue
		}
		if strings.Contains(logs, value) {
			t.Errorf("a secret planted for %q is in the log", shownBy)
		}
		if strings.Contains(rows, value) {
			t.Errorf("a secret planted for %q is in an audit log", shownBy)
		}
		for _, r := range responses {
			if strings.Contains(r.text, value) && r.name != shownBy {
				t.Errorf("the response %q shows a secret that only %q may show", r.name, shownBy)
			}
		}
		exp := org.Do(t, http.MethodGet, "/audit/export", nil, nil)
		if strings.Contains(string(exp.Body), value) {
			t.Errorf("the export of the organization's log holds a secret planted for %q", shownBy)
		}
	}
}
