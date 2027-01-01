//go:build recognizer

package recognizer_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
)

// asked is the number of requests of /v2/analyze that the recognizer of the deployment has logged. A line is written
// after its answer, so the count is read once it has stood still.
func (d *deployment) asked() int {
	d.t.Helper()
	count := func() int {
		n := 0
		for _, line := range strings.Split(d.must(time.Minute, "logs", "--no-color", "recognizer"), "\n") {
			if strings.Contains(line, `"msg": "request"`) && strings.Contains(line, `"path": "/v2/analyze"`) {
				n++
			}
		}
		return n
	}
	for last := count(); ; {
		time.Sleep(time.Second)
		n := count()
		if n == last {
			return n
		}
		last = n
	}
}

// utterance is a chat message of one language with invented values, and the labels its tokens are written with. The
// telephone numbers are of the ranges kept for fiction, or of no subscriber.
type utterance struct {
	language, country         string
	given, family             string
	mail, phone, text         string
	name, surname, phoneLabel string
}

func messages() []utterance {
	m := []utterance{
		{language: "it", country: "IT", given: "Maria", family: "Bianchi", phone: "+39 333 000 1234", name: "NOME", surname: "COGNOME", phoneLabel: "TELEFONO",
			text: "Buongiorno, sono %g %f. Scrivetemi a %m oppure chiamate il numero %p."},
		{language: "en", country: "GB", given: "Oliver", family: "Bennett", phone: "+44 20 7946 0123", name: "NAME", surname: "SURNAME", phoneLabel: "PHONE",
			text: "Good morning, my name is %g %f. Please write to %m or call me on %p."},
		{language: "fr", country: "FR", given: "Camille", family: "Durand", phone: "+33 1 99 00 12 34", name: "PRENOM", surname: "NOM", phoneLabel: "TELEPHONE",
			text: "Bonjour, je m'appelle %g %f. Écrivez-moi à %m ou appelez-moi au %p."},
		{language: "de", country: "DE", given: "Lukas", family: "Schneider", phone: "+49 30 23125 123", name: "VORNAME", surname: "NACHNAME", phoneLabel: "TELEFON",
			text: "Guten Tag, mein Name ist %g %f. Schreiben Sie mir an %m oder rufen Sie mich unter %p an."},
		{language: "es", country: "ES", given: "Lucía", family: "Fernández", phone: "+34 900 000 123", name: "NOMBRE", surname: "APELLIDO", phoneLabel: "TELEFONO",
			text: "Buenos días, me llamo %g %f. Escríbame a %m o llámeme al %p."},
	}
	for i := range m {
		m[i].mail = "contact." + m[i].language + "@example.com"
		m[i].text = strings.NewReplacer("%g", m[i].given, "%f", m[i].family, "%m", m[i].mail, "%p", m[i].phone).Replace(m[i].text)
	}
	return m
}

// replaced says what is wrong with a protected text of the message: a value in clear, or a token that is not there.
func (m utterance) replaced(t *testing.T, what, out string) {
	t.Helper()
	for _, v := range []string{m.given, m.family, m.mail, m.phone} {
		if strings.Contains(out, v) {
			t.Errorf("%s, %s: a value is in clear", what, m.language)
		}
	}
	for _, label := range []string{m.name, m.surname, "EMAIL", m.phoneLabel} {
		if !strings.Contains(out, "<"+label+"_") && !strings.Contains(out, " "+label+"_") {
			t.Errorf("%s, %s: no token %s in %s", what, m.language, label, out)
		}
	}
}

// TestT2774Deployment is T-2774: a chat message in each of the five languages is protected and restored through a
// model call and through protect, with the labels of its language; with the recognizer stopped a call is refused; and
// once it runs again with another digest, what was remembered of the first is not used.
func TestT2774Deployment(t *testing.T) {
	d := deploy(t, "")
	d.policy([]string{"person", "email", "phone"})
	if status, _, body := d.send(http.MethodPatch, d.admin+"/settings", d.adminKey, map[string]string{"language": "it", "country": "IT"}, nil); status != http.StatusOK {
		t.Fatalf("the settings: %d %s", status, body)
	}
	testutil.Eventually(t, time.Minute, "a protected call", func() bool {
		status, head, _ := d.call(fakeprovider.ModelTokens, "Buongiorno.", map[string]string{"X-Pandokos-Scope": "warm"})
		return status == http.StatusOK && head.Get("X-Pandokos-Protection") == "protected"
	})

	for _, m := range messages() {
		// The language and the country of the tenant are Italian: the others are given with the call.
		headers := map[string]string{"X-Pandokos-Scope": "call-" + m.language}
		language, country := "", ""
		if m.language != "it" {
			headers["X-Pandokos-Language"], headers["X-Pandokos-Country"] = m.language, m.country
			language, country = m.language, m.country
		}
		before := len(d.provider.Requests())
		status, head, answer := d.call(fakeprovider.ModelTokens, m.text, headers)
		if status != http.StatusOK || head.Get("X-Pandokos-Protection") != "protected" {
			t.Fatalf("the call in %s: %d %s", m.language, status, answer)
		}
		sent := d.provider.Requests()[before:]
		if len(sent) != 1 {
			t.Fatalf("the provider received %d requests", len(sent))
		}
		// The body is JSON: the angle brackets of a token may be written as escapes.
		m.replaced(t, "the model call", strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(string(sent[0].Body)))
		for _, v := range []string{m.given, m.family, m.mail, m.phone} {
			if !strings.Contains(answer, v) {
				t.Errorf("the model call, %s: a value did not come back in the answer", m.language)
			}
		}

		status, protected := d.protect("direct-"+m.language, m.text, language, country)
		if status != http.StatusOK {
			t.Fatalf("protect in %s: %d %s", m.language, status, protected)
		}
		m.replaced(t, "protect", protected)
		status, _, body := d.send(http.MethodPost, d.admin+"/restore", d.adminKey,
			map[string]any{"scope": "direct-" + m.language, "texts": []string{protected}}, nil)
		if status != http.StatusOK || !strings.Contains(body, strings.ReplaceAll(m.text, `"`, `\"`)) {
			t.Errorf("restore in %s: %d, the text did not come back", m.language, status)
		}
	}

	// The memory of answers, which is the gateway's. The words the first call makes known are asked about as such from
	// the second on, so the third is the first that asks nothing.
	first := messages()[0]
	// sentFor makes the call in the scope "memory" and returns the message that the provider received.
	sentFor := func() string {
		t.Helper()
		before := len(d.provider.Requests())
		status, _, answer := d.call(fakeprovider.ModelTokens, first.text, map[string]string{"X-Pandokos-Scope": "memory"})
		if status != http.StatusOK || len(d.provider.Requests()) != before+1 {
			t.Fatalf("the call: %d %s", status, answer)
		}
		return string(d.provider.Requests()[before].Body)
	}
	sentFor()
	held := sentFor()
	before := d.asked()
	if sentFor() != held {
		t.Error("the same text has other tokens")
	}
	if n := d.asked() - before; n != 0 {
		t.Errorf("a remembered text made %d requests", n)
	}

	// Stopped: what was not asked before is refused, on the direct API and on a model call.
	d.must(time.Minute, "stop", "recognizer")
	protect := func(text string) (int, string) { return d.protect("memory", text, "", "") }
	const unseen = "Vi scrivo per conto di Giulia Conti a proposito della pratica aperta ieri."
	if status, out := protect(unseen); status != http.StatusServiceUnavailable || strings.Contains(out, "Giulia") {
		t.Errorf("protect with the recognizer stopped: %d", status)
	}
	sent := len(d.provider.Requests())
	if status, _, body := d.call(fakeprovider.ModelTokens, unseen, map[string]string{"X-Pandokos-Scope": "memory"}); status != http.StatusServiceUnavailable || !strings.Contains(body, "protection_unavailable") {
		t.Errorf("a model call with the recognizer stopped: %d %s", status, body)
	}
	if n := len(d.provider.Requests()) - sent; n != 0 {
		t.Errorf("the provider received %d requests of a refused call", n)
	}

	// Started again with one more file of code, which nothing reads: the digest of the recognizer is another.
	d.write("other_build.py", "")
	d.write("other.yaml", "services:\n  recognizer:\n    volumes: [\"./other_build.py:/app/recognizer/other_build.py:ro\"]\n")
	d.files = append(d.files, "other.yaml")
	d.must(5*time.Minute, "up", "-d", "--no-deps", "--wait", "--wait-timeout", "240", "recognizer")
	testutil.Eventually(t, 2*time.Minute, "pandokos logs that the recognizer changed", func() bool {
		return strings.Contains(d.must(time.Minute, "logs", "--no-color", "pandokos"), "recognizer changed")
	})
	before = d.asked()
	if sentFor() != held {
		t.Error("the same text has other tokens with another recognizer")
	}
	if n := d.asked() - before; n == 0 {
		t.Error("a text remembered from another recognizer was not asked again")
	}
}
