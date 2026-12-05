// T-1360: the OpenAI and Anthropic SDKs with a token bound to a client certificate as their API key and the
// certificate on the SDK's HTTP client (sprint 8.4).
// The certificate, its authority and the token are made by the harness; the scripts hold no secret of their own.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import https from "node:https";
import { Readable } from "node:stream";
import { test } from "node:test";

import Anthropic from "@anthropic-ai/sdk";
import OpenAI from "openai";

import { CANARY_COMPLETION, CANARY_PROMPT, KEY } from "./helpers.mjs";

const BASE = process.env.PANDOKOS_BOUND_BASE_URL;
const TOKEN = process.env.PANDOKOS_BOUND_TOKEN;
for (const [name, value] of Object.entries({ BASE, TOKEN })) {
  if (!value) throw new Error(`${name} is not set: run the suite through the Go harness`);
}
const CA = readFileSync(process.env.PANDOKOS_BOUND_CA_FILE);
const CERT = { cert: readFileSync(process.env.PANDOKOS_BOUND_CERT_FILE), key: readFileSync(process.env.PANDOKOS_BOUND_KEY_FILE) };
const messages = [{ role: "user", content: CANARY_PROMPT }];

/** A fetch that presents a client certificate: the SDKs' own fetch has no option for one. */
function fetchWith(pair) {
  const agent = new https.Agent({ ca: CA, ...(pair ?? {}) });
  return (url, init = {}) =>
    new Promise((resolve, reject) => {
      const headers = {};
      new Headers(init.headers).forEach((v, k) => (headers[k] = v));
      const req = https.request(url, { method: init.method ?? "GET", headers, agent }, (res) => {
        const out = new Headers();
        for (const [k, v] of Object.entries(res.headers)) if (v !== undefined) out.set(k, Array.isArray(v) ? v.join(", ") : v);
        resolve(new Response(Readable.toWeb(res), { status: res.statusCode, headers: out }));
      });
      req.on("error", reject);
      init.signal?.addEventListener("abort", () => req.destroy(new Error("aborted")));
      if (init.body !== undefined && init.body !== null) req.write(init.body);
      req.end();
    });
}

const oai = (apiKey, pair) => new OpenAI({ baseURL: `${BASE}/openai/v1`, apiKey, fetch: fetchWith(pair), maxRetries: 0, timeout: 20000 });
const ant = (apiKey, pair) => new Anthropic({ baseURL: `${BASE}/anthropic`, apiKey, fetch: fetchWith(pair), maxRetries: 0, timeout: 20000 });

test("T-1360 OpenAI chat and stream with the bound token and the certificate", async () => {
  const client = oai(TOKEN, CERT);
  const completion = await client.chat.completions.create({ model: "fake-basic", messages });
  assert.equal(completion.choices[0].message.content, CANARY_COMPLETION);
  const stream = await client.chat.completions.create({ model: "fake-basic", messages, stream: true });
  let text = "";
  for await (const chunk of stream) text += chunk.choices[0]?.delta?.content ?? "";
  assert.equal(text, CANARY_COMPLETION + " end");
});

test("T-1360 Anthropic message with the bound token and the certificate", async () => {
  const message = await ant(TOKEN, CERT).messages.create({ model: "fake-basic", max_tokens: 16, messages });
  assert.equal(message.content[0].text, CANARY_COMPLETION);
});

test("T-1360 the token without the certificate is an authentication error", async () => {
  await assert.rejects(oai(TOKEN).chat.completions.create({ model: "fake-basic", messages }), (e) => e.status === 401);
  await assert.rejects(ant(TOKEN).messages.create({ model: "fake-basic", max_tokens: 16, messages }), (e) => e.status === 401);
});

test("T-1360 a key is still a key, with or without a certificate", async () => {
  for (const pair of [undefined, CERT]) {
    const completion = await oai(KEY, pair).chat.completions.create({ model: "fake-basic", messages });
    assert.equal(completion.choices[0].message.content, CANARY_COMPLETION);
  }
});
