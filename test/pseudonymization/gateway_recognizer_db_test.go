package pseudonymization_test

// The recognizer under the calls of the gateway: batches within its limits, texts cut at white space, a retry that
// goes on where the last call stopped, and a fair share for each tenant.

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/pandokos/pandokos/test/personal"
	"github.com/pandokos/pandokos/test/testutil"
)

// prose is n characters or a little more of words with no value in them; tag makes it differ from another.
func prose(tag string, n int) string {
	var b strings.Builder
	for i := 0; b.Len() < n; i++ {
		fmt.Fprintf(&b, "la pratica %s numero %d resta aperta. ", tag, i)
	}
	return b.String()
}

// batchCharacters is the most characters of one request of the gateway, and so of one text of it.
const batchCharacters = 3000

// charactersAsked counts the characters of the requests.
func charactersAsked(asks []ask) (n int) {
	for _, a := range asks {
		for _, s := range a.texts {
			n += utf8.RuneCountInString(s)
		}
	}
	return n
}

// withinLimits checks every request to the recognizer against the limits of a batch.
func withinLimits(t *testing.T, asks []ask) {
	t.Helper()
	for _, a := range asks {
		total := charactersAsked([]ask{a})
		if len(a.texts) > 256 || total > batchCharacters {
			t.Errorf("a request of %d texts and %d characters", len(a.texts), total)
		}
	}
}

// T-2064: batches, cuts at white space, a name at every place around a cut, no call without a kind that needs it.
func TestGatewayRecognizerBatches(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, withNames())
	g.ai.emails(address(1))

	// A name of two words every few words over 50,000 characters, so that wherever a text is cut a name stands there.
	// The recognizer also marks the first word of each when it is alone, as at the end of a part.
	var text strings.Builder
	var people, firsts []string
	for i := 0; text.Len() < 50000; i++ {
		// The letters are written twice, so that two names differ in two letters and none is taken for another.
		letters := string([]byte{byte('a' + i/676%26), byte('a' + i/26%26), byte('a' + i%26)})
		first, family := "Qor"+letters+letters, "Vel"+letters+letters
		people, firsts = append(people, first+" "+family), append(firsts, first)
		fmt.Fprintf(&text, "%s %s ha scritto ieri per la pratica aperta. ", first, family)
	}
	// Each person has a given and a family name, which a recognizer tells apart in a language it has lists for.
	for i, p := range people {
		g.ai.Person(p, personal.Part{Text: firsts[i], Role: "given"}, personal.Part{Text: p[len(firsts[i])+1:], Role: "family"})
		g.ai.Person(firsts[i], personal.Part{Text: firsts[i], Role: "given"})
	}

	t.Run("50,000 characters", func(t *testing.T) {
		r := g.call(t, a, chatPath, bodyFor(chatPath, text.String(), false), "X-Pandokos-Language", "en")
		g.served(t, "a long text", r, "Qor", "Vel")
		asks := g.ai.asked()
		withinLimits(t, asks)
		cut := 0
		for _, x := range asks {
			for _, s := range x.texts {
				cut++
				if s != "" && !strings.Contains(text.String(), s) {
					t.Error("a part is not a piece of the text")
					continue
				}
				if at := strings.Index(text.String(), s); at > 0 && text.String()[at-1] != ' ' {
					t.Error("a part begins inside a word")
				}
			}
		}
		if cut < 3 {
			t.Errorf("%d parts of a text of %d characters", cut, text.Len())
		}
		sent := g.up.last(t).body
		if n, m := strings.Count(sent, "<NAME_"), strings.Count(sent, "<SURNAME_"); n != len(people) || m != len(people) {
			t.Errorf("%d and %d tokens for %d given and family names", n, m, len(people))
		}
		if textOf(chatPath, r) != text.String() {
			t.Error("the answer is not the text restored")
		}
	})

	t.Run("many texts", func(t *testing.T) {
		had := len(g.ai.asked())
		var turns []obj
		for i := range 600 {
			turns = append(turns, obj{"role": "user", "content": fmt.Sprintf("messaggio corto numero %d", i)})
		}
		g.served(t, "600 texts", g.call(t, a, chatPath, obj{"model": chatModel, "messages": turns}))
		asks := g.ai.asked()[had:]
		if len(asks) < 3 {
			t.Errorf("%d requests for 600 texts", len(asks))
		}
		withinLimits(t, asks)
	})

	t.Run("a policy with no kind of the recognizer makes no call", func(t *testing.T) {
		b := g.bound(t, obj{"kinds": []string{}, "scope_required": false, "terms": terms("PROJECT", address(1))})
		had := len(g.ai.asked())
		g.served(t, "known values and terms only", g.call(t, b, chatPath, bodyFor(chatPath, prose("x", 30000)+address(1), false)), address(1))
		if n := len(g.ai.asked()) - had; n != 0 {
			t.Errorf("%d requests to the recognizer", n)
		}
	})
}

// T-2065: a cold conversation too long for one call passes on a retry, which asks only for what is missing.
func TestGatewayColdConversation(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, withNames())
	const perCharacter, bound = 500 * time.Microsecond, 20 * time.Second // 2,000 characters a second, and a call
	g.ai.slow(perCharacter)
	var turns []obj
	total := 0
	for i := range 25 {
		s := prose(fmt.Sprintf("turno%d", i), 4000)
		total += len(s)
		turns = append(turns, obj{"role": "user", "content": s})
	}
	// What two parts of a cut text share is read twice. A call gets through its bound less one batch, which it
	// does not start when it would be cut off; one more call is allowed for a busy machine.
	read := total + total/6
	most := int(time.Duration(read)*perCharacter/(bound-2*batchCharacters*perCharacter)) + 2
	body := obj{"model": chatModel, "messages": turns}
	for attempt := 1; ; attempt++ {
		before, asked := g.up.count(), charactersAsked(g.ai.asked())
		start := time.Now()
		r := g.call(t, a, chatPath, body)
		took := time.Since(start)
		if r.status == http.StatusOK {
			if attempt == 1 {
				t.Errorf("%d cold characters passed at once, in %v", total, took)
			}
			g.served(t, "at last", r)
			break
		}
		g.unavailable(t, "a call out of time", r, before)
		if took > bound+5*time.Second {
			t.Errorf("the refusal came after %v", took)
		}
		if charactersAsked(g.ai.asked()) == asked {
			t.Fatalf("attempt %d asked for nothing", attempt)
		}
		if attempt == most || t.Failed() {
			t.Fatalf("it did not pass at attempt %d", attempt)
		}
	}
	// Each retry asks only for what is missing: at most the batch that was cut off is asked again.
	if sent, limit := charactersAsked(g.ai.asked()), read+most*batchCharacters; sent > limit {
		t.Errorf("%d characters asked for a conversation of %d, at most %d with the requests cut off", sent, total, limit)
	}
}

// T-2066: a tenant with cold documents delays the chat message of another by one batch at most.
func TestGatewayFairShares(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	// A batch takes three seconds: long against what the chat message needs to reach the queue, also on a machine at
	// work. The batches that start before it is there are not ahead of it.
	g.ai.slow(time.Millisecond)
	a := g.bound(t, withNames())

	other := &gw{world: worldOn(t, g.d, g.server), ai: g.ai, up: g.up, proc: g.proc, client: g.client}
	for _, provider := range []string{"openai", "anthropic"} {
		other.api.Credential(t, other.tid, other.owner, provider, "main")
	}
	b := other.bound(t, withNames())

	var wg sync.WaitGroup
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var turns []obj
			for k := range 10 {
				turns = append(turns, obj{"role": "user", "content": prose(fmt.Sprintf("documento%d-%d", i, k), 19000)})
			}
			r := g.call(t, a, chatPath, obj{"model": chatModel, "messages": turns})
			if r.status != http.StatusOK && r.code() != "protection_unavailable" {
				t.Errorf("the long call: %d %q", r.status, r.code())
			}
		}()
	}
	// Both places have just been taken again: the next batch starts when one of these two ends.
	testutil.Eventually(t, 15*time.Second, "the first batches", func() bool { return len(g.ai.asked()) >= 4 })
	start := time.Now()
	r := other.call(t, b, chatPath, bodyFor(chatPath, "messaggio-del-secondo", false))
	g.ai.slow(0) // the rest of the documents
	other.served(t, "the chat message", r)
	asks := g.ai.asked()
	at := slices.IndexFunc(asks, func(x ask) bool {
		return slices.ContainsFunc(x.texts, func(s string) bool { return strings.Contains(s, "messaggio-del-secondo") })
	})
	if at < 0 {
		t.Fatal("the recognizer was not asked for the chat message")
	}
	ahead := 0
	for _, x := range asks[:at] {
		if x.at.After(start) {
			ahead++
		}
	}
	if ahead > 1 {
		t.Errorf("%d batches of the other tenant went ahead of the chat message", ahead)
	}
	if n := g.ai.most(); n > 2 {
		t.Errorf("%d requests at the recognizer at once, want 2 at most", n)
	}
	wg.Wait()
}
