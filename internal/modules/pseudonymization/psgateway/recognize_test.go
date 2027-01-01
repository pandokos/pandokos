package psgateway

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// scripted is a recognizer that finds some words as persons wherever they stand, and keeps what it was asked.
type scripted struct {
	mu      sync.Mutex
	words   []string
	batches []recognizer.Question
	digest  string
	probed  string // what Digest tells: a probe may learn of a digest before an answer does
	before  func(ctx context.Context, batch int) error
	options int
}

func (s *scripted) Ask(ctx context.Context, q recognizer.Question, options ...recognizer.AskOption) (recognizer.Answer, error) {
	s.mu.Lock()
	n := len(s.batches)
	s.batches = append(s.batches, q)
	s.options += len(options)
	digest, before := s.digest, s.before
	s.mu.Unlock()
	if before != nil {
		if err := before(ctx, n); err != nil {
			return recognizer.Answer{}, err
		}
	}
	out := recognizer.Answer{Digest: digest}
	for i, text := range q.Texts {
		var result recognizer.Result
		for at := 0; at < len(text) && slices.Contains(q.Kinds, "person"); {
			found, length := -1, 0
			for _, w := range s.words {
				if i := strings.Index(text[at:], w); i >= 0 && (found < 0 || i < found || i == found && len(w) > length) {
					found, length = i, len(w)
				}
			}
			if found < 0 {
				break
			}
			result.Findings = append(result.Findings, recognizer.Finding{Start: at + found, End: at + found + length, Kind: "person",
				Parts: []recognizer.Part{{Start: at + found, End: at + found + length, Role: recognizer.Name}}})
			at += found + length
		}
		// A candidate is a name when it is one of the words.
		if q.Candidates != nil {
			for _, c := range q.Candidates[i] {
				v := recognizer.VerdictNotAName
				if slices.Contains(s.words, text[c.Start:c.End]) {
					v = recognizer.VerdictName
				}
				result.Verdicts = append(result.Verdicts, v)
			}
		}
		out.Results = append(out.Results, result)
	}
	return out, nil
}

func (s *scripted) Digest() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.probed
}

func (s *scripted) asked() (texts []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, q := range s.batches {
		texts = append(texts, q.Texts...)
	}
	return texts
}

func over(s *scripted, o RecognizerOptions) *Recognizer {
	r := NewRecognizer(o)
	r.ask, r.digest = s.Ask, s.Digest
	return r
}

// persons is a question of these texts for persons.
func persons(texts ...string) recognizer.Question {
	return recognizer.Question{Texts: texts, Kinds: []string{"person"}}
}

func answered(t *testing.T, r *Recognizer, id tenant.ID, q recognizer.Question) []recognizer.Result {
	t.Helper()
	answer, err := r.Of(id).Ask(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if len(answer.Results) != len(q.Texts) {
		t.Fatalf("%d results for %d texts", len(answer.Results), len(q.Texts))
	}
	return answer.Results
}

func held(result recognizer.Result, text string) (out []string) {
	for _, f := range result.Findings {
		out = append(out, text[f.Start:f.End])
	}
	return out
}

func TestNoRecognizer(t *testing.T) {
	if a := NewRecognizer(RecognizerOptions{}).Of(tenant.ID{1}); a != nil {
		t.Error("without a client there is something to ask")
	}
}

func TestBatches(t *testing.T) {
	s := &scripted{words: []string{"Ada"}, digest: "d1"}
	r := over(s, RecognizerOptions{})
	texts := []string{"", "Ada è qui", "Ada è qui", strings.Repeat("é", 2000), strings.Repeat("à", 2000)}
	for i := range 600 {
		texts = append(texts, "messaggio "+strconv.Itoa(i))
	}
	q := persons(texts...)
	q.Language, q.Country = "it", "IT"
	got := answered(t, r, tenant.ID{1}, q)
	for _, b := range s.batches {
		total := 0
		for _, x := range b.Texts {
			total += utf8.RuneCountInString(x)
		}
		if total > batchChars || len(b.Texts) > batchTexts || len(b.Texts) == 0 {
			t.Errorf("a batch of %d texts and %d characters", len(b.Texts), total)
		}
		if !slices.Equal(b.Kinds, q.Kinds) || b.Language != "it" || b.Country != "IT" || b.Candidates != nil {
			t.Error("a batch does not ask what the call asks")
		}
	}
	if len(got[0].Findings) != 0 || !slices.Equal(held(got[1], texts[1]), []string{"Ada"}) || !reflect.DeepEqual(got[1], got[2]) {
		t.Error("results")
	}
	if n := len(s.asked()); n != 603 {
		t.Errorf("%d texts asked: the empty one and a text said twice are not asked", n)
	}
	had := len(s.batches)
	if again := answered(t, r, tenant.ID{1}, q); !reflect.DeepEqual(again, got) || len(s.batches) != had {
		t.Error("what was answered is asked again")
	}
	q.Texts = []string{"Ada è qui"}
	answered(t, r, tenant.ID{2}, q)
	if len(s.batches) != had+1 {
		t.Error("the answer of one tenant serves another")
	}
	q.Language = "en"
	answered(t, r, tenant.ID{1}, q)
	if len(s.batches) != had+2 {
		t.Error("the answer in one language serves another")
	}
}

// A text said twice with different candidates is two questions, and each candidate has its verdict.
func TestCandidatesTravel(t *testing.T) {
	s := &scripted{words: []string{"Ada"}, digest: "d1"}
	r := over(s, RecognizerOptions{})
	long := strings.Repeat("parola ", 900) + "Ada e Bo"
	q := recognizer.Question{Texts: []string{"Ada e Bo", "Ada e Bo", long, ""}, Candidates: [][]recognizer.Candidate{
		{{Start: 0, End: 3}}, {{Start: 6, End: 8}},
		{{Start: len(long) - 8, End: len(long) - 5}, {Start: len(long) - 2, End: len(long)}}, nil,
	}}
	got := answered(t, r, tenant.ID{1}, q)
	const name, not = recognizer.VerdictName, recognizer.VerdictNotAName
	for i, want := range [][]recognizer.Verdict{{name}, {not}, {name, not}, nil} {
		if !slices.Equal(got[i].Verdicts, want) {
			t.Errorf("text %d: verdicts %v", i, got[i].Verdicts)
		}
	}
	for _, b := range s.batches {
		for i, text := range b.Texts {
			var candidates []recognizer.Candidate
			if b.Candidates != nil {
				candidates = b.Candidates[i]
			}
			for _, c := range candidates {
				if w := text[c.Start:c.End]; w != "Ada" && w != "Bo" {
					t.Error("a candidate does not follow its text where it is cut")
				}
			}
		}
	}
}

func TestOptionsReachTheClient(t *testing.T) {
	s := &scripted{digest: "d1"}
	if _, err := over(s, RecognizerOptions{}).Of(tenant.ID{1}).Ask(context.Background(), persons("x"),
		recognizer.WithRequestID("r")); err != nil || s.options != 1 {
		t.Error("the request ID is lost")
	}
}

// A name at any place around a cut is found once, whole, with multi-byte characters before it.
func TestNoNameLostAtACut(t *testing.T) {
	const name = "Zoë Qörvel"
	s := &scripted{words: []string{name, "Zoë", "Qörvel"}, digest: "d1"}
	for at := batchChars - 450; at < batchChars+20; at++ {
		for _, filler := range []string{"è ", "漢"} {
			before := strings.Repeat(filler, at)
			before = string([]rune(before)[:at-1]) + " "
			text := before + name + " " + strings.Repeat("ù ", 600)
			got := answered(t, over(s, RecognizerOptions{}), tenant.ID{1}, persons(text))
			if !slices.Equal(held(got[0], text), []string{name}) || got[0].Findings[0].Start != len(before) {
				t.Fatalf("at %d: found %q", at, held(got[0], text))
			}
		}
	}
}

// T-2752: what was answered stays when the call ends at its time, and the next one asks only for what is missing.
func TestPartialResultsStay(t *testing.T) {
	s := &scripted{digest: "d1", before: func(_ context.Context, n int) error {
		if n == 2 {
			return &recognizer.Error{Err: recognizer.ErrTimeout}
		}
		return nil
	}}
	r := over(s, RecognizerOptions{})
	var texts []string
	for i := range 5 {
		texts = append(texts, strconv.Itoa(i)+strings.Repeat(" a", 1000))
	}
	answer, err := r.Of(tenant.ID{1}).Ask(context.Background(), persons(texts...))
	if !errors.Is(err, recognizer.ErrTimeout) || answer.Results != nil {
		t.Fatalf("%v", err)
	}
	answered(t, r, tenant.ID{1}, persons(texts...))
	if n := len(s.asked()); n != 6 {
		t.Errorf("%d texts asked for 5 with one failure", n)
	}
}

func TestBadAnswers(t *testing.T) {
	r := NewRecognizer(RecognizerOptions{})
	one := func(f recognizer.Finding) []recognizer.Result {
		return []recognizer.Result{{Findings: []recognizer.Finding{f}, Verdicts: []recognizer.Verdict{0}}}
	}
	q := persons("abc")
	q.Candidates = [][]recognizer.Candidate{{{Start: 0, End: 3}}}
	for what, results := range map[string][]recognizer.Result{
		"too few":             {},
		"a finding past":      one(recognizer.Finding{Start: 0, End: 99, Kind: "person"}),
		"a finding backwards": one(recognizer.Finding{Start: 2, End: 1, Kind: "person"}),
		"a part outside":      one(recognizer.Finding{Start: 0, End: 2, Kind: "person", Parts: []recognizer.Part{{Start: 0, End: 3}}}),
		"no verdict":          {{}},
	} {
		r.ask, r.digest = answers{results}.Ask, func() string { return "" }
		if _, err := r.Of(tenant.ID{1}).Ask(context.Background(), q); !errors.Is(err, recognizer.ErrInvalidResponse) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

type answers struct{ results []recognizer.Result }

func (a answers) Ask(context.Context, recognizer.Question, ...recognizer.AskOption) (recognizer.Answer, error) {
	return recognizer.Answer{Results: a.results}, nil
}

// An answer of another digest is not mixed with what was remembered of the one before.
func TestAnotherDigest(t *testing.T) {
	s := &scripted{words: []string{"Ada"}, digest: "d1"}
	r := over(s, RecognizerOptions{})
	answered(t, r, tenant.ID{1}, persons("Ada Bo"))
	s.words, s.digest = []string{"Bo"}, "d2"
	got := answered(t, r, tenant.ID{1}, persons("Ada Bo", "new"))
	if !slices.Equal(held(got[0], "Ada Bo"), []string{"Bo"}) {
		t.Errorf("found %q in a call that saw the new digest", held(got[0], "Ada Bo"))
	}
	if n := len(s.asked()); n != 3 {
		t.Errorf("%d texts asked", n)
	}
	// A probe learns of a digest before any answer: nothing of the old one serves.
	s.words, s.digest, s.probed = []string{"Ada"}, "d3", "d3"
	answer, err := r.Of(tenant.ID{1}).Ask(context.Background(), persons("Ada Bo"))
	if err != nil || answer.Digest != "d3" || !slices.Equal(held(answer.Results[0], "Ada Bo"), []string{"Ada"}) {
		t.Error("an answer of another digest from memory")
	}
}

func TestOneLimitForTheProcess(t *testing.T) {
	var mu sync.Mutex
	out, most := 0, 0
	s := &scripted{digest: "d1", before: func(context.Context, int) error {
		mu.Lock()
		out++
		most = max(most, out)
		mu.Unlock()
		time.Sleep(2 * time.Millisecond)
		mu.Lock()
		out--
		mu.Unlock()
		return nil
	}}
	r := over(s, RecognizerOptions{})
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			// The same texts for two tenants at once: each gets its own answer. Run with -race.
			if _, err := r.Of(tenant.ID{byte(i % 3)}).Ask(context.Background(), persons("uno "+strconv.Itoa(i/3), "due")); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if most != defaultConcurrency {
		t.Errorf("%d requests at once", most)
	}
}

// A caller that goes away while it waits, or while its batch is out, leaves no turn taken and no goroutine.
func TestCallerGoesAway(t *testing.T) {
	out := make(chan struct{}, 8)
	s := &scripted{digest: "d1", before: func(ctx context.Context, _ int) error {
		out <- struct{}{}
		<-ctx.Done()
		return &recognizer.Error{Err: recognizer.ErrTimeout}
	}}
	r := over(s, RecognizerOptions{Concurrency: 1})
	before := runtime.NumGoroutine()
	first, stop := context.WithCancel(context.Background())
	second, giveUp := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer giveUp()
	done := make(chan error)
	go func() {
		_, err := r.Of(tenant.ID{1}).Ask(first, persons("a"))
		done <- err
	}()
	<-out
	if _, err := r.Of(tenant.ID{2}).Ask(second, persons("b")); !errors.Is(err, recognizer.ErrTimeout) {
		t.Errorf("a wait out of time: %v", err)
	}
	stop()
	if err := <-done; err == nil {
		t.Error("no error")
	}
	until(t, func() bool { return runtime.NumGoroutine() <= before })
	if r.turns.free != 1 || len(r.turns.waiting) != 0 || len(s.batches) != 1 {
		t.Errorf("%d free, %d waiting, %d batches", r.turns.free, len(r.turns.waiting), len(s.batches))
	}
}

func TestCounted(t *testing.T) {
	var hits, misses int
	r := over(&scripted{digest: "d1"}, RecognizerOptions{Counted: func(h, m int) { hits, misses = hits+h, misses+m }})
	answered(t, r, tenant.ID{1}, persons("a", "b"))
	answered(t, r, tenant.ID{1}, persons("a", "c"))
	if hits != 1 || misses != 3 {
		t.Errorf("%d hits, %d misses", hits, misses)
	}
}

// Nothing of a text can be read from a Recognizer, the connections of its client included.
func TestNoTextReachable(t *testing.T) {
	s := &scripted{words: []string{"Ada"}, digest: "d1"}
	r := over(s, RecognizerOptions{})
	answered(t, r, tenant.ID{1}, persons("Ada and the yellow folder"))
	if len(r.memory.entries) != 1 {
		t.Fatalf("%d entries", len(r.memory.entries))
	}
	for _, e := range r.memory.entries {
		x := e.Value.(*remembered)
		for _, word := range []string{"Ada", "yellow", "folder"} {
			if bytes.Contains(x.sealed, []byte(word)) {
				t.Error("an entry holds a character of the text")
			}
		}
	}
}

// Near the end of the time of a call no batch is started that could not be answered: what was asked is kept, and
// each call asks for something new, so calls made again get to the end.
func TestNoBatchThatWouldBeCutOff(t *testing.T) {
	const batch = 200 * time.Millisecond // long against a pause of a machine at work
	var cutOff, answered int
	s := &scripted{digest: "d1", before: func(ctx context.Context, _ int) error {
		select {
		case <-time.After(batch):
			answered++
			return nil
		case <-ctx.Done():
			cutOff++
			return &recognizer.Error{Err: recognizer.ErrTimeout}
		}
	}}
	r := over(s, RecognizerOptions{})
	var texts []string
	for i := range 8 {
		texts = append(texts, strconv.Itoa(i)+strings.Repeat(" a", 1400))
	}
	for attempt := 1; ; attempt++ {
		had := answered
		ctx, cancel := context.WithTimeout(context.Background(), 5*batch/2)
		_, err := r.Of(tenant.ID{1}).Ask(ctx, persons(texts...))
		cancel()
		if err == nil {
			break
		}
		if !errors.Is(err, recognizer.ErrTimeout) || answered == had || attempt > 8 {
			t.Fatalf("attempt %d: %d batches more, %v", attempt, answered-had, err)
		}
	}
	if cutOff != 0 || answered != len(texts) {
		t.Errorf("%d batches cut off, %d answered for %d", cutOff, answered, len(texts))
	}
}

// atItsDeadline is a context with no time left that has not ended yet.
type atItsDeadline struct{ context.Context }

func (atItsDeadline) Deadline() (time.Time, bool) { return time.Now(), true }

// The first batch of a call is asked for whatever time is left, so that a slow batch before does not stop all.
func TestFirstBatchIsAlwaysAsked(t *testing.T) {
	s := &scripted{digest: "d1"}
	ctx := atItsDeadline{context.Background()}
	if _, err := over(s, RecognizerOptions{}).Of(tenant.ID{1}).Ask(ctx, persons("x")); err != nil || len(s.batches) != 1 {
		t.Errorf("%d batches, %v", len(s.batches), err)
	}
}
