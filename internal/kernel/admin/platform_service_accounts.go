package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// ListPlatformServiceAccounts is not implemented yet (part C4 of sprint 13.2).
func (s *server) ListPlatformServiceAccounts(_ context.Context, _ adminapi.ListPlatformServiceAccountsInput) (*adminapi.PlatformServiceAccountList, error) {
	return nil, ErrNotImplemented
}

// CreatePlatformServiceAccount is not implemented yet (part C4 of sprint 13.2).
func (s *server) CreatePlatformServiceAccount(_ context.Context, _ adminapi.CreatePlatformServiceAccountInput) (*adminapi.PlatformServiceAccount, error) {
	return nil, ErrNotImplemented
}

// GetPlatformServiceAccount is not implemented yet (part C4 of sprint 13.2).
func (s *server) GetPlatformServiceAccount(_ context.Context, _ adminapi.GetPlatformServiceAccountInput) (*adminapi.PlatformServiceAccount, error) {
	return nil, ErrNotImplemented
}

// UpdatePlatformServiceAccount is not implemented yet (part C4 of sprint 13.2).
func (s *server) UpdatePlatformServiceAccount(_ context.Context, _ adminapi.UpdatePlatformServiceAccountInput) (*adminapi.PlatformServiceAccount, error) {
	return nil, ErrNotImplemented
}

// DisablePlatformServiceAccount is not implemented yet (part C4 of sprint 13.2).
func (s *server) DisablePlatformServiceAccount(_ context.Context, _ adminapi.DisablePlatformServiceAccountInput) (*adminapi.PlatformServiceAccount, error) {
	return nil, ErrNotImplemented
}

// EnablePlatformServiceAccount is not implemented yet (part C4 of sprint 13.2).
func (s *server) EnablePlatformServiceAccount(_ context.Context, _ adminapi.EnablePlatformServiceAccountInput) (*adminapi.PlatformServiceAccount, error) {
	return nil, ErrNotImplemented
}
