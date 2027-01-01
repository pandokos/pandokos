package adminapi_test

// The operations of pseudonymization on the fake: each records its input.

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

func (f *fake) ProtectTexts(_ context.Context, in adminapi.ProtectTextsInput) (*adminapi.ProtectResponse, error) {
	f.rec("protectTexts", in)
	return &adminapi.ProtectResponse{}, nil
}
func (f *fake) RestoreTexts(_ context.Context, in adminapi.RestoreTextsInput) (*adminapi.RestoreResponse, error) {
	f.rec("restoreTexts", in)
	return &adminapi.RestoreResponse{}, nil
}
func (f *fake) CheckTexts(_ context.Context, in adminapi.CheckTextsInput) (*adminapi.CheckResponse, error) {
	f.rec("checkTexts", in)
	return &adminapi.CheckResponse{}, nil
}
func (f *fake) RegisterPeople(_ context.Context, in adminapi.RegisterPeopleInput) (*adminapi.RegisterResponse, error) {
	f.rec("registerPeople", in)
	return &adminapi.RegisterResponse{}, nil
}
func (f *fake) RemovePeople(_ context.Context, in adminapi.RemovePeopleInput) (*adminapi.RemoveResponse, error) {
	f.rec("removePeople", in)
	return &adminapi.RemoveResponse{}, nil
}
func (f *fake) EraseValues(_ context.Context, in adminapi.EraseValuesInput) (*adminapi.EraseResponse, error) {
	f.rec("eraseValues", in)
	return &adminapi.EraseResponse{}, nil
}
func (f *fake) RetireScope(_ context.Context, in adminapi.RetireScopeInput) (*adminapi.PseudonymizationScope, error) {
	f.rec("retireScope", in)
	return &adminapi.PseudonymizationScope{}, nil
}
func (f *fake) ConfigureScope(_ context.Context, in adminapi.ConfigureScopeInput) (*adminapi.PseudonymizationScope, error) {
	f.rec("configureScope", in)
	return &adminapi.PseudonymizationScope{}, nil
}
func (f *fake) DescribeScope(_ context.Context, in adminapi.DescribeScopeInput) (*adminapi.PseudonymizationScope, error) {
	f.rec("describeScope", in)
	return &adminapi.PseudonymizationScope{}, nil
}
func (f *fake) ListScopes(_ context.Context, in adminapi.ListScopesInput) (*adminapi.PseudonymizationScopeList, error) {
	f.rec("listScopes", in)
	return &adminapi.PseudonymizationScopeList{}, nil
}
func (f *fake) ExportVaultValues(_ context.Context, in adminapi.ExportVaultValuesInput) (*adminapi.Stream, error) {
	f.rec("exportVaultValues", in)
	return f.stream("exportVaultValues", "application/x-ndjson")
}
func (f *fake) GetPseudonymizationSettings(_ context.Context, in adminapi.GetPseudonymizationSettingsInput) (*adminapi.PseudonymizationSettings, error) {
	f.rec("getPseudonymizationSettings", in)
	return &adminapi.PseudonymizationSettings{}, nil
}
func (f *fake) GetPseudonymizationKinds(_ context.Context, in adminapi.GetPseudonymizationKindsInput) (*adminapi.PseudonymizationCatalogue, error) {
	f.rec("getPseudonymizationKinds", in)
	return &adminapi.PseudonymizationCatalogue{}, nil
}
func (f *fake) UpdatePseudonymizationSettings(_ context.Context, in adminapi.UpdatePseudonymizationSettingsInput) (*adminapi.PseudonymizationSettings, error) {
	f.rec("updatePseudonymizationSettings", in)
	return &adminapi.PseudonymizationSettings{}, nil
}
func (f *fake) ListPolicies(_ context.Context, in adminapi.ListPoliciesInput) (*adminapi.PseudonymizationPolicyList, error) {
	f.rec("listPolicies", in)
	return &adminapi.PseudonymizationPolicyList{}, nil
}
func (f *fake) GetPolicy(_ context.Context, in adminapi.GetPolicyInput) (*adminapi.PseudonymizationPolicy, error) {
	f.rec("getPolicy", in)
	return &adminapi.PseudonymizationPolicy{}, nil
}
func (f *fake) GetPolicyContent(_ context.Context, in adminapi.GetPolicyContentInput) (*adminapi.PseudonymizationPolicyContent, error) {
	f.rec("getPolicyContent", in)
	return &adminapi.PseudonymizationPolicyContent{}, nil
}
func (f *fake) PutPolicy(_ context.Context, in adminapi.PutPolicyInput) (*adminapi.PseudonymizationPolicy, error) {
	f.rec("putPolicy", in)
	return &adminapi.PseudonymizationPolicy{}, nil
}
func (f *fake) DeletePolicy(_ context.Context, in adminapi.DeletePolicyInput) (*adminapi.NoContent, error) {
	f.rec("deletePolicy", in)
	return &adminapi.NoContent{}, nil
}
func (f *fake) ListPolicyBindings(_ context.Context, in adminapi.ListPolicyBindingsInput) (*adminapi.PseudonymizationBindingList, error) {
	f.rec("listPolicyBindings", in)
	return &adminapi.PseudonymizationBindingList{}, nil
}
func (f *fake) GetAccountPolicy(_ context.Context, in adminapi.GetAccountPolicyInput) (*adminapi.AccountPolicy, error) {
	f.rec("getAccountPolicy", in)
	return &adminapi.AccountPolicy{}, nil
}
func (f *fake) SetAccountPolicy(_ context.Context, in adminapi.SetAccountPolicyInput) (*adminapi.AccountPolicy, error) {
	f.rec("setAccountPolicy", in)
	return &adminapi.AccountPolicy{}, nil
}
func (f *fake) ClearAccountPolicy(_ context.Context, in adminapi.ClearAccountPolicyInput) (*adminapi.NoContent, error) {
	f.rec("clearAccountPolicy", in)
	return &adminapi.NoContent{}, nil
}

func (f *fake) GetOrganizationPseudonymizationExport(_ context.Context, in adminapi.GetOrganizationPseudonymizationExportInput) (*adminapi.PseudonymizationOrganizationExport, error) {
	f.rec("getOrganizationPseudonymizationExport", in)
	return &adminapi.PseudonymizationOrganizationExport{}, nil
}

func (f *fake) PutOrganizationPseudonymizationExport(_ context.Context, in adminapi.PutOrganizationPseudonymizationExportInput) (*adminapi.PseudonymizationOrganizationExport, error) {
	f.rec("putOrganizationPseudonymizationExport", in)
	return &adminapi.PseudonymizationOrganizationExport{}, nil
}

func (f *fake) DeleteOrganizationPseudonymizationExport(_ context.Context, in adminapi.DeleteOrganizationPseudonymizationExportInput) (*adminapi.PseudonymizationOrganizationExport, error) {
	f.rec("deleteOrganizationPseudonymizationExport", in)
	return &adminapi.PseudonymizationOrganizationExport{}, nil
}
