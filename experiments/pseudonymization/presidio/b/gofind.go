//go:build ignore

// Runs the checked patterns of v0.7 (package pattern) over JSONL lines {"id","text"} read from standard input, and
// writes {"id","all","alone"}: the findings with the six kinds asked together, and with each kind asked on its own.
// Positions are in characters. Run from the root of the repository:
//
//	GOMAXPROCS=2 go run experiments/pseudonymization/presidio/b/gofind.go < in.jsonl > out.jsonl
package main

import (
	"bufio"
	"encoding/json"
	"log"
	"os"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/pattern"
)

type finding struct {
	Start int        `json:"start"`
	End   int        `json:"end"`
	Kind  canon.Kind `json:"kind"`
}

func find(text string, kinds pattern.Kinds) []finding {
	out := []finding{}
	for _, m := range pattern.Find(text, 0, len(text), kinds) {
		start := utf8.RuneCountInString(text[:m.Start])
		out = append(out, finding{start, start + utf8.RuneCountInString(text[m.Start:m.End]), m.Kind})
	}
	return out
}

func main() {
	kinds := []canon.Kind{canon.Email, canon.Phone, canon.TaxCode, canon.IBAN, canon.Card, canon.VAT}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 1<<24)
	out := bufio.NewWriter(os.Stdout)
	enc := json.NewEncoder(out)
	for in.Scan() {
		var line struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(in.Bytes(), &line); err != nil {
			log.Fatal(err)
		}
		alone := []finding{}
		for _, k := range kinds {
			alone = append(alone, find(line.Text, pattern.Of(k))...)
		}
		if err := enc.Encode(map[string]any{"id": line.ID, "all": find(line.Text, pattern.All), "alone": alone}); err != nil {
			log.Fatal(err)
		}
	}
	if err := in.Err(); err != nil {
		log.Fatal(err)
	}
	if err := out.Flush(); err != nil {
		log.Fatal(err)
	}
}
