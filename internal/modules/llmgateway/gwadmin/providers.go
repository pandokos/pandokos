package gwadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/catalog"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

// ListProviders lists the providers of the catalogue, by name.
func (s *server) ListProviders(ctx context.Context, in adminapi.ListProvidersInput) (*adminapi.ProviderList, error) {
	after, name, _, err := admin.DecodeCursor(in.Cursor, "name")
	if err != nil {
		return nil, err
	}
	limit, ask := admin.LimitOf(in.Limit)
	var rows []queries.PandokosProvider
	err = s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, _ *kqueries.Queries) error {
		q := queries.New(tx)
		var err error
		rows, err = q.ListProviders(ctx, queries.ListProvidersParams{After: after, AfterName: name, PageSize: ask})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.ProviderList{Items: []adminapi.Provider{}}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = admin.EncodeCursor("name", rows[limit-1].Name, rows[limit-1].ID)
			break
		}
		out.Items = append(out.Items, providerOut(r))
	}
	return out, nil
}

// GetProvider reads a provider.
func (s *server) GetProvider(ctx context.Context, in adminapi.GetProviderInput) (*adminapi.Provider, error) {
	var row queries.PandokosProvider
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, _ *kqueries.Queries) error {
		q := queries.New(tx)
		var err error
		row, err = q.GetProvider(ctx, in.Provider)
		return err
	})
	if admin.IsNoRowsErr(err) {
		return nil, admin.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	o := providerOut(row)
	return &o, nil
}

// errOmitAnthropic refuses the omit option for the anthropic family, which ignores it.
var errOmitAnthropic = admin.Invalid("stream_usage_option", "must be add for a provider of family anthropic")

// CreateProvider adds a provider to the catalogue.
func (s *server) CreateProvider(ctx context.Context, in adminapi.CreateProviderInput) (*adminapi.Provider, error) {
	b := in.Body
	if err := catalog.ValidateProviderName(b.Name); err != nil {
		return nil, refusal("name", err)
	}
	option := b.StreamUsageOption
	if option == "" {
		option = adminapi.StreamUsageOptionAdd
	}
	if option == adminapi.StreamUsageOptionOmit && b.ApiFamily == adminapi.ApiFamilyAnthropic {
		return nil, errOmitAnthropic
	}
	var out adminapi.Provider
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, _ *kqueries.Queries) error {
		q := queries.New(tx)
		row, err := q.CreateProvider(ctx, queries.CreateProviderParams{
			Name: b.Name, DisplayName: b.DisplayName, Description: b.Description, ApiFamily: string(b.ApiFamily), Enabled: true, DatasetProvider: b.DatasetProvider,
			StreamUsageOption: string(option),
		})
		if err != nil {
			return err
		}
		out = providerOut(row)
		return audit.RecordPlatform(ctx, tx, admin.PlatformEvent(ctx, "provider.create", "provider", row.Name, map[string]any{
			"name": row.Name, "api_family": row.ApiFamily, "display_name": row.DisplayName, "description": row.Description,
			"dataset_provider": row.DatasetProvider, "enabled": row.Enabled, "stream_usage_option": row.StreamUsageOption}))
	})
	if err != nil {
		return nil, mapCatalogError(err)
	}
	return &out, nil
}

// UpdateProvider changes the members that are present.
func (s *server) UpdateProvider(ctx context.Context, in adminapi.UpdateProviderInput) (*adminapi.Provider, error) {
	b := in.Body
	var out adminapi.Provider
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, _ *kqueries.Queries) error {
		q := queries.New(tx)
		cur, err := q.GetProvider(ctx, in.Provider)
		if admin.IsNoRowsErr(err) {
			return admin.ErrNotFound
		}
		if err != nil {
			return err
		}
		detail := map[string]any{}
		par := queries.UpdateProviderParams{Name: cur.Name}
		if b.DisplayName.Set && b.DisplayName.Value != cur.DisplayName {
			par.SetDisplayName, par.DisplayName = true, b.DisplayName.Value
			detail["display_name"] = admin.Change(cur.DisplayName, b.DisplayName.Value)
		}
		if b.Description.Set && b.Description.Value != cur.Description {
			par.SetDescription, par.Description = true, b.Description.Value
			detail["description"] = admin.Change(cur.Description, b.Description.Value)
		}
		if b.Enabled.Set && b.Enabled.Value != cur.Enabled {
			par.SetEnabled, par.Enabled = true, b.Enabled.Value
			detail["enabled"] = admin.Change(cur.Enabled, b.Enabled.Value)
		}
		if b.DatasetProvider.Set && b.DatasetProvider.Value != cur.DatasetProvider {
			par.SetDatasetProvider, par.DatasetProvider = true, b.DatasetProvider.Value
			detail["dataset_provider"] = admin.Change(cur.DatasetProvider, b.DatasetProvider.Value)
		}
		if b.StreamUsageOption.Set && b.StreamUsageOption.Value == adminapi.StreamUsageOptionOmit && cur.ApiFamily == string(adminapi.ApiFamilyAnthropic) {
			return errOmitAnthropic
		}
		if b.StreamUsageOption.Set && string(b.StreamUsageOption.Value) != cur.StreamUsageOption {
			par.SetStreamUsageOption, par.StreamUsageOption = true, string(b.StreamUsageOption.Value)
			detail["stream_usage_option"] = admin.Change(cur.StreamUsageOption, string(b.StreamUsageOption.Value))
		}
		if len(detail) == 0 {
			out = providerOut(cur)
			return nil
		}
		row, err := q.UpdateProvider(ctx, par)
		if err != nil {
			return err
		}
		out = providerOut(row)
		return audit.RecordPlatform(ctx, tx, admin.PlatformEvent(ctx, "provider.update", "provider", row.Name, detail))
	})
	if err != nil {
		return nil, mapCatalogError(err)
	}
	return &out, nil
}

// DeleteProvider removes a provider that nothing references.
func (s *server) DeleteProvider(ctx context.Context, in adminapi.DeleteProviderInput) (*adminapi.Provider, error) {
	var out adminapi.Provider
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, _ *kqueries.Queries) error {
		q := queries.New(tx)
		row, err := q.DeleteProvider(ctx, in.Provider)
		if admin.IsNoRowsErr(err) {
			return admin.ErrNotFound
		}
		if err != nil {
			return err
		}
		out = providerOut(row)
		return audit.RecordPlatform(ctx, tx, admin.PlatformEvent(ctx, "provider.delete", "provider", row.Name, map[string]any{
			"name": row.Name, "api_family": row.ApiFamily}))
	})
	if err != nil {
		return nil, mapCatalogError(err)
	}
	return &out, nil
}
