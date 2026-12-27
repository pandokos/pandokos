package anthropic_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/anthropic"
	"github.com/pandokos/pandokos/test/wire/families"
)

// The maximal body holds every block type of a request, one value in each leaf. The two lists are written by
// hand: they read no table of the code. %s is where max_tokens stands in messages and not in count_tokens.
const maximal = `{"model":"m-1",%s"temperature":1,"top_k":5,"top_p":0.9,"service_tier":"auto","speed":"standard",
 "inference_geo":"eu","metadata":{"user_id":"anna@example.com"},"stop_sequences":["Ada"],
 "system":[{"type":"text","text":"Help Ada","cache_control":{"type":"ephemeral"}}],
 "tools":[{"name":"lookup","description":"Find Ada","input_schema":{"type":"object","title":"Ada"}}],
 "tool_choice":{"type":"tool","name":"lookup"},"thinking":{"type":"enabled","budget_tokens":1024},
 "output_config":{"effort":"max"},"container":"container_1",
 "context_management":{"edits":[{"type":"clear_tool_uses_20250919"}]},
 "mcp_servers":[{"type":"url","url":"https://ada.example.com","name":"crm","authorization_token":"abc"}],
 "messages":[
  {"role":"user","content":"Call Ada"},
  {"role":"user","content":[
   {"type":"text","text":"Ada again"},
   {"type":"document","title":"Ada file","context":"about Ada","source":{"type":"text","media_type":"text/plain","data":"Ada wrote"}},
   {"type":"document","source":{"type":"content","content":[{"type":"text","text":"Ada inside"}]}},
   {"type":"search_result","source":"https://ada.example.com/a","title":"Ada","content":[{"type":"text","text":"Ada result"}]},
   {"type":"browser_state","tabs":[{"title":"Ada tab","url":"https://ada.example.com/t"}]}]},
  {"role":"assistant","content":[
   {"type":"thinking","thinking":"Ada thought","signature":"c2ln"},
   {"type":"redacted_thinking","data":"ZGF0YQ=="},
   {"type":"text","text":"Ada said","citations":[{"type":"char_location","cited_text":"Ada","document_title":"Ada doc","document_index":0,"start_char_index":1,"end_char_index":2},
    {"type":"web_search_result_location","cited_text":"Ada web","url":"https://ada.example.com/c","title":"Ada page","encrypted_index":"ZW5j"}]},
   {"type":"tool_use","id":"toolu_1","name":"lookup","input":{"who":"Ada","name":"Bruno","model":{"type":"Carla"},"n":3}},
   {"type":"server_tool_use","id":"srvtoolu_1","name":"web_search","input":{"query":"Ada Verdi"}},
   {"type":"web_search_tool_result","tool_use_id":"srvtoolu_1","content":[{"type":"web_search_result","url":"https://ada.example.com/r","title":"Ada r","encrypted_content":"ZW5j"}]},
   {"type":"web_fetch_tool_result","tool_use_id":"srvtoolu_2","content":{"type":"web_fetch_result","url":"https://ada.example.com/f","content":{"type":"document","title":"Ada t","source":{"type":"text","media_type":"text/plain","data":"Ada page"}}}},
   {"type":"code_execution_tool_result","tool_use_id":"srvtoolu_3","content":{"type":"code_execution_result","stdout":"Ada out","stderr":"Ada err","return_code":0,"content":[]}},
   {"type":"bash_code_execution_tool_result","tool_use_id":"srvtoolu_4","content":{"type":"bash_code_execution_result","stdout":"Ada bash","stderr":"Ada fail","return_code":0,"content":[]}},
   {"type":"text_editor_code_execution_tool_result","tool_use_id":"srvtoolu_5","content":{"type":"text_editor_code_execution_view_result","content":"Ada lines"}},
   {"type":"tool_search_tool_result","tool_use_id":"srvtoolu_6","content":{"type":"tool_search_tool_search_result","tool_references":[{"type":"tool_reference","tool_name":"lookup"}]}},
   {"type":"mcp_tool_use","id":"mcptoolu_1","name":"find","server_name":"crm","input":{"who":"Ada"}},
   {"type":"mcp_tool_result","tool_use_id":"mcptoolu_1","content":"Ada found","is_error":false},
   {"type":"advisor_tool_result","tool_use_id":"srvtoolu_7","content":{"type":"advisor_result","text":"Ada advice"}},
   {"type":"mcp_tool_listing","mcp_server_name":"crm"},
   {"type":"fallback","from":{"model":"m-2"},"to":{"model":"m-3"}},
   {"type":"compaction","content":"Ada summary","signature":"c2ln","encrypted_content":"ZW5j"}]},
  {"role":"user","content":[
   {"type":"tool_result","tool_use_id":"toolu_1","content":"Ada is out","is_error":false},
   {"type":"tool_result","tool_use_id":"toolu_1","content":[{"type":"text","text":"Ada was out"},
    {"type":"document","source":{"type":"text","media_type":"text/plain","data":"Ada report"}},
    {"type":"search_result","source":"s Ada","title":"t Ada","content":[{"type":"text","text":"c Ada"}]},
    {"type":"tool_reference","tool_name":"lookup"}]}]},
  {"role":"system","content":[{"type":"text","text":"Ada rule"},
   {"type":"tool_addition","tool":{"type":"mcp_tool_reference","name":"find","server_name":"crm"}},
   {"type":"tool_removal","tool":{"type":"tool_reference","tool_name":"lookup"}}]}]}`

const protected = `metadata.user_id stop_sequences.0 system.0.text messages.0.content messages.1.content.0.text
 messages.1.content.1.title messages.1.content.1.context messages.1.content.1.source.data
 messages.1.content.2.source.content.0.text messages.1.content.3.source messages.1.content.3.title
 messages.1.content.3.content.0.text messages.1.content.4.tabs.0.title messages.1.content.4.tabs.0.url
 messages.2.content.2.text messages.2.content.2.citations.0.cited_text
 messages.2.content.2.citations.0.document_title messages.2.content.2.citations.1.cited_text
 messages.2.content.2.citations.1.url messages.2.content.2.citations.1.title
 messages.2.content.3.input.who messages.2.content.3.input.name messages.2.content.3.input.model.type
 messages.2.content.4.input.query messages.2.content.5.content.0.url messages.2.content.5.content.0.title
 messages.2.content.6.content.url messages.2.content.6.content.content.title
 messages.2.content.6.content.content.source.data messages.2.content.7.content.stdout
 messages.2.content.7.content.stderr messages.2.content.8.content.stdout messages.2.content.8.content.stderr
 messages.2.content.9.content.content messages.2.content.11.input.who messages.2.content.12.content
 messages.2.content.13.content.text messages.3.content.0.content messages.3.content.1.content.0.text
 messages.3.content.1.content.1.source.data messages.3.content.1.content.2.source
 messages.3.content.1.content.2.title messages.3.content.1.content.2.content.0.text messages.4.content.0.text`

const kept = `model temperature top_k top_p service_tier speed inference_geo system.0.type system.0.cache_control.type
 tools.0.name tools.0.description tools.0.input_schema.type tools.0.input_schema.title tool_choice.type
 tool_choice.name thinking.type thinking.budget_tokens output_config.effort container
 context_management.edits.0.type mcp_servers.0.type mcp_servers.0.url mcp_servers.0.name
 mcp_servers.0.authorization_token messages.0.role messages.1.role messages.1.content.0.type
 messages.1.content.1.type messages.1.content.1.source.type messages.1.content.1.source.media_type
 messages.1.content.2.type messages.1.content.2.source.type messages.1.content.2.source.content.0.type
 messages.1.content.3.type messages.1.content.3.content.0.type messages.1.content.4.type
 messages.2.role messages.2.content.0.type messages.2.content.0.thinking messages.2.content.0.signature
 messages.2.content.1.type messages.2.content.1.data messages.2.content.2.type
 messages.2.content.2.citations.0.type messages.2.content.2.citations.0.document_index
 messages.2.content.2.citations.0.start_char_index messages.2.content.2.citations.0.end_char_index
 messages.2.content.2.citations.1.type messages.2.content.2.citations.1.encrypted_index
 messages.2.content.3.type messages.2.content.3.id messages.2.content.3.name messages.2.content.3.input.n
 messages.2.content.4.type messages.2.content.4.id messages.2.content.4.name
 messages.2.content.5.type messages.2.content.5.tool_use_id messages.2.content.5.content.0.type
 messages.2.content.5.content.0.encrypted_content messages.2.content.6.type messages.2.content.6.tool_use_id
 messages.2.content.6.content.type messages.2.content.6.content.content.type
 messages.2.content.6.content.content.source.type messages.2.content.6.content.content.source.media_type
 messages.2.content.7.type messages.2.content.7.tool_use_id messages.2.content.7.content.type
 messages.2.content.7.content.return_code messages.2.content.8.type messages.2.content.8.tool_use_id
 messages.2.content.8.content.type messages.2.content.8.content.return_code messages.2.content.9.type
 messages.2.content.9.tool_use_id messages.2.content.9.content.type messages.2.content.10.type
 messages.2.content.10.tool_use_id messages.2.content.10.content.type
 messages.2.content.10.content.tool_references.0.type messages.2.content.10.content.tool_references.0.tool_name
 messages.2.content.11.type messages.2.content.11.id messages.2.content.11.name
 messages.2.content.11.server_name messages.2.content.12.type messages.2.content.12.tool_use_id
 messages.2.content.12.is_error messages.2.content.13.type messages.2.content.13.tool_use_id
 messages.2.content.13.content.type messages.2.content.14.type messages.2.content.14.mcp_server_name
 messages.2.content.15.type messages.2.content.15.from.model messages.2.content.15.to.model
 messages.2.content.16.type messages.2.content.16.content messages.2.content.16.signature
 messages.2.content.16.encrypted_content messages.3.role messages.3.content.0.type
 messages.3.content.0.tool_use_id messages.3.content.0.is_error messages.3.content.1.type
 messages.3.content.1.tool_use_id messages.3.content.1.content.0.type messages.3.content.1.content.1.type
 messages.3.content.1.content.1.source.type messages.3.content.1.content.1.source.media_type
 messages.3.content.1.content.2.type messages.3.content.1.content.2.content.0.type
 messages.3.content.1.content.3.type messages.3.content.1.content.3.tool_name messages.4.role
 messages.4.content.0.type messages.4.content.1.type messages.4.content.1.tool.type
 messages.4.content.1.tool.name messages.4.content.1.tool.server_name messages.4.content.2.type
 messages.4.content.2.tool.type messages.4.content.2.tool.tool_name`

// TestCanaryOfTheRequest is T-2024 for the anthropic family, messages and count_tokens.
func TestCanaryOfTheRequest(t *testing.T) {
	for _, c := range []struct{ operation, extra, kept string }{
		{"messages", `"max_tokens":100,"stream":false,`, kept + " max_tokens stream"},
		{"messages.count_tokens", "", kept},
	} {
		t.Run(c.operation, func(t *testing.T) {
			body := strings.Replace(maximal, "%s", c.extra, 1)
			req := families.Parse(t, anthropic.Adapter(), c.operation, body)
			families.Classify(t, []byte(body), req, protected, c.kept)
			got, err := req.Texts()
			if err != nil {
				t.Fatal(err)
			}
			if got.Unreadable != 0 || got.KeptAtProvider || !got.Reasoning {
				t.Errorf("unreadable %d, kept %t, reasoning %t", got.Unreadable, got.KeptAtProvider, got.Reasoning)
			}
		})
	}
}

func message(block string) string {
	return `{"model":"m","max_tokens":1,"messages":[{"role":"user","content":[` + block + `]}]}`
}

// TestUnreadableAndKept: media and unknown types are unreadable; a continued thread is kept at the provider.
func TestUnreadableAndKept(t *testing.T) {
	for i, c := range []struct {
		body             string
		unreadable, kept bool
	}{
		{message(`{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGk="}}`), true, false},
		{message(`{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"aGk="}}`), true, false},
		{message(`{"type":"document","source":{"type":"url","url":"https://example.com/a.pdf"}}`), true, false},
		{message(`{"type":"document","source":{"type":"file","file_id":"f"}}`), true, false},
		{message(`{"type":"container_upload","file_id":"f"}`), true, false},
		{message(`{"type":"hologram","text":"Ada"}`), true, false},
		{message(`{"type":"tool_result","tool_use_id":"t","content":[{"type":"image","source":{"type":"url","url":"u"}}]}`), true, false},
		{message(`{"type":"text","text":7}`), true, false},
		{message(`{"type":"tool_result","tool_use_id":"t","content":7}`), true, false},
		{message(`[1,2]`), true, false},
		{`{"model":"m","max_tokens":1,"messages":[],"system":[1]}`, true, false},
		{`{"model":"m","max_tokens":1,"messages":[],"thread":{"type":"continue","id":"th"}}`, false, true},
	} {
		got, err := families.Parse(t, anthropic.Adapter(), "messages", c.body).Texts()
		if err != nil {
			t.Errorf("case %d: %v", i, err)
			continue
		}
		if (got.Unreadable > 0) != c.unreadable || got.KeptAtProvider != c.kept {
			t.Errorf("case %d: unreadable %d, kept %t", i, got.Unreadable, got.KeptAtProvider)
		}
	}
}

// TestNoWayToPassUnseen: T-2024, one case for each way a text could be missed.
func TestNoWayToPassUnseen(t *testing.T) {
	const a, b = "PLANTED-ONE", "PLANTED-TWO"
	for name, c := range map[string]struct {
		body    string
		planted []string
	}{
		"unknown member":                 {message(`{"type":"text","text":"x","note":{"deep":["` + a + `"]}}`), []string{a}},
		"nested result":                  {message(`{"type":"tool_result","tool_use_id":"t","content":[{"type":"text","text":"x","extra":{"text":"` + a + `"}}]}`), []string{a}},
		"names of structure in an input": {message(`{"type":"tool_use","id":"t","name":"f","input":{"type":"` + a + `","id":"` + b + `","mcp_servers":["` + a + `"],"tools":["` + b + `"]}}`), []string{a, b}},
		"servers below the root":         {message(`{"type":"text","text":"x","mcp_servers":["` + a + `"]}`), []string{a}},
		"signature outside reasoning":    {message(`{"type":"text","text":"x","signature":"` + a + `","encrypted_content":"` + b + `"}`), []string{a, b}},
		"member twice":                   {message(`{"type":"text","text":"` + a + `","text":"` + b + `"}`), []string{a, b}},
		"type twice":                     {message(`{"type":"redacted_thinking","type":"text","text":"` + a + `"}`), []string{a}},
		"case of a key":                  {message(`{"Type":"text","TEXT":"` + a + `","type":"text","text":"` + b + `"}`), []string{a, b}},
		"bytes that are not UTF-8":       {message(`{"type":"text","text":"` + a + "\xff" + `"}`), []string{a}},
		"an input that is a string":      {message(`{"type":"tool_use","id":"t","name":"f","input":"` + a + `"}`), []string{a}},
		"thinking with an empty signature is never changed but searched": {`{"model":"m","max_tokens":1,"messages":[{"role":"assistant","content":[{"type":"text","text":"x","thinking":"` + a + `"}]}]}`, []string{a}},
	} {
		t.Run(name, func(t *testing.T) {
			families.NoLeak(t, anthropic.Adapter(), families.Operation(t, anthropic.Adapter(), "messages"), []byte(c.body), c.planted...)
		})
	}
	// A value that a bad byte breaks is none that a detector looks for: the body is refused whole.
	broken := message(`{"type":"text","text":"PLANTED` + "\xff" + `-ONE"}`)
	_, err := families.Parse(t, anthropic.Adapter(), "messages", broken).Texts()
	if !errors.Is(err, family.ErrNotProtectable) {
		t.Errorf("a value broken by a byte that is not UTF-8 is not refused: %v", err)
	}
}

// TestProtectedBodyKeepsBrackets is T-2023 for the anthropic family.
func TestProtectedBodyKeepsBrackets(t *testing.T) {
	req := families.Parse(t, anthropic.Adapter(), "messages", message(`{"type":"text","text":"Ada"}`))
	after, err := req.WithTexts([]string{"<NAME_1> & <EMAIL_2>"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(after), `"<NAME_1> & <EMAIL_2>"`) {
		t.Errorf("the brackets are not written as they are: %s", after)
	}
}

// TestSearchedReasoning: thinking without a signature is searched; signed and redacted thinking are not.
func TestSearchedReasoning(t *testing.T) {
	body := `{"model":"m","max_tokens":1,"messages":[{"role":"assistant","content":[
	 {"type":"thinking","thinking":"READABLE","signature":""},{"type":"thinking","thinking":"SEALED","signature":"c2ln"},
	 {"type":"redacted_thinking","data":"ZGF0YQ=="},
	 {"type":"compaction","content":"UNSEALED"}]}]}`
	got, err := families.Parse(t, anthropic.Adapter(), "messages", body).Texts()
	if err != nil {
		t.Fatal(err)
	}
	if !got.Reasoning || got.Unreadable != 0 || len(got.Texts) != 0 {
		t.Errorf("reasoning %t, unreadable %d, %d texts", got.Reasoning, got.Unreadable, len(got.Texts))
	}
	all := strings.Join(got.Searched, " ")
	if !strings.Contains(all, "READABLE") || !strings.Contains(all, "UNSEALED") || strings.Contains(all, "SEALED ") {
		t.Errorf("searched: %d texts", len(got.Searched))
	}
}
