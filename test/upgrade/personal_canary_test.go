//go:build upgrade

package upgrade

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/personal"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/topology"
)

// post sends a JSON body with a key and returns the status, the headers and the answer.
func post(t *testing.T, method, url, key string, body any, header map[string]string) (int, http.Header, string) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(method, url, strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, string(out)
}

// chat is one chat completion of the model that answers with the tokens it received.
func chat(t *testing.T, gw *instance.Process, tn *topology.Tenant, content string, extra ...string) (http.Header, string) {
	t.Helper()
	header := map[string]string{"User-Agent": fakeprovider.ModelTokens, "X-Pandokos-Scope": "call"}
	for _, v := range extra {
		header["X-Pandokos-Metadata-Canary"] = v
	}
	status, head, body := post(t, http.MethodPost, gw.Scheme+"://"+gw.Inference+"/openai/v1/chat/completions", tn.Key,
		map[string]any{"model": fakeprovider.ModelTokens, "messages": []any{map[string]string{"role": "user", "content": content}}},
		header)
	if status != http.StatusOK {
		t.Fatalf("a call answered %d", status)
	}
	return head, body
}

// TestPersonalCanaryAcrossVersions is T-2090: the previous release serves beside this one during a rolling upgrade,
// with personal values in its calls: none of its outputs holds one, and no account can be bound and no text protected
// before the upgrade is declared complete.
// After "upgrade complete" an account is bound and the direct API and the gateway work on values; then the build of
// the next schema reads the vault that this release wrote.
func TestPersonalCanaryAcrossVersions(t *testing.T) {
	old, newer := instance.Previous(t), instance.Build(t)
	w := topology.NewWith(t, old)
	recognizer := personal.NewRecognizer(t)
	c, before := personal.NewCanary(), personal.NewCanary()
	w.Inst.Canaries.AddSearch(c)
	w.Inst.Canaries.AddSearch(before)

	oldAdmin := w.Start("admin", jobEnv...)
	w.Catalogue()
	w.CLI(w.Inst.PlatformKey, "model", "create", "--availability", "all", "openai/"+fakeprovider.ModelTokens)
	oldWorker := w.Start("worker", jobEnv...)
	oldGw := w.Start("gateway", jobEnv...)
	tn := w.AddTenant("canary")
	adminKey := fixture.ReadTrim(tn.Admin)

	if code, out, errs := newer.WithCanaries(w.Inst.Canaries).Run(t, w.Inst.Env, "migrate", "--rolling-only"); code != 0 {
		t.Fatalf("migrate --rolling-only: exit %d\n%s%s", code, out, errs)
	}
	env := append(recognizer.Env(), jobEnv...)
	newAdmin := w.StartBin(newer, "admin", env...)
	newGw := w.StartBin(newer, "gateway", env...)
	account := newAdmin.Scheme + "://" + newAdmin.Admin + "/v1/tenants/" + tn.ID + "/pseudonymization/accounts/" + tn.SA

	// Both releases serve. The values are sent in clear: no account is bound, and none can be.
	old1 := personal.For("old", "calls")
	name, mail := old1.Value(personal.Name), old1.Value(personal.Email)
	before.Plant(name, mail)
	content := "Sono " + name.Text + ". Scrivetemi a " + mail.Text + "."
	// The metadata of a call of an unbound account reaches the usage record: the leak of that output.
	leak := personal.For("leak", "previous")
	inMetadata, leakedMail := leak.Value(personal.Email), leak.Value(personal.Phone)
	oldHead, _ := chat(t, oldGw, tn, content, inMetadata.Text)
	chat(t, newGw, tn, content)
	status, _, body := post(t, http.MethodPut, account, adminKey, map[string]string{"policy": "canary"}, nil)
	if status != http.StatusConflict || !strings.Contains(body, "upgrade_pending") {
		t.Errorf("a binding while the previous release serves answered %d, want 409 upgrade_pending", status)
	}
	status, _, body = post(t, http.MethodPost, oldAdmin.Scheme+"://"+oldAdmin.Admin+"/v1/tenants/"+tn.ID+"/pseudonymization/protect", adminKey,
		map[string]any{"scope": "old", "texts": []any{map[string]string{"text": content}}}, nil)
	if status != http.StatusConflict || !strings.Contains(body, "upgrade_pending") {
		t.Errorf("a protection by the previous release before the upgrade is complete answered %d, want 409 upgrade_pending", status)
	}
	status, _, _ = post(t, http.MethodGet, oldAdmin.Scheme+"://"+oldAdmin.Admin+"/v1/tenants/"+mail.Text, adminKey, nil, nil)
	if status < 400 {
		t.Errorf("a value where an id goes answered %d", status)
	}

	id := oldHead.Get(family.HeaderRequestID)
	testutil.Eventually(t, time.Minute, "the usage record of the call of the previous release", func() bool {
		return strings.Contains(w.CLI(tn.Admin, "usage", "export", "--tenant", tn.ID), id)
	})
	before.Collect(personal.OutUsage, "usage export of the previous release", []byte(w.CLI(tn.Admin, "usage", "export", "--tenant", tn.ID)))
	before.Control(personal.OutUsage, id)
	before.Leak(personal.OutUsage, inMetadata)
	_, _, metrics := post(t, http.MethodGet, oldAdmin.Scheme+"://"+oldAdmin.Admin+"/metrics", fixture.ReadTrim(w.Inst.PlatformKey), nil, nil)
	before.Collect(personal.OutTelemetry, "/metrics of the previous release", []byte(metrics))
	before.Control(personal.OutTelemetry, "# TYPE")
	before.WriteLeak(personal.OutTelemetry, leakedMail, []byte(`metric{value="`+leakedMail.Text+`"} 1`))

	// The previous release leaves; the upgrade is declared complete.
	for _, p := range []*instance.Process{oldGw, oldWorker, oldAdmin} {
		if code := w.Stop(p); code != 0 {
			t.Errorf("a process of the previous release exited %d", code)
		}
		before.Collect(personal.OutLogs, "standard output of the previous release", []byte(p.Stdout.String()))
		before.Collect(personal.OutLogs, "standard error of the previous release", []byte(p.Stderr.String()))
	}
	before.Control(personal.OutLogs, id)
	inLog := leak.Value(personal.Address)
	before.WriteLeak(personal.OutLogs, inLog, []byte(`{"msg":"a leak written by the test","value":"`+inLog.Text+`"}`))
	for _, problem := range before.Verify(personal.OutLogs, personal.OutTelemetry, personal.OutUsage) {
		t.Errorf("the previous release: %s", problem)
	}
	newWorker := w.StartBin(newer, "worker", env...)
	if code, out, errs := newer.WithCanaries(w.Inst.Canaries).Run(t, w.Inst.Env, "upgrade", "complete"); code != 0 {
		t.Fatalf("upgrade complete: exit %d\n%s%s", code, out, errs)
	}

	// The scenario of this release.
	planted := personal.PlantDirect(t, personal.Installation{
		Client: &http.Client{Timeout: 30 * time.Second}, Admin: newAdmin.Scheme + "://" + newAdmin.Admin, Recognizer: recognizer,
		Tenants:  []personal.Tenant{{Name: tn.Name, ID: tn.ID, Key: adminKey, KeyFile: tn.Admin}},
		Plant:    c.Plant,
		Restrict: func(personal.Value) {},
		Command: func(tb testing.TB, keyFile string, args ...string) ([]byte, []byte) {
			tb.Helper()
			// The output is the answer of the caller: it is scanned for secrets alone.
			bin := instance.Binary{Path: newer.Path}
			code, out, errs := bin.Run(tb, []string{"PANDOKOS_CLI_SERVER=" + newAdmin.Scheme + "://" + newAdmin.Admin, "PANDOKOS_CLI_KEY_FILE=" + keyFile}, args...)
			if code != 0 {
				tb.Fatalf("%s: exit %d", strings.Join(args[:2], " "), code)
			}
			w.Inst.Canaries.ScanSecrets(tb, "output of a command of pseudonymization", []byte(out), []byte(errs))
			return []byte(out), []byte(errs)
		},
	})
	if len(planted.Values()) == 0 {
		t.Fatal("the scenario planted nothing")
	}
	if status, _, _ := post(t, http.MethodPut, account, adminKey, map[string]string{"policy": "canary"}, nil); status != http.StatusOK {
		t.Fatalf("a binding after the upgrade answered %d", status)
	}
	testutil.Eventually(t, 30*time.Second, "the binding to be in force", func() bool {
		head, _ := chat(t, newGw, tn, "scrive oggi")
		return head.Get("X-Pandokos-Protection") == "protected"
	})
	sent := personal.For(tn.Name, "vault")
	kept, keptMail := sent.Value(personal.Name), sent.Value(personal.Email)
	c.Plant(kept, keptMail)
	recognizer.Person(kept.Text)
	said := "Sono " + kept.Text + ". Scrivetemi a " + keptMail.Text + "."
	requests := len(w.Provider.Requests())
	head, answer := chat(t, newGw, tn, said)
	if head.Get("X-Pandokos-Protection") != "protected" || !strings.Contains(answer, keptMail.Text) {
		t.Error("the call of the bound account is not protected and restored")
	}
	for _, r := range w.Provider.Requests()[requests:] {
		if n := len(personal.Search(r.Body, []personal.Value{kept, keptMail})); n > 0 {
			t.Errorf("the provider received %d values of the bound account", n)
		}
	}
	vault := newAdmin.Scheme + "://" + newAdmin.Admin + "/v1/tenants/" + tn.ID + "/pseudonymization/"
	protected := protectText(t, vault+"protect", adminKey, said)
	if n := len(personal.Search([]byte(protected), []personal.Value{kept, keptMail})); n > 0 {
		t.Fatalf("the protected text holds %d values", n)
	}

	// The build of the next schema reads what this release wrote.
	next := instance.Next(t)
	if code, out, errs := next.WithCanaries(w.Inst.Canaries).Run(t, w.Inst.Env, "migrate", "--rolling-only"); code != 0 {
		t.Fatalf("migrate --rolling-only of the next build: exit %d\n%s%s", code, out, errs)
	}
	nextAdmin := replace(t, w, next, newAdmin, "admin", env...)
	nextGw := replace(t, w, next, newGw, "gateway", env...)
	vault = nextAdmin.Scheme + "://" + nextAdmin.Admin + "/v1/tenants/" + tn.ID + "/pseudonymization/"
	status, _, body = post(t, http.MethodPost, vault+"restore", adminKey,
		map[string]any{"scope": "call", "texts": []string{protected}}, nil)
	if status != http.StatusOK || !strings.Contains(body, kept.Text) || !strings.Contains(body, keptMail.Text) {
		t.Errorf("the next build answered %d and does not restore what this release protected", status)
	}
	if again := protectText(t, vault+"protect", adminKey, said); again != protected {
		t.Error("the next build gives the same values other tokens")
	}
	if _, answer := chat(t, nextGw, tn, said); !strings.Contains(answer, keptMail.Text) || len(personal.Search([]byte(answer), []personal.Value{kept})) == 0 {
		t.Error("a call of the next build does not restore")
	}

	// The outputs of this release and of the next build.
	for _, p := range []*instance.Process{nextGw, nextAdmin, newWorker} {
		w.Stop(p)
	}
	for _, p := range []*instance.Process{newAdmin, newGw, newWorker, nextAdmin, nextGw} {
		c.Collect(personal.OutLogs, "standard output", []byte(p.Stdout.String()))
		c.Collect(personal.OutLogs, "standard error", []byte(p.Stderr.String()))
	}
	c.Control(personal.OutLogs, head.Get(family.HeaderRequestID))
	leaked := personal.For("leak", "logs").Value(personal.Name)
	c.WriteLeak(personal.OutLogs, leaked, []byte(`{"msg":"a leak written by the test","value":"`+leaked.Text+`"}`))
	for _, problem := range c.Verify(personal.OutLogs) {
		t.Error(problem)
	}
}

// protectText protects one text in the scope "call" and returns it.
func protectText(t *testing.T, url, key, text string) string {
	t.Helper()
	status, _, body := post(t, http.MethodPost, url, key, map[string]any{"scope": "call", "texts": []any{map[string]string{"text": text}}}, nil)
	var out struct{ Texts []struct{ Text string } }
	if status != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil || len(out.Texts) != 1 {
		t.Fatalf("protect answered %d", status)
	}
	return out.Texts[0].Text
}
