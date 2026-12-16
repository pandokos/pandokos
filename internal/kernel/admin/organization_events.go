package admin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// The event webhook of an organization and the export of its events (sprint 13.3, part C7). The operations answer 501
// until then.

// GetOrganizationEventWebhook is not implemented yet.
func (s *server) GetOrganizationEventWebhook(context.Context, adminapi.GetOrganizationEventWebhookInput) (*adminapi.OrganizationEventWebhook, error) {
	return nil, ErrNotImplemented
}

// PutOrganizationEventWebhook is not implemented yet.
func (s *server) PutOrganizationEventWebhook(context.Context, adminapi.PutOrganizationEventWebhookInput) (*adminapi.OrganizationEventWebhookCreated, error) {
	return nil, ErrNotImplemented
}

// DeleteOrganizationEventWebhook is not implemented yet.
func (s *server) DeleteOrganizationEventWebhook(context.Context, adminapi.DeleteOrganizationEventWebhookInput) (*adminapi.OrganizationEventWebhook, error) {
	return nil, ErrNotImplemented
}

// RotateOrganizationEventWebhookSecret is not implemented yet.
func (s *server) RotateOrganizationEventWebhookSecret(context.Context, adminapi.RotateOrganizationEventWebhookSecretInput) (*adminapi.OrganizationEventWebhookCreated, error) {
	return nil, ErrNotImplemented
}

// ExportOrganizationEvents is not implemented yet.
func (s *server) ExportOrganizationEvents(context.Context, adminapi.ExportOrganizationEventsInput) (*adminapi.Stream, error) {
	return nil, ErrNotImplemented
}
