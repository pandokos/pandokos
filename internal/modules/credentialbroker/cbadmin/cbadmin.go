// Package cbadmin is the credential broker's part of the administration API: the handlers of the seven
// operations of connections (ADR 0098).
package cbadmin

import (
	"net/netip"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// Owner is the owner label of the operations of this package in the API document (x-pandokos-owner).
const Owner = "credential-broker"

// Options configure the handlers.
type Options struct {
	Base            *admin.Base
	Sealer          *vault.Sealer
	PrivateNetworks []netip.Prefix
}

// Server serves the operations of connections.
type Server struct{ o Options }

// New returns the handlers.
func New(o Options) *Server { return &Server{o: o} }

// Part is what the module registers with the administration API. It has no route yet (sprint 15.1, part C5).
func (s *Server) Part() admin.Part { return admin.Part{Owner: Owner} }
