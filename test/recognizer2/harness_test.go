//go:build recognizer2

// Package recognizer2_test runs the built image of the recognizer that speaks contract version 2
// (PANDOKOS_TEST_RECOGNIZER2_IMAGE).
package recognizer2_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/recognizer2/score"
	"github.com/pandokos/pandokos/test/testutil"
)

const imageVar = "PANDOKOS_TEST_RECOGNIZER2_IMAGE"

// image is the image under test. With the build tag and without it the tests fail: they are never skipped.
func image(t *testing.T) string {
	t.Helper()
	v := os.Getenv(imageVar)
	if v == "" {
		t.Fatal(imageVar + " is not set: build the image with make recognizer2-image and run make test-recognizer2")
	}
	return v
}

// docker runs the docker command and returns what it wrote on both outputs.
func docker(t *testing.T, args ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	return string(out), err
}

func mustDocker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := docker(t, args...)
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func unique(t *testing.T, prefix string) string {
	t.Helper()
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return prefix + "-" + hex.EncodeToString(b)
}

// hardening are the flags the image runs with in every test: read-only, without capabilities, and 1,000 MB of memory
// with no swap.
var hardening = []string{"--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
	"--memory", "1000m", "--memory-swap", "1000m", "--user", "65532:65532"}

// container is a running recognizer.
type container struct {
	ID          string
	API, Health string // host:port of the listeners published on loopback; empty without a published port
}

type startOptions struct {
	Env     []string // NAME=value
	Args    []string // further flags of docker run
	NoPorts bool
	Command []string // arguments after the image
}

// start runs the image with the hardening flags and, with published ports, waits until it is ready.
func start(t *testing.T, o startOptions) *container {
	t.Helper()
	img := image(t)
	name := unique(t, "pdk-recognizer2")
	args := append([]string{"run", "-d", "--name", name}, hardening...)
	if !o.NoPorts {
		args = append(args, "-p", "127.0.0.1::8090", "-p", "127.0.0.1::8091")
	}
	for _, e := range o.Env {
		args = append(args, "-e", e)
	}
	args = append(append(append(args, o.Args...), img), o.Command...)
	t.Cleanup(func() { _, _ = docker(t, "rm", "-f", "-v", name) })
	mustDocker(t, args...)
	c := &container{ID: name}
	if o.NoPorts {
		return c
	}
	port := func(p string) string {
		out := strings.TrimSpace(mustDocker(t, "port", name, p))
		first, _, _ := strings.Cut(out, "\n")
		return first
	}
	c.API, c.Health = port("8090/tcp"), port("8091/tcp")
	testutil.Eventually(t, time.Minute, "the recognizer ready", func() bool {
		c.running(t)
		status, _, _, err := call(http.DefaultClient, http.MethodGet, "http://"+c.Health+"/readyz", nil, nil)
		return err == nil && status == http.StatusOK
	})
	return c
}

// running fails the test when the container has stopped.
func (c *container) running(t *testing.T) {
	t.Helper()
	if strings.TrimSpace(mustDocker(t, "inspect", "-f", "{{.State.Running}}", c.ID)) != "true" {
		t.Fatalf("the recognizer stopped:\n%s", c.log(t))
	}
}

func (c *container) log(t *testing.T) string {
	t.Helper()
	return mustDocker(t, "logs", c.ID)
}

// call sends one request; a Content-Type of application/json goes with a body unless the headers give another.
func call(client *http.Client, method, url string, body []byte, headers map[string]string) (int, http.Header, []byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, r)
	if err != nil {
		return 0, nil, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, out, err
}

// query is a request of POST /v2/analyze. The members left empty are not sent.
type query struct {
	Texts      []string      `json:"texts"`
	Kinds      []string      `json:"kinds"`
	Language   string        `json:"language,omitempty"`
	Country    string        `json:"country,omitempty"`
	Candidates [][]candidate `json:"candidates,omitempty"`
	TimeoutMS  int           `json:"timeout_ms,omitempty"`
}

type candidate struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Mark  string `json:"mark"`
}

type answer struct {
	Results []struct {
		Findings []score.Finding `json:"findings"`
		Verdicts []string        `json:"verdicts"`
	} `json:"results"`
}

func (q query) body(t *testing.T) []byte {
	t.Helper()
	if q.Texts == nil {
		q.Texts = []string{}
	}
	if q.Kinds == nil {
		q.Kinds = []string{}
	}
	b, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// analyze sends a request and expects 200 with one result for each text.
func (c *container) analyze(t *testing.T, q query) answer {
	t.Helper()
	status, _, body, err := call(http.DefaultClient, http.MethodPost, "http://"+c.API+"/v2/analyze", q.body(t), nil)
	if err != nil || status != http.StatusOK {
		// The body of an error of the contract holds nothing of a text.
		t.Fatalf("/v2/analyze: %d %v %.200s", status, err, body)
	}
	var a answer
	if err := json.Unmarshal(body, &a); err != nil {
		t.Fatalf("/v2/analyze: %v", err)
	}
	if len(a.Results) != len(q.Texts) {
		t.Fatalf("%d results for %d texts", len(a.Results), len(q.Texts))
	}
	return a
}

type limitsOf struct {
	MaxTexts      int `json:"max_texts"`
	MaxTextChars  int `json:"max_text_chars"`
	MaxTotalChars int `json:"max_total_chars"`
}

// limits are those of /v2/info.
func (c *container) limits(t *testing.T) limitsOf {
	t.Helper()
	status, _, body, err := call(http.DefaultClient, http.MethodGet, "http://"+c.API+"/v2/info", nil, nil)
	if err != nil || status != http.StatusOK {
		t.Fatalf("/v2/info: %d %v", status, err)
	}
	var info struct {
		Limits limitsOf `json:"limits"`
	}
	if err := json.Unmarshal(body, &info); err != nil || info.Limits.MaxTotalChars == 0 {
		t.Fatalf("/v2/info has no limits: %v", err)
	}
	return info.Limits
}

// findings asks for every text, in requests small enough to be answered in time, and returns the findings of each.
func (c *container) findings(t *testing.T, texts []string, kinds []string, language, country string) [][]score.Finding {
	t.Helper()
	const texts64, chars = 64, 8000
	out := make([][]score.Finding, 0, len(texts))
	for from := 0; from < len(texts); {
		to, held := from, 0
		for to < len(texts) && to-from < texts64 && (to == from || held+len([]rune(texts[to])) <= chars) {
			held += len([]rune(texts[to]))
			to++
		}
		a := c.analyze(t, query{Texts: texts[from:to], Kinds: kinds, Language: language, Country: country, TimeoutMS: 120000})
		for _, r := range a.Results {
			out = append(out, r.Findings)
		}
		from = to
	}
	return out
}

// report appends a section to local/recognizer2/report.md and sets the same key in report.json.
func report(t *testing.T, key, text string, data any) {
	t.Helper()
	t.Logf("%s\n%s", key, text)
	dir := filepath.Join(testutil.RepoRoot(t), "local", "recognizer2")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(dir, "report.md"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := io.WriteString(f, "## "+key+" ("+time.Now().UTC().Format(time.RFC3339)+")\n\n```\n"+strings.TrimRight(text, "\n")+"\n```\n\n"); err != nil {
		t.Fatal(err)
	}
	all := map[string]any{}
	path := filepath.Join(dir, "report.json")
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &all)
	}
	all[key] = data
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}
