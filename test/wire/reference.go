package wire

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
)

const wordExpr = `[A-Z]{2,16}_[1-9][0-9]{0,5}`

// tokenExpr is the shape of a token, written here apart from the product.
var tokenExpr = regexp.MustCompile(`< *(?:PERSONA?_[1-9][0-9]{0,5}:(` + wordExpr + `(?: ` + wordExpr + `){0,7})|(` +
	wordExpr + `)) *>`)

// Prose restores a whole text of prose: a token all of whose words have a value is replaced.
func Prose(text string, values map[string]string) string {
	return tokenExpr.ReplaceAllStringFunc(text, func(found string) string {
		m := tokenExpr.FindStringSubmatch(found)
		words := strings.Fields(m[1] + m[2])
		shown := make([]string, len(words))
		for i, w := range words {
			v, ok := values[w]
			if !ok {
				return found
			}
			shown[i] = v
		}
		return strings.Join(shown, " ")
	})
}

// IsDocument says whether a text is a JSON object or array.
func IsDocument(text string) bool {
	t := strings.TrimSpace(text)
	return t != "" && (t[0] == '{' || t[0] == '[') && json.Valid([]byte(t))
}

// Whole restores a whole text at once: a JSON document in its string values, anything else as prose.
func Whole(text string, values map[string]string) string {
	if !IsDocument(text) {
		return Prose(text, values)
	}
	return string(MapStrings([]byte(text), func(s string) string { return Prose(s, values) }))
}

// Quote writes s as a JSON string with the brackets as they are.
func Quote(s string) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

// Segments cuts a JSON text into what is outside its strings and its strings, as written: out has one element
// more than strs, and joined in turn they are the text again.
func Segments(body []byte) (out, strs []string) {
	from := 0
	for i := 0; i < len(body); i++ {
		if body[i] != '"' {
			continue
		}
		j := i + 1
		for j < len(body) && body[j] != '"' {
			if body[j] == '\\' {
				j++
			}
			j++
		}
		if j >= len(body) {
			break
		}
		out, strs = append(out, string(body[from:i])), append(strs, string(body[i:j+1]))
		from, i = j+1, j
	}
	return append(out, string(body[from:])), strs
}

// MapStrings rewrites the string values of a JSON text, keys excluded. A string that does not change keeps its
// bytes, and so does everything that is no string.
func MapStrings(body []byte, change func(string) string) []byte {
	out, strs := Segments(body)
	var b strings.Builder
	for i, raw := range strs {
		b.WriteString(out[i])
		var s string
		if !strings.HasPrefix(strings.TrimSpace(out[i+1]), ":") && json.Unmarshal([]byte(raw), &s) == nil {
			if to := change(s); to != s {
				raw = Quote(to)
			}
		}
		b.WriteString(raw)
	}
	b.WriteString(out[len(out)-1])
	return []byte(b.String())
}
