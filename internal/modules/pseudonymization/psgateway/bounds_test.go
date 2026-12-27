package psgateway_test

import (
	"context"
	"fmt"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

func addresses(from, to int) []string {
	out := []string{}
	for i := from; i < to; i++ {
		out = append(out, fmt.Sprintf("u%d@example.com", i))
	}
	return out
}

// TestBounds is T-2033 for the three bounds of a call and for the documents held.
func TestBounds(t *testing.T) {
	refused := func(name string, s *memStore, o func(*psgateway.Options), c psgateway.Call, want string) {
		t.Helper()
		_, err := gatewayOf(t, s, o).Begin(context.Background(), c)
		if code(t, err) != want {
			t.Errorf("%s: code %q, want %q", name, code(t, err), want)
		}
		if want != "" && len(s.written) != 0 {
			t.Errorf("%s: something was written", name)
		}
	}
	refused("characters at the default", with(nil), nil, call("s", strings.Repeat("a ", 500_001)), "protection_limit")
	refused("characters under the default", with(nil), nil, call("s", strings.Repeat("a ", 499_999)), "")
	characters := func(o *psgateway.Options) { o.MaxCharacters = 10 }
	refused("characters configured, over several texts", with(nil), characters, call("s", "123456", "789012"), "protection_limit")
	refused("characters of the names of participants", with(nil), characters, participants(call("s", "12345"), 2), "protection_limit")
	refused("the last characters of the names", with(nil), characters, participants(call("s", "1234"), 2), "")
	refused("new values at the default", with(nil), nil, call("s", strings.Join(addresses(0, 2001), " ")), "protection_limit")
	three := func(o *psgateway.Options) { o.MaxNewValues = 3 }
	refused("new values configured", with(nil), three, call("s", addresses(0, 4)...), "protection_limit")

	// A conversation that passed is not refused when it grows by one message.
	g := gatewayOf(t, with(nil), three)
	history := addresses(0, 3)
	begin(t, g, call("s", history...))
	for i := 3; i < 8; i++ {
		history = append(history, addresses(i, i+1)...)
		begin(t, g, call("s", history...))
	}

	slow := recognizing(t, nil)
	slow.sleep = 2 * time.Second
	refused("time", with(func(p *policy.Policy) { p.Kinds = []canon.Kind{canon.Name} }), func(o *psgateway.Options) {
		o.Recognizer, o.ProtectTimeout = slow.client(t), 100*time.Millisecond
	}, call("s", "Ada"), "protection_unavailable")
}

// participants adds names of three characters to a call.
func participants(c psgateway.Call, n int) psgateway.Call {
	for i := range n {
		c.Identifiers = append(c.Identifiers, psgateway.Identifier{Member: "messages[].name", Value: "q" + strconv.FormatInt(int64(i%1296)+1296, 36)[1:]})
	}
	return c
}

// full gives a store with a scope "full" of 9,900 values.
func full(t testing.TB) *memStore {
	t.Helper()
	s := with(nil)
	state := s.state("full")
	var plan scope.Plan
	for i, a := range addresses(0, 9_900) {
		plan.Entries = append(plan.Entries, scope.NewEntry{Kind: canon.Email, Number: i + 1, Key: a, Shown: a})
	}
	state.Apply(plan)
	s.scopes = map[string]*scope.State{"full": state}
	return s
}

// readStore calls read when the state of a scope was read.
type readStore struct {
	*memStore
	read func()
}

func (s *readStore) Read(ctx context.Context, t tenant.ID, name string) (*scope.State, psstore.Meta, error) {
	defer s.read()
	return s.memStore.Read(ctx, t, name)
}

// TestManyParticipants: what a scope knows is prepared for all the names of a call together, so that a name costs what
// its characters cost, and a call that ends stops the reading of them.
func TestManyParticipants(t *testing.T) {
	g := gatewayOf(t, full(t), nil)
	allocated := func(n int) uint64 {
		var before, after runtime.MemStats
		c := participants(call("full", "ciao"), n)
		runtime.ReadMemStats(&before)
		begin(t, g, c)
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}
	if one, many := allocated(1), allocated(200); many > 2*one {
		t.Errorf("a call with one name allocates %d bytes, one with 200 names %d", one, many)
	}

	ctx, cancel := context.WithCancel(context.Background())
	var ended time.Time
	leaving := &readStore{memStore: full(t), read: func() {
		time.AfterFunc(30*time.Millisecond, func() { ended = time.Now(); cancel() })
	}}
	_, err := psgateway.New(psgateway.Options{Store: leaving, Lists: names.Load()}).
		Begin(ctx, participants(call("full", "ciao"), 300_000))
	if code(t, err) != "protection_unavailable" {
		t.Fatalf("a call that ended: %v", err)
	}
	if took := time.Since(ended); took > 2*time.Second {
		t.Errorf("the names of a call that ended were read for %s more", took)
	}
}

// TestHeldDocuments is T-2033 for the 1 MiB of documents of a call, shared by its texts; prose is not held.
func TestHeldDocuments(t *testing.T) {
	s, _ := issued(t, gatewayOf(t, with(nil), nil), "Zanzibar")
	if _, err := s.NewText(false).Feed(strings.Repeat("a ", 1<<21)); err != nil {
		t.Error("prose is held")
	}
	// What may open a token is held for the length of one token at most.
	in := "3 < 4 " + strings.Repeat("a ", 200)
	if out, err := s.NewText(false).Feed(in); err != nil || len(out) < len(in)-token.MaxLen {
		t.Errorf("%d bytes of %d are given at once, %v", len(out), len(in), err)
	}
	half := `{"a":"` + strings.Repeat("a", 600<<10)
	if _, err := s.NewText(false).Feed(half); err != nil {
		t.Fatalf("600 KiB of one document: %v", err)
	}
	if _, err := s.NewText(false).Feed(half); err == nil {
		t.Error("two documents of 600 KiB are held")
	}
}

// reaches says whether part is in any string or slice of bytes reachable from v.
func reaches(v reflect.Value, part string, seen map[uintptr]bool) bool {
	switch v.Kind() {
	case reflect.String:
		return strings.Contains(v.String(), part)
	case reflect.Pointer, reflect.Map:
		if v.IsNil() || seen[v.Pointer()] {
			return false
		}
		seen[v.Pointer()] = true
		if v.Kind() == reflect.Pointer {
			return reaches(v.Elem(), part, seen)
		}
		for it := v.MapRange(); it.Next(); {
			if reaches(it.Key(), part, seen) || reaches(it.Value(), part, seen) {
				return true
			}
		}
	case reflect.Interface:
		return !v.IsNil() && reaches(v.Elem(), part, seen)
	case reflect.Struct:
		// The fake store holds values by design: it is not part of the cache.
		if v.Type().Name() == "memStore" {
			return false
		}
		for i := range v.NumField() {
			if reaches(v.Field(i), part, seen) {
				return true
			}
		}
	case reflect.Slice, reflect.Array:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			b := make([]byte, v.Len())
			for i := range b {
				b[i] = byte(v.Index(i).Uint())
			}
			return strings.Contains(string(b), part)
		}
		for i := range v.Len() {
			if reaches(v.Index(i), part, seen) {
				return true
			}
		}
	}
	return false
}

// TestRecognizerMemory is T-2034.
func TestRecognizerMemory(t *testing.T) {
	const text = "please write to Ada Verdi about the yellow folder"
	w := recognizing(t, map[string]string{"Ada Verdi": "person"})
	s := with(func(p *policy.Policy) { p.Kinds = []canon.Kind{canon.Name} })
	g := gatewayOf(t, s, func(o *psgateway.Options) { o.Recognizer = w.client(t) })
	first := begin(t, g, call("", text)).Texts()[0]
	again := begin(t, g, call("", text)).Texts()[0]
	if w.times("yellow folder") != 1 || first != again || strings.Contains(first, "Ada") {
		t.Fatalf("the text was sent %d times", w.times("yellow folder"))
	}
	// Two policies share the answer.
	s.applied.Policy.ExemptModels, s.applied.ID = []string{"x/y"}, "p2"
	begin(t, g, call("", text))
	if w.times("yellow folder") != 1 {
		t.Error("another policy asks again")
	}
	if reaches(reflect.ValueOf(g), "yellow folder", map[uintptr]bool{}) {
		t.Error("the memory holds characters of a text")
	}
	// Another model: the memory is emptied when its digest is seen.
	w.mu.Lock()
	w.digest = "sha256:" + strings.Repeat("b", 64)
	w.mu.Unlock()
	begin(t, g, call("", "another text"))
	begin(t, g, call("", text))
	if w.times("yellow folder") != 2 {
		t.Errorf("after another model the text was sent %d times in all, want 2", w.times("yellow folder"))
	}
}
