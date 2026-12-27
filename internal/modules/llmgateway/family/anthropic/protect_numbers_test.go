package anthropic_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/anthropic"
	"github.com/pandokos/pandokos/test/wire/families"
)

// numbersOfTheProvider holds a number, the same one everywhere, in each member that the provider reads as a number.
const numbersOfTheProvider = `{"model":"m","max_tokens":3951234567,"server_timeout_minutes":3951234567,"temperature":3951234567,"top_k":3951234567,"top_p":3951234567,
 "thinking":{"type":"enabled","budget_tokens":3951234567},
 "output_config":{"task_budget":{"total":3951234567,"remaining":3951234567}},
 "messages":[{"role":"assistant","content":[
  {"type":"browser_state","tabs":[],"state_changes":[{"type":"download_completed","url":"u","size_bytes":3951234567}]},
  {"type":"text","text":"x","citations":[
   {"type":"char_location","cited_text":"c","document_index":3951234567,"start_char_index":3951234567,"end_char_index":3951234567},
   {"type":"page_location","cited_text":"c","document_index":3951234567,"start_page_number":3951234567,"end_page_number":3951234567},
   {"type":"content_block_location","cited_text":"c","document_index":3951234567,"start_block_index":3951234567,"end_block_index":3951234567},
   {"type":"search_result_location","cited_text":"c","search_result_index":3951234567,"start_block_index":3951234567,"end_block_index":3951234567}]},
  {"type":"code_execution_tool_result","tool_use_id":"t","content":{"type":"code_execution_result","stdout":"x","return_code":3951234567}},
  {"type":"code_execution_tool_result","tool_use_id":"t","content":{"type":"encrypted_code_execution_result","stderr":"x","return_code":3951234567}},
  {"type":"bash_code_execution_tool_result","tool_use_id":"t","content":{"type":"bash_code_execution_result","stdout":"x","return_code":3951234567}},
  {"type":"text_editor_code_execution_tool_result","tool_use_id":"t","content":{"type":"text_editor_code_execution_view_result",
   "content":"x","num_lines":3951234567,"start_line":3951234567,"total_lines":3951234567}},
  {"type":"text_editor_code_execution_tool_result","tool_use_id":"t","content":{"type":"text_editor_code_execution_str_replace_result",
   "lines":["x"],"old_start":3951234567,"old_lines":3951234567,"new_start":3951234567,"new_lines":3951234567}}]}]}`

// TestNumbersOfTheProvider: a number where the provider reads one is structure.
func TestNumbersOfTheProvider(t *testing.T) {
	got, err := families.Parse(t, anthropic.Adapter(), "messages", numbersOfTheProvider).Texts()
	if err != nil || got.Unreadable != 0 || len(got.Searched) != 0 {
		t.Errorf("%v, unreadable %d, searched %q", err, got.Unreadable, got.Searched)
	}
}

// TestNumbersWithNoRow: a number in a member that the tables do not hold is searched when it is whole.
func TestNumbersWithNoRow(t *testing.T) {
	for name, c := range map[string]struct {
		body     string
		searched []string
	}{
		"of the body":        {`{"model":"m","max_tokens":1,"messages":[],"zz":{"deep":[{"phone":3951234567}],"ratio":0.82312}}`, []string{"3951234567"}},
		"of a message":       {`{"model":"m","max_tokens":1,"messages":[{"role":"user","customer_phone":3951234567,"content":"x"}]}`, []string{"3951234567"}},
		"of a block":         {message(`{"type":"text","text":"x","phone":3951234567}`), []string{"3951234567"}},
		"of a reasoning":     {message(`{"type":"thinking","thinking":"","signature":"","phone":3951234567}`), []string{"3951234567"}},
		"in a tool's input":  {message(`{"type":"tool_use","id":"t","name":"f","input":{"phone":3951234567}}`), nil},
		"of a tool's schema": {`{"model":"m","max_tokens":1,"messages":[],"tools":[{"name":"f","input_schema":{"maximum":3951234567}}]}`, nil},
	} {
		got, err := families.Parse(t, anthropic.Adapter(), "messages", c.body).Texts()
		if err != nil || !slices.Equal(got.Searched, c.searched) {
			t.Errorf("%s: %v, searched %q", name, err, got.Searched)
		}
	}
}
