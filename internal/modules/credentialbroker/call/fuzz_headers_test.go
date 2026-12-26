package call

// The fuzz target of the filter of headers, in both directions.

import (
	"encoding/base64"
	"net/http"
	"net/textproto"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// headerBlock reads lines of the form "Name: value" as a header. A name keeps the case it is written in; a line whose
// name or value an HTTP server refuses is left out, for the filter never sees it.
func headerBlock(text string) http.Header {
	h := http.Header{}
	for line := range strings.SplitSeq(text, "\n") {
		name, v, ok := strings.Cut(line, ":")
		v = strings.Trim(v, " \t")
		if !ok || name == "" || strings.ContainsFunc(name, notInName) || strings.ContainsFunc(v, notInValue) {
			continue
		}
		h[name] = append(h[name], v)
	}
	return h
}

func notInName(r rune) bool {
	return (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && !strings.ContainsRune("!#$%&'*+-.^_`|~", r)
}

func notInValue(r rune) bool { return r < 0x20 && r != '\t' || r == 0x7f }

// plainName is a header name as the least careful server compares it: without case, "_" and "-" as one character.
func plainName(name string) string { return strings.ToLower(strings.ReplaceAll(name, "_", "-")) }

// listed reports whether a closed list removes the name.
func listed(l HeaderList, name string) bool {
	return slices.ContainsFunc(l.Names, func(n string) bool { return strings.ToLower(n) == name }) ||
		slices.ContainsFunc(l.Prefixes, func(p string) bool { return strings.HasPrefix(name, strings.ToLower(p)) })
}

// hopNames are the names in the Connection headers of h, whatever the case of theirs, each as spell gives it.
func hopNames(h http.Header, spell func(string) string) (names hops) {
	for name, values := range h {
		if strings.ToLower(name) != "connection" {
			continue
		}
		for _, v := range values {
			for _, n := range strings.Split(v, ",") {
				names = append(names, spell(strings.Trim(n, " \t")))
			}
		}
	}
	return names
}

type hops []string

func (l hops) name(n string) bool {
	return slices.ContainsFunc(l, func(h string) bool { return strings.EqualFold(h, n) })
}

// gives reports whether a value gives one of the forms of a credential back: it holds it, or is equal to one that is
// too short to be looked for inside a text.
func gives(v string, forms []string) bool {
	return slices.ContainsFunc(forms, func(f string) bool {
		if len(f) < minEchoSubstring {
			return v == f
		}
		return strings.Contains(v, f)
	})
}

// For any header and any credential that a connection takes:
//   - of what the caller sent, nothing of the fixed list, nothing that a Connection header names and no Connection
//     reach the API, whatever the case and with "_" for "-", and the credential is the one value of its header;
//   - of what the API answered, nothing that holds the credential, in any form it is looked for, reaches the caller,
//     and the headers removed for it are counted;
//   - neither direction adds a header but the credential's and the empty User-Agent, or changes one that passes.
func FuzzHeaderFilter(f *testing.F) {
	schemes := []connection.Scheme{bearer, basicAuth, keyHeader,
		{Type: connection.SchemeAPIKeyHeader, HeaderName: "api_key"}, {Type: connection.SchemeAPIKeyHeader, HeaderName: "authorization"}}
	const long, short, escaped = "planted value 1234", "k9q", "a/b c+d%e&f=g?h"
	list := func(l HeaderList) (text string) {
		for _, n := range l.Names {
			text += n + ": x\n" + strings.ToLower(n) + ": x\n" + strings.ReplaceAll(n, "-", "_") + ": x\n"
		}
		for _, p := range l.Prefixes {
			text += p + "Anything: x\n"
		}
		return text
	}
	echoed := func(s string) (text string) {
		for _, form := range append(encodedForms(s), base64.StdEncoding.EncodeToString([]byte(basicAuth.Username+":"+s))) {
			text += "X-Echo: before " + form + " after\nX-Second: clean\nX-Second: " + form + "\nLocation: https://api.example.test/cb?v=" + form + "\n"
		}
		return text
	}
	for kind := range schemes {
		f.Add("Accept: application/json\nAccept: text/xml\nUser-Agent: adapter/1.0\nX-Forward: 1\nProxy: 1\nX-Api-Key: callers\nApi-Key: callers\n",
			"close, x-hop-one", uint8(kind), long)
		f.Add(list(RequestHeadersRemoved), "", uint8(kind), long)
		f.Add(list(ResponseHeadersRemoved), "keep-alive", uint8(kind), short)
		f.Add("X-Hop-One: 1\nx_hop_two: 2\nconnection: X-Hop-Two\nCONNECTION: x-hop-three,,\nX-Hop-Three: 3\n", " X_HOP_ONE ,\tte", uint8(kind), long)
		f.Add("X-Named: 1\nauthorization: callers\n", "Authorization, X-Api-Key, api-key, connection", uint8(kind), long)
		f.Add(echoed(long), "", uint8(kind), long)
		f.Add(echoed(escaped)+"X-A%2fb: 1\n", "x-second", uint8(kind), escaped)
		f.Add("X-Equal: k9q\nX-Holds: ab-k9q-cd\nX-Scheme: Bearer k9q\n", "", uint8(kind), short)
		f.Add("X-planted-value-1: 1\n", "", uint8(kind), "planted-value-1")
	}
	f.Fuzz(func(t *testing.T, block, conn string, kind uint8, credential string) {
		s := schemes[int(kind)%len(schemes)]
		if s.CheckSecret(secret.New(credential)) != nil {
			return
		}
		in := headerBlock(block)
		if conn != "" && !strings.ContainsFunc(conn, notInValue) {
			in["Connection"] = append(in["Connection"], conn)
		}

		// To the API.
		was := in.Clone()
		out := outgoing(in, s, secret.New(credential))
		if !equalHeaders(in, was) {
			t.Fatalf("the header of the caller was changed: %q", in)
		}
		name, want, injected := "Authorization", "Bearer "+credential, "Bearer "+credential
		switch s.Type {
		case connection.SchemeAPIKeyHeader:
			name, want, injected = textproto.CanonicalMIMEHeaderKey(s.HeaderName), credential, credential
		case connection.SchemeBasic:
			injected = base64.StdEncoding.EncodeToString([]byte(s.Username + ":" + credential))
			want = "Basic " + injected
		}
		if got := out[name]; !slices.Equal(got, []string{want}) {
			t.Fatalf("%s is %q, want the credential once", name, got)
		}
		hop := hopNames(in, plainName)
		values := 0
		for n, v := range out {
			if n == name {
				continue
			}
			switch p := plainName(n); {
			case p == plainName(name):
				t.Fatalf("%q reaches the API beside %q", n, name)
			case listed(RequestHeadersRemoved, p):
				t.Fatalf("%q reaches the API", n)
			case hop.name(p) && (n != "User-Agent" || !slices.Equal(v, []string{""})): // an empty one is sent as none
				t.Fatalf("%q reaches the API, and a Connection header names it: %q", n, in)
			}
			var sentValues []string
			for from, vs := range in {
				if textproto.CanonicalMIMEHeaderKey(from) == n {
					sentValues = append(sentValues, vs...)
				}
			}
			if n == "User-Agent" && len(sentValues) == 0 || n == "User-Agent" && hop.name("user-agent") {
				sentValues = []string{""}
			}
			slices.Sort(sentValues) // two spellings of one name have no order between them
			if got := slices.Sorted(slices.Values(v)); !slices.Equal(got, sentValues) {
				t.Fatalf("%q reaches the API as %q, the caller sent %q", n, got, sentValues)
			}
			values++
		}
		if values > len(in)+1 {
			t.Fatalf("%d headers from %d", len(out), len(in))
		}

		// To the caller.
		answer := in.Clone()
		if got := secretIn(s, injected); got != credential {
			t.Fatalf("the credential read back is %q", got)
		}
		removed := filterResponse(answer, credential, injected)
		hop = hopNames(in, strings.ToLower)
		forms := append(encodedForms(credential), encodedForms(injected)...)
		echoes := 0
		for n, v := range in {
			lower := strings.ToLower(n)
			left, ok := answer[n]
			ofTheHop := listed(ResponseHeadersRemoved, lower) || hop.name(lower)
			switch {
			case !ok && !ofTheHop:
				echoes++
			case ok && ofTheHop:
				t.Fatalf("%q reaches the caller", n)
			case ok && !slices.Equal(left, v):
				t.Fatalf("%q reaches the caller as %q, the API sent %q", n, left, v)
			case ok && (slices.ContainsFunc(v, func(v string) bool { return gives(v, forms) }) ||
				slices.ContainsFunc(forms, func(f string) bool { return len(f) >= minEchoSubstring && strings.Contains(lower, strings.ToLower(f)) })):
				t.Fatalf("%q: %q reaches the caller and gives the credential back", n, v)
			}
		}
		if removed != echoes {
			t.Fatalf("%d headers are removed for the credential and %d counted", echoes, removed)
		}
		if len(answer) > len(in) {
			t.Fatalf("%d headers from %d", len(answer), len(in))
		}
	})
}
