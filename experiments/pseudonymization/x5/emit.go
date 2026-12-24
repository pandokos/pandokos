package main

// The streams of trial A0 of sprint 16.4: the recorded streams as the design would restore them, with the
// member that says which tokens were left and, in chat completions, the added chunk before [DONE]. The official
// SDKs read them from a local server (../a0/sdk). Run with: go run . -streams ../streams -emit DIR

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const notRestored = `{"tokens_not_restored":["<NOME_7>","<PERSONA_2>"]}`

type emitted struct {
	Name     string   `json:"name"`
	Protocol string   `json:"protocol"`
	Variant  string   `json:"variant"` // original, plain, member, member-bare
	Added    int      `json:"added"`   // events added to carry the end of a text
	Texts    []string `json:"texts"`   // the texts and arguments, restored whole, sorted
	Usage    bool     `json:"usage"`   // the stream carries a usage chunk (chat completions)
}

// events splits a stream into its events, each with its end.
func events(body []byte) (out [][]byte) {
	var fr framing
	fr.split(body, func(ev []byte) { out = append(out, append([]byte(nil), ev...)) })
	return out
}

func decoded(ev []byte) (map[string]any, bool) {
	p := parseEvent(ev)
	if p.data == nil {
		return nil, false
	}
	var m map[string]any
	if json.Unmarshal(p.data, &m) != nil {
		return nil, false
	}
	return m, true
}

// withMember puts the member into the one event the design chose for each protocol. bare leaves out of the added
// chunk everything but the empty choices and the member.
func withMember(protocol string, body []byte, bare bool) []byte {
	var out []byte
	var last map[string]any
	for _, ev := range events(body) {
		m, ok := decoded(ev)
		if ok && m["choices"] != nil {
			last = m
		}
		switch {
		case protocol == "messages" && ok && m["type"] == "message_delta",
			protocol == "responses" && ok && m["type"] == "response.completed":
			p := parseEvent(ev)
			d := bytes.TrimRight(p.data, " ")
			d = append(append(append([]byte(nil), d[:len(d)-1]...), `,"pandokos":`+notRestored...), '}')
			ev = withData(ev, p, d)
		case protocol == "chat" && bytes.Contains(ev, []byte("data: [DONE]")):
			chunk := `{"choices":[],"pandokos":` + notRestored + `}`
			if !bare {
				head := map[string]any{}
				for _, k := range []string{"id", "object", "created", "model"} {
					head[k] = last[k]
				}
				h, _ := json.Marshal(head)
				chunk = string(h[:len(h)-1]) + `,"choices":[],"pandokos":` + notRestored + `}`
			}
			out = append(out, "data: "+chunk+"\n\n"...)
		}
		out = append(out, ev...)
	}
	return out
}

// threeChoices is a recorded chat completion answered three times over, the chunks of the choices in turn.
func threeChoices(body []byte) (out []byte) {
	for _, ev := range events(body) {
		m, ok := decoded(ev)
		c, _ := m["choices"].([]any)
		if !ok || len(c) != 1 {
			out = append(out, ev...)
			continue
		}
		p := parseEvent(ev)
		for n := range 3 {
			d := bytes.Replace(p.data, []byte(`"choices":[{"index":0,`), []byte(`"choices":[{"index":`+string(rune('0'+n))+`,`), 1)
			out = append(out, withData(ev, p, d)...)
		}
	}
	return out
}

// openEnd appends " <" to the last prose text of a recording, as a model that stops in the middle of a comparison
// does: the bracket can still become a token, so it is held until the end of the text and leaves in an added
// event. The places of responses that say the text again say it with the same end.
func openEnd(protocol string, body []byte) []byte {
	rd, err := readStream(protocol, body)
	if err != nil {
		fatal(err)
	}
	full := ""
	for _, b := range rd.blocks {
		if b.kind == "text" && b.text() != "" {
			full = b.text()
		}
	}
	evs := events(body)
	at, field := -1, ""
	var from member2
	for i, ev := range evs {
		p := parseEvent(ev)
		if p.data == nil {
			continue
		}
		d := p.data
		top := members(d, 0)
		var holder int = -1
		switch protocol {
		case "messages":
			if m, ok := get(top, "delta"); ok && d[m.start] == '{' {
				holder, field = m.start, "text"
			}
		case "chat":
			if c, ok := get(top, "choices"); ok {
				if els := elements(d, c.start); len(els) == 1 {
					if m, ok := get(members(d, els[0][0]), "delta"); ok {
						holder, field = m.start, "content"
					}
				}
			}
		case "responses":
			if m, ok := get(top, "type"); ok {
				if t, _ := str(d, m); t == "response.output_text.delta" {
					holder, field = 0, "delta"
				}
			}
		}
		if holder < 0 {
			continue
		}
		if m, ok := get(members(d, holder), field); ok {
			if s, ok := str(d, m); ok && s != "" {
				at, from = i, member2{m.start, m.end, s}
			}
		}
	}
	p := parseEvent(evs[at])
	evs[at] = withData(evs[at], p, apply(p.data, []edit{{from.start, from.end, quoted(from.text + " <")}}))
	out := bytes.Join(evs, nil)
	if protocol == "responses" {
		out = bytes.ReplaceAll(out, []byte(`"text":`+quoted(full)), []byte(`"text":`+quoted(full+" <")))
	}
	return out
}

type member2 struct {
	start, end int
	text       string
}

// withoutUsage drops the usage chunk, as the gateway does when the caller did not ask for it.
func withoutUsage(body []byte) (out []byte) {
	for _, ev := range events(body) {
		if m, ok := decoded(ev); ok {
			if c, is := m["choices"].([]any); is && len(c) == 0 && m["usage"] != nil {
				continue
			}
		}
		out = append(out, ev...)
	}
	return out
}

func emit(recs []recording, dir string) {
	var list []emitted
	one := func(name, protocol string, v values, in []byte) {
		out, rw := restore(protocol, v, in)
		before, err := readStream(protocol, in)
		if err != nil {
			fatal(err)
		}
		var texts []string
		for _, b := range before.blocks {
			if (b.kind == "text" || b.kind == "tool_use") && b.text() != "" {
				texts = append(texts, whole(b.text(), v, &report{}))
			}
		}
		sort.Strings(texts)
		// The stream as recorded, as a control: what an SDK cannot read of it is not the doing of the design.
		var came []string
		for _, b := range before.blocks {
			if (b.kind == "text" || b.kind == "tool_use") && b.text() != "" {
				came = append(came, b.text())
			}
		}
		sort.Strings(came)
		if err := os.WriteFile(filepath.Join(dir, name+".original.sse"), in, 0o600); err != nil {
			fatal(err)
		}
		list = append(list, emitted{name + ".original", protocol, "original", 0, came, false})
		usage := protocol == "chat" && !bytes.Equal(withoutUsage(out), out)
		variants := map[string][]byte{"plain": out, "member": withMember(protocol, out, false)}
		if protocol == "chat" {
			variants["member-bare"] = withMember(protocol, out, true)
		}
		for variant, body := range variants {
			file := name + "." + variant
			if err := os.WriteFile(filepath.Join(dir, file+".sse"), body, 0o600); err != nil {
				fatal(err)
			}
			list = append(list, emitted{file, protocol, variant, added(rw), texts, usage})
		}
	}
	for _, r := range recs {
		name := strings.ReplaceAll(r.name, "/", "--")
		one(name, r.protocol, r.v, r.body)
		if strings.HasSuffix(r.name, "01-prose") {
			open := openEnd(r.protocol, r.body)
			one(name+"-open-end", r.protocol, r.v, open)
			if r.protocol == "chat" {
				one(name+"-open-end-n3", r.protocol, r.v, threeChoices(open))
			}
		}
		if r.protocol == "chat" {
			one(name+"-n3", r.protocol, r.v, threeChoices(r.body))
			one(name+"-nousage", r.protocol, r.v, withoutUsage(r.body))
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	b, err := json.MarshalIndent(list, "", " ")
	if err != nil {
		fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.json"), b, 0o600); err != nil {
		fatal(err)
	}
}
