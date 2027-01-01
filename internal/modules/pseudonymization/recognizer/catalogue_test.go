package recognizer_test

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// TestPinnedDigest is T-2748: another digest than the pinned one gives digest_mismatch and no result.
func TestPinnedDigest(t *testing.T) {
	ctx := context.Background()
	pin := func(o *recognizer.Options) { o.ModelDigest = digestA }
	f := newRecognizer2(t)
	f.set(func(r *recognizer2) { r.info, r.answer = catalogueOf("2.0", digestB), replyOf(digestB, found()) })
	c, logs, seen := client(t, f.URL, pin)
	got, err := c.Ask(ctx, question(nil, "ok"))
	if !errors.Is(err, recognizer.ErrModel) || recognizer.Outcome(err) != "digest_mismatch" || got.Results != nil {
		t.Errorf("Ask: %v with %+v", err, got.Results)
	}
	if o := seen.all(); len(o) != 1 || o[0] != "digest_mismatch" {
		t.Errorf("observed %v", o)
	}
	if _, err := c.ReadCatalogue(ctx); !errors.Is(err, recognizer.ErrModel) || recognizer.Outcome(err) != "digest_mismatch" {
		t.Errorf("ReadCatalogue: %v", err)
	}
	if _, ok := c.Catalogue(); ok || c.Digest() != "" {
		t.Error("something of a recognizer that is not the pinned one is held")
	}
	if len(logs.Find(t, "recognizer changed")) != 0 {
		t.Error("a refused recognizer is reported as a change")
	}
	f.set(func(r *recognizer2) { r.info, r.answer = catalogueOf("2.0", digestA), replyOf(digestA, found()) })
	if _, err := c.ReadCatalogue(ctx); err != nil {
		t.Errorf("the pinned one: %v", err)
	}
	if _, err := c.Ask(ctx, question(nil, "ok")); err != nil {
		t.Errorf("the pinned one: %v", err)
	}
}

// TestChangedDigest is T-2748: without a pin a new digest is kept, the catalogue is read again and the change is
// written once.
func TestChangedDigest(t *testing.T) {
	ctx := context.Background()
	f := newRecognizer2(t)
	c, logs, _ := client(t, f.URL)
	ask := func() {
		t.Helper()
		got, err := c.Ask(ctx, question(nil, "ok"))
		if err != nil || len(got.Results) != 1 {
			t.Fatalf("Ask: %v", err)
		}
	}
	ask()
	if info, _ := f.counts(); info != 0 {
		t.Fatalf("%d catalogues read by a question before the first one was read", info)
	}
	if _, err := c.ReadCatalogue(ctx); err != nil {
		t.Fatal(err)
	}
	ask()
	if info, _ := f.counts(); info != 1 || c.Digest() != digestA || len(logs.Find(t, "recognizer changed")) != 0 {
		t.Fatalf("%d catalogues, digest %s, before any change", info, c.Digest())
	}

	// The catalogue cannot be read: the last one stays, and the next question tries again.
	f.set(func(r *recognizer2) {
		r.answer, r.infoStatus, r.info = replyOf(digestB, found()), 503, errorBody("not_ready")
	})
	ask()
	if got, ok := c.Catalogue(); !ok || got.Digest != digestA || c.Digest() != digestB {
		t.Errorf("held %v %s, digest %s", ok, got.Digest, c.Digest())
	}
	f.set(func(r *recognizer2) { r.infoStatus, r.info = 200, catalogueOf("2.0", digestB) })
	ask()
	ask()
	ask()
	if got, ok := c.Catalogue(); !ok || got.Digest != digestB {
		t.Errorf("held %v %s", ok, got.Digest)
	}
	if info, _ := f.counts(); info != 3 {
		t.Errorf("%d catalogues read, want 3", info)
	}
	lines := logs.Find(t, "recognizer changed")
	if len(lines) != 1 || lines[0]["level"] != "WARN" || lines[0]["previous_digest"] != digestA || lines[0]["digest"] != digestB {
		t.Errorf("the lines: %v", lines)
	}
}

// TestCatalogue is T-2749: every member of /v2/info is read; it is held after a probe that failed, and there is
// none before the first.
func TestCatalogue(t *testing.T) {
	ctx := context.Background()
	f := newRecognizer2(t)
	f.set(func(r *recognizer2) { r.info = catalogueOf("2.7", digestA) })
	c, _, _ := client(t, f.URL)
	if _, ok := c.Catalogue(); ok {
		t.Fatal("a catalogue before the first was read")
	}
	got, err := c.ReadCatalogue(ctx)
	if err != nil {
		t.Fatalf("ReadCatalogue: %v", err)
	}
	want := recognizer.Catalogue{
		Contract: "2.7", Engine: recognizer.Engine{Name: "pandokos-recognizer", Version: "9.9.9"}, Digest: digestA,
		Model:     recognizer.Model{Name: modelName, Digest: digestB},
		Languages: map[string]recognizer.Language{"it": {Roles: true, Similar: true}, "nl": {}},
		Countries: []string{"DE", "IT"},
		Kinds: map[string]recognizer.KindInfo{
			"person":       {Level: "measured", Measured: []recognizer.Pair{{Language: "de", Country: "DE"}, {Language: "it", Country: "IT"}}},
			"vat":          {Level: "measured", Measured: []recognizer.Pair{{Language: "it", Country: "IT"}}, Countries: []string{"DE", "IT"}},
			"organization": {Level: "declared"},
		},
		Limits: recognizer.CatalogueLimits{MaxBodyBytes: 1048576, MaxTexts: 256, MaxTextChars: 20000,
			MaxTotalChars: 20000, MaxCandidates: 4096},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
	held := func(when string) {
		t.Helper()
		if got, ok := c.Catalogue(); !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: held %v %+v", when, ok, got)
		}
	}
	held("after it was read")

	good := catalogueOf("2.0", digestA)
	with := func(old, new string) string {
		t.Helper()
		if !strings.Contains(good, old) {
			t.Fatalf("no %s in the good catalogue", old)
		}
		return strings.Replace(good, old, new, 1)
	}
	for name, c2 := range map[string]struct {
		status  int
		body    string
		outcome string
	}{
		"a recognizer of version 1": {404, errorBody("not_found"), "contract_mismatch"},
		"contract 1.0":              {200, infoOf("1.0", digestA), "contract_mismatch"},
		"contract 3.0":              {200, catalogueOf("3.0", digestA), "contract_mismatch"},
		"no contract":               {200, `{}`, "contract_mismatch"},
		"not ready":                 {503, errorBody("not_ready"), "unavailable"},
		"not JSON":                  {200, "<html>", "invalid_response"},
		"a digest of another form":  {200, with(digestA, "sha256:1"), "invalid_response"},
		"a model name":              {200, with(modelName, "a sentence of words"), "invalid_response"},
		"no languages":              {200, with(`"languages"`, `"other"`), "invalid_response"},
		"a language":                {200, with(`"nl":`, `"a sentence":`), "invalid_response"},
		"no countries":              {200, with(`"countries":["DE","IT"],"kinds"`, `"kinds"`), "invalid_response"},
		"a country":                 {200, with(`"countries":["DE","IT"],"kinds"`, `"countries":["Germany"],"kinds"`), "invalid_response"},
		"no kinds":                  {200, with(`"kinds"`, `"other"`), "invalid_response"},
		"a kind":                    {200, with(`"organization"`, `"Another Kind"`), "invalid_response"},
		"a level":                   {200, with(`"declared"`, `"perhaps"`), "invalid_response"},
		"a pair":                    {200, with(`"de-DE"`, `"de"`), "invalid_response"},
		"a country of a kind":       {200, with(`"countries":["DE","IT"]}`, `"countries":["de"]}`), "invalid_response"},
		"a limit":                   {200, with(`"max_texts":256`, `"max_texts":0`), "invalid_response"},
		"no limit of candidates":    {200, with(`"max_candidates"`, `"other"`), "invalid_response"},
	} {
		f.set(func(r *recognizer2) { r.infoStatus, r.info = c2.status, c2.body })
		_, err := c.ReadCatalogue(ctx)
		if recognizer.Outcome(err) != c2.outcome {
			t.Errorf("%s: %v, want %s", name, err, c2.outcome)
		}
		held(name)
	}
	t.Run("none after a probe that was the first and failed", func(t *testing.T) {
		c, _, _ := client(t, answering(t, http.StatusNotFound, errorBody("not_found")).URL)
		if _, err := c.ReadCatalogue(ctx); !errors.Is(err, recognizer.ErrContract) {
			t.Errorf("%v, want ErrContract", err)
		}
		if _, ok := c.Catalogue(); ok {
			t.Error("a catalogue is held")
		}
	})
}
