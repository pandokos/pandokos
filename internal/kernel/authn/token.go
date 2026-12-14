package authn

import (
	"bytes"
	"context"
	"crypto"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	jose "github.com/go-jose/go-jose/v4"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/jwks"
	"github.com/pandokos/pandokos/internal/kernel/organization"
)

// KindToken is the kind of a credential that is a JWT of a registered issuer. It is accepted by
// the authenticator of the gateway and, with tokens.admin_listener, by the administration listener's; it has no key
// letter, because a token is not a key and Parse never returns it.
const KindToken Kind = 'j'

// TokenOptions configure the validation of tokens. Keys is required when KindToken is accepted.
type TokenOptions struct {
	Keys        KeySource     // where verification keys come from
	MaxBytes    int           // tokens.max_token_bytes
	ClockSkew   time.Duration // tokens.clock_skew
	MaxLifetime time.Duration // tokens.max_lifetime
	// Listener is the listener whose authenticator this is: ListenerInference (the default) or ListenerAdmin. The
	// accounts of the platform and of organizations authenticate on the administration listener only.
	Listener string
}

// The listeners a token is presented to.
const (
	ListenerInference = "inference"
	ListenerAdmin     = "admin"
)

// KeySource gives the verification key of a token. ErrKeyNotFound of package jwks is a refusal; an
// error that wraps authz.ErrUnavailable means the keys cannot be obtained now. *jwks.Cache is the
// implementation of the gateway.
type KeySource interface {
	Key(ctx context.Context, src jwks.Source, kid, alg string) (crypto.PublicKey, error)
}

// registration is what validation needs of an issuer of an organization or of the platform.
type registration struct {
	Scope, ID      string          // Scope is "organization" or "platform"
	OrganizationID organization.ID // zero for the platform
	// Legacy is a platform issuer that lists tenants and has not been converted: its tokens take the path of v0.4,
	// with the tenant claim.
	Legacy                    bool
	Issuer, Audience, JWKSURI string
	Algorithms                []string
	SubjectClaim, TenantClaim string
	RequiredClaims            map[string]string
	Enabled                   bool
	// RequireBinding refuses a token without cnf.x5t#S256; authorities is the pool of the registration's client
	// certificate authorities, nil for an empty bundle (sprint 8.4, section 5.5).
	RequireBinding bool
	authorities    *x509.CertPool
}

// verified is what a valid token yields. Bound says that the token carries cnf.x5t#S256, Thumbprint (its
// 43 characters of unpadded base64url, as received: the token path keeps no member that holds bytes of a digest).
type verified struct {
	Subject, TenantClaimValue string
	Thumbprint                string
	Bound                     bool
}

const (
	maxAudiences  = 16  // entries of aud that are looked at
	maxClaimChars = 255 // subject and tenant claim, in characters
	maxTimeValue  = 1e12
)

// productAlgorithms is the allow-list of the product (section 5.3): asymmetric algorithms only.
// It is applied before any key is looked up and whatever a registration stores.
var productAlgorithms = map[string]bool{
	"RS256": true, "RS384": true, "RS512": true, "PS256": true, "PS384": true, "PS512": true,
	"ES256": true, "ES384": true, "ES512": true, "EdDSA": true,
}

// looksLikeToken reports whether presented has the shape of a compact JWT of at most maxBytes
// (section 5.2): exactly three non-empty segments of the unpadded base64url alphabet, and not a
// value that starts like a key.
func looksLikeToken(presented string, maxBytes int) bool {
	if len(presented) == 0 || len(presented) > maxBytes || strings.HasPrefix(presented, "pdk_") {
		return false
	}
	dots, segLen := 0, 0
	for i := 0; i < len(presented); i++ {
		switch c := presented[i]; {
		case c == '.':
			if segLen == 0 {
				return false
			}
			dots++
			segLen = 0
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
			segLen++
		default:
			return false
		}
	}
	return dots == 2 && segLen > 0
}

// decodeObject decodes a JSON object whose member names are all different at the top level, with
// nothing after it. Duplicate names are refused here, by Pandokos's own decoding, because the
// decoders of other implementations disagree about which of two members wins.
func decodeObject(b []byte) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("not an object")
	}
	m := map[string]json.RawMessage{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		name, ok := t.(string)
		if !ok {
			return nil, errors.New("not a member name")
		}
		if _, dup := m[name]; dup {
			return nil, errors.New("duplicate member")
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		m[name] = v
	}
	if t, err := dec.Token(); err != nil || t != json.Delim('}') {
		return nil, errors.New("unterminated object")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing data")
	}
	return m, nil
}

func segment(s string) ([]byte, error) { return base64.RawURLEncoding.Strict().DecodeString(s) }

// asString returns the string a raw JSON value is.
func asString(raw json.RawMessage) (string, bool) {
	var s string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

// audiences reads aud: a string or an array of at most maxAudiences strings. An absent aud is no
// audience, not a failure.
func audiences(raw json.RawMessage, present bool) ([]string, bool) {
	if !present {
		return nil, true
	}
	if s, ok := asString(raw); ok {
		return []string{s}, true
	}
	var arr []json.RawMessage
	if len(raw) == 0 || raw[0] != '[' || json.Unmarshal(raw, &arr) != nil || len(arr) > maxAudiences {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, r := range arr {
		s, ok := asString(r)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// peek decodes the header and the payload of a token without trusting them: checks 1, 2 and the
// shapes of 3. It returns the algorithm and key ID of the header and the issuer and audiences of
// the payload, which only select a registration, and nothing else of the payload. A missing iss
// or aud is returned empty: selection finds no registration for it.
func peek(presented string) (alg, kid, iss string, aud []string, err error) {
	malformed := &Failure{Reason: ReasonMalformed}
	parts := strings.Split(presented, ".")
	if len(parts) != 3 {
		return "", "", "", nil, malformed
	}
	hb, herr := segment(parts[0])
	pb, perr := segment(parts[1])
	// The signature is decoded strictly too: a segment with bits set that no byte uses decodes to
	// the same signature as the canonical one, and so would give one token several spellings.
	if _, serr := segment(parts[2]); herr != nil || perr != nil || serr != nil {
		return "", "", "", nil, malformed
	}
	hdr, herr := decodeObject(hb)
	pay, perr := decodeObject(pb)
	if herr != nil || perr != nil {
		return "", "", "", nil, malformed
	}
	alg, ok := asString(hdr["alg"])
	if _, crit := hdr["crit"]; crit || !ok || !productAlgorithms[alg] {
		return "", "", "", nil, &Failure{Reason: ReasonAlgorithmNotAllowed}
	}
	if raw, present := hdr["kid"]; present {
		if kid, ok = asString(raw); !ok {
			return "", "", "", nil, malformed
		}
	}
	if raw, present := pay["iss"]; present {
		if iss, ok = asString(raw); !ok {
			return "", "", "", nil, malformed
		}
	}
	raw, present := pay["aud"]
	if aud, ok = audiences(raw, present); !ok {
		return "", "", "", nil, malformed
	}
	return alg, kid, iss, aud, nil
}

// seconds reads a numeric claim as an instant. A value that is not a JSON number, or lies
// outside plus or minus 1e12 seconds, is not an instant.
func seconds(raw json.RawMessage) (time.Time, bool) {
	if len(raw) == 0 || raw[0] == '"' {
		return time.Time{}, false
	}
	v, err := strconv.ParseFloat(string(raw), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > maxTimeValue {
		return time.Time{}, false
	}
	sec := math.Floor(v)
	return time.Unix(int64(sec), int64((v-sec)*1e9)), true
}

// claimString reads a string claim of 1 to maxClaimChars characters.
func claimString(claims map[string]json.RawMessage, name string) (string, bool) {
	s, ok := asString(claims[name])
	if !ok || s == "" || utf8.RuneCountInString(s) > maxClaimChars {
		return "", false
	}
	return s, true
}

// hasClaim reports whether the claim holds the wanted string, or an array of values that has it.
func hasClaim(raw json.RawMessage, want string) bool {
	if s, ok := asString(raw); ok {
		return s == want
	}
	var arr []json.RawMessage
	if len(raw) == 0 || raw[0] != '[' || json.Unmarshal(raw, &arr) != nil {
		return false
	}
	for _, r := range arr {
		if s, ok := asString(r); ok && s == want {
			return true
		}
	}
	return false
}

// verifyJWT runs checks 4 to 9 of section 5.4 for a token that peek accepted with the algorithm
// alg and key ID kid: the algorithm, the key, the signature, issuer and audience, the instants and
// the lifetime. The library is given exactly the one algorithm; the claims are read from the
// payload that verification returns, never from peek. A refusal is a *Failure with a reason only;
// keys that cannot be obtained are an error that wraps authz.ErrUnavailable.
func verifyJWT(ctx context.Context, keys KeySource, now time.Time, presented, alg, kid string, c JWTCheck) (map[string]json.RawMessage, error) {
	fail := func(reason string) *Failure { return &Failure{Reason: reason} }
	// 4: the algorithm in the product's list (again) and in the check's.
	listed := false
	for _, x := range c.Algorithms {
		listed = listed || x == alg
	}
	if !productAlgorithms[alg] || !listed {
		return nil, fail(ReasonAlgorithmNotAllowed)
	}
	// 5: the key, from the check's source only.
	jws, err := jose.ParseSignedCompact(presented, []jose.SignatureAlgorithm{jose.SignatureAlgorithm(alg)})
	if err != nil || len(jws.Signatures) != 1 || jws.Signatures[0].Header.Algorithm != alg {
		return nil, fail(ReasonMalformed)
	}
	pub, err := keys.Key(ctx, jwks.Source{Issuer: c.Issuer, JWKSURI: c.JWKSURI}, kid, alg)
	switch {
	case errors.Is(err, jwks.ErrKeyNotFound):
		return nil, fail(ReasonUnknownSigningKey)
	case err != nil && errors.Is(err, authz.ErrUnavailable):
		return nil, err
	case err != nil:
		return nil, errors.Join(authz.ErrUnavailable, err)
	case !jwks.Fits(pub, alg): // whatever the source hands over, the type and size must fit
		return nil, fail(ReasonUnknownSigningKey)
	}
	// 6: the signature, over the first two segments as received.
	payload, err := jws.Verify(pub)
	if err != nil {
		return nil, fail(ReasonBadSignature)
	}
	claims, err := decodeObject(payload)
	if err != nil {
		return nil, fail(ReasonMalformed)
	}
	// 7: issuer and audience, again, from the verified payload.
	if iss, _ := asString(claims["iss"]); iss != c.Issuer {
		return nil, fail(ReasonIssuerMismatch)
	}
	raw, present := claims["aud"]
	auds, ok := audiences(raw, present)
	if !ok {
		return nil, fail(ReasonMalformed)
	}
	found := false
	for _, x := range auds {
		found = found || x == c.Audience
	}
	if !found {
		return nil, fail(ReasonWrongAudience)
	}
	// 8: exp is required; nbf and iat are honoured when present.
	skew := c.ClockSkew
	exp, ok := seconds(claims["exp"])
	if !ok || !now.Before(exp.Add(skew)) {
		return nil, fail(ReasonExpired)
	}
	if raw, present := claims["nbf"]; present {
		if nbf, ok := seconds(raw); !ok || now.Before(nbf.Add(-skew)) {
			return nil, fail(ReasonNotYetValid)
		}
	}
	start := now
	if raw, present := claims["iat"]; present {
		iat, ok := seconds(raw)
		if !ok || iat.After(now.Add(skew)) {
			return nil, fail(ReasonNotYetValid)
		}
		start = iat
	}
	// 9: the lifetime.
	if exp.Sub(start) > c.MaxLifetime {
		return nil, fail(ReasonLifetimeTooLong)
	}
	return claims, nil
}

// validate runs checks 4 to 12 of section 5.4 against the registration, for a token that peek
// accepted with the algorithm alg and key ID kid. A refusal is a *Failure; keys that cannot be
// obtained are an error that wraps authz.ErrUnavailable.
func (a *Authenticator) validate(ctx context.Context, presented, alg, kid string, r registration) (verified, error) {
	fail := func(reason string) *Failure {
		return &Failure{Reason: reason, IssuerID: r.ID, IssuerScope: r.Scope}
	}
	if !r.Enabled {
		return verified{}, fail(ReasonIssuerDisabled)
	}
	claims, err := verifyJWT(ctx, a.tok.Keys, a.now(), presented, alg, kid, JWTCheck{
		Issuer: r.Issuer, Audience: r.Audience, JWKSURI: r.JWKSURI, Algorithms: r.Algorithms,
		ClockSkew: a.tok.ClockSkew, MaxLifetime: a.tok.MaxLifetime,
	})
	var f *Failure
	if errors.As(err, &f) {
		return verified{}, fail(f.Reason)
	}
	if err != nil {
		return verified{}, err
	}
	// 10: the required claims.
	for name, want := range r.RequiredClaims {
		if !hasClaim(claims[name], want) {
			return verified{}, fail(ReasonRequiredClaimMissing)
		}
	}
	// The confirmation claim: after the required claims and before the subject (section 5.5).
	thumbprint, bound, ok := confirmation(claims)
	if !ok {
		return verified{}, fail(ReasonMalformed)
	}
	// 11: the subject.
	subject, ok := claimString(claims, r.SubjectClaim)
	if !ok || strings.ContainsFunc(subject, unicode.IsControl) {
		return verified{}, fail(ReasonSubjectMissing)
	}
	v := verified{Subject: subject, Bound: bound}
	if bound {
		v.Thumbprint = base64.RawURLEncoding.EncodeToString(thumbprint[:])
	}
	// 12: the tenant claim of a legacy registration; no other registration reads it.
	if r.Legacy {
		if v.TenantClaimValue, ok = claimString(claims, r.TenantClaim); !ok || strings.ContainsFunc(v.TenantClaimValue, unicode.IsControl) {
			f := fail(ReasonTenantClaimMissing)
			f.Subject = subject
			return verified{}, f
		}
	}
	return v, nil
}
