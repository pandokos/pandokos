package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/adminapi"
)

// The ten operations of the certificate scopes and mappings of sprint 8.3 answer 404 until the operations
// are removed from the API (a client certificate is no longer a credential; ADR 0087).

func (s *server) ListCertificateScopes(_ context.Context, _ adminapi.ListCertificateScopesInput) (*adminapi.CertificateScopeList, error) {
	return nil, errNotFound
}

func (s *server) ListTenantCertificateScopes(_ context.Context, _ adminapi.ListTenantCertificateScopesInput) (*adminapi.CertificateScopeList, error) {
	return nil, errNotFound
}

func (s *server) CreateCertificateScope(_ context.Context, _ adminapi.CreateCertificateScopeInput) (*adminapi.CertificateScope, error) {
	return nil, errNotFound
}

func (s *server) GetCertificateScope(_ context.Context, _ adminapi.GetCertificateScopeInput) (*adminapi.CertificateScope, error) {
	return nil, errNotFound
}

func (s *server) UpdateCertificateScope(_ context.Context, _ adminapi.UpdateCertificateScopeInput) (*adminapi.CertificateScope, error) {
	return nil, errNotFound
}

func (s *server) DeleteCertificateScope(_ context.Context, _ adminapi.DeleteCertificateScopeInput) (*adminapi.NoContent, error) {
	return nil, errNotFound
}

func (s *server) ListCertificateMappings(_ context.Context, _ adminapi.ListCertificateMappingsInput) (*adminapi.CertificateMappingList, error) {
	return nil, errNotFound
}

func (s *server) CreateCertificateMapping(_ context.Context, _ adminapi.CreateCertificateMappingInput) (*adminapi.CertificateMapping, error) {
	return nil, errNotFound
}

func (s *server) GetCertificateMapping(_ context.Context, _ adminapi.GetCertificateMappingInput) (*adminapi.CertificateMapping, error) {
	return nil, errNotFound
}

func (s *server) DeleteCertificateMapping(_ context.Context, _ adminapi.DeleteCertificateMappingInput) (*adminapi.NoContent, error) {
	return nil, errNotFound
}
