package replicas

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/requestid"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/personal"
	"github.com/pandokos/pandokos/test/testutil"
)

// spread sends each request of the administration API to the next replica.
type spread struct {
	hosts []string
	next  atomic.Int64
}

func (s *spread) RoundTrip(r *http.Request) (*http.Response, error) {
	out := r.Clone(r.Context())
	out.URL.Host, out.Host = s.hosts[int(s.next.Add(1))%len(s.hosts)], ""
	return http.DefaultTransport.RoundTrip(out)
}

// protectedCall is one chat completion of the model that answers with the tokens it received.
func protectedCall(t *testing.T, w *World, i int, key, scope, content string, stream bool, header map[string]string) (http.Header, string) {
	t.Helper()
	p := w.Replica(i)
	body, err := json.Marshal(map[string]any{"model": fakeprovider.ModelTokens, "stream": stream,
		"messages": []any{map[string]string{"role": "user", "content": content}}})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, p.Scheme+"://"+p.Inference+"/openai/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", fakeprovider.ModelTokens)
	req.Header.Set("X-Pandokos-Scope", scope)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := w.client.Do(req)
	if err != nil {
		t.Fatalf("replica %d: %v", i, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("replica %d: a call answered %d", i, resp.StatusCode)
	}
	if !stream {
		return resp.Header, string(b)
	}
	// The text of a stream is in pieces: put them together.
	var text strings.Builder
	for _, line := range strings.Split(string(b), "\n") {
		var event struct {
			Choices []struct{ Delta struct{ Content string } }
		}
		if data, ok := strings.CutPrefix(line, "data: "); ok && json.Unmarshal([]byte(data), &event) == nil {
			for _, c := range event.Choices {
				text.WriteString(c.Delta.Content)
			}
		}
	}
	return resp.Header, text.String()
}

// TestReplicasPersonalCanary is T-2088: invented personal values go through the direct API and the gateway of one
// installation with three replicas, each request to the next replica. A binding set through one replica protects a
// call at another, two replicas that protect the same new values of a scope at the same moment give each value one
// token, and no output of a replica holds a value.
func TestReplicasPersonalCanary(t *testing.T) {
	t.Parallel()
	w := New(t)
	w.DB.CompleteUpgrade(t)
	recognizer := personal.NewRecognizer(t)
	c := personal.NewCanary()
	w.Inst.Canaries.AddSearch(c)
	w.Boot(recognizer.Env()...)
	w.CLI(0, w.Inst.PlatformKey, "model", "create", "--availability", "all", "openai/"+fakeprovider.ModelTokens)
	tenants := []*Tenant{w.AddTenant("canary-a"), w.AddTenant("canary-b")}
	a := tenants[0]
	adminKey := readTrim(a.Admin)

	balancer := &spread{}
	var direct []personal.Tenant
	for i := range Count {
		u, err := url.Parse(w.Admin(i))
		if err != nil {
			t.Fatal(err)
		}
		balancer.hosts = append(balancer.hosts, u.Host)
	}
	for _, tn := range tenants {
		direct = append(direct, personal.Tenant{Name: tn.Name, ID: tn.ID, Key: readTrim(tn.Admin), KeyFile: tn.Admin})
	}
	admin := &http.Client{Timeout: 30 * time.Second, Transport: balancer}
	var commands atomic.Int64
	var commandErrors bytes.Buffer
	planted := personal.PlantDirect(t, personal.Installation{
		Client: admin, Admin: w.Admin(0), Recognizer: recognizer, Tenants: direct,
		Plant:    c.Plant,
		Restrict: func(v personal.Value) { c.Restrict(v, personal.OutColumns) },
		Command: func(tb testing.TB, keyFile string, args ...string) ([]byte, []byte) {
			tb.Helper()
			// The standard output is the answer of the caller: it is scanned for secrets alone.
			bin := instance.Binary{Path: w.Inst.Bin.Path}
			server := w.Admin(int(commands.Add(1)) % Count)
			code, out, errs := bin.Run(tb, []string{"PANDOKOS_CLI_SERVER=" + server, "PANDOKOS_CLI_KEY_FILE=" + keyFile}, args...)
			if code != 0 {
				tb.Fatalf("%s: exit %d", strings.Join(args[:2], " "), code)
			}
			w.Inst.Canaries.ScanSecrets(tb, "output of a command of pseudonymization", []byte(out), []byte(errs))
			commandErrors.WriteString(errs)
			return []byte(out), []byte(errs)
		},
	})
	for _, ans := range planted.Answers {
		strangers := slices.DeleteFunc(planted.Values(), func(v personal.Value) bool { return slices.Contains(ans.Own, v) })
		if ans.Status >= 400 {
			strangers = planted.Values()
		}
		for _, hit := range personal.Search(ans.Body, strangers) {
			t.Errorf("the answer of %s holds a %s that is not its own", ans.Source, strangers[hit.Value].Kind)
		}
	}

	// The binding. The account is exempt first: what it sends reaches the provider as it is, with values that are the
	// leaks of the outputs that such a call may reach.
	account := func(replica int, body string) string {
		t.Helper()
		req, err := http.NewRequest(http.MethodPut, w.Admin(replica)+"/v1/tenants/"+a.ID+"/pseudonymization/accounts/"+a.SA, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+adminKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := w.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("the policy of the account through replica %d: %d", replica, resp.StatusCode)
		}
		return resp.Header.Get(requestid.Header)
	}
	open := personal.For("leak", "exempt")
	sent, metadata := open.Value(personal.Name), open.Value(personal.Email)
	clearText := "scrive " + sent.Text
	account(0, `{"exempt":true}`)
	testutil.Eventually(t, 30*time.Second, "the exemption to be in force on replica 2", func() bool {
		head, _ := protectedCall(t, w, 2, a.Key, "exempt", clearText, false, map[string]string{"X-Pandokos-Metadata-Canary": metadata.Text})
		return head.Get("X-Pandokos-Protection") == "exempt-account"
	})
	bound := account(1, `{"policy":"canary"}`)
	testutil.Eventually(t, 30*time.Second, "the binding set through replica 1 to protect a call at replica 2", func() bool {
		head, _ := protectedCall(t, w, 2, a.Key, "bound", "scrive oggi", false, nil)
		return head.Get("X-Pandokos-Protection") == "protected"
	})

	// The gateway of every replica, whole and streamed: a value that a pattern finds and a name that only the
	// recognizer finds. The provider receives neither, and the caller gets both back.
	before := len(w.Provider.Requests())
	var own []personal.Value
	var callID string
	for i := range Count {
		for _, stream := range []bool{false, true} {
			set := personal.For(a.Name, "gateway-"+string(rune('a'+i))+map[bool]string{false: "w", true: "s"}[stream])
			name, mail := set.Value(personal.Name), set.Value(personal.Email)
			c.Plant(name, mail)
			own = append(own, name, mail)
			recognizer.Person(name.Text)
			recognizer.Canonical("email", mail.Text, mail.Text)
			head, text := protectedCall(t, w, i, a.Key, "call", "Sono "+name.Text+". Scrivetemi a "+mail.Text+".", stream, nil)
			if head.Get("X-Pandokos-Protection") != "protected" {
				t.Errorf("replica %d: the call is not protected", i)
			}
			if len(personal.Search([]byte(text), []personal.Value{name})) == 0 || len(personal.Search([]byte(text), []personal.Value{mail})) == 0 {
				t.Errorf("replica %d, stream %t: the caller does not get its values back", i, stream)
			}
			callID = head.Get(family.HeaderRequestID)
		}
	}
	requests := w.Provider.Requests()
	if len(requests) != before+2*Count {
		t.Fatalf("the provider received %d requests, want %d", len(requests)-before, 2*Count)
	}
	for i, r := range requests[before:] {
		if n := len(personal.Search(r.Body, own)); n > 0 {
			t.Errorf("the provider received %d planted values in protected request %d", n, i)
		}
	}

	// The same moment: replicas 1 and 2 protect the same new values of one scope. Each value has one token.
	tokens := regexp.MustCompile(`<EMAIL_[0-9]+>`)
	const rounds, each = 10, 8
	for round := range rounds {
		scope := "race-" + string(rune('a'+round))
		var texts []any
		for i := range each {
			mail := personal.For(a.Name, scope+string(rune('a'+i))).Value(personal.Email)
			c.Plant(mail)
			recognizer.Canonical("email", mail.Text, mail.Text)
			texts = append(texts, map[string]string{"text": "scrivi a " + mail.Text})
		}
		body, err := json.Marshal(map[string]any{"scope": scope, "texts": texts})
		if err != nil {
			t.Fatal(err)
		}
		answers := [2]string{}
		start := make(chan struct{})
		var wg sync.WaitGroup
		for j := range answers {
			u := w.Admin(j+1) + "/v1/tenants/" + a.ID + "/pseudonymization/protect"
			wg.Add(1)
			go func() {
				defer wg.Done()
				req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, u, bytes.NewReader(body))
				if err != nil {
					return
				}
				req.Header.Set("Authorization", "Bearer "+adminKey)
				req.Header.Set("Content-Type", "application/json")
				<-start
				resp, err := w.client.Do(req)
				if err != nil {
					return
				}
				defer resp.Body.Close()
				b, _ := io.ReadAll(resp.Body)
				if resp.StatusCode == http.StatusOK {
					var out struct{ Texts []struct{ Text string } }
					if json.Unmarshal(b, &out) == nil {
						for _, x := range out.Texts {
							answers[j] += x.Text + "\n"
						}
					}
				}
			}()
		}
		close(start)
		wg.Wait()
		if got := len(tokens.FindAllString(answers[0], -1)); got != each {
			t.Fatalf("round %d: %d tokens in the first answer, want %d", round, got, each)
		}
		if answers[0] != answers[1] {
			t.Errorf("round %d: two replicas give the same values other tokens", round)
		}
		var scopes struct{ Entries int }
		req, err := http.NewRequest(http.MethodPost, w.Admin(0)+"/v1/tenants/"+a.ID+"/pseudonymization/scopes/describe", strings.NewReader(`{"scope":"`+scope+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+adminKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := w.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		err = json.NewDecoder(resp.Body).Decode(&scopes)
		resp.Body.Close()
		if err != nil || scopes.Entries != each {
			t.Errorf("round %d: the scope holds %d entries, want %d (%v)", round, scopes.Entries, each, err)
		}
	}

	// The outputs: each with a control that the product wrote and a leak of the shape of a value.
	description := personal.For("leak", "description").Value(personal.Address)
	body, _ := json.Marshal(map[string]string{"description": description.Text})
	req, err := http.NewRequest(http.MethodPatch, w.Admin(0)+"/v1/tenants/"+a.ID+"/service-accounts/"+a.SA, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+adminKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := w.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	changed := resp.Header.Get(requestid.Header)
	if resp.StatusCode != http.StatusOK || changed == "" || callID == "" || bound == "" {
		t.Fatalf("the change of the description: %d", resp.StatusCode)
	}

	testutil.Eventually(t, time.Minute, "the usage record of the last call", func() bool {
		return strings.Contains(w.CLI(0, a.Admin, "usage", "export", "--tenant", a.ID), callID)
	})
	c.Collect(personal.OutUsage, "usage export", []byte(w.CLI(0, a.Admin, "usage", "export", "--tenant", a.ID)))
	c.Control(personal.OutUsage, callID)
	c.Leak(personal.OutUsage, metadata)
	c.Collect(personal.OutAudit, "audit export", []byte(w.CLI(1, a.Admin, "audit", "export", "--tenant", a.ID)))
	c.Control(personal.OutAudit, changed)
	c.Leak(personal.OutAudit, description)

	for _, r := range w.Provider.Requests() {
		c.Collect(personal.OutProvider, "the requests of the provider", r.Body)
	}
	c.Control(personal.OutProvider, "<EMAIL_1>")
	c.Leak(personal.OutProvider, sent)

	columns := everyRow(t, w)
	c.Collect(personal.OutColumns, "the rows of the database", columns)
	c.Control(personal.OutColumns, changed)
	c.Leak(personal.OutColumns, description)

	for i := range Count {
		c.Collect(personal.OutTelemetry, "/metrics", []byte(w.Scrape(i)))
	}
	c.Control(personal.OutTelemetry, "pandokos_pseudonymization_requests")
	spanned := personal.For("leak", "metrics").Value(personal.Name)
	c.WriteLeak(personal.OutTelemetry, spanned, []byte(`metric{value="`+spanned.Text+`"} 1`))

	for i := range Count {
		p := w.Replica(i)
		if code := w.Stop(i); code != 0 {
			t.Errorf("replica %d exited %d", i, code)
		}
		c.Collect(personal.OutLogs, "standard output", []byte(p.Stdout.String()))
		c.Collect(personal.OutLogs, "standard error", []byte(p.Stderr.String()))
	}
	c.Collect(personal.OutLogs, "standard error of the commands of pseudonymization", commandErrors.Bytes())
	c.Control(personal.OutLogs, callID)
	logged := personal.For("leak", "logs").Value(personal.Name)
	line, _ := json.Marshal(map[string]string{"msg": "a leak written by the test", "value": logged.Text})
	c.WriteLeak(personal.OutLogs, logged, line)

	for _, problem := range c.Verify(personal.OutLogs, personal.OutTelemetry, personal.OutUsage, personal.OutAudit,
		personal.OutProvider, personal.OutColumns) {
		t.Error(problem)
	}
}

// everyRow reads every row of every table of the product as PostgreSQL writes it, bytes in hexadecimal.
func everyRow(t *testing.T, w *World) []byte {
	t.Helper()
	ctx := context.Background()
	conn := w.DB.Super(t)
	rows, err := conn.Query(ctx, `SELECT tablename::text FROM pg_catalog.pg_tables WHERE schemaname = 'pandokos' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	rows.Close()
	var all bytes.Buffer
	for _, table := range tables {
		var text string
		if err := conn.QueryRow(ctx, `SELECT coalesce(string_agg(x::text, E'\n'), '') FROM pandokos."`+table+`" x`).Scan(&text); err != nil {
			t.Fatal(err)
		}
		all.WriteString(table + "\n" + text + "\n")
	}
	return all.Bytes()
}
