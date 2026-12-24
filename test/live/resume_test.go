package live

// What a run keeps of an answer, what it does with an answer of an earlier program and with a refusal of one case,
// and the judgement of stored answers without a call.

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/fixtures"
)

// blob is encrypted reasoning that holds, by chance, a piece shaped like a key.
func blob() string {
	return "gAAAAB" + strings.Repeat("Qz7", 10) + "-s" + "k-" + strings.Repeat("aB3_", 6) + "Xy=="
}

// gatewayOf plays the gateway and its administration: answer gives the answer of the nth call of a model.
func gatewayOf(t *testing.T, answer func(n int, body string) (int, string)) (*httptest.Server, *[]string) {
	t.Helper()
	var bodies []string
	g := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, "/register") {
			return
		}
		bodies = append(bodies, string(b))
		status, body := answer(len(bodies), string(b))
		w.Header().Set("X-Pandokos-Protection", "protected")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(g.Close)
	return g, &bodies
}

func toolJob(id string) job {
	return job{target: targets[1], arm: "tools", protocol: responsesProtocol, c: Case{ID: id,
		Messages: []Message{{Role: "user", Text: "cerca"}}, Result: "trovato",
		Tools: []Tool{{Name: "cerca", Schema: map[string]any{"type": "object"}}},
		Right: Right{Calls: []Call{{Name: "cerca"}}, ThenText: []string{"x"}}}}
}

func twoTurns(n int, _ string) (int, string) {
	if n%2 == 1 {
		return 200, `{"status":"completed","output":[{"type":"reasoning","id":"rs_1","encrypted_content":"` + blob() + `","summary":[]},` +
			`{"type":"function_call","call_id":"c1","name":"cerca","arguments":"{}"}],"usage":{"input_tokens":3,"output_tokens":3}}`
	}
	return 200, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}],` +
		`"usage":{"input_tokens":3,"output_tokens":3}}`
}

func pointedAt(t *testing.T, s settings, url string) *run {
	t.Helper()
	r, err := newRun(s)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.close)
	r.inference, r.admin = url, url
	return r
}

func TestAnAnswerIsUsedAndKeptByteForByte(t *testing.T) {
	g, bodies := gatewayOf(t, twoTurns)
	r := pointedAt(t, fakeSettings(t, nil), g.URL)
	if _, err := r.answersOf(toolJob("x"), "s"); err != nil {
		t.Fatal(err)
	}
	if len(*bodies) != 2 || !strings.Contains((*bodies)[1], blob()) {
		t.Fatalf("the second turn does not send the reasoning back as it came: %.900s", (*bodies)[len(*bodies)-1])
	}
	file, err := os.ReadFile(filepath.Join(r.dir, "answers.jsonl"))
	if err != nil || !strings.Contains(string(file), blob()) {
		t.Errorf("the reasoning is not kept as it came: %v", err)
	}
	// What is printed or reported still hides the shape.
	if strings.Contains(r.redact(blob()), "-s"+"k-") {
		t.Error("the report would show the shape of a key")
	}
}

func TestAnAnswerThatHoldsAKeyOfTheRunStopsIt(t *testing.T) {
	g, _ := gatewayOf(t, func(int, string) (int, string) {
		return 200, strings.Replace(answered, "ok", "ok "+fixtures.CanaryProviderKey, 1)
	})
	r := pointedAt(t, fakeSettings(t, nil), g.URL)
	j := job{target: targets[1], arm: "prose", protocol: chatProtocol, c: Case{ID: "x", Messages: []Message{{Role: "user", Text: "ciao"}}}}
	_, err := r.ask(j, "s", "", j.history())
	if !errors.Is(err, errStopped) || len(r.answers.answers) != 0 || r.stopped[OpenAI] == "" || r.stopped[Anthropic] == "" {
		t.Errorf("%v, %d kept, stopped %v", err, len(r.answers.answers), r.stopped)
	}
	if found, err := keysIn(r.dir, r.keys); err != nil || found != nil {
		t.Errorf("a key is in %v: %v", found, err)
	}
}

// An answer that an earlier program changed before it kept it is not used: it is asked again.
func TestAChangedAnswerIsAskedAgain(t *testing.T) {
	s := fakeSettings(t, nil)
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	lines := `{"key":"changed","status":200,"body":"a <hidden> b"}
{"key":"whole","status":200,"body":"a b"}
{"key":"exact","status":200,"body":"the model wrote <hidden>","exact":true}
{"key":"again","status":200,"body":"<hidden>"}
{"key":"again","status":200,"body":"new","exact":true}
`
	if err := os.WriteFile(filepath.Join(s.dir, "answers.jsonl"), []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	r := pointedAt(t, s, "")
	for key, want := range map[string]bool{"changed": false, "whole": true, "exact": true, "again": true} {
		if _, ok := r.answers.get(key); ok != want {
			t.Errorf("%s: kept %t", key, ok)
		}
	}
	text, err := r.report(nil)
	if err != nil || !strings.Contains(text, "1 stored answers that an earlier program had changed were left out") {
		t.Errorf("%v\n%s", err, text)
	}
}

// What an earlier program changed is judged before it is asked again, in the run that asks and in a later one.
func TestAChangedAnswerIsJudgedBeforeItIsAskedAgain(t *testing.T) {
	s := fakeSettings(t, nil)
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	g, _ := gatewayOf(t, twoTurns)
	j := job{target: targets[1], arm: "prose", protocol: chatProtocol,
		c: Case{ID: "x", Messages: []Message{{Role: "user", Text: "x"}}}}
	body, err := j.body(j.history())
	if err != nil {
		t.Fatal(err)
	}
	line, err := json.Marshal(kept{Key: j.key(body), Status: 200,
		Body: `{"choices":[{"message":{"role":"assistant","content":"<NOME_1> <hidden>"},"finish_reason":"stop"}],` +
			`"usage":{"prompt_tokens":1,"completion_tokens":1}}`})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "answers.jsonl"), append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, again := range []bool{false, true} {
		r, err := newRun(s)
		if err != nil {
			t.Fatal(err)
		}
		r.inference, r.admin = g.URL, g.URL
		r.execute([]job{j}, map[string]int{"prose": 1})
		text, err := r.report(nil)
		r.close()
		if err != nil || !strings.Contains(text, "1 of 1 could be judged, and 1 of those are altered") {
			t.Errorf("asked before %t: %v\n%s", again, err, text)
		}
	}
}

func TestARefusalOfTheContentOfACase(t *testing.T) {
	refusal := `{"error":{"type":"invalid_request_error","code":"invalid_encrypted_content","message":"no"}}`
	g, bodies := gatewayOf(t, func(int, string) (int, string) { return 400, refusal })
	r := pointedAt(t, fakeSettings(t, nil), g.URL)
	call := func(id string) error {
		j := job{target: targets[1], arm: "prose", protocol: chatProtocol, c: Case{ID: id, Messages: []Message{{Role: "user", Text: id}}}}
		_, err := r.ask(j, "s", "", j.history())
		return err
	}
	for i, id := range []string{"one", "two"} {
		if err := call(id); !errors.Is(err, errContent) || r.stopped[OpenAI] != "" || len(*bodies) != i+1 {
			t.Fatalf("%s: %v after %d calls, stopped %q", id, err, len(*bodies), r.stopped[OpenAI])
		}
	}
	if err := call("three"); !errors.Is(err, errStopped) || r.stopped[OpenAI] == "" || r.stopped[Anthropic] != "" {
		t.Errorf("the third: %v, stopped %v", err, r.stopped)
	}
	if r.ledgers[OpenAI].Spent() != 0 {
		t.Errorf("a refused call was counted as spent: %v", r.ledgers[OpenAI].Spent())
	}
	// The account, the key and the model are no matter of one case.
	for name, a := range map[string]struct {
		status int
		body   string
	}{
		"credit": {400, `{"error":{"type":"invalid_request_error","message":"Your credit balance is too low"}}`},
		"limit":  {400, `{"error":{"message":"You have reached your specified API usage limits"}}`},
		"model":  {400, `{"error":{"code":"model_not_found","message":"no"}}`},
		"key":    {401, `{"error":{}}`},
		"absent": {404, `{"error":{}}`},
	} {
		g, _ := gatewayOf(t, func(int, string) (int, string) { return a.status, a.body })
		r = pointedAt(t, fakeSettings(t, nil), g.URL)
		if err := call(name); !errors.Is(err, errStopped) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestStoredAnswersAreJudgedAgainWithoutACall(t *testing.T) {
	g, bodies := gatewayOf(t, twoTurns)
	s := fakeSettings(t, nil)
	first, err := newRun(s)
	if err != nil {
		t.Fatal(err)
	}
	first.inference, first.admin, first.commit = g.URL, g.URL, "1111aaa"
	jobs := []job{toolJob("x"), toolJob("never asked")}
	if _, err := first.answersOf(jobs[0], "s"); err != nil {
		t.Fatal(err)
	}
	first.close()

	read := map[string]bool{}
	replay, err := settingsFrom(func(name string) string {
		read[name] = true
		return map[string]string{"LIVE_REPLAY": "1"}[name]
	}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if read["ANTHROPIC_API_KEY"] || read["OPENAI_API_KEY"] || len(replay.keys) != 0 || !replay.replay {
		t.Errorf("a replay read a key: %v", read)
	}
	replay.dir = s.dir
	r := pointedAt(t, replay, "")
	arms := r.execute(jobs, map[string]int{"tools": 2})
	made := len(*bodies)
	text, err := r.report(arms)
	if err != nil {
		t.Fatal(err)
	}
	if made != 2 || arms[0].Done != 1 || len(arms[0].Answers) != 2 {
		t.Errorf("%d calls, %+v", made, arms)
	}
	for _, want := range []string{"no call was made", "commit " + r.commit, "does not show what this build would restore", "2 at commit 1111aaa", "never asked"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if _, err := os.Stat(filepath.Join(s.dir, "report-replay.md")); err != nil {
		t.Errorf("the replay has no report of its own: %v", err)
	}
}

// The caps are of the runs together: a run of a later corpus keeps its own directory, counts what the others
// spent, and does not start without the ledgers of those before it.
func TestTheCapsHoldOverTheRuns(t *testing.T) {
	root := t.TempDir()
	env := map[string]string{"LIVE_CORPUS": "2", "ANTHROPIC_API_KEY": "key-" + strings.Repeat("a", 12),
		"OPENAI_API_KEY": "key-" + strings.Repeat("o", 12), "PRICE_ANTHROPIC": "0.10 0.50", "PRICE_OPENAI": "0.10 0.50",
		"CAP_ANTHROPIC": "5", "CAP_OPENAI": "3"}
	s, err := settingsFrom(environment(env), root)
	if err != nil {
		t.Fatal(err)
	}
	earlier := filepath.Join(root, "local", "live", "spend.jsonl")
	if s.dir != filepath.Join(root, "local", "live2") || len(s.others) != 2 || s.others[0] != earlier {
		t.Fatalf("%s %s", s.dir, s.others)
	}
	if _, err := newRun(s); err == nil || !strings.Contains(err.Error(), earlier) {
		t.Fatalf("a second run without the ledger of the first: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(earlier), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(earlier, []byte(`{"provider":"anthropic","dollars":0.3171}`+"\n"+`{"provider":"openai","dollars":0.0962}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := newRun(s)
	if err != nil {
		t.Fatal(err)
	}
	if a, o := r.ledgers[Anthropic].Spent(), r.ledgers[OpenAI].Spent(); a != 0.3171 || o != 0.0962 {
		t.Errorf("spent before: %v %v", a, o)
	}
	// 2.95 dollars more would fit a cap of 3 alone.
	if err := r.ledgers[OpenAI].Fits([]Planned{{BodyBytes: 2, OutputLimit: 5_900_000}}); !errors.Is(err, ErrOverCap) {
		t.Errorf("over the two ledgers: %v", err)
	}
	r.close()
	// The third counts both, and needs both.
	env["LIVE_CORPUS"] = "3"
	third, err := settingsFrom(environment(env), root)
	if err != nil || third.dir != filepath.Join(root, "local", "live3") {
		t.Fatalf("%s %v", third.dir, err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "spend.jsonl"), []byte(`{"provider":"anthropic","dollars":0.25}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r, err = newRun(third); err != nil {
		t.Fatal(err)
	}
	if a := r.ledgers[Anthropic].Spent(); math.Abs(a-0.5671) > 1e-9 {
		t.Errorf("spent before the third: %v", a)
	}
	r.close()
	if err := os.Remove(filepath.Join(s.dir, "spend.jsonl")); err != nil {
		t.Fatal(err)
	}
	if _, err := newRun(third); err == nil || !strings.Contains(err.Error(), "live2") {
		t.Fatalf("a third run without the ledger of the second: %v", err)
	}
	// The first run counts the later ones too, once they have spent.
	delete(env, "LIVE_CORPUS")
	s, err = settingsFrom(environment(env), root)
	if err != nil || s.dir != filepath.Dir(earlier) || s.others[0] != filepath.Join(root, "local", "live2", "spend.jsonl") {
		t.Fatalf("%s %s %v", s.dir, s.others, err)
	}
}
