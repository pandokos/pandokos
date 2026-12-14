package admin

import (
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
)

// TestOrganizationProblems is the mapping of §5.5: the errors of the store and of the decision become the problem codes of the API.
func TestOrganizationProblems(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"a decision in a suspended organization", errOrganizationState, 403, "organization_suspended"},
		{"another organization's tenant", store.ErrNotInOrganization, 404, "not_found"},
		{"no organization in the transaction", store.ErrNoOrganization, 403, "forbidden"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &server{Base: &Base{log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
			w := httptest.NewRecorder()
			s.fail(w, httptest.NewRequest("POST", "/x", nil), nil, tc.err)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), `"code":"`+tc.code+`"`) {
				t.Errorf("%d %s, want %d %s", w.Code, w.Body.String(), tc.status, tc.code)
			}
		})
	}
}

// TestOrganizationTarget is the organization an operation acts on: the caller's own without a name in the path,
// or by its ID or its name; any other is not own.
func TestOrganizationTarget(t *testing.T) {
	t.Parallel()
	own, other := organization.ID{1}, organization.ID{2}
	p := authz.Principal{OrganizationID: own, OrganizationName: "acme"}
	for _, tc := range []struct {
		name   string
		params map[string]string
		id     organization.ID
		isOwn  bool
	}{
		{"no organization in the path", map[string]string{}, own, false},
		{"its ID", map[string]string{"organization": own.String()}, own, true},
		{"its name", map[string]string{"organization": "acme"}, own, true},
		{"another ID", map[string]string{"organization": other.String()}, other, false},
		{"another name", map[string]string{"organization": "other"}, organization.ID{}, false},
	} {
		id, isOwn := organizationTarget(p, &adminapi.Operation{ID: "listOrganizationTenants"}, tc.params)
		if id != tc.id || isOwn != tc.isOwn {
			t.Errorf("%s: %v %v, want %v %v", tc.name, id, isOwn, tc.id, tc.isOwn)
		}
	}
	if id, isOwn := organizationTarget(p, &adminapi.Operation{ID: "getOwnOrganization"}, map[string]string{}); id != own || !isOwn {
		t.Errorf("getOwnOrganization: %v %v", id, isOwn)
	}
	if _, isOwn := organizationTarget(authz.Principal{}, &adminapi.Operation{ID: "listOrganizationTenants"}, map[string]string{"organization": "acme"}); isOwn {
		t.Error("a principal without an organization owns one")
	}
}
