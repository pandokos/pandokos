package recognizer_test

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// TestContractAndModel is T-1878: another major version of the contract and another model than the pinned one are
// refused; a change of the model is reported once.
func TestContractAndModel(t *testing.T) {
	ctx := context.Background()

	t.Run("info", func(t *testing.T) {
		f := answering(t, http.StatusOK, infoOf("1.7", digestA))
		c, _, _ := client(t, f.URL, func(o *recognizer.Options) { o.ModelDigest = digestA })
		got, err := c.SpanInfo(ctx)
		if err != nil {
			t.Fatalf("Info: %v", err)
		}
		want := recognizer.SpanInfo{
			Contract: "1.7", Engine: recognizer.Engine{Name: "pandokos-recognizer", Version: "0.7.0"},
			Model: recognizer.Model{Name: modelName, Digest: digestA}, Languages: []string{"it"},
			Kinds:      []recognizer.Kind{recognizer.Person, recognizer.Address, recognizer.Other},
			Parameters: recognizer.Parameters{PartChars: 400, PartOverlap: 80, PartTokens: 512, Floor: 0.05},
			Limits:     recognizer.SpanLimits{MaxBodyBytes: 1048576, MaxTexts: 256, MaxTextChars: 20000, MaxTotalChars: 60000},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%+v, want %+v", got, want)
		}
		if r := f.received(); r.Method != http.MethodGet || r.Path != "/v1/info" {
			t.Errorf("%s %s", r.Method, r.Path)
		}
	})

	for _, version := range []string{"2.0", "0.9", "", "one"} {
		t.Run("contract "+version, func(t *testing.T) {
			c, _, _ := client(t, answering(t, http.StatusOK, infoOf(version, digestA)).URL)
			_, err := c.SpanInfo(ctx)
			if !errors.Is(err, recognizer.ErrContract) || recognizer.Outcome(err) != "contract_mismatch" {
				t.Errorf("%v, outcome %q, want ErrContract", err, recognizer.Outcome(err))
			}
		})
	}

	t.Run("the pinned digest, in Info and in Analyze", func(t *testing.T) {
		pin := func(o *recognizer.Options) { o.ModelDigest = digestA }
		c, _, _ := client(t, answering(t, http.StatusOK, infoOf("1.0", digestB)).URL, pin)
		if _, err := c.SpanInfo(ctx); !errors.Is(err, recognizer.ErrModel) || recognizer.Outcome(err) != "model_mismatch" {
			t.Errorf("Info: %v, want ErrModel", err)
		}
		c, _, seen := client(t, answering(t, http.StatusOK, answerOf(digestB, "")).URL, pin)
		got, err := c.Analyze(ctx, []string{"ok"})
		if !errors.Is(err, recognizer.ErrModel) || got.Results != nil {
			t.Errorf("Analyze: %v with %+v, want ErrModel and nothing", err, got.Results)
		}
		if o := seen.all(); len(o) != 1 || o[0] != "model_mismatch" {
			t.Errorf("observed %v", o)
		}
	})

	t.Run("a change of the digest is reported once", func(t *testing.T) {
		var changed atomic.Bool
		f := newFake(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			digest := digestA
			if changed.Load() {
				digest = digestB
			}
			reply(w, http.StatusOK, answerOf(digest, ""))
		})
		c, logs, _ := client(t, f.URL)
		call := func() {
			if _, err := c.Analyze(ctx, []string{"ok"}); err != nil {
				t.Fatalf("Analyze: %v", err)
			}
		}
		call()
		call()
		if n := len(logs.Find(t, "recognizer model changed")); n != 0 {
			t.Fatalf("%d lines before the model changed", n)
		}
		changed.Store(true)
		call()
		call()
		call()
		lines := logs.Find(t, "recognizer model changed")
		if len(lines) != 1 || lines[0]["level"] != "WARN" || lines[0]["model"] != modelName || lines[0]["model_digest"] != digestB {
			t.Errorf("the lines: %v", lines)
		}
	})
}
