package cbadmin

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/oauth"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/queries"
)

// ConsentOptions configure the start of a consent.
type ConsentOptions struct {
	// RedirectURI is the address of the return at this installation; empty: no consent can be started.
	RedirectURI string
	// TTL is the life of a started consent.
	TTL time.Duration
}

const (
	consentTTL      = 10 * time.Minute
	maxReturnURL    = 2048
	consentResource = "connection_consent"
)

// CheckReturnURL checks where a browser may be sent when a consent ends: https, or http with a loopback host, no user
// information and no fragment. It returns the address as it was given, with its host. No error quotes the address.
func CheckReturnURL(raw string) (canonical, host string, err error) {
	bad := errors.New("must be an https URL (http only with a loopback host) of at most 2048 characters, without user information or a fragment")
	if len(raw) > maxReturnURL || strings.ContainsFunc(raw, func(r rune) bool { return r < 0x21 || r > 0x7e || r == '#' }) {
		return "", "", bad
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return "", "", bad
	}
	switch u.Scheme {
	case "https":
	case "http":
		a, perr := netip.ParseAddr(u.Hostname())
		if !strings.EqualFold(u.Hostname(), "localhost") && (perr != nil || !a.IsLoopback()) {
			return "", "", bad
		}
	default:
		return "", "", bad
	}
	host = u.Host
	if h, _, serr := net.SplitHostPort(u.Host); serr == nil {
		host = h
	}
	return raw, strings.ToLower(strings.Trim(host, "[]")), nil
}

// consentOf is the connection that a consent operation names, locked: only a connection of an application has one.
func (ses *session) consentOf(ctx context.Context, name string) (queries.PandokosConnection, error) {
	c, err := ses.lock(ctx, name)
	if err != nil {
		return c, err
	}
	if c.Scheme != connection.TypeOAuth2AuthorizationCode || c.ApplicationID == nil {
		return c, admin.InvalidState("scheme.type", "only a connection of type oauth2_authorization_code has a consent")
	}
	return c, nil
}

// StartConnectionConsent answers the address that a person opens to consent. It replaces a consent started earlier;
// the state is in the answer only, and the verifier is sealed with the tenant's data key.
func (s *Server) StartConnectionConsent(ctx context.Context, in adminapi.StartConnectionConsentInput) (*adminapi.ConnectionConsent, error) {
	var returnURL, returnHost string
	if in.Body.ReturnURL != "" {
		var err error
		if returnURL, returnHost, err = CheckReturnURL(in.Body.ReturnURL); err != nil {
			return nil, admin.Invalid("return_url", err.Error())
		}
	}
	ttl := s.o.Consent.TTL
	if ttl <= 0 {
		ttl = consentTTL
	}
	var out *adminapi.ConnectionConsent
	err := s.inTenant(ctx, in.Tenant, func(ctx context.Context, ses *session) error {
		c, err := ses.consentOf(ctx, in.Connection)
		if err != nil {
			return err
		}
		// A person must not be sent to consent for a connection that an operator has just stopped.
		if c.StoppedBy != nil {
			who := "by the platform"
			if *c.StoppedBy == byOrganization {
				who = "by its organization"
			}
			return admin.InvalidState("enabled", "the connection was disabled "+who+"; enable it first")
		}
		app, err := ses.q.GetTenantOAuthApplication(ctx, *c.ApplicationID)
		if err != nil {
			return err
		}
		if !app.Enabled {
			return admin.InvalidState("scheme.application", "the application is disabled")
		}
		if s.o.Consent.RedirectURI == "" {
			return admin.InvalidState("redirect_uri", "this installation has no credential-broker.oauth.public_origin")
		}
		var params map[string]string
		if err := json.Unmarshal([]byte(app.AuthorizationParams), &params); err != nil {
			return err
		}
		state, hash, err := oauth.NewState(ses.tid)
		if err != nil {
			return err
		}
		verifier, err := oauth.NewVerifier()
		if err != nil {
			return err
		}
		record, err := ses.q.NewConnectionCredentialID(ctx)
		if err != nil {
			return err
		}
		sealed, err := s.o.Sealer.Seal(ctx, ses.tx, ses.tid, record, verifier)
		if err != nil {
			return err
		}
		if _, err := ses.q.DeleteConnectionConsent(ctx, c.ID); err != nil {
			return err
		}
		expires, err := ses.q.InsertConnectionConsent(ctx, queries.InsertConnectionConsentParams{
			TenantID: ses.tid.String(), ConnectionID: c.ID, ID: record, SettingsVersion: c.SettingsVersion, ApplicationVersion: app.Version,
			StateHash: hash[:], KeyVersion: sealed.KeyVersion, VerifierSealed: sealed.Secret, RedirectUri: s.o.Consent.RedirectURI,
			ReturnUrl: returnURL, Lifetime: queries.Interval(ttl),
		})
		if err != nil {
			return err
		}
		expires = expires.UTC()
		// A late revocation must not end the consent that the person is about to give through the same application.
		if _, err := ses.q.DeleteApplicationRevocations(ctx, *c.ApplicationID); err != nil {
			return err
		}
		out = &adminapi.ConnectionConsent{ExpiresAt: expires, AuthorizationURL: oauth.AuthorizeURL(oauth.AuthorizeRequest{
			AuthorizationURL: app.AuthorizationUrl, ClientID: app.ClientID, RedirectURI: s.o.Consent.RedirectURI, State: state,
			Challenge: oauth.Challenge(verifier), Scopes: app.Scopes, Params: params,
		})}
		if err := admin.RecordDataKey(ctx, ses.tx, ses.tid, sealed); err != nil {
			return err
		}
		detail := map[string]any{"name": c.Name, "application": app.Name, "expires_at": expires.Format(time.RFC3339)}
		if returnHost != "" {
			detail["return_host"] = returnHost
		}
		return ses.record(ctx, consentResource+".start", c.ID, detail)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RevokeConnectionConsent deletes what was obtained and a started consent; a token that the service can be told of
// is queued, sealed, for the data plane, which alone opens it.
func (s *Server) RevokeConnectionConsent(ctx context.Context, in adminapi.RevokeConnectionConsentInput) (*adminapi.ConnectionConsentRevoked, error) {
	var out *adminapi.ConnectionConsentRevoked
	err := s.inTenant(ctx, in.Tenant, func(ctx context.Context, ses *session) error {
		c, err := ses.consentOf(ctx, in.Connection)
		if err != nil {
			return err
		}
		// Read before the revocation deletes the grant.
		held, err := ses.grant(ctx, c)
		if err != nil {
			return err
		}
		revocation, err := ses.q.RevokeConnectionGrant(ctx, c.ID)
		if err != nil {
			return err
		}
		if revocation == "" {
			return admin.InvalidState("scheme.application", "the connection has no consent to revoke")
		}
		out = &adminapi.ConnectionConsentRevoked{ServiceRevocation: adminapi.ConnectionServiceRevocation(revocation)}
		detail := map[string]any{"name": c.Name, "service_revocation": revocation}
		if held.ConsentedAt != nil {
			detail["consented_at"] = held.ConsentedAt.UTC().Format(time.RFC3339)
		}
		return ses.record(ctx, consentResource+".revoke", c.ID, detail)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
