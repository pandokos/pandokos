package detect_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// fuzzKnown are the values a scope may hold in FuzzFind, as they are registered: a bit of an argument chooses each.
var fuzzKnown = []struct {
	kind  canon.Kind
	label string
	value string
}{
	{canon.Name, "", "Zzyzx"},
	{canon.Name, "", "Qw\u00ebrtj\u00f2"},
	{canon.Email, "", "zed.quokka@example.org"},
	{canon.Phone, "", "+39 347 765 4321"},
	{canon.IBAN, "", "IT60 X054 2811 1010 0000 0123 456"},
	{canon.Address, "", "via delle Zzyzx, 12"},
	{canon.Other, "CODE", "PR-998877"},
	{canon.Other, "PROJECT", "\u5317\u6597 zefiro"},
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// answering is a recognizer in memory. For each text it gives the spans that marks describe, in code points, three
// bytes each: the gap from the span before, the length, and the kind and score. A span may pass the end of the text
// when the high bit of its third byte is set, which the client must refuse.
func answering(marks []byte) detect.Analyzer {
	respond := func(r *http.Request) (*http.Response, error) {
		var request struct{ Texts []string }
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			return nil, err
		}
		results := make([]any, 0, len(request.Texts))
		for _, text := range request.Texts {
			n, at := utf8.RuneCountInString(text), 0
			spans := []any{}
			for i := 0; i+2 < len(marks) && len(spans) < 200; i += 3 {
				start := at + int(marks[i]%32)
				end := start + 1 + int(marks[i+1]%64)
				if marks[i+2]&0x80 == 0 {
					end = min(end, n)
					if start >= end {
						break
					}
				}
				kind := []string{"person", "address", "other", "person"}[marks[i+2]&3]
				spans = append(spans, map[string]any{"start": start, "end": end, "kind": kind,
					"score": float64(marks[i+2]>>2&15) / 15})
				at = end
			}
			results = append(results, map[string]any{"spans": spans})
		}
		body, err := json.Marshal(map[string]any{"model": map[string]string{"name": "test-model", "digest": digest},
			"results": results})
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(bytes.NewReader(body))}, nil
	}
	return recognizer.New(recognizer.Options{Transport: transport(respond), Address: &url.URL{Scheme: "http", Host: "r"},
		RequestTimeout: time.Minute, MaxRequestBytes: 1 << 22})
}

// FuzzFind holds, for any text, any known values of a set and any answer of the recognizer: each finding lies inside
// the view that is returned, begins and ends on character boundaries, comes after the one before and overlaps none;
// and a known value that the view holds as it was registered, set apart from its neighbours, is found.
func FuzzFind(f *testing.F) {
	marks := []byte{0, 5, 0x3c, 1, 40, 0x3d, 2, 3, 0x02, 0, 63, 0x3c}
	for _, text := range []string{
		"", "a", "call Zzyzx Qwërtjò at +39 347 765 4321 or zed.quokka@example.org",
		`ri\nZzyzx \u005aZzyzx c:\users\zzyzx \\nQwërtjò \ud800 \u00`,
		`{"who":"Zzyzx","n":393477654321,"note":"{\"iban\":\"IT60X0542811101000000123456\"}","e":"a\/b\tc"}`,
		`[1,"via delle Zzyzx, 12",{"PR-998877":"PR-998877"}]`,
		"<NAME_1> <PERSON_1:NAME_2 SURNAME_3> NAME_4 \\u003cEMAIL_1\\u003e <NAME",
		"Zzyzx\u0301 e\u0301' d'Zzyzx O\u2019Qwërtjò-Zzyzx 北斗 zefiro北斗\xf0\x9f\x98\x80",
		"Sig. Rossi abita in via Roma 12, CF RSSMRA80A01H501U, carta 4111 1111 1111 1111",
		strings.Repeat("Zzyzx a@b.co 3471234567 ", 300),
		strings.Repeat(`\\n`, 500) + "Qwërtjò" + strings.Repeat("é", 2000),
	} {
		f.Add(text, uint16(0xffff), uint8(0), uint16(0), marks)
		f.Add(text, uint16(0x00ff), uint8(3), uint16(7), []byte{})
		f.Add(text, uint16(0x01a5), uint8(9), uint16(30), []byte{0, 63, 0x3c, 0, 63, 0x80})
	}
	all := append(slices.Clone(sixKinds), named...)
	rules := ruled(f, all, always, custom("PRACTICE", "PR-[0-9]{6}", "PAIR", "[0-9]{2}.[A-Z]{1,9}"),
		terms("PRODUCT", "nord via", "C++"))
	lists := names.Load()

	f.Fuzz(func(t *testing.T, text string, chosen uint16, planted uint8, at uint16, marks []byte) {
		if len(text) > 1<<14 || len(marks) > 600 || !utf8.ValidString(text) {
			return
		}
		mode := canon.Normalized
		if chosen&0x8000 != 0 {
			mode = canon.Exact
		}
		known := scope.Known{Mode: mode}
		var registered []string
		for i, v := range fuzzKnown {
			if chosen&(1<<i) == 0 {
				continue
			}
			registered = append(registered, v.value)
			if v.kind == canon.Name {
				known.Names = append(known.Names, canon.Key(canon.Name, mode, v.value))
				continue
			}
			ref := scope.Ref{Kind: v.kind, Label: v.label, Number: i + 1}
			known.Values = append(known.Values, scope.KnownValue{Ref: ref, Key: canon.Key(v.kind, mode, v.value)})
		}
		slices.Sort(known.Names)
		// One value is written into the text, at a place the input chooses.
		if planted&0x80 == 0 {
			i := int(at) % (len(text) + 1)
			for i > 0 && i < len(text) && !utf8.RuneStart(text[i]) {
				i--
			}
			text = text[:i] + "; " + fuzzKnown[int(planted)%len(fuzzKnown)].value + " ; " + text[i:]
		}
		view, err := jsontext.Decode(text, true)
		if err != nil {
			return
		}
		p := &detect.Pipeline{Lists: lists}
		asked := detect.ModeKnown
		if len(marks) > 0 {
			asked, p.Recognizer = "all", answering(marks)
		}
		spans, err := p.Recognize(context.Background(), asked, []jsontext.View{view})
		if err != nil {
			return // a refusal: nothing is protected and nothing is sent
		}
		scanned, err := p.Scan([]jsontext.View{view}, rules)
		if err != nil {
			return
		}
		out, read, _ := p.Find([]jsontext.View{view}, spans, scanned, known, near)
		if len(out) != 1 || len(read) != 1 {
			t.Fatalf("%d lists and %d views for one text", len(out), len(read))
		}
		whole := read[0].Text()
		boundary := func(i int) bool { return i == len(whole) || utf8.RuneStart(whole[i]) }
		covered := make([]bool, len(whole))
		end := 0
		for _, x := range out[0] {
			if x.Start < end || x.End <= x.Start || x.End > len(whole) {
				t.Fatalf("a finding from %d to %d after one that ends at %d, of %d bytes", x.Start, x.End, end, len(whole))
			}
			if !boundary(x.Start) || !boundary(x.End) {
				t.Fatalf("a finding from %d to %d cuts a character", x.Start, x.End)
			}
			end = x.End
			for i := x.Start; i < x.End; i++ {
				covered[i] = true
			}
		}
		// In a document only the strings are read: a key is not.
		regions := [][2]int{{0, len(whole)}}
		if leaves := read[0].Leaves(); len(leaves) > 0 {
			regions = regions[:0]
			for _, l := range leaves {
				if !l.Number {
					regions = append(regions, [2]int{l.Start, l.End})
				}
			}
		}
		for _, value := range registered {
			apart := "; " + value + " ;"
			for _, r := range regions {
				for from := r[0]; ; {
					i := strings.Index(whole[from:r[1]], apart)
					if i < 0 {
						break
					}
					start := from + i + 2
					for n, c := range value {
						if (unicode.IsLetter(c) || unicode.IsDigit(c)) && !covered[start+n] {
							t.Fatalf("byte %d of a known value of %d bytes, at %d, is not found", n, len(value), start)
						}
					}
					from = start
				}
			}
		}
	})
}
