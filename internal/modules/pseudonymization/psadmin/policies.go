package psadmin

import (
	"context"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// The operations on the policies of a tenant.

var errNotYet = errors.New("psadmin: the operation is not there yet")

// ListPolicies serves listPolicies.
func (s *Server) ListPolicies(context.Context, adminapi.ListPoliciesInput) (*adminapi.PseudonymizationPolicyList, error) {
	return nil, errNotYet
}

// GetPolicy serves getPolicy.
func (s *Server) GetPolicy(context.Context, adminapi.GetPolicyInput) (*adminapi.PseudonymizationPolicy, error) {
	return nil, errNotYet
}

// GetPolicyContent serves getPolicyContent.
func (s *Server) GetPolicyContent(context.Context, adminapi.GetPolicyContentInput) (*adminapi.PseudonymizationPolicyContent, error) {
	return nil, errNotYet
}

// PutPolicy serves putPolicy.
func (s *Server) PutPolicy(context.Context, adminapi.PutPolicyInput) (*adminapi.PseudonymizationPolicy, error) {
	return nil, errNotYet
}

// DeletePolicy serves deletePolicy.
func (s *Server) DeletePolicy(context.Context, adminapi.DeletePolicyInput) (*adminapi.NoContent, error) {
	return nil, errNotYet
}
