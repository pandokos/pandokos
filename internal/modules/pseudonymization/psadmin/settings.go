package psadmin

import (
	"context"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
)

func settingsAnswer(x psstore.Settings) *adminapi.PseudonymizationSettings {
	out := &adminapi.PseudonymizationSettings{DefaultRestore: modeName(x.DefaultRestore), DefaultSimilarWords: x.DefaultSimilarWords,
		ExportEnabled: x.Export.Enabled, ExportEndpoint: x.Export.Endpoint, ExportHeadersSet: x.Export.HeadersSet,
		OrganizationExportEndpoint: x.Export.OrganizationEndpoint}
	if x.UnusedRetentionDays != nil {
		out.UnusedRetentionDays = *x.UnusedRetentionDays
	}
	return out
}

// GetPseudonymizationSettings serves getPseudonymizationSettings.
func (s *Server) GetPseudonymizationSettings(ctx context.Context, in adminapi.GetPseudonymizationSettingsInput) (*adminapi.PseudonymizationSettings, error) {
	return run(ctx, s, "get_settings", in.Tenant, func(ctx context.Context, t tenant.ID) (*adminapi.PseudonymizationSettings, error) {
		x, err := s.o.Store.Settings(ctx, t)
		if err != nil {
			return nil, err
		}
		return settingsAnswer(x), nil
	})
}

// UpdatePseudonymizationSettings serves updatePseudonymizationSettings.
func (s *Server) UpdatePseudonymizationSettings(ctx context.Context, in adminapi.UpdatePseudonymizationSettingsInput) (*adminapi.PseudonymizationSettings, error) {
	return run(ctx, s, "update_settings", in.Tenant, func(ctx context.Context, t tenant.ID) (*adminapi.PseudonymizationSettings, error) {
		body := in.Body
		var c psstore.SettingsChange
		if body.DefaultRestore.Set {
			m := modeOf(body.DefaultRestore.Value)
			c.DefaultRestore = &m
		}
		if body.DefaultSimilarWords.Set {
			c.DefaultSimilarWords = &body.DefaultSimilarWords.Value
		}
		if c.SetRetention = body.UnusedRetentionDays.Set; c.SetRetention && !body.UnusedRetentionDays.Null {
			c.UnusedRetentionDays = &body.UnusedRetentionDays.Value
		}
		if body.ExportEnabled.Set || body.ExportEndpoint.Set || body.ExportHeaders.Set {
			if err := s.gate(ctx, ExportGateSchema, &s.exportComplete); err != nil {
				return nil, err
			}
			var err error
			if c.Export, err = s.exportChange(body); err != nil {
				return nil, err
			}
		}
		x, err := s.o.Store.UpdateSettings(ctx, t, c, func(ctx context.Context, tx store.Tx, before, after psstore.Settings) error {
			detail := map[string]any{}
			if a, b := before.DefaultRestore, after.DefaultRestore; a != b {
				detail["default_restore"] = admin.Change(modeName(a), modeName(b))
			}
			if a, b := before.DefaultSimilarWords, after.DefaultSimilarWords; a != b {
				detail["default_similar_words"] = admin.Change(a, b)
			}
			if a, b := days(before.UnusedRetentionDays), days(after.UnusedRetentionDays); a != b {
				detail["unused_retention_days"] = admin.Change(a, b)
			}
			exportDetail(detail, before.Export, after.Export)
			if err := admin.RecordDataKey(ctx, tx, t, after.Export.Sealed); err != nil {
				return err
			}
			return s.record(ctx, tx, t, "pseudonymization_settings.update", resourceSettings, t.String(), detail)
		})
		var refusedBy *psstore.ExportError
		if errors.As(err, &refusedBy) {
			return nil, invalidState("export_"+refusedBy.Member, refusedBy.Why)
		}
		if errors.Is(err, psstore.ErrInvalidState) {
			field := "default_restore"
			if c.DefaultSimilarWords != nil && *c.DefaultSimilarWords {
				field = "default_similar_words"
			}
			return nil, invalidState(field, "similar words need the normalized restoration")
		}
		if err != nil {
			return nil, err
		}
		return settingsAnswer(x), nil
	})
}

// days is a number of days of retention as an audit row writes it: nothing for never.
func days(n *int) any {
	if n == nil {
		return nil
	}
	return *n
}
