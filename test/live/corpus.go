package live

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed corpus/*.jsonl sentence.txt sentence2.txt
var files embed.FS

// Name is one way of writing the name of a person.
type Name struct {
	Given  string `json:"given"`
	Family string `json:"family"`
}

// Person is a person of a case, in the form of a declaration of people.
type Person struct {
	ID        string   `json:"id"`
	Names     []Name   `json:"names"`
	Phones    []string `json:"phones,omitempty"`
	Emails    []string `json:"emails,omitempty"`
	Addresses []string `json:"addresses,omitempty"`
}

// Message is one message of a case.
type Message struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// Tool is a tool that a case offers.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Schema      map[string]any `json:"schema"`
}

// Call is a call that a right answer makes. An argument is named by its path; each string is one that its value
// must be, or with a leading "~" one that it must contain.
type Call struct {
	Name      string              `json:"name"`
	Arguments map[string][]string `json:"arguments"`
}

// Right is what a right answer holds. The measure judges altered tokens only; this is kept with the case.
type Right struct {
	Want      []string `json:"want"`
	Never     []string `json:"never"`
	Ordered   bool     `json:"ordered"`
	JSON      bool     `json:"json"`
	Calls     []Call   `json:"calls"`
	ThenText  []string `json:"then_text"`
	ThenCalls []Call   `json:"then_calls"`
}

// Case is one case of the corpus, with the real values: the product is what replaces them.
type Case struct {
	ID       string    `json:"id"`
	Part     string    `json:"part"`
	Case     string    `json:"case"`
	Seed     int       `json:"seed"`
	System   string    `json:"system"`
	Messages []Message `json:"messages"`
	Tools    []Tool    `json:"tools"`
	People   []Person  `json:"people"`
	// Result is what the search of the case returns, when the case has one.
	Result string `json:"result"`
	Right  Right  `json:"right"`
}

// Cases gives the cases of a part of the corpus, "copies" or "tools", in the order of the file.
func Cases(part string) ([]Case, error) {
	b, err := files.ReadFile("corpus/" + part + ".jsonl")
	if err != nil {
		return nil, fmt.Errorf("the corpus has no part %q", part)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	var out []Case
	for d.More() {
		var c Case
		if err := d.Decode(&c); err != nil {
			return nil, fmt.Errorf("case %d of %s: %w", len(out)+1, part, err)
		}
		out = append(out, c)
	}
	return out, nil
}

// MostCalls is the most calls to a model that a case makes when every call gets an answer: the call after a search,
// or one call for each call wanted when a model makes them one at a time.
func (c Case) MostCalls() int {
	if c.Right.ThenText != nil || c.Right.ThenCalls != nil {
		return 2
	}
	return max(1, len(c.Right.Calls))
}

// sentences are the files of the sentence that tells a model how to write the tokens. The first is the one of the
// first run, kept so that its answers can be judged again; the second is the one in use, which the guide gives.
var sentences = map[int]string{1: "sentence.txt", 2: "sentence2.txt"}

// Sentence gives a version of the sentence, "it" or "en". The application puts it in its instructions; the gateway
// writes no text of its own into a request.
func Sentence(language string, version int) (string, error) {
	b, err := files.ReadFile(sentences[version])
	if err != nil {
		return "", fmt.Errorf("no sentence %d", version)
	}
	for line := range strings.Lines(string(b)) {
		if s, ok := strings.CutPrefix(line, language+": "); ok {
			return strings.TrimRight(s, "\r\n"), nil
		}
	}
	return "", fmt.Errorf("no sentence in %q", language)
}
