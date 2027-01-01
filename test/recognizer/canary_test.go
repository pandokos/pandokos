//go:build recognizer

package recognizer_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/pandokos/pandokos/test/testutil"
)

func random(t *testing.T, n int, alphabet string) string {
	t.Helper()
	b := make([]byte, n)
	for i := range b {
		at, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			t.Fatal(err)
		}
		b[i] = alphabet[at.Int64()]
	}
	return string(b)
}

const (
	lower = "abcdefghijklmnopqrstuvwxyz"
	upper = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	digit = "0123456789"
)

// luhn is the check digit that makes digits a card number.
func luhn(digits string) string {
	sum := 0
	for i := range len(digits) {
		d := int(digits[len(digits)-1-i] - '0')
		if i%2 == 0 {
			d = d*2%10 + d*2/10
		}
		sum += d
	}
	return strconv.Itoa((10 - sum%10) % 10)
}

// ibanOf is an Italian account number with right check digits.
func ibanOf(t *testing.T) string {
	bban := random(t, 1, upper) + random(t, 22, digit)
	var n strings.Builder
	for _, r := range bban + "IT00" {
		if unicode.IsLetter(r) {
			fmt.Fprint(&n, int(r-'A')+10)
		} else {
			n.WriteRune(r)
		}
	}
	value, _ := new(big.Int).SetString(n.String(), 10)
	return fmt.Sprintf("IT%02d%s", 98-new(big.Int).Mod(value, big.NewInt(97)).Int64(), bban)
}

type canary struct {
	values []string // one of every kind, made at run time
	name   string   // the person, whose words are candidates
	search []string // what must appear nowhere
}

func canaries(t *testing.T) canary {
	t.Helper()
	word := func(n int) string { return random(t, 1, upper) + random(t, n-1, lower) }
	card := "4" + random(t, 14, digit)
	name := word(9) + " " + word(11)
	c := canary{name: name, values: []string{
		name,
		"via " + word(10) + " " + random(t, 2, "123456789"),
		word(10),
		random(t, 8, lower) + "@" + random(t, 8, lower) + ".example",
		"+39 395 " + random(t, 7, digit),
		card + luhn(card),
		ibanOf(t),
		random(t, 1, "12") + random(t, 1, "012345678") + "/0" + random(t, 1, "123456789") + "/19" + random(t, 2, digit),
		word(12) + " S.r.l.",
		"user_" + random(t, 10, lower),
		random(t, 8, lower) + random(t, 8, digit),
		"10." + random(t, 2, "123456789") + "." + random(t, 2, "123456789") + "." + random(t, 2, "123456789"),
		"https://" + random(t, 10, lower) + ".example/" + random(t, 8, lower),
		"45." + random(t, 6, digit) + ", 9." + random(t, 6, digit),
		random(t, 2, upper) + random(t, 3, digit) + random(t, 2, upper),
		random(t, 2, upper) + random(t, 7, digit),
		random(t, 6, upper) + "85T10" + random(t, 1, upper) + random(t, 3, digit) + random(t, 1, upper),
		random(t, 11, digit),
		"C" + random(t, 1, upper) + random(t, 5, digit) + random(t, 2, upper),
	}}
	if len(c.values) != len(allKinds) {
		t.Fatal("not a value of every kind")
	}
	for _, v := range c.values {
		c.search = append(c.search, v)
		for _, w := range strings.FieldsFunc(v, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			// The words that the values share with any text are not secrets of this one.
			if len(w) > 4 && w != "https" && w != "example" {
				c.search = append(c.search, w)
			}
		}
	}
	return c
}

func (c canary) text() string {
	return "Sono " + strings.Join(c.values, "; poi ") + "."
}

// candidates points at the two words of the planted name.
func (c canary) candidates() []candidate {
	first, second, _ := strings.Cut(c.name, " ")
	return []candidate{{5, 5 + len(first), "known"}, {6 + len(first), 6 + len(first) + len(second), "similar"}}
}

// quiet fails when the container wrote a file, has a mount, or a planted value is in the headers or in its log.
func (c *container) quiet(t *testing.T, headers string, search []string) {
	t.Helper()
	time.Sleep(time.Second)
	c.running(t)
	testutil.AssertAbsent(t, "the headers", headers, search...)
	testutil.AssertAbsent(t, "the log of the container", c.log(t), search...)
	if diff := strings.TrimSpace(mustDocker(t, "diff", c.ID)); diff != "" {
		t.Errorf("the container changed files:\n%s", diff)
	}
	if m := strings.TrimSpace(mustDocker(t, "inspect", "-f", "{{len .Mounts}}", c.ID)); m != "0" {
		t.Errorf("%s mounts", m)
	}
}

// TestT2730CanaryValid is T-2730: values of every kind in texts and candidates of valid requests appear in no header
// and no line of the log, and the container writes no file.
func TestT2730CanaryValid(t *testing.T) {
	planted := canaries(t)
	c := start(t, startOptions{})
	var headers strings.Builder
	every := c.info(t).kindsOf("IT")
	for _, more := range []fields{
		italian(fields{"candidates": [][]candidate{planted.candidates()}}),
		{"country": "IT"},
		{"country": "IT", "language": "en", "timeout_ms": 1},
	} {
		body := marshal(t, request([]string{planted.text()}, every, more))
		status, header, _, err := call(http.DefaultClient, http.MethodPost, "http://"+c.API+"/v2/analyze", body,
			map[string]string{"X-Pandokos-Request-Id": "canary-1"})
		if err != nil || (status != 200 && status != 504) {
			t.Fatalf("a valid request: %d %v", status, err)
		}
		fmt.Fprintln(&headers, header)
	}
	c.quiet(t, headers.String(), planted.search)
}

// canonical is the one member of an answer that says a value, by contract: that of a finding. Some requests of T-2731
// are valid, and a planted word can be found in them: `user_abc` as a person is answered with `User_abc`.
var canonical = regexp.MustCompile(`"canonical": ?"(\\.|[^"\\])*"`)

// TestT2731CanaryInvalid is T-2731: values in invalid requests come back nowhere, but a name of the allowed form.
func TestT2731CanaryInvalid(t *testing.T) {
	planted := canaries(t)
	text, marker := planted.text(), planted.values[9]
	c := start(t, startOptions{})
	var headers, answers strings.Builder
	send := func(method, address, path string, body []byte, h map[string]string) []byte {
		status, header, out, err := call(http.DefaultClient, method, "http://"+address+path, body, h)
		if err != nil {
			return nil
		}
		fmt.Fprintln(&headers, status, header)
		return out
	}
	post := func(body []byte, h map[string]string) {
		answers.Write(send(http.MethodPost, c.API, "/v2/analyze", body, h))
	}

	first, _, _ := strings.Cut(planted.name, " ")
	for _, change := range []fields{
		{"kinds": nil}, {"kinds": text}, {"kinds": []string{first, first}}, {"kinds": []string{planted.name}},
		{"language": planted.name}, {"language": nil}, {"country": planted.name}, {"timeout_ms": text}, {text: 1},
		{"texts": text}, {"texts": []any{text, 1}}, {"candidates": text}, {"candidates": []any{[]any{fields{text: 1}}}},
		{"candidates": [][]fields{{{"start": 0, "end": 4, "mark": marker}}}},
		{"candidates": [][]fields{{{"start": 9999, "end": 10000, "mark": "known"}}}},
		{"language": nil, "candidates": [][]candidate{planted.candidates()}},
	} {
		body := fields{"texts": []string{text}, "kinds": []string{"person"}}
		for k, v := range change {
			body[k] = v
		}
		post(marshal(t, body), nil)
	}
	good := marshal(t, request([]string{text}, []string{"person"}, nil))
	quoted := string(marshal(t, text))
	for _, body := range []string{quoted, "[" + quoted + "]", `{"texts":[` + quoted, `{"texts":[` + quoted + `],"texts":[],"kinds":[]}`,
		`{"texts":[` + quoted + `],"kinds":[],"timeout_ms":NaN}`, `{"texts":["` + marker + `\ud800"],"kinds":[]}`,
		`{"texts":["` + marker + "\xff" + `"],"kinds":[]}`} {
		post([]byte(body), nil)
	}
	post(marshal(t, request([]string{strings.Repeat(text+" ", 2000)}, []string{"person"}, nil)), nil)
	similar := fields{"candidates": [][]candidate{planted.candidates()}}
	post(marshal(t, request([]string{text}, []string{"person"}, similar)), nil)
	for _, more := range []fields{{"language": "zz"}, {"country": "ZZ"}, nil} {
		post(marshal(t, request([]string{text}, []string{"person", "tax_code"}, more)), nil)
	}
	// An unknown kind of the allowed form comes back, in the answer alone.
	kind := "k" + random(t, 12, lower)
	out := send(http.MethodPost, c.API, "/v2/analyze", marshal(t, request([]string{text}, []string{kind}, nil)), nil)
	var r reply
	if err := json.Unmarshal(out, &r); err != nil || r.Error == nil || r.Error.Value != kind {
		t.Errorf("an unknown kind: %.200s", out)
	}
	answers.WriteString(strings.ReplaceAll(string(out), kind, ""))

	for _, x := range []struct {
		method, address, path string
		headers               map[string]string
	}{
		{"GET", c.API, "/v2/" + marker, nil},
		{"GET", c.API, "/v2/info?name=" + url.QueryEscape(text), nil},
		{"POST", c.API, "/v2/analyze?q=" + marker, nil},
		{"POST", c.API, "/v2/analyze", map[string]string{"X-Pandokos-Request-Id": marker + " " + first}},
		{"POST", c.API, "/v2/analyze", map[string]string{"X-Pandokos-Request-Id": strings.Repeat(marker, 20)}},
		{"POST", c.API, "/v2/analyze", map[string]string{"Content-Type": "application/" + marker}},
		{"POST", c.API, "/v2/analyze", map[string]string{"X-Other": text, "User-Agent": text}},
		{strings.ToUpper(marker), c.API, "/v2/analyze", nil},
		{"GET", c.Health, "/" + marker, nil},
	} {
		var body []byte
		if x.method == http.MethodPost {
			body = good
		}
		answers.Write(send(x.method, x.address, x.path, body, x.headers))
	}
	// Without a version on the request line, and a request cut before its end.
	answers.WriteString(c.raw(t, "GET /v2/info?q="+marker+"\r\n\r\n"))
	answers.WriteString(c.raw(t, "GET /"+marker+"\r\n\r\n"))
	answers.WriteString(c.raw(t, "POST /v2/analyze HTTP/1.1\r\nContent-Type: application/json\r\nContent-Length: 100000\r\n\r\n{\"texts\":[\""+marker))

	search := slices.Clone(planted.search)
	testutil.AssertAbsent(t, "the answers", canonical.ReplaceAllString(answers.String(), ""), search...)
	c.quiet(t, headers.String(), append(search, kind))
}

// TestT2744CanaryLoad is T-2744: after the texts of 200 values of the measures have been analyzed, the log holds no
// word of any of them. A failure says how many, never which: the texts are measure files.
func TestT2744CanaryLoad(t *testing.T) {
	c := start(t, startOptions{})
	c.ask(t, []string{"ok"}, []string{"person"}, italian())
	// What the log says by itself.
	own := spoken(c.log(t))
	sent, words := 0, []string{}
	for _, pair := range pairs {
		language, country, _ := strings.Cut(pair, "-")
		var batch []string
		picked := 0
		for i, row := range texts(t, pair+"-measure.jsonl") {
			if i%20 != 0 || picked >= 34 {
				continue
			}
			for _, e := range row.Entities {
				if len(e.Value) < 6 || picked >= 34 {
					continue
				}
				picked++
				if !slices.Contains(batch, row.Text) {
					batch = append(batch, row.Text)
				}
				for _, w := range strings.FieldsFunc(e.Value, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
					if len(w) > 4 && !strings.Contains(own, strings.ToLower(w)) {
						words = append(words, strings.ToLower(w))
					}
				}
			}
		}
		sent += picked
		c.findings(t, batch, measuredKinds[:7], language, country)
	}
	time.Sleep(time.Second)
	c.running(t)
	if sent < 200 {
		t.Fatalf("%d values sampled, want 200", sent)
	}
	log, held := spoken(c.log(t)), 0
	for _, w := range words {
		if strings.Contains(log, w) {
			held++
		}
	}
	if held != 0 {
		t.Errorf("the log holds %d words of the values", held)
	}
}

// spoken is the log without its times and durations, in lower case.
func spoken(log string) string {
	var out strings.Builder
	for _, line := range strings.Split(log, "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) != nil {
			out.WriteString(line + "\n")
			continue
		}
		delete(m, "time")
		delete(m, "duration_ms")
		delete(m, "queue_ms")
		b, _ := json.Marshal(m)
		out.Write(append(b, '\n'))
	}
	return strings.ToLower(out.String())
}
