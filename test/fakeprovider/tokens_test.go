package fakeprovider

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/fixtures"
)

// The request of each protocol: a system text and a definition of tools that hold shapes of tokens, which are not
// read, a history, and the last turn.
func tokensRequest(path string, stream, tools bool) string {
	var b map[string]any
	user := func(s string) map[string]any { return map[string]any{"role": "user", "content": s} }
	history := []any{user("I am <NAME_1>"), map[string]any{"role": "assistant", "content": "Yes, <NAME_1>."},
		user("write to <EMAIL_1> and <PERSON_2:NAME_3 SURNAME_4>, not <EMAIL_1>")}
	tool := map[string]any{"name": "book", "description": "for <CARD_9>"}
	switch path {
	case pathChat:
		b = map[string]any{"messages": append([]any{map[string]any{"role": "system", "content": "as <PHONE_9>"}}, history...)}
		tool = map[string]any{"type": "function", "function": tool}
	case pathResponses:
		b = map[string]any{"instructions": "as <PHONE_9>", "input": history}
		tool["type"] = "function"
	case pathMessages:
		b = map[string]any{"system": "as <PHONE_9>", "messages": history, "max_tokens": 100}
	}
	b["model"], b["stream"] = ModelTokens, stream
	if tools {
		b["tools"] = []any{tool}
	}
	out, _ := json.Marshal(b)
	return string(out)
}

// tokensAnswer is what a caller reads of an answer: the pieces of the text and of the arguments of the tool.
type tokensAnswer struct {
	text, args []string
	tool       string
}

func (a tokensAnswer) joined() (string, string) {
	return strings.Join(a.text, ""), strings.Join(a.args, "")
}

func askTokens(t *testing.T, s *Server, path, control string, stream, tools bool) tokensAnswer {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.URL()+path, strings.NewReader(tokensRequest(path, stream, tools)))
	if err != nil {
		t.Fatal(err)
	}
	if path == pathMessages {
		req.Header.Set("X-Api-Key", fixtures.CanaryProviderKey)
		req.Header.Set("Anthropic-Version", "2023-06-01")
	} else {
		req.Header.Set("Authorization", "Bearer "+fixtures.CanaryProviderKey)
	}
	if control != "" {
		req.Header.Set("User-Agent", control)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("%d %v %s", res.StatusCode, err, raw)
	}
	var out tokensAnswer
	type object = map[string]any
	at := func(v any, names ...any) any {
		for _, n := range names {
			switch k := n.(type) {
			case string:
				m, _ := v.(object)
				v = m[k]
			case int:
				l, _ := v.([]any)
				if k >= len(l) {
					return nil
				}
				v = l[k]
			}
		}
		return v
	}
	add := func(list *[]string, v any) {
		if s, _ := v.(string); s != "" {
			*list = append(*list, s)
		}
	}
	name := func(v any) {
		if s, _ := v.(string); s != "" {
			out.tool = s
		}
	}
	read := func(v object) {
		switch path {
		case pathChat:
			for _, member := range []string{"message", "delta"} {
				add(&out.text, at(v, "choices", 0, member, "content"))
				add(&out.args, at(v, "choices", 0, member, "tool_calls", 0, "function", "arguments"))
				name(at(v, "choices", 0, member, "tool_calls", 0, "function", "name"))
			}
		case pathResponses:
			switch v["type"] {
			case "response.output_text.delta":
				add(&out.text, v["delta"])
			case "response.function_call_arguments.delta":
				add(&out.args, v["delta"])
			case "response.output_item.added":
				name(at(v, "item", "name"))
			case nil:
				items, _ := v["output"].([]any)
				for _, i := range items {
					add(&out.text, at(i, "content", 0, "text"))
					add(&out.args, at(i, "arguments"))
					name(at(i, "name"))
				}
			}
		case pathMessages:
			switch v["type"] {
			case "content_block_start":
				name(at(v, "content_block", "name"))
			case "content_block_delta":
				add(&out.text, at(v, "delta", "text"))
				add(&out.args, at(v, "delta", "partial_json"))
			case "message":
				blocks, _ := v["content"].([]any)
				for _, b := range blocks {
					add(&out.text, at(b, "text"))
					name(at(b, "name"))
					if in := at(b, "input"); in != nil {
						j, _ := json.Marshal(in)
						add(&out.args, string(j))
					}
				}
			}
		}
	}
	if !stream {
		var v object
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("%v: %s", err, raw)
		}
		read(v)
		return out
	}
	for _, ev := range splitEvents(raw) {
		for _, line := range strings.Split(string(ev), "\n") {
			data, ok := strings.CutPrefix(line, "data: ")
			if !ok || data == "[DONE]" {
				continue
			}
			var v object
			if err := json.Unmarshal([]byte(data), &v); err != nil {
				t.Fatalf("%v: %s", err, data)
			}
			read(v)
		}
	}
	return out
}

func argsOf(t *testing.T, args string) []string {
	t.Helper()
	var v struct{ Values []string }
	if err := json.Unmarshal([]byte(args), &v); err != nil {
		t.Fatalf("%v: %q", err, args)
	}
	return v.Values
}

// TestTokensModel: the model fake-tokens answers, on the three protocols, with the tokens of the conversation it
// received, as text and as the arguments of a tool, cut where the control says.
func TestTokensModel(t *testing.T) {
	want := []string{"<NAME_1>", "<EMAIL_1>", "<PERSON_2:NAME_3 SURNAME_4>"}
	text := "Seen: <NAME_1> and <EMAIL_1> and <PERSON_2:NAME_3 SURNAME_4> end."
	for name, path := range map[string]string{"chat": pathChat, "responses": pathResponses, "messages": pathMessages} {
		t.Run(name, func(t *testing.T) {
			s := New(t)
			for _, stream := range []bool{false, true} {
				a := askTokens(t, s, path, "", stream, true)
				got, args := a.joined()
				if got != text || a.tool != "book" || !slices.Equal(argsOf(t, args), want) {
					t.Fatalf("stream %v: text %q, tool %q, arguments %q", stream, got, a.tool, args)
				}
			}
			t.Run("no tools declared, no tool call", func(t *testing.T) {
				for _, stream := range []bool{false, true} {
					if a := askTokens(t, s, path, "", stream, false); len(a.args) != 0 || a.tool != "" {
						t.Errorf("stream %v: %+v", stream, a)
					}
				}
			})
			t.Run("cut at every position of a token", func(t *testing.T) {
				for n := 1; n < len("<EMAIL_1>"); n++ {
					a := askTokens(t, s, path, "fake-tokens cut="+strconv.Itoa(n), true, true)
					got, args := a.joined()
					if got != text || !slices.Equal(argsOf(t, args), want) {
						t.Fatalf("cut %d: %q %q", n, got, args)
					}
					for _, pieces := range [][]string{a.text, a.args} {
						for _, tok := range want {
							if n >= len(tok) {
								continue
							}
							if !slices.ContainsFunc(pieces, func(p string) bool { return strings.HasSuffix(p, tok[:n]) }) {
								t.Errorf("cut %d: no piece ends with %q of %q", n, tok[:n], pieces)
							}
							if slices.ContainsFunc(pieces, func(p string) bool { return strings.Contains(p, tok) }) {
								t.Errorf("cut %d: %q is whole in one piece", n, tok)
							}
						}
					}
				}
			})
			t.Run("one character an event", func(t *testing.T) {
				a := askTokens(t, s, path, "fake-tokens chars", true, true)
				got, args := a.joined()
				if got != text || len(a.text) != len(text) || len(a.args) != len(args) {
					t.Errorf("%q in %d pieces, arguments in %d", got, len(a.text), len(a.args))
				}
			})
			t.Run("spaces next to the brackets", func(t *testing.T) {
				got, args := askTokens(t, s, path, "fake-tokens spaces", true, true).joined()
				if !strings.Contains(got, "< EMAIL_1 >") || argsOf(t, args)[1] != "< EMAIL_1 >" {
					t.Errorf("%q %q", got, args)
				}
			})
			t.Run("no brackets in the arguments", func(t *testing.T) {
				got, args := askTokens(t, s, path, "fake-tokens bare", false, true).joined()
				if got != text || argsOf(t, args)[1] != "EMAIL_1" {
					t.Errorf("%q %q", got, args)
				}
			})
			t.Run("a token never issued and one with a changed number", func(t *testing.T) {
				got, args := askTokens(t, s, path, "fake-tokens unknown", true, true).joined()
				for _, tok := range []string{"<PROJECT_7>", "<NAME_1001>", "<name 5>"} {
					if !strings.Contains(got, tok) || !slices.Contains(argsOf(t, args), tok) {
						t.Errorf("%s is not in %q and %q", tok, got, args)
					}
				}
			})
		})
	}
}
