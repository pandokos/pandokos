package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
)

// The JSON report of organization-move writes every control character as a JSON escape, and the value that a program reads is
// the same.
func TestOrganizationMoveJSONEscapesControlCharacters(t *testing.T) {
	const text = "a\x1b[2J\u009b31m\x7f <b>"
	var out, errs bytes.Buffer
	if code := printMoveReport("verify", &move.VerifyReport{Differences: []string{text}}, t.TempDir(), "json", &out, &errs); code != moveFailed || errs.Len() != 0 {
		t.Fatalf("exit %d, standard error %q", code, errs.String())
	}
	const want = "{\n  \"differences\": [\n    \"a\\u001b[2J\\u009b31m\\u007f \\u003cb\\u003e\"\n  ],\n  \"tables\": null\n}\n"
	if out.String() != want {
		t.Errorf("the report is\n%q, want\n%q", out.String(), want)
	}
	var got move.VerifyReport
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || len(got.Differences) != 1 || got.Differences[0] != text {
		t.Errorf("a program reads %q (%v), want %q", got.Differences, err, text)
	}
}
