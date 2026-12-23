package connection_test

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
	"github.com/pandokos/pandokos/test/testutil"
)

// documentNamePattern is the pattern of the schema Name of the API document.
func documentNamePattern(t *testing.T) *regexp.Regexp {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "api", "openapi", "admin.v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Pattern string `yaml:"pattern"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	p := doc.Components.Schemas["Name"].Pattern
	if p == "" {
		t.Fatal("the document has no pattern for Name")
	}
	return regexp.MustCompile(p)
}

// fieldOf is the member an error names, "" when it is not an error of the rules.
func fieldOf(err error) string {
	var e *connection.Error
	if errors.As(err, &e) {
		return e.Field
	}
	return ""
}

// T-1645: the rules of the name and the description of a connection; the name pattern is the document's Name.
func TestNameAndDescription(t *testing.T) {
	doc := documentNamePattern(t)
	names := []string{"a", "0", "a-b", "crm", "crm-eu-1", strings.Repeat("a", 63), "", "-a", "a-", "A", "Crm", "a_b", "a b", "a/b", "a.b",
		"é", strings.Repeat("a", 64), "a\n", "a\x00"}
	for _, n := range names {
		err := connection.CheckName(n)
		if want := doc.MatchString(n); want && err != nil {
			t.Errorf("name %q is a Name of the document and was refused: %v", n, err)
		} else if !want && (err == nil || fieldOf(err) != "name") {
			t.Errorf("name %q is not a Name of the document and gave %v, want an error on name", n, err)
		}
	}
	for _, d := range []string{"", "a description", strings.Repeat("d", 500), strings.Repeat("é", 500)} {
		if err := connection.CheckDescription(d); err != nil {
			t.Errorf("a description of %d characters was refused: %v", len([]rune(d)), err)
		}
	}
	for _, d := range []string{strings.Repeat("d", 501), strings.Repeat("é", 501)} {
		if err := connection.CheckDescription(d); err == nil || fieldOf(err) != "description" {
			t.Errorf("a description of %d characters gave %v, want an error on description", len([]rune(d)), err)
		}
	}
}
