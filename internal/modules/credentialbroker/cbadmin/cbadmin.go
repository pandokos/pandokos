// Package cbadmin is the credential broker's part of the administration API: the handlers of the seven
// operations of connections (ADR 0098).
//
// Rules that hold for every handler here: a write locks the connection's row first; the audit row is written in the
// transaction that changes the data; the secret of a request is a secret.Secret from the moment it is read; only
// metadata of a stored credential is read, the admin role cannot read the sealed secret.
package cbadmin

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// Owner is the owner label of the operations of this package in the API document (x-pandokos-owner).
const Owner = "credential-broker"

// gateSchema is the schema whose upgrade must be declared complete before a connection is created: a worker of an
// earlier release does not erase the module's rows with a tenant.
const gateSchema = 28

var errUpgradePending = errors.New("cbadmin: the upgrade that brings connections is not complete")

// Options configure the handlers.
type Options struct {
	// Base is the kit of the administration API.
	Base *admin.Base
	// Sealer seals the credentials of connections, in the module's key domain.
	Sealer *vault.Sealer
	// PrivateNetworks are the networks that private connections may reach.
	PrivateNetworks []netip.Prefix
	// Consent is what a consent is started with.
	Consent ConsentOptions
}

// ConsentOptions configure the start of a consent.
type ConsentOptions struct {
	RedirectURI string        // empty: the start answers invalid_state
	TTL         time.Duration // the life of a started consent
}

// Server serves the operations of connections.
type Server struct {
	o Options
	// complete keeps a true answer of the gate for the life of the process.
	complete atomic.Bool
}

var _ adminapi.CredentialBrokerServer = (*Server)(nil)

// New returns the handlers.
func New(o Options) *Server { return &Server{o: o} }

// Part is what the module registers with the administration API.
func (s *Server) Part() admin.Part {
	return admin.Part{Owner: Owner, Routes: adminapi.CredentialBrokerRoutes(s).MapErrors(mapError)}
}

// mapError turns the errors that only a handler of this package returns into their problems.
func mapError(err error) error {
	if errors.Is(err, errUpgradePending) {
		return &adminapi.RequestError{Status: http.StatusConflict, Code: adminapi.ProblemCodeUpgradePending}
	}
	return err
}

func (s *Server) gate(ctx context.Context) error {
	if s.complete.Load() {
		return nil
	}
	done, err := s.o.Base.DB().UpgradeCompleted(ctx, gateSchema)
	if err != nil {
		return err
	}
	if !done {
		return errUpgradePending
	}
	s.complete.Store(true)
	return nil
}

// fieldError is the field of the request that a rule of the domain names; nil for no error.
func fieldError(err error) *adminapi.FieldError {
	var e *connection.Error
	if !errors.As(err, &e) {
		return nil
	}
	return &adminapi.FieldError{Field: e.Field, Message: e.Message}
}
