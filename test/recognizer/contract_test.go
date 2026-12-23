//go:build recognizer

package recognizer_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var digestForm = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// TestT1887InfoAndResults is T-1887: every member of /v1/info with its type, one result per text in order, for
// 0, 1 and 256 texts and an empty text, with the same digest.
func TestT1887InfoAndResults(t *testing.T) {
	c := start(t, startOptions{})
	status, header, body, err := call(http.DefaultClient, http.MethodGet, "http://"+c.API+"/v1/info", nil, nil)
	if err != nil || status != 200 || !strings.HasPrefix(header.Get("Content-Type"), "application/json") {
		t.Fatalf("/v1/info: %d %v %s", status, err, header.Get("Content-Type"))
	}
	var info struct {
		Contract   *string `json:"contract"`
		Engine     struct{ Name, Version string }
		Model      model    `json:"model"`
		Languages  []string `json:"languages"`
		Kinds      []string `json:"kinds"`
		Parameters struct {
			PartChars   *int     `json:"part_chars"`
			PartOverlap *int     `json:"part_overlap"`
			PartTokens  *int     `json:"part_tokens"`
			Floor       *float64 `json:"floor"`
		} `json:"parameters"`
		Limits struct {
			Body  int `json:"max_body_bytes"`
			Texts int `json:"max_texts"`
			Text  int `json:"max_text_chars"`
			Total int `json:"max_total_chars"`
		} `json:"limits"`
	}
	if err := json.Unmarshal(body, &info); err != nil {
		t.Fatal(err)
	}
	p := info.Parameters
	if info.Contract == nil || *info.Contract != "1.0" || info.Engine.Name != "pandokos-recognizer" || info.Engine.Version == "" ||
		info.Model.Name == "" || !digestForm.MatchString(info.Model.Digest) || !slices.Equal(info.Languages, []string{"it"}) ||
		!slices.Equal(info.Kinds, []string{"person", "address", "other"}) || p.PartChars == nil || p.PartOverlap == nil ||
		p.PartTokens == nil || *p.PartTokens != 512 || p.Floor == nil || *p.Floor != 0.05 || *p.PartChars <= *p.PartOverlap ||
		info.Limits.Body != 1048576 || info.Limits.Texts != 256 || info.Limits.Text != 20000 || info.Limits.Total != 60000 {
		t.Errorf("/v1/info: %s", body)
	}
	many := make([]string, 256)
	for i := range many {
		many[i] = "va bene"
	}
	many[7], many[255] = "Sono Maria Bianchi", ""
	for name, texts := range map[string][]string{"none": {}, "one": {"Sono Maria Bianchi"}, "256": many, "empty": {""}} {
		t.Run(name, func(t *testing.T) {
			a := c.analyze(t, texts...)
			if a.Model != info.Model {
				t.Errorf("model %+v, info %+v", a.Model, info.Model)
			}
			for i, r := range a.Results {
				person := slices.ContainsFunc(r.Spans, func(s span) bool { return s.Kind == "person" && s.Score >= .5 })
				if want := strings.Contains(texts[i], "Maria"); person != want {
					t.Errorf("result %d: a person %v, want %v", i, person, want)
				}
				if r.Spans == nil {
					t.Errorf("result %d has no spans member", i)
				}
			}
		})
	}
}

// TestT1888Positions is T-1888: positions count code points, around emoji, joined emoji, flags, combining
// accents, astral letters, CRLF and tabs.
func TestT1888Positions(t *testing.T) {
	const family, flag, accent = "👨‍👩‍👧‍👦", "🇮🇹", "Niccolo\u0300 Ferrara"
	cases := []struct{ before, name, after string }{
		{"😀 Sono ", "Maria Bianchi", ""},
		{"😀😀😀 Mi chiamo ", "Luca Rossi", " 😀"},
		{"Ciao, sono ", "Giulia Conti", "😀 grazie"},
		{family + " Sono ", "Marco Russo", ""},
		{"Buongiorno " + family + family + " mi chiamo ", "Elena Serra", "."},
		{"Il signor ", "Andrea Porta", " " + family},
		{flag + " Sono ", "Sofia Ferrara", ""},
		{flag + flag + flag + " La paziente ", "Chiara Rossi", " " + flag},
		{"Mi chiamo ", accent, ""},
		{"Perche\u0301 no? Sono ", "Maria Russo", ", cosi\u0300 e\u0300"},
		{"Attivita\u0300 gia\u0300 fatta da ", "Paolo Bianchi", "."},
		{"𝔸𝔹ℂ Sono ", "Laura Conti", ""},
		{"𠀋 il cliente ", "Giuseppe Serra", " 𝕏"},
		{"🧑🏽‍⚕️ La dottoressa ", "Francesca Porta", " riceve oggi"},
		{"Riga uno\r\nSono ", "Matteo Rossi", "\r\nRiga tre"},
		{"\r\n\r\nMi chiamo ", "Sara Bianchi", "\r\n"},
		{"Nome:\t", "Davide Russo", "\tfine"},
		{"\t\tCognome e nome:\t", "Conti Alessia", ""},
		{"Cliente:\r\n\t", "Stefano Ferrara", "\t\r\n"},
		{"😀\tSono ", "Martina Serra", "\t😀"},
		{"Ho parlato con ", "Roberto Porta", " ieri 👍"},
		{"👍👍 Scrivo per conto di ", "Anna Rossi", ""},
		{"❤️ Un saluto da ", "Valentina Bianchi", " ❤️"},
		{"1️⃣ Intestatario: ", "Antonio Russo", ""},
		{"Il mio nome e\u0300 ", "Federica Conti", " 🎉"},
		{"« Sono ", "Simone Ferrara", " »"},
		{"“Mi chiamo ", "Silvia Serra", "” 😀"},
		{"e\u0301e\u0301e\u0301 firmato ", "Giorgio Porta", ""},
		{"𓀀 La signora ", "Paola Rossi", " chiama"},
		{"🏳️‍🌈 Sono ", "Lorenzo Bianchi", " 🏳️‍🌈"},
	}
	if len(cases) != 30 {
		t.Fatalf("%d sentences, want 30", len(cases))
	}
	c := start(t, startOptions{})
	texts := make([]string, len(cases))
	for i, k := range cases {
		texts[i] = k.before + k.name + k.after
	}
	a := c.analyze(t, texts...)
	for i, k := range cases {
		from := utf8.RuneCountInString(k.before)
		to := from + utf8.RuneCountInString(k.name)
		if !slices.ContainsFunc(a.Results[i].Spans, func(s span) bool { return s.Kind == "person" && s.Start == from && s.End == to }) {
			t.Errorf("sentence %d: no person span %d to %d: %+v", i, from, to, a.Results[i].Spans)
		}
		length, end := utf8.RuneCountInString(texts[i]), 0
		for _, s := range a.Results[i].Spans {
			if s.Start < end || s.End <= s.Start || s.End > length || s.Score < .05 || s.Score > 1 {
				t.Errorf("sentence %d: span %+v", i, s)
			}
			end = s.End
		}
	}
}

// bad is one request that the contract refuses.
type bad struct {
	name, method, path string
	body               []byte
	headers            map[string]string
	noLength           bool // sent chunked, without Content-Length
	status             int
	code               string
}

// badRequests are the refused requests of the contract, each carrying payload where it can.
func badRequests(payload string) []bad {
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	p := q(payload)
	post := func(name, body string, status int, code string) bad {
		return bad{name: name, method: "POST", path: "/v1/analyze", body: []byte(body), status: status, code: code}
	}
	list := func(n int, text string) string {
		return `{"texts":[` + strings.TrimSuffix(strings.Repeat(q(text)+",", n), ",") + "]}"
	}
	long := payload + strings.Repeat(" a", 10001)
	invalid := func(name, body string) bad { return post(name, body, 400, "invalid_request") }
	chunked := post("a body over the limit without Content-Length", `{"texts":[`+p+`]}`, 413, "too_large")
	chunked.noLength = true
	media := post("another media type", `{"texts":[`+p+`]}`, 415, "unsupported_media_type")
	media.headers = map[string]string{"Content-Type": "text/plain"}
	return []bad{
		invalid("broken JSON", `{"texts":[`+p),
		invalid("not an object", `[`+p+`]`),
		invalid("texts a string", `{"texts":`+p+`}`),
		invalid("a text a number", `{"texts":[`+p+`,7]}`),
		invalid("timeout_ms a string", `{"texts":[`+p+`],"timeout_ms":"1"}`),
		invalid("timeout_ms 0", `{"texts":[`+p+`],"timeout_ms":0}`),
		invalid("timeout_ms too large", `{"texts":[`+p+`],"timeout_ms":120001}`),
		invalid("an unknown member", `{"texts":[`+p+`],`+p+`:1}`),
		invalid("a member twice", `{"texts":[`+p+`],"texts":[`+p+`]}`),
		invalid("no texts", `{"timeout_ms":10}`),
		invalid("an unpaired surrogate", `{"texts":[`+strings.TrimSuffix(p, `"`)+`\ud800"]}`),
		invalid("bytes that are not UTF-8", `{"texts":[`+strings.TrimSuffix(p, `"`)+"\xff\xfe\"]}"),
		post("a body over the limit", `{"texts":[`+p+`]}`+strings.Repeat(" ", 1<<20), 413, "too_large"),
		chunked,
		post("257 texts", list(257, payload), 413, "too_large"),
		post("a text of over 20,000 characters", list(1, long), 413, "too_large"),
		post("a total over 60,000 characters", list(4, payload+strings.Repeat("a", 15001)), 413, "too_large"),
		{name: "another method", method: "PUT", path: "/v1/analyze", body: []byte(`{"texts":[` + p + `]}`), status: 405, code: "method_not_allowed"},
		{name: "another path", method: "POST", path: "/v1/other", body: []byte(`{"texts":[` + p + `]}`), status: 404, code: "not_found"},
		media,
	}
}

// send sends a refused request to the API of c.
func (c *container) send(t *testing.T, b bad) (int, http.Header, []byte) {
	t.Helper()
	if !b.noLength {
		status, header, body, err := call(http.DefaultClient, b.method, "http://"+c.API+b.path, b.body, b.headers)
		if err != nil {
			t.Fatalf("%s: %v", b.name, err)
		}
		return status, header, body
	}
	conn, err := net.Dial("tcp", c.API)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	req := "POST " + b.path + " HTTP/1.1\r\nHost: " + c.API + "\r\nContent-Type: application/json\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n" +
		strconv.FormatInt(int64(len(b.body)), 16) + "\r\n" + string(b.body) + "\r\n0\r\n\r\n"
	// The answer may come before the whole request is read.
	_, _ = io.WriteString(conn, req)
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("%s: %v", b.name, err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, out
}

// raw sends bytes as they are to the API of c and returns all that comes back before the connection is closed.
func (c *container) raw(t *testing.T, request string) []byte {
	t.Helper()
	conn, err := net.Dial("tcp", c.API)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err := io.WriteString(conn, request); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("%q: %v", request, err)
	}
	return out
}

// TestT1889Errors is T-1889: each error of the contract has its status, its code and a message that is the same
// whatever the request holds.
func TestT1889Errors(t *testing.T) {
	c := start(t, startOptions{})
	first, second := badRequests("Sono Maria Bianchi"), badRequests("Sono Luca Ferrara, via Roma 5")
	for i, b := range first {
		t.Run(b.name, func(t *testing.T) {
			var messages []string
			for _, r := range []bad{b, second[i]} {
				status, header, body := c.send(t, r)
				var e struct {
					Error struct{ Code, Message string } `json:"error"`
				}
				d := json.NewDecoder(bytes.NewReader(body))
				d.DisallowUnknownFields()
				if err := d.Decode(&e); err != nil {
					t.Fatalf("%d, a body that is no error of the contract: %v %.200s", status, err, body)
				}
				if status != r.status || e.Error.Code != r.code || e.Error.Message == "" {
					t.Errorf("%d %q, want %d %q", status, e.Error.Code, r.status, r.code)
				}
				for _, part := range []string{"Maria", "Bianchi", "Ferrara", "Roma"} {
					if strings.Contains(string(body)+fmt.Sprint(header), part) {
						t.Errorf("the answer holds a part of the request")
					}
				}
				messages = append(messages, e.Error.Message)
			}
			if messages[0] != messages[1] {
				t.Errorf("two messages for one error: %q and %q", messages[0], messages[1])
			}
		})
	}
	// A request line without a version is HTTP/0.9: the answer is the error alone, with no status line.
	t.Run("a request without a version", func(t *testing.T) {
		for _, line := range []string{"GET /v1/info\r\n\r\n", "GET /Maria\r\n\r\n"} {
			var e struct {
				Error struct{ Code, Message string } `json:"error"`
			}
			body := c.raw(t, line)
			if err := json.Unmarshal(body, &e); err != nil || e.Error.Code != "invalid_request" || strings.Contains(string(body), "Maria") {
				t.Errorf("%q: %v %.200s", line, err, body)
			}
		}
		if log := c.log(t); strings.Contains(log, `"level": "error"`) {
			t.Errorf("a line of level error:\n%s", log)
		}
	})
	c.running(t)
}
