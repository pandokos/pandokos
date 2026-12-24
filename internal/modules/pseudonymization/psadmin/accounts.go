package psadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// The operations on the bindings of the service accounts.

// ListPolicyBindings serves listPolicyBindings.
func (s *Server) ListPolicyBindings(context.Context, adminapi.ListPolicyBindingsInput) (*adminapi.PseudonymizationBindingList, error) {
	return nil, errNotYet
}

// GetAccountPolicy serves getAccountPolicy.
func (s *Server) GetAccountPolicy(context.Context, adminapi.GetAccountPolicyInput) (*adminapi.AccountPolicy, error) {
	return nil, errNotYet
}

// SetAccountPolicy serves setAccountPolicy.
func (s *Server) SetAccountPolicy(context.Context, adminapi.SetAccountPolicyInput) (*adminapi.AccountPolicy, error) {
	return nil, errNotYet
}

// ClearAccountPolicy serves clearAccountPolicy.
func (s *Server) ClearAccountPolicy(context.Context, adminapi.ClearAccountPolicyInput) (*adminapi.NoContent, error) {
	return nil, errNotYet
}
