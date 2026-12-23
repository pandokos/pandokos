package main

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestSets holds that the committed sets are what the generator writes, and that each has the size and the values
// that the measures ask of it (the design of sprint 16.1, section 7).
func TestSets(t *testing.T) {
	t.Chdir("../../..")
	for set := range sets {
		t.Run(set, func(t *testing.T) {
			want, err := lines(set)
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(dir, "corpus", set+".jsonl"))
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("corpus/%s.jsonl is not what go run ./test/recognizer/gen %s writes: %v", set, set, err)
			}
			rows, err := sets[set]()
			if err != nil {
				t.Fatal(err)
			}
			names, addresses := 0, 0
			for _, r := range rows {
				text := []rune(r.Text)
				if strings.ContainsAny(r.Text, "{}") && set != "long" {
					t.Fatalf("%s: a place left empty", r.ID)
				}
				if slot.MatchString(r.Text) {
					t.Fatalf("%s: a place left empty", r.ID)
				}
				for _, e := range r.Entities {
					if e.Start < 0 || e.End <= e.Start || e.End > len(text) || strings.TrimSpace(string(text[e.Start:e.End])) == "" {
						t.Fatalf("%s: entity %+v", r.ID, e)
					}
					if e.Label == "person" {
						names++
					} else {
						addresses++
					}
				}
			}
			switch set {
			case "final":
				if names < 1000 || addresses < 1000 {
					t.Errorf("%d names and %d addresses, want at least 1,000 of each", names, addresses)
				}
			case "long":
				if len(rows) != 60 || slices.ContainsFunc(rows, func(r row) bool { return utf8.RuneCountInString(r.Text) > 20000 }) {
					t.Errorf("%d texts, or one over the limit of the recognizer", len(rows))
				}
			case "medical":
				if len(rows) != 300 || names+addresses != 0 {
					t.Errorf("%d sentences with %d values", len(rows), names+addresses)
				}
			case "alphabets":
				if len(rows) != 200 || names != 200 {
					t.Errorf("%d messages with %d names", len(rows), names)
				}
			}
		})
	}
}

// TestSample holds that the checked sample is 100 lines of each of three halves, each with a verdict, and that its
// lines of tuning and holdout are rows of the corpus.
func TestSample(t *testing.T) {
	t.Chdir("../../..")
	texts := map[string]string{}
	for _, set := range []string{"tuning", "holdout"} {
		rows, err := corpus(set)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			texts[set+":"+r.ID] = r.Text
		}
	}
	f, err := os.Open(filepath.Join(dir, "review", "sample.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	count, verdicts := map[string]int{}, map[string]int{}
	s := bufio.NewScanner(f)
	for n := 0; s.Scan(); n++ {
		if n == 0 {
			continue // the names of the columns
		}
		fields := strings.Split(s.Text(), "\t")
		if len(fields) != 5 {
			t.Fatalf("line %d: %d columns", n+1, len(fields))
		}
		set, _, _ := strings.Cut(fields[0], ":")
		count[set]++
		verdicts[fields[3]]++
		if want, ok := texts[fields[0]]; set != "test" && (!ok || strings.Join(strings.Fields(want), " ") != strings.Join(strings.Fields(strings.ReplaceAll(fields[1], `\n`, "\n")), " ")) {
			t.Errorf("%s is not that row of the corpus", fields[0])
		}
	}
	if count["tuning"] != 100 || count["test"] != 100 || count["holdout"] != 100 || verdicts["ok"]+verdicts["unnatural"]+verdicts["wrong"] != 300 {
		t.Errorf("lines %v, verdicts %v", count, verdicts)
	}
}
