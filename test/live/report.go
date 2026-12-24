package live

import (
	"fmt"
	"io"
	"math"
	"strings"
)

// MaxAltered is the most altered answers with which an arm passes.
const MaxAltered = 2

// Judged is the verdict of one answer of a case.
type Judged struct {
	Case string
	Verdict
}

// Arm is one part of the corpus on one model. Done is the number of its cases that got every answer: a case can
// give more than one answer, so the answers alone do not say that the arm is complete.
type Arm struct {
	Name, Model string
	Cases, Done int
	Answers     []Judged
}

// Wilson is the 95% interval of a share of k in n.
func Wilson(k, n int) (low, high float64) {
	if n == 0 {
		return 0, 1
	}
	const z = 1.959964
	p, m := float64(k)/float64(n), float64(n)
	middle := p + z*z/(2*m)
	half := z * math.Sqrt(p*(1-p)/m+z*z/(4*m*m))
	d := 1 + z*z/m
	return max(0, (middle-half)/d), min(1, (middle+half)/d)
}

func (a Arm) counts() (altered, refused int) {
	for _, j := range a.Answers {
		if j.Altered {
			altered++
		}
		if j.Refused {
			refused++
		}
	}
	return altered, refused
}

// Outcome is "passes", "fails" or "not complete". An arm with too many altered answers fails, complete or not.
func (a Arm) Outcome() string {
	altered, _ := a.counts()
	switch {
	case altered > MaxAltered:
		return "fails"
	case a.Cases == 0 || a.Done < a.Cases:
		return "not complete"
	}
	return "passes"
}

// WriteReport writes the report of the arms: a table, then every altered answer, the refused ones told apart. The
// interval is reported and does not decide.
func WriteReport(w io.Writer, arms []Arm) error {
	var table, list strings.Builder
	fmt.Fprintf(&table, "# Altered tokens with real models\n\n"+
		"An arm passes with at most %d altered answers. A refusal by the product counts as altered.\n\n"+
		"| Arm | Model | Cases | Answers | Altered | of which refused | Share | 95%% interval (Wilson) | Result |\n"+
		"|---|---|---|---|---|---|---|---|---|\n", MaxAltered)
	for _, a := range arms {
		altered, refused := a.counts()
		share, interval := "-", "-"
		if n := len(a.Answers); n > 0 {
			low, high := Wilson(altered, n)
			share = fmt.Sprintf("%.2f%%", 100*float64(altered)/float64(n))
			interval = fmt.Sprintf("%.2f%% to %.2f%%", 100*low, 100*high)
		}
		fmt.Fprintf(&table, "| %s | %s | %d of %d | %d | %d | %d | %s | %s | %s |\n",
			a.Name, a.Model, a.Done, a.Cases, len(a.Answers), altered, refused, share, interval, a.Outcome())
		for _, j := range a.Answers {
			if !j.Altered {
				continue
			}
			var why []string
			if j.Refused {
				why = append(why, "refused")
			}
			if j.NotRestored > 0 {
				why = append(why, fmt.Sprintf("%d reported by the product", j.NotRestored))
			}
			why = append(why, j.Found...)
			fmt.Fprintf(&list, "- %s, %s, %s: %s\n", a.Name, a.Model, j.Case, strings.Join(why, "; "))
		}
	}
	_, err := fmt.Fprintf(w, "%s\n## Altered answers\n\n%s", table.String(), list.String())
	return err
}
