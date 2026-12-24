// Command a0sdk reads the streams of trial A0 with the official Go SDK of OpenAI, the one test/sdk pins: event
// by event and with its accumulator. One line of JSON a reading.
//
//	go run . FOLDER http://127.0.0.1:PORT
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/responses"
)

const member = `{"tokens_not_restored":["<NOME_7>","<PERSONA_2>"]}`

type kase struct {
	Name, Protocol, Variant string
	Texts                   []string
}

func chat(ctx context.Context, c openai.Client, seen *[]string) (events, accumulated []string, err error) {
	s := c.Chat.Completions.NewStreaming(ctx, openai.ChatCompletionNewParams{
		Model: "m", Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("x")},
	})
	texts := map[string]string{}
	var acc openai.ChatCompletionAccumulator
	refused := false
	for s.Next() {
		chunk := s.Current()
		if f, ok := chunk.JSON.ExtraFields["pandokos"]; ok {
			*seen = append(*seen, f.Raw())
		}
		if !acc.AddChunk(chunk) {
			refused = true
		}
		for _, ch := range chunk.Choices {
			texts[fmt.Sprint(ch.Index)] += ch.Delta.Content
			for _, t := range ch.Delta.ToolCalls {
				texts[fmt.Sprint(ch.Index, ".", t.Index)] += t.Function.Arguments
			}
		}
	}
	if err := s.Err(); err != nil {
		return nil, nil, err
	}
	for _, t := range texts {
		events = append(events, t)
	}
	if refused {
		return events, []string{"the accumulator refused a chunk"}, nil
	}
	for _, ch := range acc.Choices {
		accumulated = append(accumulated, ch.Message.Content)
		for _, t := range ch.Message.ToolCalls {
			accumulated = append(accumulated, t.Function.Arguments)
		}
	}
	return events, accumulated, nil
}

// respond gives the texts by the deltas and those of the response that ends the stream.
func respond(ctx context.Context, c openai.Client, seen *[]string) (events, completed []string, err error) {
	s := c.Responses.NewStreaming(ctx, responses.ResponseNewParams{
		Model: "m", Input: responses.ResponseNewParamsInputUnion{OfString: openai.String("x")},
	})
	texts := map[string]string{}
	for s.Next() {
		e := s.Current()
		switch v := e.AsAny().(type) {
		case responses.ResponseTextDeltaEvent:
			texts[fmt.Sprint(v.OutputIndex, ".", v.ContentIndex)] += v.Delta
		case responses.ResponseFunctionCallArgumentsDeltaEvent:
			texts[fmt.Sprint(v.OutputIndex)] += v.Delta
		case responses.ResponseCompletedEvent:
			if f, ok := v.JSON.ExtraFields["pandokos"]; ok {
				*seen = append(*seen, f.Raw())
			}
			for _, item := range v.Response.Output {
				switch item.Type {
				case "message":
					for _, p := range item.Content {
						completed = append(completed, p.Text)
					}
				case "function_call":
					completed = append(completed, item.Arguments.OfString)
				}
			}
		}
	}
	if err := s.Err(); err != nil {
		return nil, nil, err
	}
	for _, t := range texts {
		events = append(events, t)
	}
	return events, completed, nil
}

func verdict(got, want []string, err error) string {
	if err != nil {
		return "fail: " + err.Error()
	}
	clean := func(in []string) (out []string) {
		for _, t := range in {
			if t != "" {
				out = append(out, t)
			}
		}
		slices.Sort(out)
		return out
	}
	if slices.Equal(clean(got), clean(want)) {
		return "ok"
	}
	return "wrong"
}

func main() {
	var list []kase
	b, err := os.ReadFile(os.Args[1] + "/index.json")
	if err == nil {
		err = json.Unmarshal(b, &list)
	}
	if err != nil {
		panic(err)
	}
	enc := json.NewEncoder(os.Stdout)
	for _, k := range list {
		read := map[string]func(context.Context, openai.Client, *[]string) ([]string, []string, error){"chat": chat, "responses": respond}[k.Protocol]
		if read == nil {
			continue // test/sdk pins no Go SDK of Anthropic
		}
		client := openai.NewClient(option.WithBaseURL(os.Args[2]+"/"+k.Name+"/v1/"), option.WithAPIKey("synthetic-key"), option.WithMaxRetries(0))
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		var seen []string
		events, whole, err := read(ctx, client, &seen)
		cancel()
		m := "none"
		if slices.Contains(seen, member) {
			m = "read"
		} else if len(seen) > 0 {
			m = "other: " + seen[0]
		}
		for mode, got := range map[string][]string{"events": events, "helper": whole} {
			_ = enc.Encode(map[string]string{"sdk": "go", "protocol": k.Protocol, "name": k.Name, "variant": k.Variant, "mode": mode, "text": verdict(got, k.Texts, err), "member": m})
		}
	}
}
