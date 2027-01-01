package pseudonymization_test

// Retired scopes, as a property over the handlers: T-1919.

import (
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// T-1919: under every name a token restores only the text that the scope of that name gave it; no call under a
// retired name issues a token; the successor named is never retired and always has a name. Two fixed cases are the
// ones of the review.
func TestRetiredScopes(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario Rossi", "Giulia Rossi", "Mario", "Giulia", "Rossi")

	// A holds Mario 1 and Rossi 2; B holds Giulia 1, Mario 2 and Rossi 3; A is retired into B.
	a := w.protected(t, "fixed-a", "Mario Rossi")
	w.protect(t, "fixed-b", "Giulia Mario Rossi")
	w.retire(t, "fixed-a", "fixed-b")
	r := w.post(t, "/protect", obj{"scope": "fixed-a", "texts": []obj{{"text": "Giulia"}}})
	refused(t, "protect under the retired name", r, http.StatusConflict, "scope_retired")
	if successor(r) != "fixed-b" {
		t.Errorf("successor %q", successor(r))
	}
	if w.restored(t, "fixed-a", "<NAME_1>") != "Mario" || w.restored(t, "fixed-a", a) != "Mario Rossi" {
		t.Error("the retired name does not restore its own Mario")
	}
	// The chain: after B is retired into C no call under A or B issues a token.
	// A protect that finds nothing creates no scope, and only a scope that exists is retired into.
	w.must(t, "/scopes/configure", obj{"scope": "fixed-c"}, nil)
	w.retire(t, "fixed-b", "fixed-c")
	before := w.api.SnapshotTenant(t, w.tid)
	for _, s := range []string{"fixed-a", "fixed-b"} {
		r := w.post(t, "/protect", obj{"scope": s, "texts": []obj{{"text": "Giulia"}}})
		refused(t, s+" after the chain", r, http.StatusConflict, "scope_retired")
		if successor(r) != "fixed-c" {
			t.Errorf("%s: successor %q", s, successor(r))
		}
	}
	if w.api.SnapshotTenant(t, w.tid) != before {
		t.Error("a refused call wrote something")
	}

	texts := []string{"Mario Rossi", "Giulia Rossi", "Mario", "Giulia", "Rossi"}
	for h := range 200 {
		rng := rand.New(rand.NewPCG(uint64(h), 1919))
		names := []string{"h" + strconv.Itoa(h) + "-a", "h" + strconv.Itoa(h) + "-b", "h" + strconv.Itoa(h) + "-c"}
		given := map[string]map[string]string{} // name -> token -> what it restored to when it was issued
		retired := map[string]bool{}
		for _, n := range names {
			given[n] = map[string]string{}
			w.must(t, "/scopes/configure", obj{"scope": n}, nil)
		}
		for call := range 14 {
			name := names[rng.IntN(3)]
			if rng.IntN(5) == 0 {
				into := names[rng.IntN(3)]
				status, code := w.status(t, "POST", "/scopes/retire", obj{"scope": name, "into": into})
				switch {
				case status == http.StatusOK:
					retired[name] = true
				case name != into && !retired[name] && !retired[into]:
					t.Fatalf("history %d call %d: retire %d %q", h, call, status, code)
				case (retired[name] || retired[into]) && name != into && code != "scope_retired":
					t.Fatalf("history %d call %d: retiring with a retired scope is %d %q", h, call, status, code)
				}
				continue
			}
			text := texts[rng.IntN(len(texts))]
			r := w.post(t, "/protect", obj{"scope": name, "texts": []obj{{"text": text}}})
			if retired[name] {
				s := successor(r)
				if r.Status != http.StatusConflict || r.Problem() != "scope_retired" || s == "" || retired[s] || !slices.Contains(names, s) {
					t.Fatalf("history %d call %d: under a retired name %d %q, successor known and live: %v", h, call, r.Status, r.Problem(), s != "" && !retired[s])
				}
				continue
			}
			var out protectOut
			if r.Status != http.StatusOK {
				t.Fatalf("history %d call %d: protect %d %q", h, call, r.Status, r.Problem())
			}
			r.JSON(t, &out)
			for _, tok := range tokensIn(out.Texts[0]) {
				value := w.restored(t, name, tok)
				if old, ok := given[name][tok]; ok && old != value {
					t.Fatalf("history %d call %d: a token of the name restores to something else", h, call)
				}
				given[name][tok] = value
			}
			if w.restored(t, name, out.Texts[0]) != text {
				t.Fatalf("history %d call %d: the answer does not restore", h, call)
			}
		}
		// Under every name, every token any scope issued restores what this name gave it, or nothing.
		var all []string
		for _, m := range given {
			for tok := range m {
				all = append(all, tok)
			}
		}
		slices.Sort(all)
		for _, n := range names {
			for _, tok := range slices.Compact(all) {
				got := w.restored(t, n, tok)
				want, mine := given[n][tok]
				inner := strings.Trim(tok, "<>")
				switch {
				case mine && got != want:
					t.Fatalf("history %d: a token of a name changed its value", h)
				case !mine && got != tok && !strings.Contains(inner, "PERSON"):
					// The scope may hold the number under the other label: then it is one it issued.
					number := inner[strings.LastIndex(inner, "_"):]
					if !slices.ContainsFunc(all, func(o string) bool {
						_, ok := given[n][o]
						return ok && strings.HasSuffix(o, number+">")
					}) {
						t.Fatalf("history %d: a name restores a number its scope never issued", h)
					}
				}
			}
		}
	}
}
