package openai

import (
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
)

// The closed tables of the request bodies: what each path holds. A path without a row is text, and a
// whole number there is searched: what the provider reads as a number has its row.

var requestTables = map[string]family.Table{
	OperationChatCompletions: chatTable(),
	OperationResponses:       responsesTable(),
	OperationEmbeddings: family.NewTable(rows{
		"model": word, "input": family.Strs(), "user": family.Str(), "encoding_format": word, "dimensions": number,
	}),
}

type (
	rows  = family.Members
	types = family.Types
)

var word, number = family.Word(), family.Number()

// numbers adds to m the members that hold a number.
func numbers(m rows, names ...string) rows {
	for _, name := range names {
		m[name] = number
	}
	return m
}

// apart is a value whose texts are not exported: reasoning, a file name, or something of a tool server or of a
// tool the provider runs. They are protected as any other text.
var apart = family.NotExported

// words makes the rows of an object whose named members are structure.
func words(names ...string) rows {
	out := rows{"type": word}
	for _, name := range names {
		out[name] = word
	}
	return out
}

// part makes the row of a part or of the object of a type: its type is structure.
func part(m rows) *family.Rule { return family.Object(typed(m)) }

// unreadable is part for a type that cannot be read.
func unreadable(m rows) *family.Rule { return family.Unreadable(typed(m)) }

func typed(m rows) rows {
	out := rows{"type": word}
	for name, rule := range m {
		out[name] = rule
	}
	return out
}

func imageURL() *family.Rule { return family.Object(words("url", "detail")) }

func chatTable() family.Table {
	chatParts := types{
		"text":        part(rows{"text": family.Str()}),
		"refusal":     part(rows{"refusal": family.Str()}),
		"image_url":   unreadable(rows{"image_url": imageURL()}),
		"input_audio": unreadable(rows{"input_audio": family.Definition()}),
		"file":        unreadable(rows{"file": family.Object(rows{"file_data": word, "file_id": word, "filename": apart(family.Str())})}),
	}
	content := family.Typed(chatParts)
	function := family.Object(rows{"name": word, "arguments": family.Arguments()})
	calls := types{
		"function": part(rows{"id": word, "function": function}),
		"custom":   part(rows{"id": word, "custom": family.Object(rows{"name": word, "input": family.Str()})}),
	}
	annotations := types{
		"url_citation": part(rows{"url_citation": family.Object(numbers(rows{"url": family.Str(), "title": family.Str()},
			"start_index", "end_index"))}),
	}
	message := family.Object(rows{
		"role": word, "name": family.ParticipantName("messages[].name"), "content": content, "refusal": family.Str(),
		"tool_calls": family.List(family.Typed(calls)), "tool_call_id": word, "function_call": function,
		"audio":       family.Unreadable(rows{"id": word}),
		"annotations": apart(family.List(family.Typed(annotations))),
		// The names under which compatible providers give back the reasoning of an earlier answer.
		"reasoning": apart(nil), "reasoning_content": apart(nil), "reasoning_details": apart(nil),
		"thinking_blocks": apart(nil),
	})
	return family.NewTable(family.WithRouterModelMembers(numbers(rows{
		"model":             word,
		"messages":          family.List(message),
		"user":              family.Str(),
		"safety_identifier": family.Str(),
		// The keys are structure, every value is text.
		"metadata":   family.Map(family.Str()),
		"prediction": family.Object(rows{"type": word, "content": content}),
		"stop":       family.Strs(),
		"logit_bias": family.NumberMap(),

		"tools":           family.Definition(),
		"tool_choice":     family.Choice(),
		"functions":       family.Definition(),
		"function_call":   family.Choice(),
		"response_format": family.Definition(),

		"stream_options": family.Object(rows{"include_usage": word, "include_obfuscation": word}),
		"web_search_options": family.Object(rows{
			"search_context_size": word,
			"user_location": family.Object(rows{
				"type": word, "approximate": family.Object(rows{"country": word, "timezone": word}),
			}),
		}),
		"reasoning_effort":       word,
		"service_tier":           word,
		"verbosity":              word,
		"modalities":             family.List(word),
		"audio":                  family.Object(rows{"voice": family.Choice(), "format": word}),
		"prompt_cache_retention": word,
	}, "temperature", "top_p", "n", "seed", "max_tokens", "max_completion_tokens", "presence_penalty",
		"frequency_penalty", "top_logprobs")))
}

// item makes the row of an item of the input: what identifies it and says how it went is structure.
func item(m rows) *family.Rule {
	out := words("id", "call_id", "status", "created_by")
	for name, rule := range m {
		out[name] = rule
	}
	return family.Object(out)
}

// untypedItem says what an item of the input without a type is: the short form of a message, or a reference.
func untypedItem(o family.Obj) string {
	switch {
	case o.Has("role"):
		return "message"
	case o.Has("id") && o.Only("id", "type"):
		return "item_reference"
	}
	return ""
}

func responsesTable() family.Table {
	annotations := types{
		"file_citation":           part(rows{"file_id": word, "filename": family.Str(), "index": number}),
		"url_citation":            part(numbers(rows{"url": family.Str(), "title": family.Str()}, "start_index", "end_index")),
		"container_file_citation": part(numbers(rows{"container_id": word, "file_id": word, "filename": family.Str()}, "start_index", "end_index")),
		"file_path":               part(rows{"file_id": word, "index": number}),
	}
	contentParts := types{
		"input_text": part(rows{"text": family.Str()}),
		"output_text": part(rows{
			"text": family.Str(), "annotations": apart(family.List(family.Typed(annotations))),
			"logprobs": family.AnswerPieces(),
		}),
		"refusal":     part(rows{"refusal": family.Str()}),
		"input_image": unreadable(rows{"image_url": word, "file_id": word, "detail": word}),
		"input_file": unreadable(rows{
			"file_data": word, "file_id": word, "file_url": word, "filename": apart(family.Str()), "detail": word,
		}),
		"input_audio":           unreadable(rows{"input_audio": family.Definition(), "format": family.Object(numbers(words(), "sample_rate"))}),
		"input_video_reference": unreadable(rows{"id": word, "video_id": word}),
	}
	content := family.Typed(contentParts)

	url := part(rows{"url": family.Str()})
	searchActions := types{
		"search": part(rows{
			"query": family.Str(), "queries": family.Strs(),
			"sources": family.List(family.Typed(types{"url": url})),
		}),
		"open_page":    url,
		"find":         part(rows{"url": family.Str(), "pattern": family.Str()}),
		"find_in_page": part(rows{"url": family.Str(), "pattern": family.Str()}),
	}
	point := numbers(rows{}, "x", "y")
	computerActions := types{
		"click":        part(rows{"button": word, "x": number, "y": number}),
		"double_click": part(point),
		"drag":         part(rows{"path": family.List(family.Object(point))}),
		"keypress":     part(rows{"keys": family.Strs()}),
		"move":         part(point),
		"screenshot":   part(nil),
		"scroll":       part(numbers(rows{}, "x", "y", "scroll_x", "scroll_y")),
		"type":         part(rows{"text": family.Str()}),
		"wait":         part(nil),
	}
	computerAction := family.Typed(computerActions)
	codeOutputs := types{
		"logs":  part(rows{"logs": family.Str()}),
		"image": unreadable(rows{"url": word}),
	}
	screenshots := types{
		"computer_screenshot": unreadable(rows{"image_url": word, "file_id": word, "detail": word}),
	}
	outcomes := types{"exit": part(rows{"exit_code": number}), "timeout": part(nil)}
	file := part(rows{"path": family.Str(), "diff": family.Str()})
	patches := types{"create_file": file, "update_file": file, "delete_file": file}
	safetyChecks := family.List(family.Object(rows{"id": word, "code": word}))

	// Reasoning is never changed. A block with encrypted content is closed to everybody.
	said := func(text *family.Rule) *family.Rule {
		return family.List(family.Object(rows{"type": word, "text": text}))
	}
	reasoning := family.Reasoning([]string{"encrypted_content"},
		rows{
			"type": word, "id": word, "status": word, "encrypted_content": word,
			"summary": said(word), "content": said(word),
		},
		rows{
			"type": word, "id": word, "status": word, "encrypted_content": word,
			"summary": said(nil), "content": said(nil),
		})
	compaction := words("id", "encrypted_content", "created_by")

	caller := family.Object(words("caller_id"))
	arguments := item(rows{
		"name": word, "namespace": word, "server_label": word, "execution": word,
		"arguments": family.Arguments(), "caller": caller,
	})
	outputs := item(rows{"output": content, "caller": caller})
	definitions := item(rows{"role": word, "execution": word, "tools": family.Definition()})

	items := types{
		"message": item(rows{
			"role": word, "content": content, "phase": word, "name": family.ParticipantName("input[].name"),
		}),
		"item_reference": family.Held(item(nil)),
		"reasoning":      reasoning,
		"compaction":     family.Reasoning([]string{"encrypted_content"}, compaction, compaction),

		"function_call":           arguments,
		"function_call_output":    outputs,
		"custom_tool_call":        item(rows{"name": word, "namespace": word, "input": family.Str(), "caller": caller}),
		"custom_tool_call_output": outputs,
		"web_search_call": apart(item(rows{
			"action":  family.Typed(searchActions),
			"results": family.List(family.Object(numbers(rows{}, "image_height", "image_width", "thumbnail_height", "thumbnail_width"))),
		})),
		"file_search_call": apart(item(rows{
			"queries": family.Strs(),
			"results": family.List(family.Object(rows{
				"file_id": word, "filename": family.Str(), "text": family.Str(), "attributes": family.Map(nil), "score": number,
			})),
		})),
		"mcp_list_tools": apart(item(rows{"server_label": word, "tools": family.Definition(), "error": family.Str()})),
		"mcp_call": apart(item(rows{
			"server_label": word, "name": word, "arguments": family.Arguments(), "output": family.Str(),
			"approval_request_id": word, "error": family.Open(numbers(rows{}, "code")),
		})),
		"code_interpreter_call": apart(item(rows{
			"container_id": word, "code": family.Str(), "outputs": family.List(family.Typed(codeOutputs)),
		})),
		"computer_call": item(rows{
			"action": computerAction, "actions": family.List(computerAction), "pending_safety_checks": safetyChecks,
		}),
		"computer_call_output": item(rows{
			"output": family.Typed(screenshots), "acknowledged_safety_checks": safetyChecks,
		}),
		"shell_call": apart(item(rows{
			"action": family.Object(numbers(rows{"commands": family.Strs()}, "timeout_ms", "max_output_length")), "environment": family.Object(words("container_id")),
		})),
		"shell_call_output": apart(item(rows{"output": family.List(family.Object(rows{
			"stdout": family.Str(), "stderr": family.Str(), "outcome": family.Typed(outcomes),
		})), "max_output_length": number})),
		"apply_patch_call":        item(rows{"operation": family.Typed(patches)}),
		"apply_patch_call_output": item(rows{"output": family.Str()}),
		"program":                 apart(item(rows{"code": family.Str(), "fingerprint": word})),
		"program_output":          apart(item(rows{"result": family.Str()})),
		"tool_search_call":        apart(arguments),
		"tool_search_output":      apart(definitions),
		"additional_tools":        definitions,
		"configuration_update":    item(rows{"reasoning": family.Object(rows{"effort": word})}),
		"compaction_trigger":      item(nil),
		"mcp_approval_request":    apart(arguments),
		"mcp_approval_response":   apart(item(rows{"approval_request_id": word, "approve": word, "reason": family.Str()})),
		"reasoning_deadline":      item(rows{"deadline": family.Str(), "reason": word}),
		"current_time_reminder":   item(rows{"current_time": family.Str()}),
		"clock_call":              item(nil),
		"clock_call_output":       outputs,
		"image_generation_call": apart(item(rows{
			"revised_prompt": family.Str(), "result": family.Media(),
			"action": word, "background": word, "output_format": word, "quality": word, "size": word,
			"svg_usage": family.Object(numbers(rows{}, "input_tokens", "output_tokens", "reasoning_tokens", "total_tokens")),
		})),
		"video_read_call": apart(item(numbers(rows{
			"execution": word,
			"frames": family.Object(numbers(rows{
				"crop": family.Object(numbers(rows{}, "x", "y", "height", "width")),
				"size": family.Object(numbers(rows{}, "height", "width")),
			}, "fps")),
		}, "start_seconds", "end_seconds", "compression"))),
		"video_read_call_output":     apart(outputs),
		"video_metadata_call":        apart(arguments),
		"video_metadata_call_output": apart(outputs),
	}

	return family.NewTable(family.WithRouterModelMembers(numbers(rows{
		"model":             word,
		"instructions":      family.Str(),
		"input":             family.Items(items, untypedItem),
		"user":              family.Str(),
		"safety_identifier": family.Str(),
		"metadata":          family.Map(family.Str()),

		"tools":       family.Definition(),
		"tool_choice": family.Choice(),
		"text":        family.Object(rows{"verbosity": word, "format": family.Definition()}),

		"reasoning": family.Object(rows{
			"effort": word, "summary": word, "generate_summary": word, "mode": word, "context": word,
		}),
		"truncation":             word,
		"include":                family.List(word),
		"service_tier":           word,
		"prompt_cache_retention": word,
		"stream_options":         family.Object(rows{"include_usage": word, "include_obfuscation": word}),
		"context_management":     family.List(family.Object(numbers(words(), "compact_threshold"))),

		"previous_response_id": family.Held(word),
		"conversation":         family.Held(family.Choice()),
		"prompt":               family.Held(family.Object(rows{"id": word, "version": word})),
	}, "temperature", "top_p", "top_logprobs", "max_output_tokens", "max_tool_calls")))
}
