package admin_test

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/session"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

// people is an administration API with sign-in (sprint 4.2), a platform administrator and a tenant.
type people struct {
	api      *apitest.API
	d        *dbtest.Database
	root     dbtest.Person // a platform administrator, signed in nowhere yet
	tenant   adminapi.Tenant
	tid      tenant.ID
	adminKey string // the key of the first administrator of the tenant
}

func newPeople(t *testing.T, cfg apitest.PeopleConfig) *people {
	t.Helper()
	return peopleOn(t, apitest.NewPeople(t, cfg))
}

func peopleOn(t *testing.T, api *apitest.API) *people {
	t.Helper()
	p := &people{api: api, d: api.DB}
	p.root = p.d.PlatformUser(t, "root.admin", []string{"platform-admin"})
	p.tenant, p.adminKey = api.Tenant(t, "acme")
	var err error
	if p.tid, err = tenant.ParseID(p.tenant.ID); err != nil {
		t.Fatal(err)
	}
	return p
}

// organizationMember adds a user of the organization of tenant tid and makes it a member of the tenant: the member of a
// tenant that the platform side manages.
func organizationMember(t *testing.T, d *dbtest.Database, tid tenant.ID, username string, roles ...string) dbtest.Person {
	t.Helper()
	u := d.SeedOrganizationUser(t, d.OrganizationOf(t, tid), username)
	d.Member(t, tid, u.ID, roles)
	return u
}

// signInOfOrganization returns a browser signed in as a user of the organization.
func signInOfOrganization(t *testing.T, api *apitest.API, org organization.ID, who dbtest.Person) *apitest.Browser {
	t.Helper()
	var name string
	if err := api.DB.Super(t).QueryRow(context.Background(), "SELECT name FROM pandokos.organization WHERE id = $1::uuid", org.String()).Scan(&name); err != nil {
		t.Fatal(err)
	}
	b := api.NewBrowser()
	body := map[string]any{"organization": name, "username": who.Username, "password": who.Password}
	if r := b.Do(t, http.MethodPost, "/v1/auth/sign-in", body, nil); r.Status != http.StatusOK {
		t.Fatalf("sign-in as a user of the organization: %d %s", r.Status, r.Body)
	}
	return b
}

// signIn returns a browser signed in as the person.
func (p *people) signIn(t *testing.T, who dbtest.Person) *apitest.Browser {
	t.Helper()
	b := p.api.NewBrowser()
	b.MustSignIn(t, who.Username, who.Password)
	return b
}

// sessionOf returns a browser holding a session that is made without a sign-in (a seeded session).
func (p *people) sessionOf(t *testing.T, userID string) *apitest.Browser {
	t.Helper()
	b := p.api.NewBrowser()
	var tok string
	err := p.api.Admin.Platform(context.Background(), func(ctx context.Context, tx store.Tx) error {
		secretTok, _, err := p.api.People.Sessions.Create(ctx, tx, userID, "local")
		tok = secretTok.Reveal()
		return err
	})
	if err != nil {
		t.Fatalf("seed a session: %v", err)
	}
	b.SetCookie(session.CookieName, tok)
	return b
}

// platformCall is a call with the platform key.
func (p *people) platform(t *testing.T, method, path string, body any) *apitest.Response {
	t.Helper()
	return p.api.Do(t, method, path, p.api.PlatformKey(), body, nil)
}

// tenantCall is a call with the key of the first administrator of the tenant.
func (p *people) tenantKey(t *testing.T, method, path string, body any) *apitest.Response {
	t.Helper()
	return p.api.Do(t, method, path, p.adminKey, body, nil)
}

func (p *people) membersPath(suffix string) string {
	return "/v1/tenants/" + p.tenant.ID + "/members" + suffix
}

var reIDs = regexp.MustCompile(`[0-9a-f]{32}`)

// normalize removes what differs between two answers of one kind: the request ID.
func normalize(r *apitest.Response) string {
	return reIDs.ReplaceAllString(string(r.Body), "ID")
}

func code(t testing.TB, r *apitest.Response, status int) adminapi.ProblemCode {
	t.Helper()
	if r.Status != status {
		t.Fatalf("status %d, want %d\n%s", r.Status, status, r.Body)
	}
	return problem(t, r).Code
}

// setCookies returns the Set-Cookie headers of a response.
func setCookies(r *apitest.Response) []string { return r.Header.Values("Set-Cookie") }

// clearsSession reports whether the response tells the browser to forget the session cookie.
func clearsSession(r *apitest.Response) bool {
	for _, c := range setCookies(r) {
		if strings.HasPrefix(c, session.CookieName+"=;") && strings.Contains(c, "Max-Age=0") {
			return true
		}
	}
	return false
}

func since(t time.Time) time.Duration { return time.Since(t) }

var _ = http.StatusOK
