package call

// The headers of a brokered call (sprint 15.2, section 5.4): what is removed in each direction, the one place where
// the credential is written, and the filter of an answer that echoes it.

import (
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// HeaderList is a closed list of header names: exact names, in canonical form, and prefixes.
type HeaderList struct{ Names, Prefixes []string }

// has reports whether the list removes the header name, compared without case.
func (l HeaderList) has(name string) bool {
	return slices.ContainsFunc(l.Names, func(n string) bool { return strings.EqualFold(n, name) }) ||
		slices.ContainsFunc(l.Prefixes, func(p string) bool { return len(name) >= len(p) && strings.EqualFold(name[:len(p)], p) })
}

// RequestHeadersRemoved are the headers of the caller that are not forwarded; the connection's own header and what
// Connection names are removed too.
var RequestHeadersRemoved = HeaderList{
	Names: []string{"Authorization", "Cookie",
		"Connection", "Keep-Alive", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "Expect",
		"Forwarded", "Via", "X-Real-Ip",
		"Traceparent", "Tracestate", "Baggage",
		"Host", "Content-Length"},
	Prefixes: []string{"Proxy-", "X-Forwarded-", "X-Pandokos-"},
}

// ResponseHeadersRemoved are the headers of the answer that are not returned; what Connection names and every
// header that echoes the credential are removed too.
var ResponseHeadersRemoved = HeaderList{
	Names: []string{"Connection", "Keep-Alive", "Te", "Trailer", "Transfer-Encoding", "Upgrade",
		"Set-Cookie", "Set-Cookie2", "Authentication-Info",
		"Alt-Svc"},
	Prefixes: []string{"Proxy-", "X-Pandokos-"},
}

// named are the headers that the Connection headers of h name: they belong to one hop.
func named(h http.Header) (l HeaderList) {
	for name, values := range h {
		if !strings.EqualFold(name, "Connection") {
			continue
		}
		for _, v := range values {
			for token := range strings.SplitSeq(v, ",") {
				if token = textproto.TrimString(token); token != "" {
					l.Names = append(l.Names, token)
				}
			}
		}
	}
	return l
}

// dashed is a header name as a server of the CGI kind reads it: "_" and "-" are one character.
func dashed(name string) string { return strings.ReplaceAll(name, "_", "-") }

// outgoing returns the header of the outgoing request: what the caller sent without the list, without what its
// Connection headers name and without the connection's own header, then the credential by the scheme. Names are
// compared with "_" read as "-". The header
// of the caller is not changed. Without a User-Agent, an empty one stops the library from adding its own.
func outgoing(in http.Header, s connection.Scheme, sec secret.Secret) http.Header {
	hop := named(in)
	for i := range hop.Names {
		hop.Names[i] = dashed(hop.Names[i])
	}
	out := make(http.Header, len(in)+1)
	for name, values := range in {
		if n := dashed(name); RequestHeadersRemoved.has(n) || hop.has(n) ||
			s.Type == connection.SchemeAPIKeyHeader && strings.EqualFold(n, dashed(s.HeaderName)) {
			continue
		}
		key := textproto.CanonicalMIMEHeaderKey(name)
		out[key] = append(out[key], values...)
	}
	if _, ok := out["User-Agent"]; !ok {
		out["User-Agent"] = []string{""}
	}
	inject(out, s, sec)
	return out
}

// inject writes the credential, as the one value of its header. It is the one function of the package that calls
// Reveal; it returns the value it wrote (for basic, the base64 text), for the echo filter, and nothing else keeps it.
// A scheme it does not know writes nothing and returns "": such a call must not be sent.
func inject(h http.Header, s connection.Scheme, sec secret.Secret) (injected string) {
	name, prefix := "Authorization", ""
	switch s.Type {
	case connection.SchemeAPIKeyHeader:
		name, injected = s.HeaderName, sec.Reveal()
	case connection.SchemeBearer:
		injected = "Bearer " + sec.Reveal()
	case connection.SchemeBasic:
		prefix, injected = "Basic ", base64.StdEncoding.EncodeToString([]byte(s.Username+":"+sec.Reveal()))
	}
	if name == "" || injected == "" {
		return ""
	}
	for k := range h {
		if strings.EqualFold(k, name) {
			delete(h, k)
		}
	}
	h[textproto.CanonicalMIMEHeaderKey(name)] = []string{prefix + injected}
	return injected
}

// secretIn returns the secret that the value returned by inject holds, so that the echo filter can look for it too
// without opening the credential a second time.
func secretIn(s connection.Scheme, injected string) string {
	switch s.Type {
	case connection.SchemeBearer:
		return strings.TrimPrefix(injected, "Bearer ")
	case connection.SchemeBasic:
		b, err := base64.StdEncoding.DecodeString(injected)
		if err != nil {
			return ""
		}
		password, _ := strings.CutPrefix(string(b), s.Username+":")
		return password
	}
	return injected
}

// minEchoSubstring is the length from which a value is looked for inside a header; a shorter one, which ordinary
// text can hold by chance, removes only a header equal to it.
const minEchoSubstring = 8

// echoes reports whether text gives the credential back.
func echoes(text, credential string) bool {
	switch {
	case credential == "":
		return false
	case len(credential) >= minEchoSubstring:
		return strings.Contains(text, credential)
	}
	return text == credential || text == "Bearer "+credential || text == "Basic "+credential
}

// encodedForms are a credential and the ways a path or a query writes it, with either case of the hexadecimal
// digits, when they differ from it.
func encodedForms(credential string) []string {
	forms := []string{credential}
	for _, f := range []string{url.PathEscape(credential), url.QueryEscape(credential)} {
		for _, f := range []string{f, lowerEscapes(f)} {
			if !slices.Contains(forms, f) {
				forms = append(forms, f)
			}
		}
	}
	return forms
}

// lowerEscapes writes the two digits of every %XX of an escaped text in lower case.
func lowerEscapes(s string) string {
	b := []byte(s)
	for i := 0; i+2 < len(b); i++ {
		if b[i] == '%' {
			b[i+1], b[i+2] = lowerByte(b[i+1]), lowerByte(b[i+2])
		}
	}
	return string(b)
}

// readings are a text of an answer as it is, and with its escapes decoded as a path and as a query reads them:
// encoders differ in the bytes that they escape.
func readings(text string) []string {
	if !strings.ContainsAny(text, "%+") {
		return []string{text}
	}
	return []string{text, unescaped(text), unescaped(strings.ReplaceAll(text, "+", " "))}
}

// unescaped decodes every well-formed %XX and leaves the rest, which can be no escape, as it is.
func unescaped(s string) string {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if d, err := hex.DecodeString(s[i+1 : i+3]); err == nil {
				b = append(b, d[0])
				i += 2
				continue
			}
		}
		b = append(b, s[i])
	}
	return string(b)
}

func lowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

// filterResponse removes the list, what the answer's Connection headers name, and every header that echoes; it
// returns how many it removed as echoes.
func filterResponse(h http.Header, secret, injected string) (removed int) {
	hop := named(h)
	credentials := append(encodedForms(secret), encodedForms(injected)...)
	for name, values := range h {
		if ResponseHeadersRemoved.has(name) || hop.has(name) {
			delete(h, name)
			continue
		}
		var texts []string
		for _, v := range values {
			texts = append(texts, readings(v)...)
		}
		names := readings(name)
		if slices.ContainsFunc(credentials, func(c string) bool {
			// A name holds it too; without case, because the library rewrites the case of the names it reads.
			return len(c) >= minEchoSubstring && slices.ContainsFunc(names, func(n string) bool {
				return strings.Contains(strings.ToLower(n), strings.ToLower(c))
			}) || slices.ContainsFunc(texts, func(t string) bool { return echoes(t, c) })
		}) {
			delete(h, name)
			removed++
		}
	}
	return removed
}
