package wire

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Recording is one stream recorded from a provider, with the values its tokens stand for.
type Recording struct {
	Name     string // folder and file, without the extension
	Protocol string // "messages", "chat" or "responses"
	Body     []byte
	Values   map[string]string // "NAME_1" to the value
}

// Recordings reads the streams recorded for the trial of rewriting streams, copied into testdata: no code reads
// the folder of the trials. Their answers are of requests with invented people.
func Recordings() ([]Recording, error) {
	_, self, _, _ := runtime.Caller(0)
	dir := filepath.Join(filepath.Dir(self), "testdata", "streams")
	files, err := filepath.Glob(filepath.Join(dir, "*", "*.sse"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var out []Recording
	for _, f := range files {
		folder := filepath.Base(filepath.Dir(f))
		r := Recording{Name: folder + "/" + strings.TrimSuffix(filepath.Base(f), ".sse"),
			Protocol: folder[strings.LastIndexByte(folder, '-')+1:]}
		if r.Body, err = os.ReadFile(f); err != nil {
			return nil, err
		}
		raw, err := os.ReadFile(strings.TrimSuffix(f, ".sse") + ".json")
		if err != nil {
			return nil, err
		}
		var meta struct {
			Values map[string]string `json:"values"`
		}
		if err := json.Unmarshal(raw, &meta); err != nil {
			return nil, fmt.Errorf("%s: %w", r.Name, err)
		}
		r.Values = meta.Values
		out = append(out, r)
	}
	if len(out) != 38 {
		return nil, fmt.Errorf("%d recorded streams, want 38", len(out))
	}
	return out, nil
}
