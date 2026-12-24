"""T-2094: the OpenAI and Anthropic SDKs on an account with a pseudonymization policy.

The provider is the model fake-tokens, which answers with the tokens it received; its User-Agent control says how
it writes them. The protected key and values come from the harness.
"""

import json
import os

import anthropic
import openai
import pytest

from conftest import ANTHROPIC_BASE, OPENAI_BASE, anthropic_client, openai_client, upstream_last

KEY = os.environ["PANDOKOS_PROTECTED_KEY"]
NAME = os.environ["PANDOKOS_PROTECTED_NAME"]
EMAIL = os.environ["PANDOKOS_PROTECTED_EMAIL"]

MODEL = "fake-tokens"
QUESTION = f"Sono {NAME}. Scrivetemi a {EMAIL}."
RESTORED = f"Seen: {NAME} and {EMAIL} end."
LEFT = ["<PROJECT_7>", "<NAME_1001>", "<name 5>"]
RESTORED_WITH_LEFT = f"Seen: {NAME} and {EMAIL} and {LEFT[0]} and {LEFT[1]} and {LEFT[2]} end."
# The cut is at every position of the address's token; its shorter neighbour is cut with it.
CONTROLS = ["", "chars", "spaces", "bare"] + [f"cut={n}" for n in range(1, len("<EMAIL_1>"))]

SCHEMA = {"type": "object"}
CHAT_TOOLS = [{"type": "function", "function": {"name": "book", "parameters": SCHEMA}}]
RESPONSES_TOOLS = [{"type": "function", "name": "book", "parameters": SCHEMA}]
MESSAGES_TOOLS = [{"name": "book", "input_schema": SCHEMA}]


def options(scope, control=""):
    headers = {"User-Agent": f"{MODEL} {control}".strip()}
    if scope:
        headers["X-Pandokos-Scope"] = scope
    return headers


def turns(content):
    return [{"role": "user", "content": content}] if isinstance(content, str) else content


# Each call returns the text, the arguments of the tool, the tokens the stream says it left, and the headers.


def chat(content, stream, headers):
    client = openai_client(OPENAI_BASE, KEY)
    raw = client.chat.completions.with_raw_response.create(
        model=MODEL, messages=turns(content), tools=CHAT_TOOLS, stream=stream, extra_headers=headers
    )
    if not stream:
        message = raw.parse().choices[0].message
        return message.content, message.tool_calls[0].function.arguments, None, raw.headers
    text, args, left = "", "", None
    for chunk in raw.parse():
        left = (chunk.model_extra or {}).get("pandokos", left)
        for choice in chunk.choices:
            text += choice.delta.content or ""
            for call in choice.delta.tool_calls or []:
                args += call.function.arguments or ""
    return text, args, left, raw.headers


def responses(content, stream, headers):
    client = openai_client(OPENAI_BASE, KEY)
    raw = client.responses.with_raw_response.create(
        model=MODEL, input=turns(content), tools=RESPONSES_TOOLS, stream=stream, extra_headers=headers
    )

    def call_arguments(response):
        return next(item.arguments for item in response.output if item.type == "function_call")

    if not stream:
        response = raw.parse()
        return response.output_text, call_arguments(response), None, raw.headers
    text, args, left, last = "", "", None, None
    for event in raw.parse():
        if event.type == "response.output_text.delta":
            text += event.delta
        elif event.type == "response.function_call_arguments.delta":
            args += event.delta
        elif event.type == "response.completed":
            last = event.response
            left = (event.model_extra or {}).get("pandokos")
    assert (last.output_text, call_arguments(last)) == (text, args)
    return text, args, left, raw.headers


def messages(content, stream, headers):
    client = anthropic_client(ANTHROPIC_BASE, KEY)
    raw = client.messages.with_raw_response.create(
        model=MODEL, max_tokens=300, messages=turns(content), tools=MESSAGES_TOOLS, stream=stream, extra_headers=headers
    )
    if not stream:
        blocks = raw.parse().content
        text = next(b.text for b in blocks if b.type == "text")
        tool = next(b.input for b in blocks if b.type == "tool_use")
        return text, json.dumps(tool), None, raw.headers
    text, args, left = "", "", None
    for event in raw.parse():
        if event.type == "content_block_delta" and event.delta.type == "text_delta":
            text += event.delta.text
        elif event.type == "content_block_delta" and event.delta.type == "input_json_delta":
            args += event.delta.partial_json
        elif event.type == "message_delta":
            left = (event.model_extra or {}).get("pandokos")
    return text, args, left, raw.headers


CALLS = {"chat": chat, "responses": responses, "messages": messages}


def provider_saw_no_value():
    assert upstream_last()["body_has_protected_values"] is False


@pytest.mark.parametrize("stream", [False, True])
@pytest.mark.parametrize("name", CALLS)
def test_t2094_the_answer_is_restored_for_every_cut(name, stream):
    for i, control in enumerate(CONTROLS):
        text, args, left, headers = CALLS[name](QUESTION, stream, options(f"py-{name}-{i}-{stream}", control))
        assert (text, left) == (RESTORED, None), control
        assert json.loads(args) == {"values": [NAME, EMAIL]}, control
        assert headers["x-pandokos-protection"] == "protected"
        provider_saw_no_value()


@pytest.mark.parametrize("stream", [False, True])
@pytest.mark.parametrize("name", CALLS)
def test_t2094_the_tokens_not_restored_are_reported(name, stream):
    text, args, left, headers = CALLS[name](QUESTION, stream, options(f"py-left-{name}-{stream}", "unknown"))
    assert text == RESTORED_WITH_LEFT
    assert json.loads(args) == {"values": [NAME, EMAIL] + LEFT}
    if stream:
        assert left == {"tokens_not_restored": LEFT}
    else:
        assert headers["x-pandokos-tokens-not-restored"] == ", ".join(LEFT)


@pytest.mark.parametrize("stream", [False, True])
@pytest.mark.parametrize("name", CALLS)
def test_t2094_a_history_of_50_messages(name, stream):
    history = [
        {"role": "user" if i % 2 == 0 else "assistant", "content": f"Turno {i}: sono {NAME}. Scrivetemi a {EMAIL}."}
        for i in range(50)
    ]
    text, args, _, _ = CALLS[name](history, stream, options(f"py-history-{name}", "cut=4"))
    assert text == RESTORED
    assert json.loads(args) == {"values": [NAME, EMAIL]}
    provider_saw_no_value()


IMAGE_URL = "https://esempio.test/a.png"
IMAGES = {
    "chat": [{"type": "image_url", "image_url": {"url": IMAGE_URL}}],
    "responses": [{"type": "input_image", "image_url": IMAGE_URL, "detail": "auto"}],
    "messages": [{"type": "image", "source": {"type": "url", "url": IMAGE_URL}}],
}
TOO_LONG = "parole " * (20_000 // 6)

# The code, the scope, the content and the error of the SDK.
REFUSALS = [
    ("scope_required", "", QUESTION, 400, "BadRequestError"),
    ("content_not_protectable", "r", None, 422, "UnprocessableEntityError"),
    ("protection_limit", "r", TOO_LONG, 413, "APIStatusError"),
    ("protection_unavailable", "r", "recognizer-down", 503, "InternalServerError"),
    ("restoration_failed", "unrecorded", QUESTION, 502, "InternalServerError"),
]


@pytest.mark.parametrize("name", CALLS)
@pytest.mark.parametrize("code, scope, content, status, kind", REFUSALS, ids=[r[0] for r in REFUSALS])
def test_t2094_a_refusal_is_the_error_of_the_sdk(name, code, scope, content, status, kind):
    sdk = anthropic if name == "messages" else openai
    if content is None:
        content = [{"role": "user", "content": IMAGES[name]}]
    with pytest.raises(sdk.APIStatusError) as info:
        CALLS[name](content, False, options(scope))
    assert isinstance(info.value, getattr(sdk, kind)), type(info.value).__name__
    assert info.value.status_code == status
    assert info.value.response.headers["x-pandokos-error"] == code
