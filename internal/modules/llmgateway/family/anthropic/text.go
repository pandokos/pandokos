package anthropic

import "github.com/pandokos/pandokos/internal/modules/llmgateway/family"

// The closed tables of the request bodies: what each path holds. A path without a row is text, and a
// whole number there is searched: what the provider reads as a number has its row.

// requestTables holds the table of each operation; counting tokens reads the body of a message.
var requestTables = func() map[string]family.Table {
	t := messagesTable()
	return map[string]family.Table{OperationMessages: t, OperationCountTokens: t}
}()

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

// apart is a value whose texts are not exported: a file name, or something of a tool server or of a tool the
// provider runs. They are protected as any other text. Reasoning is not among the texts at all.
var apart = family.NotExported

// block makes the row of a block: its type and its cache mark are structure.
func block(m rows) *family.Rule { return family.Object(with(m)) }

// unreadable is block for a type that cannot be read.
func unreadable(m rows) *family.Rule { return family.Unreadable(with(m)) }

func with(m rows) rows {
	out := rows{"type": word, "cache_control": family.Object(rows{"type": word, "ttl": word})}
	for name, rule := range m {
		out[name] = rule
	}
	return out
}

// words makes the row of an object whose named members are structure.
func words(names ...string) rows {
	out := rows{"type": word}
	for _, name := range names {
		out[name] = word
	}
	return out
}

func messagesTable() family.Table {
	blocks, results := types{}, types{}
	content := family.Typed(blocks)
	result := family.Typed(results)
	resultError := func() *family.Rule { return block(words("error_code")) }
	toolCall := func(more rows) *family.Rule {
		m := rows{"id": word, "name": word, "input": family.Arguments(), "caller": family.Object(words("tool_id"))}
		for name, rule := range more {
			m[name] = rule
		}
		return block(m)
	}
	toolResult := func(c *family.Rule) *family.Rule {
		return block(rows{"tool_use_id": word, "is_error": word, "content": c, "caller": family.Object(words("tool_id"))})
	}

	citation := func(m rows) *family.Rule {
		m["type"] = word
		return family.Object(m)
	}
	citations := types{
		"char_location": citation(numbers(rows{"cited_text": family.Str(), "document_title": family.Str(), "file_id": word},
			"document_index", "start_char_index", "end_char_index")),
		"page_location": citation(numbers(rows{"cited_text": family.Str(), "document_title": family.Str(), "file_id": word},
			"document_index", "start_page_number", "end_page_number")),
		"content_block_location": citation(numbers(rows{
			"cited_text": family.Str(), "document_title": family.Str(), "file_id": word,
		}, "document_index", "start_block_index", "end_block_index")),
		"web_search_result_location": citation(rows{
			"cited_text": family.Str(), "url": family.Str(), "title": family.Str(), "encrypted_index": word,
		}),
		"search_result_location": citation(numbers(rows{
			"cited_text": family.Str(), "source": family.Str(), "title": family.Str(),
		}, "search_result_index", "start_block_index", "end_block_index")),
	}

	sources := types{
		"text":    family.Object(rows{"type": word, "media_type": word, "data": family.Str()}),
		"content": family.Object(rows{"type": word, "content": content}),
		"base64":  family.Unreadable(words("media_type", "data")),
		"url":     family.Unreadable(words("url")),
		"file":    family.Unreadable(words("file_id")),
	}

	blocks["text"] = block(rows{"text": family.Str(), "citations": apart(family.List(family.Typed(citations)))})
	blocks["image"] = unreadable(rows{"source": family.Definition()})
	blocks["document"] = block(rows{
		"title": apart(family.Str()), "context": family.Str(), "citations": family.Definition(),
		"source": family.Typed(sources),
	})
	blocks["search_result"] = block(rows{
		"source": family.Str(), "title": family.Str(), "content": content, "citations": family.Definition(),
	})
	blocks["browser_state"] = apart(block(rows{"tabs": family.List(family.Object(rows{
		"title": family.Str(), "url": family.Str(), "tab_id": word,
	})), "state_changes": family.List(family.Object(numbers(rows{}, "size_bytes")))}))
	blocks["container_upload"] = unreadable(rows{"file_id": word})

	// Reasoning is never changed.
	blocks["thinking"] = family.Reasoning([]string{"signature"},
		with(rows{"thinking": word, "signature": word}), with(rows{"signature": word}))
	blocks["redacted_thinking"] = family.Reasoning([]string{"data"},
		with(rows{"data": word}), with(rows{"data": word}))
	blocks["compaction"] = family.Reasoning([]string{"signature", "encrypted_content"},
		with(rows{"content": word, "signature": word, "encrypted_content": word}),
		with(rows{"signature": word, "encrypted_content": word}))

	blocks["tool_use"] = toolCall(nil)
	blocks["server_tool_use"] = apart(toolCall(nil))
	blocks["mcp_tool_use"] = apart(toolCall(rows{"server_name": word}))
	blocks["tool_result"] = toolResult(content)
	blocks["mcp_tool_result"] = apart(toolResult(content))
	for _, kind := range []string{
		"web_search_tool_result", "web_fetch_tool_result", "code_execution_tool_result",
		"bash_code_execution_tool_result", "text_editor_code_execution_tool_result", "tool_search_tool_result",
		"advisor_tool_result",
	} {
		blocks[kind] = apart(toolResult(result))
	}

	blocks["tool_reference"] = block(rows{"tool_name": word})
	blocks["mcp_tool_reference"] = block(rows{"name": word, "server_name": word})
	blocks["mcp_toolset_reference"] = block(rows{"server_name": word})
	blocks["mcp_tool_listing"] = block(rows{"mcp_server_name": word, "tools": family.Definition()})
	blocks["tool_addition"] = block(rows{"tool": content})
	blocks["tool_removal"] = block(rows{"tool": content})
	blocks["tool_definition"] = block(rows{"name": word, "tool": family.Definition(), "definition": family.Definition()})
	blocks["fallback"] = block(rows{
		"from": family.Object(rows{"model": word}), "to": family.Object(rows{"model": word}),
		"trigger": family.Object(words("category")),
	})

	results["web_search_result"] = block(rows{
		"url": family.Str(), "title": family.Str(), "encrypted_content": word, "page_age": word,
	})
	results["web_search_tool_result_error"] = resultError()
	results["web_fetch_result"] = block(rows{"url": family.Str(), "content": content, "retrieved_at": word})
	results["web_fetch_tool_result_error"] = resultError()
	for _, kind := range []string{"code_execution_result", "bash_code_execution_result"} {
		results[kind] = block(rows{"stdout": family.Str(), "stderr": family.Str(), "content": result, "return_code": number})
	}
	results["encrypted_code_execution_result"] = block(rows{
		"encrypted_stdout": word, "stderr": family.Str(), "content": result, "return_code": number,
	})
	results["code_execution_output"] = block(rows{"file_id": word})
	results["bash_code_execution_output"] = block(rows{"file_id": word})
	results["code_execution_tool_result_error"] = resultError()
	results["bash_code_execution_tool_result_error"] = resultError()
	results["text_editor_code_execution_view_result"] = block(numbers(rows{"content": family.Str(), "file_type": word},
		"num_lines", "start_line", "total_lines"))
	results["text_editor_code_execution_create_result"] = block(rows{"is_file_update": word})
	results["text_editor_code_execution_str_replace_result"] = block(numbers(rows{"lines": family.List(family.Str())},
		"old_start", "old_lines", "new_start", "new_lines"))
	results["text_editor_code_execution_tool_result_error"] = block(rows{
		"error_code": word, "error_message": family.Str(),
	})
	results["tool_search_tool_search_result"] = block(rows{"tool_references": content})
	results["tool_search_tool_result_error"] = block(rows{"error_code": word, "error_message": family.Str()})
	results["advisor_result"] = block(rows{"text": family.Str()})
	results["advisor_redacted_result"] = block(rows{"encrypted_content": word})
	results["advisor_tool_result_error"] = resultError()

	thread := types{
		"new":      family.Object(words()),
		"continue": family.Held(family.Object(words("id"))),
	}
	edit := family.Object(rows{
		"type": word, "trigger": family.Definition(), "keep": family.Choice(), "clear_at_least": family.Definition(),
		"exclude_tools": family.Definition(), "clear_tool_inputs": family.Definition(),
	})

	return family.NewTable(family.WithRouterModelMembers(numbers(rows{
		"model": word,
		"messages": family.List(family.Object(rows{
			"role": word, "content": content, "name": family.ParticipantName("messages[].name"),
		})),
		"system": content,
		// The keys are structure, every value is text, the identifier of a user included.
		"metadata":       family.Map(family.Str()),
		"stop_sequences": family.Strs(),

		"tools":         family.Definition(),
		"tool_choice":   family.Definition(),
		"output_format": family.Definition(),
		// The tool servers hold addresses and credentials.
		"mcp_servers": family.Definition(),

		"service_tier":  word,
		"speed":         word,
		"inference_geo": word,
		"thinking":      family.Object(numbers(words("display"), "budget_tokens")),
		"output_config": family.Object(rows{
			"effort": word, "format": family.Definition(), "task_budget": family.Object(numbers(rows{}, "total", "remaining")),
		}),
		"container":          family.Choice(),
		"cache_control":      family.Object(words("ttl")),
		"context_management": family.Object(rows{"edits": family.List(edit)}),
		"thread":             family.Typed(thread),
		"fallbacks": family.OtherModels(family.List(family.Object(rows{
			"model": word, "speed": word, "thinking": family.Object(words("display")),
			"output_config": family.Object(rows{"effort": word, "format": family.Definition()}),
		}))),
	}, "max_tokens", "server_timeout_minutes", "temperature", "top_k", "top_p")))
}
