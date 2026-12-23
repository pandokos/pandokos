package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// TestPseudonymizationProblems is T-1927: the ten codes of the vault, the document's list, the member successor
// and Retry-After.
func TestPseudonymizationProblems(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("../../../api/openapi/admin.v1.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas struct {
				ProblemCode struct {
					Enum []string `yaml:"enum"`
				} `yaml:"ProblemCode"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	const successor = "synthetic-successor"
	for _, tc := range []struct {
		code          adminapi.ProblemCode
		status        int
		title, detail string
	}{
		{"scope_busy", 503, "Scope busy", "The scope is being changed by another request. Repeat the request."},
		{"scope_retired", 409, "Scope retired", "The scope was retired into another. Use the scope named in successor."},
		{"scope_limit_reached", 409, "Scope limit reached", "The scope holds its maximum number of values, people or numbers."},
		{"tenant_scope_limit_reached", 409, "Tenant scope limit reached", "The tenant holds its maximum number of scopes."},
		{"tokens_not_restored", 409, "Tokens not restored", "Some tokens could not be restored. Nothing was restored."},
		{"json_not_preserved", 422, "JSON not preserved", "The document could not be kept valid. Nothing was written."},
		{"recognizer_not_configured", 409, "Recognizer not configured", "This installation has no recognizer. Nothing was protected."},
		{"recognizer_unavailable", 503, "Recognizer unavailable", "The recognizer did not answer. Nothing was protected."},
		{"recognizer_timeout", 504, "Recognizer timeout", "The recognizer did not answer in time. Nothing was protected."},
		{"recognizer_too_large", 413, "Too large for the recognizer", "The texts are too large for the recognizer. Nothing was protected."},
	} {
		t.Run(string(tc.code), func(t *testing.T) {
			if !tc.code.Valid() || !slices.Contains(doc.Components.Schemas.ProblemCode.Enum, string(tc.code)) {
				t.Errorf("the code is not in the document")
			}
			var log bytes.Buffer
			s := &server{Base: &Base{log: slog.New(slog.NewJSONHandler(&log, nil))}}
			w := httptest.NewRecorder()
			st := &reqState{id: "req-1", operation: "op"}
			r := httptest.NewRequest(http.MethodPost, "/x", nil)
			r = r.WithContext(context.WithValue(r.Context(), stateKey{}, st))
			// The successor is given with every code: only scope_retired writes it.
			s.fail(w, r, nil, fmt.Errorf("wrapped: %w", &adminapi.RequestError{Code: tc.code, Successor: successor}))
			s.logRequest(r, st, w.Code, 0)
			var p adminapi.Problem
			if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
				t.Fatal(err)
			}
			if w.Code != tc.status || p.Status != tc.status || p.Code != tc.code || p.Title != tc.title || p.Detail != tc.detail ||
				p.Type != "urn:pandokos:problem:"+string(tc.code) {
				t.Errorf("%d %s", w.Code, w.Body.String())
			}
			want := ""
			if tc.code == adminapi.ProblemCodeScopeRetired {
				want = successor
			}
			if p.Successor != want || strings.Contains(w.Body.String(), `"successor"`) != (want != "") {
				t.Errorf("successor %q, want %q", p.Successor, want)
			}
			retry := ""
			if tc.code == adminapi.ProblemCodeScopeBusy {
				retry = "1"
			}
			if got := w.Header().Get("Retry-After"); got != retry {
				t.Errorf("Retry-After %q, want %q", got, retry)
			}
			if !strings.Contains(log.String(), `"error_code":"`+string(tc.code)+`"`) || strings.Contains(log.String(), successor) {
				t.Errorf("the request line: %s", log.String())
			}
		})
	}
}
