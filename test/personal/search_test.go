package personal_test

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"

	"github.com/pandokos/pandokos/test/personal"
)

func gz(b []byte) []byte {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write(b)
	_ = w.Close()
	return out.Bytes()
}

func jsonOf(s string) []byte {
	b, _ := json.Marshal(map[string]string{"v": s})
	return b
}

// asciiJSON writes every character beyond ASCII, and the apostrophe, as a \u escape.
func asciiJSON(s string) []byte {
	var out strings.Builder
	out.WriteString(`{"v":"`)
	for _, r := range s {
		if r > 127 || r == '\'' {
			fmt.Fprintf(&out, `\u%04x`, r)
		} else {
			out.WriteRune(r)
		}
	}
	out.WriteString(`"}`)
	return []byte(out.String())
}

func found(out []byte, v personal.Value) bool {
	return len(personal.Search(out, []personal.Value{v})) > 0
}

// T-2086: each decoder alone. Each form is one that no other decoding reads: where a word of a name alone would be
// found anyway, the value is one that is searched whole.
func TestDecoders(t *testing.T) {
	t.Parallel()
	set := personal.For("t", "decoders")
	name, address, email := set.Value(personal.Name), set.Value(personal.Address), set.Value(personal.Email)
	// A value whose base64 needs the two characters of the alphabet of URLs.
	odd := personal.Value{Kind: personal.Term, Text: strings.Repeat("??>>~~", 6) + set.Value(personal.Match).Text}
	pad := "log line before the value "
	plainForm := personal.Value{Kind: personal.Term, Text: "Progetto " + set.Value(personal.Allowed).Text + " nuovo"}
	long := strings.Repeat("abcdefgh", 30)
	// Longer than a line of 76 characters of base64, so that it is cut wherever it starts.
	wide := personal.Value{Kind: personal.Term, Text: strings.Repeat(set.Value(personal.Match).Text+" ", 4)}
	b64 := base64.StdEncoding.EncodeToString([]byte(long + wide.Text + long))
	wrapped := ""
	for i := 0; i < len(b64); i += 76 {
		wrapped += b64[i:min(i+76, len(b64))] + "\r\n"
	}
	forms := []struct {
		name  string
		value personal.Value
		out   []byte
	}{
		{"plain", name, []byte(pad + name.Text)},
		{"upper case", name, []byte(strings.ToUpper(name.Text))},
		{"decomposed", address, []byte(norm.NFD.String(address.Text))},
		{"json", address, jsonOf(address.Text + "\n")},
		{"json escapes", address, asciiJSON(address.Text)},
		{"go quoted", address, []byte(fmt.Sprintf("%+q", address.Text))},
		// A plus sign stays a plus sign in a path, and is a space in a form.
		{"percent path", email, []byte("/a/" + strings.ReplaceAll(email.Text, "@", "%40"))},
		{"percent query", address, []byte("q=" + url.QueryEscape(address.Text) + "&x=1")},
		// A form with no percent escape: its spaces are all that says so.
		{"form without escapes", plainForm, []byte("q=" + url.QueryEscape(plainForm.Text))},
		{"html", address, []byte("<p>" + html.EscapeString(address.Text) + "</p>")},
		{"sql", address, []byte("DETAIL:  parameters: $1 = '" + strings.ReplaceAll(address.Text, "'", "''") + "'")},
		{"base64", name, []byte(pad + base64.StdEncoding.EncodeToString([]byte(name.Text)))},
		{"base64 raw", name, []byte("k=" + base64.RawStdEncoding.EncodeToString([]byte(name.Text)))},
		{"base64url", odd, []byte(pad + base64.RawURLEncoding.EncodeToString([]byte(odd.Text)))},
		{"base64 wrapped", wide, []byte(wrapped)},
		{"base64 in path", name, []byte("/v1/x/" + base64.StdEncoding.EncodeToString([]byte(name.Text)))},
		{"hex", name, []byte(`\x` + hex.EncodeToString([]byte(name.Text)))},
		{"hex odd offset", name, []byte("a" + hex.EncodeToString([]byte(name.Text)))},
		{"gzip", address, append([]byte("header"), gz([]byte(strings.Repeat(pad, 20)+address.Text+strings.Repeat(pad, 20)+address.Text))...)},
	}
	for _, f := range forms {
		if !found(f.out, f.value) {
			t.Errorf("%s: the value is not found", f.name)
		}
	}
	if found([]byte("nothing of the kind, D'Anv Qoli "+long), name) {
		t.Error("a value is found where there is none")
	}
}

// T-2086: a value in JSON in base64 at each of three offsets in gzip.
func TestNested(t *testing.T) {
	t.Parallel()
	for _, v := range personal.For("t", "nested").Values() {
		for offset := range 3 {
			body := append([]byte(strings.Repeat("x", offset)), asciiJSON(v.Text)...)
			out := gz([]byte("payload " + base64.StdEncoding.EncodeToString(body)))
			if !found(out, v) {
				t.Errorf("%s at offset %d is not found", v.Kind, offset)
			}
		}
	}
}

// T-2086: the depth of the decoding is bounded by personal.Depth: a value under that many layers is found, one
// layer more is not.
func TestDepth(t *testing.T) {
	t.Parallel()
	if personal.Depth < 5 {
		t.Fatalf("the depth is %d", personal.Depth)
	}
	v := personal.For("t", "depth").Value(personal.Email)
	out := []byte(v.Text)
	for range personal.Depth {
		out = []byte(base64.StdEncoding.EncodeToString(out))
	}
	if !found(out, v) {
		t.Errorf("a value under %d layers is not found", personal.Depth)
	}
	if found([]byte(base64.StdEncoding.EncodeToString(out)), v) {
		t.Errorf("a value under %d layers is found: the bound is not the one stated", personal.Depth+1)
	}
}

// T-2086: the canonical needle of each kind, however the value is spaced or cased.
func TestCanonicalForms(t *testing.T) {
	t.Parallel()
	set := personal.For("t", "canonical")
	for _, v := range set.Values() {
		if !found([]byte("x "+strings.ToUpper(v.Text)+" y"), v) {
			t.Errorf("%s in upper case is not found", v.Kind)
		}
	}
	for _, kind := range []personal.Kind{personal.Phone, personal.IBAN, personal.Card, personal.TaxCode, personal.VAT} {
		v := set.Value(kind)
		bare := strings.Map(func(r rune) rune {
			if r == ' ' || r == '+' {
				return -1
			}
			return r
		}, v.Text)
		dashed := strings.ReplaceAll(v.Text, " ", "-")
		for _, form := range []string{bare, dashed} {
			if !found([]byte(form), v) {
				t.Errorf("%s written otherwise is not found", kind)
			}
		}
	}
	name := set.Value(personal.Name)
	for _, word := range strings.Fields(name.Text) {
		if !found([]byte("about "+word+" only"), name) {
			t.Error("a word of a name alone is not found")
		}
	}
}

// T-2086: a missing control fails, a missing leak fails, and a planted value that is found fails.
func TestCanaryNeedsControlAndLeak(t *testing.T) {
	t.Parallel()
	planted := personal.For("t", "ledger").Value(personal.Name)
	leak := personal.For("t", "ledger-leak").Value(personal.Email)
	row := personal.OutLogs
	full := func(change string) []string {
		c := personal.NewCanary()
		c.Plant(planted)
		out := "request_id=r-1234 " + leak.Text
		switch change {
		case "no control":
			out = leak.Text
		case "no leak":
			out = "request_id=r-1234"
		case "planted":
			out += " " + base64.StdEncoding.EncodeToString([]byte(planted.Text))
		}
		if change != "not collected" {
			c.Collect(row, "log", []byte(out))
		}
		if change != "control not given" {
			c.Control(row, "r-1234")
		}
		if change != "leak not given" {
			c.Leak(row, leak)
		}
		return c.Verify(row)
	}
	if p := full(""); len(p) != 0 {
		t.Fatalf("a whole row fails: %v", p)
	}
	for _, change := range []string{"no control", "no leak", "planted", "not collected", "control not given", "leak not given"} {
		if len(full(change)) == 0 {
			t.Errorf("%s: the row passes", change)
		}
	}
	// A leak written into the collected bytes by the test counts, in the encoding of the output.
	c := personal.NewCanary()
	c.Collect(row, "log", []byte("r-1234\n"))
	c.Control(row, "r-1234")
	c.WriteLeak(row, leak, jsonOf(leak.Text))
	if p := c.Verify(row); len(p) != 0 {
		t.Errorf("a written leak: %v", p)
	}
	// Verify names every row asked for.
	if p := c.Verify(row, personal.OutColumns); len(p) == 0 {
		t.Error("a row with nothing passes")
	}
}

// T-2086: a large output is searched in pieces, and nothing is lost where two of them meet.
func TestLargeOutput(t *testing.T) {
	t.Parallel()
	v := personal.For("t", "large").Value(personal.Address)
	encoded := base64.StdEncoding.EncodeToString([]byte(v.Text))
	line := strings.Repeat("-", 99) + "\n"
	lines := strings.Repeat(line, personal.Piece/len(line))
	// A compressed stream that crosses the end of a piece, and a value on the line that ends one.
	noise := make([]byte, personal.Piece)
	_, _ = rand.Read(noise) // does not compress, so that the stream is as long as two pieces
	for name, out := range map[string]string{
		"at the end of a piece": lines[:personal.Piece-len(encoded)/2] + encoded + "\n" + lines,
		"one long line":         strings.Repeat("-", personal.Piece-len(v.Text)/2) + v.Text + strings.Repeat("-", 100),
		"a compressed stream":   lines + string(gz(append(noise, lines[:1<<17]+v.Text+lines[:1<<17]...))),
	} {
		if !found([]byte(out), v) {
			t.Errorf("%s: the value is not found", name)
		}
	}
}

// T-2086: a value that may be in the outputs a row names is a defect in every other, and a harness that scans as the
// outputs come does not report it.
func TestRestrictedValue(t *testing.T) {
	t.Parallel()
	name := personal.Value{Kind: "scope name", Text: "s-" + strings.ToLower(personal.For("t", "restricted").Literal)}
	leak := personal.For("t", "restricted-leak").Value(personal.Email)
	c := personal.NewCanary()
	c.Restrict(name, personal.OutColumns)
	for _, row := range []personal.Output{personal.OutColumns, personal.OutLogs} {
		c.Collect(row, "bytes", []byte("r-10 "+name.Text+" "+leak.Text))
		c.Control(row, "r-10")
		c.Leak(row, leak)
	}
	if p := c.Verify(personal.OutColumns); len(p) != 0 {
		t.Errorf("in its own row: %v", p)
	}
	if p := c.Verify(personal.OutLogs); len(p) != 1 {
		t.Errorf("in another row: %v", p)
	}
	if found := c.Find([]byte(name.Text)); len(found) != 0 {
		t.Errorf("a harness reports %v", found)
	}
}

// T-2086: what the product makes of a value is that value: a telephone number without its prefix, and the key of an
// address, by which the product compares it.
func TestKeysOfTheProduct(t *testing.T) {
	t.Parallel()
	set := personal.For("t", "keys")
	phone, address := set.Value(personal.Phone), set.Value(personal.Address)
	for _, c := range []struct {
		kind  canon.Kind
		value personal.Value
	}{{canon.Phone, phone}, {canon.Address, address}} {
		key := canon.Key(c.kind, canon.Normalized, c.value.Text)
		if len(personal.Search([]byte("key="+key), []personal.Value{c.value})) == 0 {
			t.Errorf("the key of the %s is not found", c.value.Kind)
		}
	}
}

// T-2086: a control or a leak that every output holds, being empty or too short, proves nothing and is reported.
func TestControlAndLeakTooShort(t *testing.T) {
	t.Parallel()
	leak := personal.For("t", "short").Value(personal.Email)
	for name, add := range map[string]func(c *personal.Canary){
		"an empty control": func(c *personal.Canary) { c.Control(personal.OutLogs, ""); c.Leak(personal.OutLogs, leak) },
		"a short control":  func(c *personal.Canary) { c.Control(personal.OutLogs, "r-1"); c.Leak(personal.OutLogs, leak) },
		"an empty leak": func(c *personal.Canary) {
			c.Control(personal.OutLogs, "request")
			c.Leak(personal.OutLogs, personal.Value{Kind: personal.Name})
		},
		"a leak of separators alone": func(c *personal.Canary) {
			c.Control(personal.OutLogs, "request")
			c.Leak(personal.OutLogs, personal.Value{Kind: personal.Phone, Text: "+ - ( )"})
		},
	} {
		c := personal.NewCanary()
		c.Collect(personal.OutLogs, "bytes", []byte("request r-1 "+leak.Text))
		add(c)
		if p := c.Verify(personal.OutLogs); len(p) != 1 || !strings.Contains(p[0], "too short") {
			t.Errorf("%s: %v", name, p)
		}
	}
}

// A number that is no character is left as it is written, and what follows it is still read.
func TestEscapesOutOfRange(t *testing.T) {
	for in, want := range map[string]string{
		`\UFFFFFFFF\u0041`: `\UFFFFFFFFA`,
		`\U00110000x`:      `\U00110000x`,
		`\U0010FFFF`:       "\U0010FFFF",
	} {
		if got := string(unbackslash([]byte(in))); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}
