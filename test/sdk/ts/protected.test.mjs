// T-2095: the OpenAI and Anthropic SDKs on an account with a pseudonymization policy. The provider is the model
// fake-tokens, which answers with the tokens it received; its User-Agent control says how it writes them. The
// protected key and values come from the harness.
import Anthropic from "@anthropic-ai/sdk";
import OpenAI from "openai";
import assert from "node:assert/strict";
import { test } from "node:test";

import { ANTHROPIC_BASE, OPENAI_BASE, anthropic, openai, upstreamLast } from "./helpers.mjs";

const { PANDOKOS_PROTECTED_KEY: KEY, PANDOKOS_PROTECTED_NAME: NAME, PANDOKOS_PROTECTED_EMAIL: EMAIL } = process.env;
assert.ok(KEY && NAME && EMAIL, "the harness did not pass the protected account");

const MODEL = "fake-tokens";
const QUESTION = `Sono ${NAME}. Scrivetemi a ${EMAIL}.`;
const RESTORED = `Seen: ${NAME} and ${EMAIL} end.`;
const LEFT = ["<PROJECT_7>", "<NAME_1001>", "<name 5>"];
const RESTORED_WITH_LEFT = `Seen: ${NAME} and ${EMAIL} and ${LEFT[0]} and ${LEFT[1]} and ${LEFT[2]} end.`;
// The cut is at every position of the address's token; its shorter neighbour is cut with it.
const CONTROLS = ["", "chars", "spaces", "bare", ...Array.from({ length: "<EMAIL_1>".length - 1 }, (_, i) => `cut=${i + 1}`)];

const SCHEMA = { type: "object" };
const turns = (content) => (typeof content === "string" ? [{ role: "user", content }] : content);
const options = (scope, control = "") => ({
  headers: { "User-Agent": `${MODEL} ${control}`.trim(), ...(scope ? { "X-Pandokos-Scope": scope } : {}) },
});

// Each call returns the text, the arguments of the tool, what the stream says of the tokens left, and the headers.
const CALLS = {
  async chat(content, stream, opts) {
    const request = {
      model: MODEL,
      messages: turns(content),
      tools: [{ type: "function", function: { name: "book", parameters: SCHEMA } }],
      stream,
    };
    const { data, response } = await openai(OPENAI_BASE, KEY).chat.completions.create(request, opts).withResponse();
    if (!stream) {
      const { content: text, tool_calls: calls } = data.choices[0].message;
      return { text, args: calls[0].function.arguments, headers: response.headers };
    }
    let text = "";
    let args = "";
    let left;
    for await (const chunk of data) {
      left = chunk.pandokos ?? left;
      for (const choice of chunk.choices) {
        text += choice.delta.content ?? "";
        for (const call of choice.delta.tool_calls ?? []) args += call.function?.arguments ?? "";
      }
    }
    return { text, args, left, headers: response.headers };
  },

  async responses(content, stream, opts) {
    const request = { model: MODEL, input: turns(content), tools: [{ type: "function", name: "book", parameters: SCHEMA }], stream };
    const { data, response } = await openai(OPENAI_BASE, KEY).responses.create(request, opts).withResponse();
    const callArguments = (r) => r.output.find((item) => item.type === "function_call").arguments;
    const outputText = (r) => r.output.flatMap((item) => (item.type === "message" ? item.content.map((c) => c.text) : [])).join("");
    if (!stream) return { text: data.output_text, args: callArguments(data), headers: response.headers };
    let text = "";
    let args = "";
    let left;
    let last;
    for await (const event of data) {
      if (event.type === "response.output_text.delta") text += event.delta;
      if (event.type === "response.function_call_arguments.delta") args += event.delta;
      if (event.type === "response.completed") {
        last = event.response;
        left = event.pandokos;
      }
    }
    assert.deepEqual([outputText(last), callArguments(last)], [text, args]);
    return { text, args, left, headers: response.headers };
  },

  async messages(content, stream, opts) {
    const request = { model: MODEL, max_tokens: 300, messages: turns(content), tools: [{ name: "book", input_schema: SCHEMA }], stream };
    const { data, response } = await anthropic(ANTHROPIC_BASE, KEY).messages.create(request, opts).withResponse();
    if (!stream) {
      const text = data.content.find((b) => b.type === "text").text;
      const input = data.content.find((b) => b.type === "tool_use").input;
      return { text, args: JSON.stringify(input), headers: response.headers };
    }
    let text = "";
    let args = "";
    let left;
    for await (const event of data) {
      if (event.type === "content_block_delta" && event.delta.type === "text_delta") text += event.delta.text;
      if (event.type === "content_block_delta" && event.delta.type === "input_json_delta") args += event.delta.partial_json;
      if (event.type === "message_delta") left = event.pandokos;
    }
    return { text, args, left, headers: response.headers };
  },
};

const providerSawNoValue = async () => assert.equal((await upstreamLast()).body_has_protected_values, false);

const IMAGE_URL = "https://esempio.test/a.png";
const IMAGES = {
  chat: [{ type: "image_url", image_url: { url: IMAGE_URL } }],
  responses: [{ type: "input_image", image_url: IMAGE_URL, detail: "auto" }],
  messages: [{ type: "image", source: { type: "url", url: IMAGE_URL } }],
};

// The code, the scope, the content and the error of the SDK.
const REFUSALS = [
  ["scope_required", "", QUESTION, 400, "BadRequestError"],
  ["content_not_protectable", "r", undefined, 422, "UnprocessableEntityError"],
  ["protection_limit", "r", "parole ".repeat(Math.floor(20000 / 6)), 413, "APIError"],
  ["protection_unavailable", "r", "recognizer-down", 503, "InternalServerError"],
  ["restoration_failed", "unrecorded", QUESTION, 502, "InternalServerError"],
];

for (const [name, call] of Object.entries(CALLS)) {
  for (const stream of [false, true]) {
    test(`T-2095 ${name}, stream ${stream}: the answer is restored for every cut`, async () => {
      for (const [i, control] of CONTROLS.entries()) {
        const got = await call(QUESTION, stream, options(`ts-${name}-${i}-${stream}`, control));
        assert.deepEqual([got.text, got.left], [RESTORED, undefined], control);
        assert.deepEqual(JSON.parse(got.args), { values: [NAME, EMAIL] }, control);
        assert.equal(got.headers.get("x-pandokos-protection"), "protected");
        await providerSawNoValue();
      }
    });

    test(`T-2095 ${name}, stream ${stream}: the tokens not restored are reported`, async () => {
      const got = await call(QUESTION, stream, options(`ts-left-${name}-${stream}`, "unknown"));
      assert.equal(got.text, RESTORED_WITH_LEFT);
      assert.deepEqual(JSON.parse(got.args), { values: [NAME, EMAIL, ...LEFT] });
      if (stream) assert.deepEqual(got.left, { tokens_not_restored: LEFT });
      else assert.equal(got.headers.get("x-pandokos-tokens-not-restored"), LEFT.join(", "));
    });

    test(`T-2095 ${name}, stream ${stream}: a history of 50 messages`, async () => {
      const history = Array.from({ length: 50 }, (_, i) => ({
        role: i % 2 === 0 ? "user" : "assistant",
        content: `Turno ${i}: sono ${NAME}. Scrivetemi a ${EMAIL}.`,
      }));
      const got = await call(history, stream, options(`ts-history-${name}`, "cut=4"));
      assert.equal(got.text, RESTORED);
      assert.deepEqual(JSON.parse(got.args), { values: [NAME, EMAIL] });
      await providerSawNoValue();
    });
  }

  test(`T-2095 ${name}: each refusal is the error of the SDK`, async () => {
    const sdk = name === "messages" ? Anthropic : OpenAI;
    for (const [code, scope, content, status, kind] of REFUSALS) {
      const request = content ?? [{ role: "user", content: IMAGES[name] }];
      await assert.rejects(call(request, false, options(scope)), (error) => {
        assert.ok(error instanceof sdk[kind], `${code}: ${error.constructor.name}`);
        assert.deepEqual([error.status, error.headers.get("x-pandokos-error")], [status, code]);
        return true;
      });
    }
  });
}
