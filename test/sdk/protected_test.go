package sdk

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/packages/respjson"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testutil"
)

// The answer of the model fake-tokens to a request that holds the protected name and address, as the caller of the
// protected account reads it.
func restoredText() string { return "Seen: " + protectedName + " and " + protectedEmail + " end." }

func question() string {
	return "Sono " + protectedName + ". Scrivetemi a " + protectedEmail + "."
}

// controls are the ways the fake writes its tokens. The cut is at every position of the address's token, whose
// shorter neighbour is cut with it.
func controls() []string {
	out := []string{"", "chars", "spaces", "bare"}
	for n := 1; n < len("<EMAIL_1>"); n++ {
		out = append(out, "cut="+strconv.Itoa(n))
	}
	return out
}

// startProtected is a gateway with the protected account, and a client of it.
func startProtected(t *testing.T) (openai.Client, *fakeprovider.Server) {
	t.Helper()
	up := fakeprovider.New(t)
	targets := map[string]gateway.Target{"openai/" + fakeprovider.ModelTokens: testutil.TargetFor(up, "openai", fakeprovider.ModelTokens)}
	addr, _ := startServerKeys(t, map[string]string{"openai": "openai"}, targets,
		map[string]string{"openai": fixtures.CanaryProviderKey}, nil, map[string]authz.Principal{protectedKey: protectedPrincipal()})
	return newClient("http://"+addr+"/openai/v1", protectedKey), up
}

// protectedOptions name the scope and steer the fake.
func protectedOptions(scope, control string) []option.RequestOption {
	out := []option.RequestOption{option.WithHeader("User-Agent", strings.TrimSpace(fakeprovider.ModelTokens+" "+control))}
	if scope != "" {
		out = append(out, option.WithHeader("X-Pandokos-Scope", scope))
	}
	return out
}

// providerSawNoValue fails when the provider was sent one of the values.
func providerSawNoValue(t *testing.T, up *fakeprovider.Server) {
	t.Helper()
	if len(up.Requests()) == 0 {
		t.Fatal("the provider received nothing")
	}
	for i, r := range up.Requests() {
		if strings.Contains(string(r.Body), protectedName) || strings.Contains(string(r.Body), protectedEmail) {
			t.Fatalf("the provider received a value in its request %d", i)
		}
	}
}

// checkArguments demands the arguments of the tool: valid JSON that holds the values.
func checkArguments(t *testing.T, args string, more ...string) {
	t.Helper()
	var got struct{ Values []string }
	if err := json.Unmarshal([]byte(args), &got); err != nil {
		t.Fatalf("the arguments are no JSON: %v: %q", err, args)
	}
	if want := append([]string{protectedName, protectedEmail}, more...); !slices.Equal(got.Values, want) {
		t.Fatalf("the arguments hold %q, want %q", got.Values, want)
	}
}

// left are the tokens that the control unknown adds.
var left = []string{"<PROJECT_7>", "<NAME_1001>", "<name 5>"}

func textWithLeft() string {
	return strings.TrimSuffix(restoredText(), " end.") + " and " + strings.Join(left, " and ") + " end."
}

// checkMember demands the member of a stream that names the tokens left.
func checkMember(t *testing.T, field respjson.Field) {
	t.Helper()
	var got struct {
		Tokens []string `json:"tokens_not_restored"`
	}
	if err := json.Unmarshal([]byte(field.Raw()), &got); err != nil || !reflect.DeepEqual(got.Tokens, left) {
		t.Errorf("the member of the tokens left: %v %q", err, field.Raw())
	}
}

func chatParams(text string) openai.ChatCompletionNewParams {
	return openai.ChatCompletionNewParams{
		Model:    fakeprovider.ModelTokens,
		Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage(text)},
		Tools: []openai.ChatCompletionToolUnionParam{openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{
			Name: "book"})},
	}
}

func responsesParams(text string) responses.ResponseNewParams {
	return responses.ResponseNewParams{
		Model: fakeprovider.ModelTokens,
		Input: responses.ResponseNewParamsInputUnion{OfString: openai.String(text)},
		Tools: []responses.ToolUnionParam{{OfFunction: &responses.FunctionToolParam{Name: "book",
			Parameters: map[string]any{"type": "object"}}}},
	}
}

// chatRead makes a chat call, whole or streamed, and returns the text, the arguments and the member of the stream.
func chatRead(t *testing.T, client openai.Client, stream bool, p openai.ChatCompletionNewParams,
	opts []option.RequestOption) (text, args string, member respjson.Field) {
	t.Helper()
	if !stream {
		c, err := client.Chat.Completions.New(ctx10(t), p, opts...)
		if err != nil {
			t.Fatal(err)
		}
		m := c.Choices[0].Message
		return m.Content, m.ToolCalls[0].Function.Arguments, member
	}
	s := client.Chat.Completions.NewStreaming(ctx10(t), p, opts...)
	for s.Next() {
		chunk := s.Current()
		if f, ok := chunk.JSON.ExtraFields["pandokos"]; ok {
			member = f
		}
		for _, c := range chunk.Choices {
			text += c.Delta.Content
			for _, call := range c.Delta.ToolCalls {
				args += call.Function.Arguments
			}
		}
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	return text, args, member
}

// responsesRead is chatRead for the responses operation. A stream says its texts again in its last event.
func responsesRead(t *testing.T, client openai.Client, stream bool, p responses.ResponseNewParams,
	opts []option.RequestOption) (text, args string, member respjson.Field) {
	t.Helper()
	argsOf := func(r responses.Response) (out string) {
		for _, item := range r.Output {
			if item.Type == "function_call" {
				out = item.Arguments.OfString
			}
		}
		return out
	}
	if !stream {
		r, err := client.Responses.New(ctx10(t), p, opts...)
		if err != nil {
			t.Fatal(err)
		}
		return r.OutputText(), argsOf(*r), member
	}
	s := client.Responses.NewStreaming(ctx10(t), p, opts...)
	var last responses.Response
	for s.Next() {
		ev := s.Current()
		switch ev.Type {
		case "response.output_text.delta":
			text += ev.Delta
		case "response.function_call_arguments.delta":
			args += ev.Delta
		case "response.completed":
			last = ev.Response
			member = ev.AsResponseCompleted().JSON.ExtraFields["pandokos"]
		}
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	if last.OutputText() != text || argsOf(last) != args {
		t.Fatalf("the last event says %q and %q, the pieces %q and %q", last.OutputText(), argsOf(last), text, args)
	}
	return text, args, member
}

// TestProtectedAccount is T-2093: the official Go SDK of OpenAI on an account with a pseudonymization policy.
func TestProtectedAccount(t *testing.T) {
	type read func(t *testing.T, client openai.Client, text string, stream bool, opts []option.RequestOption) (string, string, respjson.Field)
	for name, call := range map[string]read{
		"chat completions": func(t *testing.T, c openai.Client, text string, stream bool, o []option.RequestOption) (string, string, respjson.Field) {
			return chatRead(t, c, stream, chatParams(text), o)
		},
		"responses": func(t *testing.T, c openai.Client, text string, stream bool, o []option.RequestOption) (string, string, respjson.Field) {
			return responsesRead(t, c, stream, responsesParams(text), o)
		},
	} {
		t.Run(name, func(t *testing.T) {
			client, up := startProtected(t)
			for i, control := range controls() {
				for _, stream := range []bool{false, true} {
					what := fmt.Sprintf("control %q, stream %v", control, stream)
					text, args, member := call(t, client, question(), stream, protectedOptions(fmt.Sprintf("s%d-%v", i, stream), control))
					if text != restoredText() || member.Valid() {
						t.Fatalf("%s: %q, member %q", what, text, member.Raw())
					}
					checkArguments(t, args)
				}
			}
			t.Run("tokens not restored", func(t *testing.T) {
				var raw *http.Response
				text, args, _ := call(t, client, question(), false, append(protectedOptions("left", "unknown"), option.WithResponseInto(&raw)))
				header := raw.Header
				if text != textWithLeft() || header.Get("X-Pandokos-Tokens-Not-Restored") != strings.Join(left, ", ") ||
					header.Get("X-Pandokos-Protection") != "protected" {
					t.Errorf("%q, headers %v", text, header)
				}
				checkArguments(t, args, left...)
				text, args, member := call(t, client, question(), true, protectedOptions("left-stream", "unknown"))
				if text != textWithLeft() {
					t.Errorf("the stream: %q", text)
				}
				checkArguments(t, args, left...)
				checkMember(t, member)
			})
			providerSawNoValue(t, up)
		})
	}
	t.Run("a history of 50 messages", func(t *testing.T) {
		client, up := startProtected(t)
		chat, resp := chatParams(""), responsesParams("")
		chat.Messages = nil
		var items responses.ResponseInputParam
		for i := range 50 {
			text := fmt.Sprintf("Turno %d: sono %s. Scrivetemi a %s.", i, protectedName, protectedEmail)
			role := responses.EasyInputMessageRoleUser
			if i%2 == 0 {
				chat.Messages = append(chat.Messages, openai.UserMessage(text))
			} else {
				role = responses.EasyInputMessageRoleAssistant
				chat.Messages = append(chat.Messages, openai.AssistantMessage(text))
			}
			items = append(items, responses.ResponseInputItemParamOfMessage(text, role))
		}
		resp.Input = responses.ResponseNewParamsInputUnion{OfInputItemList: items}
		for _, stream := range []bool{false, true} {
			text, args, _ := chatRead(t, client, stream, chat, protectedOptions("history", "cut=4"))
			if text != restoredText() {
				t.Errorf("chat, stream %v: %q", stream, text)
			}
			checkArguments(t, args)
			text, args, _ = responsesRead(t, client, stream, resp, protectedOptions("history", "cut=4"))
			if text != restoredText() {
				t.Errorf("responses, stream %v: %q", stream, text)
			}
			checkArguments(t, args)
		}
		providerSawNoValue(t, up)
	})
	t.Run("the refusals are errors of the SDK", func(t *testing.T) {
		client, up := startProtected(t)
		image := chatParams("")
		image.Messages = []openai.ChatCompletionMessageParamUnion{openai.UserMessage([]openai.ChatCompletionContentPartUnionParam{
			openai.ImageContentPart(openai.ChatCompletionContentPartImageImageURLParam{URL: "https://esempio.test/a.png"})})}
		for _, c := range []struct {
			scope, code string
			status      int
			params      openai.ChatCompletionNewParams
		}{
			{"", "scope_required", 400, chatParams(question())},
			{"r", "content_not_protectable", 422, image},
			{"r", "protection_limit", 413, chatParams(strings.Repeat("parole ", maxProtected/6))},
			{"r", "protection_unavailable", 503, chatParams(recognizerDown)},
			{unrecorded, "restoration_failed", 502, chatParams(question())},
		} {
			before := len(up.Requests())
			_, err := client.Chat.Completions.New(ctx10(t), c.params, protectedOptions(c.scope, "")...)
			var apiErr *openai.Error
			if !errors.As(err, &apiErr) || apiErr.StatusCode != c.status || apiErr.Response.Header.Get("X-Pandokos-Error") != c.code {
				t.Errorf("%s: %v", c.code, err)
			}
			want := 0
			if c.code == "restoration_failed" { // the only one after the provider was called
				want = 1
			}
			if got := len(up.Requests()) - before; got != want {
				t.Errorf("%s: the provider received %d requests", c.code, got)
			}
		}
	})
}
