package psdeclare_test

// The export of the text of protected calls in the member: T-2073.

import (
	"slices"
	"strings"
	"testing"
)

func TestPlanAndApplyTheExport(t *testing.T) {
	t.Parallel()
	in := newInstallation(t, true)
	const want = `pseudonymization:
  export: {enabled: true, endpoint: "https://collector.example.com"}
`
	p := in.plan(t, want)
	if got := lines(p); !slices.Equal(got, []string{"update pseudonymization_export"}) {
		t.Fatalf("the plan is %v: %s", got, all(p))
	}
	in.apply(t, p)
	if got := in.do(t, "GET", "/pseudonymization/settings", nil); !strings.Contains(got, `"export_enabled":true`) ||
		!strings.Contains(got, `"export_endpoint":"https://collector.example.com"`) {
		t.Errorf("the settings after the apply: %s", got)
	}
	if again := in.plan(t, want); len(lines(again)) != 0 {
		t.Errorf("a second plan has %v", lines(again))
	}
	// A member without the export leaves it as it is.
	if p := in.plan(t, "pseudonymization: {}\n"); len(lines(p)) != 0 {
		t.Errorf("a member without the export plans %v", lines(p))
	}

	// The export is written back, and never a header.
	value := "Bearer " + "test-" + "declared"
	in.do(t, "PATCH", "/pseudonymization/settings", map[string]any{"export_headers": map[string]string{"Authorization": value}})
	text, leftOut := in.export(t, in.key)
	if !strings.Contains(text, "https://collector.example.com") || strings.Contains(text, value) || len(leftOfModule(leftOut)) != 0 {
		t.Errorf("the export of the document: %s; left out %v", text, leftOut)
	}

	// Stored headers do not follow to another address; no address removes them.
	_, err := in.diff(t, in.key, strings.Replace(want, "collector.", "other.", 1))
	if err == nil || !strings.Contains(err.Error(), "export.endpoint") {
		t.Errorf("another address with stored headers: %v", err)
	}
	p = in.plan(t, "pseudonymization:\n  export: {enabled: false}\n")
	if !strings.Contains(line(p, "pseudonymization_export"), "headers are removed") {
		t.Errorf("the line: %s", all(p))
	}
	in.apply(t, p)

	// A caller that may not read the settings cannot plan an export, and plans the rest.
	reader := in.caller(t, writerPermissions("pseudonymization_policy:read", "pseudonymization_policy:write"))
	if _, err := in.diff(t, reader, want); err == nil || !strings.Contains(err.Error(), "settings") {
		t.Errorf("without the permission: %v", err)
	}
	if _, err := in.diff(t, reader, "pseudonymization: {}\n"); err != nil {
		t.Errorf("without the permission and with no export: %v", err)
	}
}
