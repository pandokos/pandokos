//go:build recognizer

// Package recognizer_test runs the built image of the recognizer (PANDOKOS_TEST_RECOGNIZER_IMAGE).
package recognizer_test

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

	"github.com/pandokos/pandokos/test/testutil"
)

const imageVar = "PANDOKOS_TEST_RECOGNIZER_IMAGE"

// image is the image under test. With the build tag and without it the tests fail: they are never skipped.
func image(t *testing.T) string {
	t.Helper()
	v := os.Getenv(imageVar)
	if v == "" {
		t.Fatal(imageVar + " is not set: build the image with make recognizer-image and run make test-recognizer")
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

// hardening are the flags the image must run with (the design, section 5.1).
var hardening = []string{"--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--memory", "600m", "--user", "65532:65532"}

// container is a running recognizer.
type container struct {
	ID          string
	API, Health string // host:port of the listeners published on loopback; empty without a published port
}

type startOptions struct {
	Env     []string // NAME=value
	Args    []string // further flags of docker run
	NoPorts bool
}

// start runs the image with the hardening flags and, with published ports, waits until it is ready.
func start(t *testing.T, o startOptions) *container {
	t.Helper()
	img := image(t)
	name := unique(t, "pdk-recognizer")
	args := append([]string{"run", "-d", "--name", name}, hardening...)
	if !o.NoPorts {
		args = append(args, "-p", "127.0.0.1::8090", "-p", "127.0.0.1::8091")
	}
	for _, e := range o.Env {
		args = append(args, "-e", e)
	}
	args = append(append(args, o.Args...), img)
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
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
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

type span struct {
	Start int     `json:"start"`
	End   int     `json:"end"`
	Kind  string  `json:"kind"`
	Score float64 `json:"score"`
}

type model struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
}

type answer struct {
	Model   model `json:"model"`
	Results []struct {
		Spans []span `json:"spans"`
	} `json:"results"`
}

func requestOf(t *testing.T, texts []string, extra map[string]any) []byte {
	t.Helper()
	if texts == nil {
		texts = []string{}
	}
	m := map[string]any{"texts": texts}
	for k, v := range extra {
		m[k] = v
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// analyze sends texts and expects 200.
func (c *container) analyze(t *testing.T, texts ...string) answer {
	t.Helper()
	status, _, body, err := call(http.DefaultClient, http.MethodPost, "http://"+c.API+"/v1/analyze", requestOf(t, texts, nil), nil)
	if err != nil || status != http.StatusOK {
		t.Fatalf("/v1/analyze: %d %v %s", status, err, body)
	}
	var a answer
	if err := json.Unmarshal(body, &a); err != nil {
		t.Fatalf("/v1/analyze: %v", err)
	}
	if len(a.Results) != len(texts) {
		t.Fatalf("%d results for %d texts", len(a.Results), len(texts))
	}
	return a
}

// report appends a section to local/recognizer/report.md and sets the same key in report.json.
func report(t *testing.T, key, text string, data any) {
	t.Helper()
	t.Logf("%s\n%s", key, text)
	dir := filepath.Join(testutil.RepoRoot(t), "local", "recognizer")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(dir, "report.md"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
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
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}
