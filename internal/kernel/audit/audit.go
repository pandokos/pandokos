// Package audit writes audit events in the transaction of the change they describe (AUD-03).
package audit

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/idem"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/telemetry"
)

const maxDetailBytes = 8192

// ActorType is the type of the actor of an event: "platform", "service_account", "anonymous", "host".
type ActorType string

// The actor types written by this sprint.
const (
	ActorPlatform       ActorType = "platform"
	ActorServiceAccount ActorType = "service_account"
	ActorUser           ActorType = "user"
	ActorAnonymous      ActorType = "anonymous"
	ActorHost           ActorType = "host"
)

// Actor is who did it.
type Actor struct {
	Type  ActorType
	ID    string // service account ID or key ID of the platform key; "" when unknown
	Name  string
	KeyID string // key ID of the credential used; "" for the host
}

// ActorOf returns the actor of a principal: the account of a program of the platform or of an organization, with
// the key that was presented in its own field; the key itself for a platform key that has no account yet.
func ActorOf(p authz.Principal) Actor {
	t := ActorServiceAccount
	switch p.Kind {
	case authz.KindPlatform:
		t = ActorPlatform
	case authz.KindUser:
		t = ActorUser
	}
	id := p.ID
	if p.ServiceAccountID != "" {
		id = p.ServiceAccountID
	}
	return Actor{Type: t, ID: id, Name: p.Name, KeyID: p.KeyID}
}

// Event is one audit record.
type Event struct {
	Actor        Actor
	Action       string // "tenant.create"
	ResourceType string // "tenant"
	ResourceID   string
	Outcome      string // "success" or "failure"
	RequestID    string
	Reason       string         // from the request body, when given
	Detail       map[string]any // redacted description of the change
	// SupportActionID names the support action the change was made under; empty for none.
	SupportActionID string
}

func sensitive(key string) bool {
	k := strings.ToLower(key)
	return telemetry.IsSensitiveKey(k) || k == "secret_hash" || k == "hash"
}

func walk(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if sensitive(k) || walk(e) {
				return true
			}
		}
	case []any:
		for _, e := range x {
			if walk(e) {
				return true
			}
		}
	}
	return false
}

// marshalDetail encodes a detail as JSON text and refuses a sensitive key at any depth and a
// detail over 8192 bytes. A nil detail is "{}".
func marshalDetail(detail map[string]any) (string, error) {
	if detail == nil {
		return "{}", nil
	}
	b, err := json.Marshal(detail)
	if err != nil {
		return "", errors.New("audit: the detail cannot be encoded")
	}
	if len(b) > maxDetailBytes {
		return "", errors.New("audit: the detail is too large")
	}
	var generic any
	if err := json.Unmarshal(b, &generic); err != nil {
		return "", errors.New("audit: the detail cannot be decoded")
	}
	if walk(generic) {
		return "", errors.New("audit: the detail holds a sensitive member")
	}
	return string(b), nil
}

// RecordTenant writes e to the audit log of the tenant whose session tx is.
func RecordTenant(ctx context.Context, tx store.Tx, id tenant.ID, e Event) error {
	// A principal that runs under a support action names it on every row that it writes.
	if p, ok := authz.FromContext(ctx); ok {
		if e.SupportActionID == "" {
			e.SupportActionID = p.SupportActionID
		}
		// A row that an organization writes in a tenant, from outside it or under one of its support actions, names
		// the organization.
		if org := actingOrganization(p); !org.IsZero() && e.Actor.ID == ActorOf(p).ID {
			d := make(map[string]any, len(e.Detail)+1)
			maps.Copy(d, e.Detail)
			d["organization_id"] = org.String()
			e.Detail = d
		}
	}
	detail, err := marshalDetail(e.Detail)
	if err != nil {
		return err
	}
	var action *string
	if e.SupportActionID != "" {
		action = &e.SupportActionID
	}
	if err := queries.New(tx).InsertAuditEvent(ctx, queries.InsertAuditEventParams{
		SupportActionID: action,
		TenantID:        id.String(), ActorType: string(e.Actor.Type), ActorID: e.Actor.ID, ActorName: e.Actor.Name, KeyID: e.Actor.KeyID,
		Action: e.Action, ResourceType: e.ResourceType, ResourceID: e.ResourceID, Outcome: e.Outcome,
		RequestID: e.RequestID, Reason: e.Reason, Detail: detail,
	}); err != nil {
		return err
	}
	return markCreate(ctx, tx, e)
}

// actingOrganization is the organization that the principal acts for in a tenant: its own, or the one that opened the
// support action it runs under; zero for any other principal.
func actingOrganization(p authz.Principal) organization.ID {
	if !p.SupportOrganizationID.IsZero() {
		return p.SupportOrganizationID
	}
	return p.OrganizationID
}

// RecordIntervention writes e to the audit log of tenant id and to the platform's, with the tenant
// ID added to the detail of the platform's row. tx comes from store.DB.ActInTenant.
func RecordIntervention(ctx context.Context, tx store.Tx, id tenant.ID, e Event) error {
	if err := RecordTenant(ctx, tx, id, e); err != nil {
		return err
	}
	platform := e
	platform.Detail = make(map[string]any, len(e.Detail)+1)
	for k, v := range e.Detail {
		platform.Detail[k] = v
	}
	platform.Detail["tenant_id"] = id.String()
	return RecordPlatform(ctx, tx, platform)
}

// markCreate gives the claim of an idempotency key, when the request carries one, its commit mark
// in the transaction of the first success event: the creation and its memory are one atomic fact.
func markCreate(ctx context.Context, tx store.Tx, e Event) error {
	if e.Outcome != "success" {
		return nil
	}
	return idem.Mark(ctx, tx, e.ResourceType, e.ResourceID)
}

// RecordPlatform writes e to the platform audit log; tx is in platform scope.
func RecordPlatform(ctx context.Context, tx store.Tx, e Event) error {
	detail, err := marshalDetail(e.Detail)
	if err != nil {
		return err
	}
	if err := queries.New(tx).InsertPlatformAuditEvent(ctx, queries.InsertPlatformAuditEventParams{
		ActorType: string(e.Actor.Type), ActorID: e.Actor.ID, ActorName: e.Actor.Name, KeyID: e.Actor.KeyID,
		Action: e.Action, ResourceType: e.ResourceType, ResourceID: e.ResourceID, Outcome: e.Outcome,
		RequestID: e.RequestID, Reason: e.Reason, Detail: detail,
	}); err != nil {
		return err
	}
	return markCreate(ctx, tx, e)
}

// RecordOrganization writes e to the audit log of organization id; tx is in the organization scope of id, or in
// platform scope for what the platform does to an organization. The detail is redacted as for a tenant.
func RecordOrganization(ctx context.Context, tx store.Tx, id organization.ID, e Event) error {
	detail, err := marshalDetail(e.Detail)
	if err != nil {
		return err
	}
	if err := queries.New(tx).InsertOrganizationAuditEvent(ctx, queries.InsertOrganizationAuditEventParams{
		OrganizationID: id.String(), ActorType: string(e.Actor.Type), ActorID: e.Actor.ID, ActorName: e.Actor.Name, KeyID: e.Actor.KeyID,
		Action: e.Action, ResourceType: e.ResourceType, ResourceID: e.ResourceID, Outcome: e.Outcome,
		RequestID: e.RequestID, Reason: e.Reason, Detail: detail,
	}); err != nil {
		return err
	}
	return markCreate(ctx, tx, e)
}

// RecordAuthFailure writes an authentication failure of the inference listener to the audit
// log of the tenant whose session tx is, through the one function the gateway role may
// execute. keyID is the key ID that was presented, reason a lower-case word, requestID the
// 32-hex request ID.
func RecordAuthFailure(ctx context.Context, tx store.Tx, keyID, reason, requestID string) error {
	return queries.New(tx).RecordAuthFailure(ctx, queries.RecordAuthFailureParams{KeyID: keyID, Reason: reason, RequestID: requestID})
}

// RecordTokenAuthFailure writes the refusal of a token of the inference listener to the audit log
// of the tenant whose session tx is, through the one function the gateway role may execute. scope
// is "tenant" or "platform", issuerID the ID of the registration that selected the token, reason a
// lower-case word, subject the verified subject (empty unless the signature was verified) and
// requestID the 32-hex request ID. It is given no token, no header and no unverified claim.
func RecordTokenAuthFailure(ctx context.Context, tx store.Tx, scope, issuerID, reason, subject, requestID string) error {
	return queries.New(tx).RecordTokenAuthFailure(ctx, queries.RecordTokenAuthFailureParams{
		Scope: scope, IssuerID: issuerID, Reason: reason, Subject: subject, RequestID: requestID,
	})
}

// RecordIssuerTokenFailure writes the refusal of a token whose identity is no tenant's to the audit log of the issuer's
// organization, or to the platform's for an issuer of the platform, through the one function the gateway and the
// administration roles may execute; tx needs no scope. listener is "inference" or "admin". It reports whether a row
// was written: an issuer that no longer exists, or whose organization is deleted, has no log.
func RecordIssuerTokenFailure(ctx context.Context, tx store.Tx, issuerID, reason, subject, listener, requestID string) (bool, error) {
	return queries.New(tx).RecordOrganizationTokenFailure(ctx, queries.RecordOrganizationTokenFailureParams{
		IssuerID: issuerID, Reason: reason, Subject: subject, Listener: listener, RequestID: requestID,
	})
}
