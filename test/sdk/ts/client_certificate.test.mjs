// T-1325: the OpenAI and Anthropic SDKs with a client certificate on the connection and the literal
// client-certificate as their API key (sprint 8.3, section 5.10).
// The certificate and the authorities are files the harness makes; the scripts hold no secret of their own.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import https from "node:https";
import { Readable } from "node:stream";
import { test } from "node:test";

import Anthropic from "@anthropic-ai/sdk";
import OpenAI from "openai";

import { CANARY_COMPLETION, CANARY_PROMPT, KEY } from "./helpers.mjs";

const BASE = process.env.PANDOKOS_MTLS_BASE_URL;
const CA = readFileSync(process.env.PANDOKOS_MTLS_CA_FILE);
const files = (cert, key) => ({ cert: readFileSync(cert), key: readFileSync(key) });
const CERT = files(process.env.PANDOKOS_MTLS_CERT_FILE, process.env.PANDOKOS_MTLS_KEY_FILE);
const STRANGER = files(process.env.PANDOKOS_MTLS_STRANGER_CERT_FILE, process.env.PANDOKOS_MTLS_STRANGER_KEY_FILE);
const LITERAL = "client-certificate";
const messages = [{ role: "user", content: CANARY_PROMPT }];

for (const [name, value] of Object.entries({ BASE })) {
  if (!value) throw new Error(`${name} is not set: run the suite through the Go harness`);
}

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

test("T-1325 OpenAI chat and stream with the certificate and the literal", async () => {
  const client = oai(LITERAL, CERT);
  const completion = await client.chat.completions.create({ model: "fake-basic", messages });
  assert.equal(completion.choices[0].message.content, CANARY_COMPLETION);
  const stream = await client.chat.completions.create({ model: "fake-basic", messages, stream: true });
  let text = "";
  for await (const chunk of stream) text += chunk.choices[0]?.delta?.content ?? "";
  assert.equal(text, CANARY_COMPLETION + " end");
});

test("T-1325 Anthropic message with the certificate and the literal", async () => {
  const message = await ant(LITERAL, CERT).messages.create({ model: "fake-basic", max_tokens: 16, messages });
  assert.equal(message.content[0].text, CANARY_COMPLETION);
});

test("T-1325 a key is still a key, with or without a certificate", async () => {
  for (const pair of [undefined, CERT]) {
    const completion = await oai(KEY, pair).chat.completions.create({ model: "fake-basic", messages });
    assert.equal(completion.choices[0].message.content, CANARY_COMPLETION);
  }
});

test("T-1325 a wrong key is refused with a good certificate", async () => {
  await assert.rejects(oai("pdk_wrong", CERT).chat.completions.create({ model: "fake-basic", messages }), (e) => e.status === 401);
});

test("T-1325 the literal without a certificate is refused", async () => {
  await assert.rejects(oai(LITERAL).chat.completions.create({ model: "fake-basic", messages }), (e) => e.status === 401);
  await assert.rejects(ant(LITERAL).messages.create({ model: "fake-basic", max_tokens: 16, messages }), (e) => e.status === 401);
});

test("T-1325 a certificate of an unknown authority fails the handshake", async () => {
  await assert.rejects(oai(LITERAL, STRANGER).chat.completions.create({ model: "fake-basic", messages }));
});
