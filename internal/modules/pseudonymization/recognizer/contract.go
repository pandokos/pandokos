package recognizer

import (
	"regexp"
	"strings"
)

// The contract, version 1: JSON over HTTP. A client ignores the members of an answer it does not know.

const (
	pathInfo    = "/v1/info"
	pathAnalyze = "/v1/analyze"

	contractMajor = "1"

	maxAnswerBytes = 4 << 20
)

// What a recognizer says of itself ends in log lines, so only values of these shapes are accepted: none of them
// can hold a sentence.
var (
	reContract  = regexp.MustCompile(`^([0-9]{1,4})\.[0-9]{1,4}$`)
	reDigest    = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	reModelName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)
)

type analyzeRequest struct {
	Texts     []string `json:"texts"`
	TimeoutMS int64    `json:"timeout_ms"`
}

type analyzeAnswer struct {
	Model   wireModel    `json:"model"`
	Results []wireResult `json:"results"`
}

type wireResult struct {
	Spans []wireSpan `json:"spans"`
}

// wireSpan is a span as sent: positions in code points. A member that is absent stays nil.
type wireSpan struct {
	Start *int     `json:"start"`
	End   *int     `json:"end"`
	Kind  *Kind    `json:"kind"`
	Score *float64 `json:"score"`
}

type wireModel struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
}

type infoAnswer struct {
	Contract string `json:"contract"`
	Engine   struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"engine"`
	Model      wireModel `json:"model"`
	Languages  []string  `json:"languages"`
	Kinds      []Kind    `json:"kinds"`
	Parameters struct {
		PartChars   int     `json:"part_chars"`
		PartOverlap int     `json:"part_overlap"`
		PartTokens  int     `json:"part_tokens"`
		Floor       float64 `json:"floor"`
	} `json:"parameters"`
	Limits struct {
		MaxBodyBytes  int `json:"max_body_bytes"`
		MaxTexts      int `json:"max_texts"`
		MaxTextChars  int `json:"max_text_chars"`
		MaxTotalChars int `json:"max_total_chars"`
	} `json:"limits"`
}

// errorOverloaded is the one code of an error answer that changes how a status is read.
const errorOverloaded = "overloaded"

// sameMajor reports whether version is a major.minor of the major version of this client.
func sameMajor(version string) bool {
	m := reContract.FindStringSubmatch(version)
	return m != nil && strings.TrimLeft(m[1], "0") == contractMajor
}
