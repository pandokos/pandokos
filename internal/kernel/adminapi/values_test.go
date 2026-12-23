package adminapi

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

// Bodies shaped as the generator writes them: one marked x-pandokos-values, and the same one without the mark.
type valuesName struct {
	Given  string `json:"given,omitempty"`
	Family string `json:"family,omitempty"`
}

type valuesPerson struct {
	ID    string       `json:"id"`
	Names []valuesName `json:"names,omitempty"`
}

type plainBody struct {
	Scope  string                 `json:"scope"`
	People []valuesPerson         `json:"people,omitempty"`
	Main   *valuesPerson          `json:"main,omitempty"`
	Change Optional[valuesPerson] `json:"change,omitzero"`
	Labels map[string]string      `json:"labels,omitempty"`
}

// markedBody has the members of plainBody and the marker.
type markedBody plainBody

func (*markedBody) carriesValues() {}

func decodeString(body string, dst any) *RequestError {
	r, _ := http.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	err := decodeBody(r, 1<<16, true, nil, nil, dst)
	var re *RequestError
	if err != nil && !errors.As(err, &re) {
		panic("not a RequestError")
	}
	return re
}

// TestUnknownMemberOfABodyWithValues is the router's half of T-1926.
func TestUnknownMemberOfABodyWithValues(t *testing.T) {
	t.Parallel()
	const canary = "Synthetic Person"
	for _, tc := range []struct{ name, body, path string }{
		{"at the top", `{"scope":"s","Synthetic Person":1}`, "body"},
		{"in an array", `{"people":[{"id":"a","Synthetic Person":1}]}`, "people[0]"},
		{"in the second item", `{"people":[{"id":"a","names":[{}]},{"id":"b","names":[{"given":"x"},{"Synthetic Person":1}]}]}`, "people[1].names[1]"},
		{"in an object", `{"main":{"id":"a","Synthetic Person":1}}`, "main"},
		{"in an optional object", `{"change":{"id":"a","names":[{"Synthetic Person":{"deep":[1e400]}}]}}`, "change.names[0]"},
		{"after members of every kind", `{"labels":{"Synthetic Person":"v"},"people":null,"scope":"s","Synthetic Person":1}`, "body"},
		{"a name in another case is a member", `{"PEOPLE":[{"ID":"a","Synthetic Person":1}]}`, "people[0]"},
		{"the first of two", `{"people":[{"Synthetic Person":1}],"Synthetic Person":2}`, "people[0]"},
	} {
		re := decodeString(tc.body, &markedBody{})
		if re == nil || re.Code != ProblemCodeInvalidRequest || len(re.Fields) != 1 {
			t.Errorf("%s: %v", tc.name, re)
			continue
		}
		f := re.Fields[0]
		if f.Field != tc.path || f.Message != "has a member that is not part of this body" {
			t.Errorf("%s: field %q, message %q", tc.name, f.Field, f.Message)
		}
		if strings.Contains(f.Field+f.Message, canary) {
			t.Errorf("%s: the name of the member is repeated", tc.name)
		}
		// Every other body answers as before: the member is named.
		re = decodeString(tc.body, &plainBody{})
		if re == nil || len(re.Fields) != 1 || re.Fields[0].Field != canary || re.Fields[0].Message != "is not a member of this body" {
			t.Errorf("%s, a body without the mark: %v", tc.name, re)
		}
	}
	if re := decodeString(`{"scope":"s","people":[{"id":"a"}],"labels":{"any":"v"}}`, &markedBody{}); re != nil {
		t.Errorf("a good body is refused: %v", re.Fields)
	}
}
