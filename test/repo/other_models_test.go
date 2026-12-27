package repo

import (
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/anthropic"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/openai"
)

// TestMembersThatNameAnotherModel keeps the places that say "other models may answer" in step: a row that a
// text table marks so is in the list of members its family refuses, and the gateway guide names every member
// of the lists and holds the message of the refusal.
func TestMembersThatNameAnotherModel(t *testing.T) {
	for _, f := range []struct {
		name       string
		rows, list []string
	}{
		{anthropic.Name, anthropic.OtherModelRows(), anthropic.OtherModelMembers},
		{openai.Name, openai.OtherModelRows(), openai.OtherModelMembers},
	} {
		if len(f.rows) == 0 {
			t.Errorf("%s: no row of a text table says that other models may answer", f.name)
		}
		for _, row := range f.rows {
			// A row does not say that the way goes into the elements of an array.
			if !slices.ContainsFunc(f.list, func(name string) bool { return strings.ReplaceAll(name, "[]", "") == row }) {
				t.Errorf("%s: %q lets other models answer and a request that sets it is not refused", f.name, row)
			}
		}
	}

	guide := read(t, "docs/operations/gateway.md")
	if !strings.Contains(guide, family.CodeInvalidRequest.Message()) {
		t.Error("the gateway guide does not hold the message of invalid_request")
	}
	const title = "## 3b. What the provider does on the caller's word"
	_, section, ok := strings.Cut(guide, title+"\n")
	if !ok {
		t.Fatalf("the gateway guide has no section %q", title)
	}
	section, _, _ = strings.Cut(section, "\n## ")
	names := slices.Concat(anthropic.OtherModelMembers, openai.OtherModelMembers,
		[]string{anthropic.ToolModel, anthropic.InlineToolModel}, openai.ToolPlaces)
	for _, member := range openai.ToolModels {
		names = append(names, "tools[]."+member)
	}
	for _, name := range names {
		if !strings.Contains(section, "`"+name+"`") {
			t.Errorf("the section %q does not name `%s`", title, name)
		}
	}
}
