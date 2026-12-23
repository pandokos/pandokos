package psadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

func settingsAnswer(x Settings) *adminapi.PseudonymizationSettings {
	return &adminapi.PseudonymizationSettings{DefaultRestore: modeName(x.Defaults.Restore),
		DefaultSimilarWords: x.Defaults.SimilarWords, UnusedRetentionDays: x.UnusedRetentionDays}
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
		change := func(current Settings) (Settings, error) {
			next := current
			body := in.Body
			if body.DefaultRestore.Set {
				next.Defaults.Restore = modeOf(body.DefaultRestore.Value)
			}
			if body.DefaultSimilarWords.Set {
				next.Defaults.SimilarWords = body.DefaultSimilarWords.Value
			}
			if body.UnusedRetentionDays.Set {
				next.UnusedRetentionDays = 0
				if !body.UnusedRetentionDays.Null {
					next.UnusedRetentionDays = body.UnusedRetentionDays.Value
				}
			}
			if next.Defaults.SimilarWords && next.Defaults.Restore == canon.Exact {
				field := "default_restore"
				if body.DefaultSimilarWords.Set {
					field = "default_similar_words"
				}
				return current, invalidState(field, "similar words need the normalized restoration")
			}
			return next, nil
		}
		x, err := s.o.Store.UpdateSettings(ctx, t, change, func(tx store.Tx, before, after Settings) error {
			detail := map[string]any{}
			if a, b := before.Defaults.Restore, after.Defaults.Restore; a != b {
				detail["default_restore"] = admin.Change(modeName(a), modeName(b))
			}
			if a, b := before.Defaults.SimilarWords, after.Defaults.SimilarWords; a != b {
				detail["default_similar_words"] = admin.Change(a, b)
			}
			if a, b := before.UnusedRetentionDays, after.UnusedRetentionDays; a != b {
				detail["unused_retention_days"] = admin.Change(days(a), days(b))
			}
			return s.record(ctx, tx, t, "pseudonymization_settings.update", resourceSettings, t.String(), detail)
		})
		if err != nil {
			return nil, err
		}
		return settingsAnswer(x), nil
	})
}

// days is a number of days of retention as an audit row writes it: nothing for never.
func days(n int) any {
	if n == 0 {
		return nil
	}
	return n
}
