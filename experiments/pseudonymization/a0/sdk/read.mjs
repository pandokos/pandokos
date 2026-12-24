// Reads the streams of trial A0 with the official TypeScript SDKs: event by event and with the helpers that put
// the whole answer together. One line of JSON a reading. Run from a folder that holds node_modules:
//   node read.mjs FOLDER http://127.0.0.1:PORT
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { pathToFileURL } from "node:url";

const require = createRequire(pathToFileURL(process.cwd() + "/x.js"));
const OpenAI = require("openai").default;
const Anthropic = require("@anthropic-ai/sdk").default;

const [folder, base] = process.argv.slice(2);
const MEMBER = JSON.stringify({ tokens_not_restored: ["<NOME_7>", "<PERSONA_2>"] });
const messages = [{ role: "user", content: "x" }];

const add = (m, k, v) => m.set(k, (m.get(k) ?? "") + v);
const look = (seen, o) => { if (o && o.pandokos) seen.push(JSON.stringify(o.pandokos)); };

const readers = {
  chat: {
    async events(c, seen) {
      const out = new Map();
      for await (const chunk of await c.chat.completions.create({ model: "m", messages, stream: true })) {
        look(seen, chunk);
        for (const ch of chunk.choices) {
          if (ch.delta.content) add(out, `${ch.index}`, ch.delta.content);
          for (const t of ch.delta.tool_calls ?? []) add(out, `${ch.index}.${t.index}`, t.function.arguments ?? "");
        }
      }
      return [...out.values()];
    },
    async helper(c, seen) {
      const stream = c.chat.completions.stream({ model: "m", messages });
      stream.on("chunk", (chunk) => look(seen, chunk));
      const final = await stream.finalChatCompletion();
      return final.choices.flatMap((ch) => [ch.message.content, ...(ch.message.tool_calls ?? []).map((t) => t.function.arguments)]);
    },
  },
  responses: {
    async events(c, seen) {
      const out = new Map();
      for await (const e of await c.responses.create({ model: "m", input: "x", stream: true })) {
        look(seen, e);
        if (e.type === "response.output_text.delta" || e.type === "response.function_call_arguments.delta") add(out, `${e.output_index}.${e.content_index}`, e.delta);
      }
      return [...out.values()];
    },
    async helper(c, seen) {
      const stream = c.responses.stream({ model: "m", input: "x" });
      stream.on("event", (e) => look(seen, e));
      const final = await stream.finalResponse();
      return final.output.flatMap((i) => (i.type === "message" ? i.content.filter((p) => p.type === "output_text").map((p) => p.text) : i.type === "function_call" ? [i.arguments] : []));
    },
  },
  messages: {
    async events(c, seen) {
      const out = new Map();
      for await (const e of await c.messages.create({ model: "m", max_tokens: 8, messages, stream: true })) {
        look(seen, e);
        if (e.type === "content_block_delta") add(out, e.index, e.delta.text ?? e.delta.partial_json ?? "");
      }
      return [...out.values()];
    },
    async helper(c, seen) {
      const stream = c.messages.stream({ model: "m", max_tokens: 8, messages });
      stream.on("streamEvent", (e) => look(seen, e));
      const final = await stream.finalMessage();
      return final.content.flatMap((b) => (b.type === "text" ? [b.text] : b.type === "tool_use" ? [b.input] : []));
    },
  },
};

// The helper of messages gives the arguments of a tool as an object.
const sorted = (v) => (v && typeof v === "object" ? Object.fromEntries(Object.keys(v).sort().map((k) => [k, sorted(v[k])])) : v);
const norm = (t) => {
  try {
    const v = typeof t === "string" ? JSON.parse(t) : t;
    return v && typeof v === "object" && !Array.isArray(v) ? JSON.stringify(sorted(v)) : t;
  } catch {
    return t;
  }
};

for (const kase of JSON.parse(readFileSync(`${folder}/index.json`, "utf8"))) {
  for (const mode of ["events", "helper"]) {
    const baseURL = `${base}/${kase.name}`;
    const opts = { apiKey: "synthetic-key", maxRetries: 0, timeout: 20000 };
    const client = kase.protocol === "messages" ? new Anthropic({ ...opts, baseURL }) : new OpenAI({ ...opts, baseURL: `${baseURL}/v1` });
    const seen = [];
    const line = { sdk: "typescript", protocol: kase.protocol, name: kase.name, variant: kase.variant, mode };
    try {
      let got = (await readers[kase.protocol][mode](client, seen)).filter((t) => t !== null && t !== undefined && t !== "");
      let want = kase.texts ?? [];
      if (kase.protocol === "messages" && mode === "helper") [got, want] = [got.map(norm), want.map(norm)];
      line.text = JSON.stringify([...got].sort()) === JSON.stringify([...want].sort()) ? "ok" : "wrong";
    } catch (e) {
      line.text = `fail: ${e.constructor.name}: ${e.message}`.slice(0, 200);
    }
    line.member = seen.includes(MEMBER) ? "read" : seen.length ? "other" : "none";
    console.log(JSON.stringify(line));
  }
}
