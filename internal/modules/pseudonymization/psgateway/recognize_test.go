package psgateway

import (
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

// scripted is a recognizer that marks some words wherever they stand whole, and keeps what it was asked.
type scripted struct {
	mu      sync.Mutex
	words   []string
	batches [][]string
	digest  string
	probed  string // what Digest tells: a probe may learn of a model before an answer does
	before  func(ctx context.Context, batch int) error
	options int
}

func (s *scripted) Analyze(ctx context.Context, texts []string, options ...recognizer.AnalyzeOption) (recognizer.Answer, error) {
	s.mu.Lock()
	n := len(s.batches)
	s.batches = append(s.batches, slices.Clone(texts))
	s.options += len(options)
	digest, before := s.digest, s.before
	s.mu.Unlock()
	if before != nil {
		if err := before(ctx, n); err != nil {
			return recognizer.Answer{}, err
		}
	}
	out := recognizer.Answer{Model: recognizer.Model{Name: "m", Digest: digest}}
	for _, text := range texts {
		var spans []recognizer.Span
		for at := 0; at < len(text); {
			found, length := -1, 0
			for _, w := range s.words {
				if i := strings.Index(text[at:], w); i >= 0 && (found < 0 || i < found || i == found && len(w) > length) {
					found, length = i, len(w)
				}
			}
			if found < 0 {
				break
			}
			spans = append(spans, recognizer.Span{Start: at + found, End: at + found + length, Kind: recognizer.Person, Score: .9})
			at += found + length
		}
		out.Results = append(out.Results, recognizer.Result{Spans: spans})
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
	return slices.Concat(s.batches...)
}

func over(s *scripted, o RecognizerOptions) *Recognizer {
	r := NewRecognizer(o)
	r.analyze, r.model = s.Analyze, s.Digest
	return r
}

func analyze(t *testing.T, r *Recognizer, id tenant.ID, texts ...string) [][]recognizer.Span {
	t.Helper()
	answer, err := r.Of(id).Analyze(context.Background(), texts)
	if err != nil {
		t.Fatal(err)
	}
	if len(answer.Results) != len(texts) {
		t.Fatalf("%d results for %d texts", len(answer.Results), len(texts))
	}
	out := make([][]recognizer.Span, len(texts))
	for i, x := range answer.Results {
		out[i] = x.Spans
	}
	return out
}

func held(spans []recognizer.Span, text string) (out []string) {
	for _, s := range spans {
		out = append(out, text[s.Start:s.End])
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
	got := analyze(t, r, tenant.ID{1}, texts...)
	for _, b := range s.batches {
		total := 0
		for _, x := range b {
			total += utf8.RuneCountInString(x)
		}
		if total > batchChars || len(b) > batchTexts || len(b) == 0 {
			t.Errorf("a batch of %d texts and %d characters", len(b), total)
		}
	}
	if len(got[0]) != 0 || !slices.Equal(held(got[1], texts[1]), []string{"Ada"}) || !reflect.DeepEqual(got[1], got[2]) {
		t.Error("results")
	}
	if n := len(s.asked()); n != 603 {
		t.Errorf("%d texts asked: the empty one and a text said twice are not asked", n)
	}
	had := len(s.batches)
	if again := analyze(t, r, tenant.ID{1}, texts...); !reflect.DeepEqual(again, got) || len(s.batches) != had {
		t.Error("what was answered is asked again")
	}
	analyze(t, r, tenant.ID{2}, "Ada è qui")
	if len(s.batches) != had+1 {
		t.Error("the answer of one tenant serves another")
	}
}

func TestOptionsReachTheClient(t *testing.T) {
	s := &scripted{digest: "d1"}
	if _, err := over(s, RecognizerOptions{}).Of(tenant.ID{1}).Analyze(context.Background(), []string{"x"},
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
			got := analyze(t, over(s, RecognizerOptions{}), tenant.ID{1}, text)
			if !slices.Equal(held(got[0], text), []string{name}) || got[0][0].Start != len(before) {
				t.Fatalf("at %d: found %q at %v", at, held(got[0], text), got[0])
			}
		}
	}
}

// What one batch answered stays when a later one fails, and the next call asks only for what is missing.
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
	answer, err := r.Of(tenant.ID{1}).Analyze(context.Background(), texts)
	if !errors.Is(err, recognizer.ErrTimeout) || answer.Results != nil {
		t.Fatalf("%v", err)
	}
	analyze(t, r, tenant.ID{1}, texts...)
	if n := len(s.asked()); n != 6 {
		t.Errorf("%d texts asked for 5 with one failure", n)
	}
}

func TestBadAnswers(t *testing.T) {
	r := NewRecognizer(RecognizerOptions{})
	for what, answer := range map[string][]recognizer.Result{
		"too few":          {},
		"a span past":      {{Spans: []recognizer.Span{{Start: 0, End: 99}}}},
		"a span backwards": {{Spans: []recognizer.Span{{Start: 2, End: 1}}}},
	} {
		r.analyze, r.model = answers{answer}.Analyze, func() string { return "" }
		if _, err := r.Of(tenant.ID{1}).Analyze(context.Background(), []string{"abc"}); !errors.Is(err, recognizer.ErrInvalidResponse) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

type answers struct{ results []recognizer.Result }

func (a answers) Analyze(context.Context, []string, ...recognizer.AnalyzeOption) (recognizer.Answer, error) {
	return recognizer.Answer{Results: a.results}, nil
}

// An answer of another model is not mixed with what was remembered of the one before.
func TestAnotherModel(t *testing.T) {
	s := &scripted{words: []string{"Ada"}, digest: "d1"}
	r := over(s, RecognizerOptions{})
	analyze(t, r, tenant.ID{1}, "Ada Bo")
	s.words, s.digest = []string{"Bo"}, "d2"
	got := analyze(t, r, tenant.ID{1}, "Ada Bo", "new")
	if !slices.Equal(held(got[0], "Ada Bo"), []string{"Bo"}) {
		t.Errorf("found %q in a call that saw the new model", held(got[0], "Ada Bo"))
	}
	if n := len(s.asked()); n != 3 {
		t.Errorf("%d texts asked", n)
	}
	// A probe learns of a model before any answer: nothing of the old one serves.
	s.words, s.digest, s.probed = []string{"Ada"}, "d3", "d3"
	if got := analyze(t, r, tenant.ID{1}, "Ada Bo"); !slices.Equal(held(got[0], "Ada Bo"), []string{"Ada"}) {
		t.Error("an answer of another model from memory")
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
			if _, err := r.Of(tenant.ID{byte(i % 3)}).Analyze(context.Background(), []string{"uno " + strconv.Itoa(i/3), "due"}); err != nil {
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
		_, err := r.Of(tenant.ID{1}).Analyze(first, []string{"a"})
		done <- err
	}()
	<-out
	if _, err := r.Of(tenant.ID{2}).Analyze(second, []string{"b"}); !errors.Is(err, recognizer.ErrTimeout) {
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
	analyze(t, r, tenant.ID{1}, "a", "b")
	analyze(t, r, tenant.ID{1}, "a", "c")
	if hits != 1 || misses != 3 {
		t.Errorf("%d hits, %d misses", hits, misses)
	}
}

// Nothing of a text can be read from a Recognizer, the connections of its client included.
func TestNoTextReachable(t *testing.T) {
	s := &scripted{words: []string{"Ada"}, digest: "d1"}
	r := over(s, RecognizerOptions{})
	analyze(t, r, tenant.ID{1}, "Ada and the yellow folder")
	for _, e := range r.memory.entries {
		x := e.Value.(*remembered)
		if len(x.spans) != 1 || reflect.TypeOf(x.spans[0]).Size() > spanBytes {
			t.Error("an entry holds more than places")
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
		_, err := r.Of(tenant.ID{1}).Analyze(ctx, texts)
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
	if _, err := over(s, RecognizerOptions{}).Of(tenant.ID{1}).Analyze(ctx, []string{"x"}); err != nil || len(s.batches) != 1 {
		t.Errorf("%d batches, %v", len(s.batches), err)
	}
}
