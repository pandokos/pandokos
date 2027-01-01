package recognizer

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

const (
	pathInfo2      = "/v2/info"
	contractMajor2 = "2"
)

// The names of a catalogue are those a question may carry, so only these shapes are accepted.
var (
	reKind     = regexp.MustCompile(`^[a-z][a-z_]{0,39}$`)
	reLanguage = regexp.MustCompile(`^[a-z]{2,3}$`)
	reCountry  = regexp.MustCompile(`^[A-Z]{2}$`)
	rePair     = regexp.MustCompile(`^([a-z]{2,3})-([A-Z]{2})$`)
)

// Catalogue is what a recognizer of version 2 says of itself. Its maps and lists are shared: they are only read.
type Catalogue struct {
	Contract  string
	Engine    Engine
	Digest    string // of everything an answer depends on
	Model     Model
	Languages map[string]Language
	Countries []string
	Kinds     map[string]KindInfo
	Limits    CatalogueLimits
}

// Language says what a recognizer can do in a language.
type Language struct {
	Roles   bool `json:"roles"`   // first names are told from surnames
	Similar bool `json:"similar"` // words that look like a known one can be judged
}

// KindInfo says how well a kind is found, and where.
type KindInfo struct {
	Level     string // "measured" or "declared"
	Measured  []Pair
	Countries []string // nil for a kind that is not national
}

// Pair is a language in a country.
type Pair struct{ Language, Country string }

// CatalogueLimits are those of one request.
type CatalogueLimits struct{ MaxBodyBytes, MaxTexts, MaxTextChars, MaxTotalChars, MaxCandidates int }

type catalogueAnswer struct {
	Contract string `json:"contract"`
	Engine   struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"engine"`
	Digest    string              `json:"digest"`
	Model     wireModel           `json:"model"`
	Languages map[string]Language `json:"languages"`
	Countries []string            `json:"countries"`
	Kinds     map[string]struct {
		Level     string   `json:"level"`
		Measured  []string `json:"measured"`
		Countries []string `json:"countries"`
	} `json:"kinds"`
	Limits struct {
		MaxBodyBytes  int `json:"max_body_bytes"`
		MaxTexts      int `json:"max_texts"`
		MaxTextChars  int `json:"max_text_chars"`
		MaxTotalChars int `json:"max_total_chars"`
		MaxCandidates int `json:"max_candidates"`
	} `json:"limits"`
}

// ReadCatalogue asks GET /v2/info, checks the contract and, if pinned, the digest, and holds the answer. A failed
// reading leaves what was held.
func (c *Client) ReadCatalogue(ctx context.Context) (Catalogue, error) {
	ctx, cancel := context.WithTimeout(ctx, c.o.RequestTimeout)
	defer cancel()
	data, err := c.do(ctx, http.MethodGet, pathInfo2, nil, "")
	if err != nil {
		return Catalogue{}, ofVersion2(err)
	}
	catalogue, err := decodeCatalogue(data)
	if err != nil {
		return Catalogue{}, &Error{Err: err, Status: http.StatusOK}
	}
	if err := c.acceptDigest(ctx, catalogue.Digest); err != nil {
		return Catalogue{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.held = &catalogue
	return catalogue, nil
}

// Catalogue is the last one read; false when none is held.
func (c *Client) Catalogue() (Catalogue, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.held == nil {
		return Catalogue{}, false
	}
	return *c.held, true
}

// drop forgets the catalogue held.
func (c *Client) drop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.held = nil
}

// acceptDigest refuses a digest that is not the pinned one, and reports once each change of it.
func (c *Client) acceptDigest(ctx context.Context, digest string) error {
	if c.o.ModelDigest != "" && !strings.EqualFold(digest, c.o.ModelDigest) {
		return &Error{Err: ErrDigest, Status: http.StatusOK}
	}
	c.mu.Lock()
	previous := c.digest
	c.digest = digest
	c.mu.Unlock()
	if previous != "" && previous != digest && c.o.Logger != nil {
		c.o.Logger.WarnContext(ctx, "recognizer changed", "previous_digest", previous, "digest", digest)
	}
	return nil
}

// decodeCatalogue checks an answer of /v2/info. The contract is read first: another major version may have another
// shape.
func decodeCatalogue(data []byte) (Catalogue, error) {
	var head struct {
		Contract string `json:"contract"`
	}
	if document(data, &head) != nil {
		return Catalogue{}, ErrInvalidResponse
	}
	if m := reContract.FindStringSubmatch(head.Contract); m == nil || strings.TrimLeft(m[1], "0") != contractMajor2 {
		return Catalogue{}, ErrContract
	}
	var a catalogueAnswer
	if document(data, &a) != nil {
		return Catalogue{}, ErrInvalidResponse
	}
	model, ok := modelOf(a.Model)
	l := a.Limits
	if !ok || !reDigest.MatchString(a.Digest) || a.Languages == nil || a.Countries == nil || a.Kinds == nil ||
		min(l.MaxBodyBytes, l.MaxTexts, l.MaxTextChars, l.MaxTotalChars, l.MaxCandidates) <= 0 ||
		!all(reCountry, a.Countries) {
		return Catalogue{}, ErrInvalidResponse
	}
	for language := range a.Languages {
		if !reLanguage.MatchString(language) {
			return Catalogue{}, ErrInvalidResponse
		}
	}
	kinds := make(map[string]KindInfo, len(a.Kinds))
	for name, k := range a.Kinds {
		if !reKind.MatchString(name) || k.Level != "measured" && k.Level != "declared" ||
			!all(rePair, k.Measured) || !all(reCountry, k.Countries) {
			return Catalogue{}, ErrInvalidResponse
		}
		info := KindInfo{Level: k.Level, Countries: k.Countries}
		for _, pair := range k.Measured {
			m := rePair.FindStringSubmatch(pair)
			info.Measured = append(info.Measured, Pair{Language: m[1], Country: m[2]})
		}
		kinds[name] = info
	}
	return Catalogue{
		Contract: a.Contract, Engine: Engine(a.Engine), Digest: a.Digest, Model: model,
		Languages: a.Languages, Countries: a.Countries, Kinds: kinds, Limits: CatalogueLimits(a.Limits),
	}, nil
}

// all reports whether every value has the form.
func all(form *regexp.Regexp, values []string) bool {
	return !slices.ContainsFunc(values, func(v string) bool { return !form.MatchString(v) })
}
