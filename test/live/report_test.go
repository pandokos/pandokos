package live

import (
	"math"
	"strings"
	"testing"
)

func arm(cases, done, altered, refused int) Arm {
	a := Arm{Name: "prose", Model: "model-x", Cases: cases, Done: done}
	for i := range done {
		j := Judged{Case: "copies/2000/case-" + string(rune('a'+i%26))}
		if i < altered {
			j.Verdict = Judge(Reply{Texts: []string{"NOME_7"}})
		} else if i < altered+refused {
			j.Verdict = Judge(Reply{Refused: true})
		}
		a.Answers = append(a.Answers, j)
	}
	return a
}

func TestWilson(t *testing.T) {
	for _, c := range []struct {
		k, n      int
		low, high float64
	}{{0, 600, 0, .006362}, {2, 600, .000915, .012071}, {50, 100, .403832, .596168}, {0, 0, 0, 1}} {
		low, high := Wilson(c.k, c.n)
		if math.Abs(low-c.low) > 1e-5 || math.Abs(high-c.high) > 1e-5 {
			t.Errorf("%d of %d: %f %f", c.k, c.n, low, high)
		}
	}
}

func TestOutcome(t *testing.T) {
	for _, c := range []struct {
		a    Arm
		want string
	}{
		{arm(600, 600, 0, 0), "passes"},
		{arm(600, 600, 2, 0), "passes"},
		{arm(600, 600, 3, 0), "fails"},
		{arm(600, 600, 2, 1), "fails"},
		{arm(600, 599, 0, 0), "not complete"},
		{arm(600, 10, 3, 0), "fails"},
		{arm(0, 0, 0, 0), "not complete"},
	} {
		if got := c.a.Outcome(); got != c.want {
			t.Errorf("%d of %d, %d judged: %s, want %s", c.a.Done, c.a.Cases, len(c.a.Answers), got, c.want)
		}
	}
}

func TestReport(t *testing.T) {
	var b strings.Builder
	if err := WriteReport(&b, []Arm{arm(600, 600, 1, 1), arm(600, 0, 0, 0)}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"| prose | model-x | 600 of 600 | 600 | 2 | 1 | 0 | 0.33% | 0.09% to 1.21% | passes |",
		"| prose | model-x | 0 of 600 | 0 | 0 | 0 | 0 | - | - | not complete |",
		"- prose, model-x, copies/2000/case-a: NOME_7",
		"- prose, model-x, copies/2000/case-b: refused",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no line %q in\n%s", want, b.String())
		}
	}
	if strings.Contains(b.String(), "case-c") {
		t.Errorf("a right answer is listed:\n%s", b.String())
	}
}

// An answer cut at the limit with nothing to judge is no clean answer: it is counted apart and is not in the share.
func TestAnAnswerCutWithNoTextIsCountedApart(t *testing.T) {
	for name, c := range map[string]struct {
		reply Reply
		empty bool
	}{
		"cut with nothing":   {Reply{Texts: []string{"", " \n"}, Cut: true}, true},
		"cut with a text":    {Reply{Texts: []string{"Ciao"}, Cut: true}, false},
		"cut with arguments": {Reply{Texts: []string{""}, Arguments: []string{"{}"}, Cut: true}, false},
		"cut and altered":    {Reply{NotRestored: 1, Cut: true}, false},
		"empty and not cut":  {Reply{Texts: []string{""}}, false},
	} {
		if got := Judge(c.reply); got.Empty != c.empty {
			t.Errorf("%s: %+v", name, got)
		}
	}
	arm := Arm{Name: "prose", Model: "m", Cases: 3, Done: 3, Answers: []Judged{{Case: "a"}, {Case: "b", Verdict: Verdict{Empty: true}},
		{Case: "c", Verdict: Verdict{Altered: true, NotRestored: 1}}}}
	var out strings.Builder
	if err := WriteReport(&out, []Arm{arm}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"| prose | m | 3 of 3 | 2 | 1 | 0 | 1 | 50.00% |", "Cut with no text", "Reasoning is not judged"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
	// An arm of which nothing is left to judge has not passed.
	arm.Answers = []Judged{{Case: "a", Verdict: Verdict{Empty: true}}}
	if got := arm.Outcome(); got != "not complete" {
		t.Errorf("%s", got)
	}
}

// An arm of which fewer answers are judged than it has cases has not passed.
func TestAnArmWithFewerJudgedAnswersThanCasesIsNotComplete(t *testing.T) {
	arm := Arm{Cases: 3, Done: 3, Answers: []Judged{{Case: "a"}, {Case: "b"}, {Case: "c", Verdict: Verdict{Empty: true}}}}
	if got := arm.Outcome(); got != "not complete" {
		t.Errorf("2 judged of 3 cases: %s", got)
	}
	arm.Answers = append(arm.Answers, Judged{Case: "c"})
	if got := arm.Outcome(); got != "passes" {
		t.Errorf("3 judged of 3 cases: %s", got)
	}
}
