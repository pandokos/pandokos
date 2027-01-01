//go:build recognizer2

// The five tests of failures of the trial of the contract.
package recognizer2_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// faulty starts the image with one part broken once it is loaded.
func faulty(t *testing.T, fault string) *container {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("testdata", "faulty.py"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// The user of the image reads it.
	if err := os.WriteFile(filepath.Join(dir, "faulty.py"), b, 0o444); err != nil {
		t.Fatal(err)
	}
	return start(t, startOptions{Env: []string{"FAULT=" + fault},
		Args:    []string{"-v", dir + ":/faulty:ro", "--entrypoint", python},
		Command: []string{"-I", "/faulty/faulty.py"}})
}

// TestT2728Failures are the failures of the trial: a fixed text, and nothing of a request in the log.
func TestT2728Failures(t *testing.T) {
	internal := errorOf{Code: "internal", Message: "the recognizer failed"}
	for _, fault := range []string{"model", "model-nan"} {
		t.Run("a model that fails is an error: "+fault, func(t *testing.T) {
			c := faulty(t, fault)
			if e := c.refused(t, 500, []string{"Sono Mario Rossi"}, []string{"person"}, italian()); e != internal {
				t.Errorf("%+v", e)
			}
			more := italian(fields{"candidates": [][]candidate{{{5, 10, "known"}}}})
			if e := c.refused(t, 500, []string{"Sono Mario"}, []string{"tax_code"}, more); e.Code != "internal" {
				t.Errorf("%+v", e)
			}
			// A request that needs only rules does not run it.
			text := "cf " + cf
			if got := shown(text, c.ask(t, []string{text}, []string{"tax_code"}, italian())[0]); !slices.Equal(got, []found{{cf, "tax_code"}}) {
				t.Errorf("%v", got)
			}
			log := c.log(t)
			if strings.Contains(log, "Rossi") || strings.Contains(log, "Fantozzini") || !strings.Contains(log, `"error": "`) {
				t.Errorf("the log:\n%s", log)
			}
		})
	}
	for _, fault := range []string{"engine", "warning"} {
		t.Run("an engine that fails is an error: "+fault, func(t *testing.T) {
			c := faulty(t, fault)
			if e := c.refused(t, 500, []string{"chiama 342 000 1234"}, []string{"phone"}, italian()); e.Code != "internal" {
				t.Errorf("%+v", e)
			}
			if log := c.log(t); strings.Contains(log, "Fantozzini") {
				t.Errorf("the log:\n%s", log)
			}
		})
	}
	t.Run("the log holds no part of a request", func(t *testing.T) {
		c := start(t, startOptions{})
		c.ask(t, []string{"Ermete Zacconi " + cf + " IT60X054281110100000012345Z"}, c.info(t).kindsOf("IT"), italian())
		c.refused(t, 400, []string{"ok"}, []string{"zacconi"}, nil)
		log := c.log(t)
		low := strings.ToLower(log)
		if strings.Contains(low, "zacconi") || strings.Contains(low, strings.ToLower(cf)) || strings.Contains(low, "it60") {
			t.Errorf("the log:\n%s", log)
		}
		// The library of the model may write what it makes of the machine while it loads, before the first line of the
		// server; it has no setting for it. From that line on, every line is JSON.
		lines := strings.Split(strings.TrimSpace(log), "\n")
		for len(lines) > 1 && strings.Contains(lines[0], "onnxruntime") && !json.Valid([]byte(lines[0])) {
			lines = lines[1:]
		}
		for _, line := range lines {
			if !json.Valid([]byte(line)) {
				t.Errorf("a line that is not JSON: %s", line)
			}
		}
	})
}
