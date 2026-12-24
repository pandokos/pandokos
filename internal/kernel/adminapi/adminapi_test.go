package adminapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

const (
	tid  = "0192f0f0-0000-7000-8000-000000000001"
	sid  = "0192f0f0-0000-7000-8000-000000000002"
	vk   = "tabcdefghijklmnop"
	pk   = "pabcdefghijklmnop"
	cid  = "0192f0f0-0000-7000-8000-000000000003"
	mid  = "0192f0f0-0000-7000-8000-000000000004" // a model
	pvid = "0192f0f0-0000-7000-8000-000000000005" // a price version, a price import
	did  = "0192f0f0-0000-7000-8000-000000000006" // an event destination
)

// fake is an adminapi.Server that records the input of every call and answers with zero values.
type fake struct {
	adminapi.Server // every operation has a method below; the embedded interface only keeps the fake short to read
	mu              sync.Mutex
	got             map[string]any
}

func (f *fake) rec(id string, in any) { f.mu.Lock(); f.got[id] = in; f.mu.Unlock() }
func (f *fake) last(id string) any    { f.mu.Lock(); defer f.mu.Unlock(); return f.got[id] }
func (f *fake) reset()                { f.mu.Lock(); f.got = map[string]any{}; f.mu.Unlock() }

func (f *fake) ListPermissions(_ context.Context, in adminapi.ListPermissionsInput) (*adminapi.PermissionList, error) {
	f.rec("listPermissions", in)
	return &adminapi.PermissionList{}, nil
}
func (f *fake) ListBuiltinRoles(_ context.Context, in adminapi.ListBuiltinRolesInput) (*adminapi.BuiltinRoleList, error) {
	f.rec("listBuiltinRoles", in)
	return &adminapi.BuiltinRoleList{}, nil
}
func (f *fake) ListRoles(_ context.Context, in adminapi.ListRolesInput) (*adminapi.RoleList, error) {
	f.rec("listRoles", in)
	return &adminapi.RoleList{}, nil
}
func (f *fake) CreateRole(_ context.Context, in adminapi.CreateRoleInput) (*adminapi.Role, error) {
	f.rec("createRole", in)
	return &adminapi.Role{}, nil
}
func (f *fake) GetRole(_ context.Context, in adminapi.GetRoleInput) (*adminapi.Role, error) {
	f.rec("getRole", in)
	return &adminapi.Role{}, nil
}
func (f *fake) UpdateRole(_ context.Context, in adminapi.UpdateRoleInput) (*adminapi.Role, error) {
	f.rec("updateRole", in)
	return &adminapi.Role{}, nil
}
func (f *fake) DeleteRole(_ context.Context, in adminapi.DeleteRoleInput) (*adminapi.NoContent, error) {
	f.rec("deleteRole", in)
	return &adminapi.NoContent{}, nil
}
func (f *fake) DeactivateRole(_ context.Context, in adminapi.DeactivateRoleInput) (*adminapi.Role, error) {
	f.rec("deactivateRole", in)
	return &adminapi.Role{}, nil
}
func (f *fake) ActivateRole(_ context.Context, in adminapi.ActivateRoleInput) (*adminapi.Role, error) {
	f.rec("activateRole", in)
	return &adminapi.Role{}, nil
}
func (f *fake) ListTenantSupportActions(_ context.Context, in adminapi.ListTenantSupportActionsInput) (*adminapi.SupportActionList, error) {
	f.rec("listTenantSupportActions", in)
	return &adminapi.SupportActionList{}, nil
}
func (f *fake) OpenSupportAction(_ context.Context, in adminapi.OpenSupportActionInput) (*adminapi.SupportAction, error) {
	f.rec("openSupportAction", in)
	return &adminapi.SupportAction{}, nil
}
func (f *fake) GetTenantSupportAction(_ context.Context, in adminapi.GetTenantSupportActionInput) (*adminapi.SupportAction, error) {
	f.rec("getTenantSupportAction", in)
	return &adminapi.SupportAction{}, nil
}
func (f *fake) CloseSupportAction(_ context.Context, in adminapi.CloseSupportActionInput) (*adminapi.SupportAction, error) {
	f.rec("closeSupportAction", in)
	return &adminapi.SupportAction{}, nil
}
func (f *fake) ListSupportActions(_ context.Context, in adminapi.ListSupportActionsInput) (*adminapi.SupportActionList, error) {
	f.rec("listSupportActions", in)
	return &adminapi.SupportActionList{}, nil
}
func (f *fake) GetSupportAction(_ context.Context, in adminapi.GetSupportActionInput) (*adminapi.SupportAction, error) {
	f.rec("getSupportAction", in)
	return &adminapi.SupportAction{}, nil
}
func (f *fake) EndSupportAction(_ context.Context, in adminapi.EndSupportActionInput) (*adminapi.SupportAction, error) {
	f.rec("endSupportAction", in)
	return &adminapi.SupportAction{}, nil
}
func (f *fake) GetAuthMethods(_ context.Context, in adminapi.GetAuthMethodsInput) (*adminapi.AuthMethods, error) {
	f.rec("getAuthMethods", in)
	return &adminapi.AuthMethods{}, nil
}
func (f *fake) CompleteOidcSignIn(_ context.Context, in adminapi.CompleteOidcSignInInput) (*adminapi.Redirect, error) {
	f.rec("completeOidcSignIn", in)
	return &adminapi.Redirect{Location: "/somewhere"}, nil
}
func (f *fake) StartOidcSignIn(_ context.Context, in adminapi.StartOidcSignInInput) (*adminapi.Redirect, error) {
	f.rec("startOidcSignIn", in)
	return &adminapi.Redirect{Location: "/somewhere"}, nil
}
func (f *fake) ChangePassword(_ context.Context, in adminapi.ChangePasswordInput) (*adminapi.Session, error) {
	f.rec("changePassword", in)
	return &adminapi.Session{}, nil
}
func (f *fake) ListOwnSessions(_ context.Context, in adminapi.ListOwnSessionsInput) (*adminapi.SessionList, error) {
	f.rec("listOwnSessions", in)
	return &adminapi.SessionList{}, nil
}
func (f *fake) DeleteOwnSession(_ context.Context, in adminapi.DeleteOwnSessionInput) (*adminapi.Session, error) {
	f.rec("deleteOwnSession", in)
	return &adminapi.Session{}, nil
}
func (f *fake) SignIn(_ context.Context, in adminapi.SignInInput) (*adminapi.Session, error) {
	f.rec("signIn", in)
	return &adminapi.Session{}, nil
}
func (f *fake) SignOut(_ context.Context, in adminapi.SignOutInput) (*adminapi.SignedOut, error) {
	f.rec("signOut", in)
	return &adminapi.SignedOut{}, nil
}
func (f *fake) ListMembers(_ context.Context, in adminapi.ListMembersInput) (*adminapi.MemberList, error) {
	f.rec("listMembers", in)
	return &adminapi.MemberList{}, nil
}
func (f *fake) CreateMember(_ context.Context, in adminapi.CreateMemberInput) (*adminapi.MemberCreated, error) {
	f.rec("createMember", in)
	return &adminapi.MemberCreated{}, nil
}
func (f *fake) GetMember(_ context.Context, in adminapi.GetMemberInput) (*adminapi.Member, error) {
	f.rec("getMember", in)
	return &adminapi.Member{}, nil
}
func (f *fake) UpdateMember(_ context.Context, in adminapi.UpdateMemberInput) (*adminapi.Member, error) {
	f.rec("updateMember", in)
	return &adminapi.Member{}, nil
}
func (f *fake) DeleteMember(_ context.Context, in adminapi.DeleteMemberInput) (*adminapi.Member, error) {
	f.rec("deleteMember", in)
	return &adminapi.Member{}, nil
}
func (f *fake) DisableMember(_ context.Context, in adminapi.DisableMemberInput) (*adminapi.Member, error) {
	f.rec("disableMember", in)
	return &adminapi.Member{}, nil
}
func (f *fake) EnableMember(_ context.Context, in adminapi.EnableMemberInput) (*adminapi.Member, error) {
	f.rec("enableMember", in)
	return &adminapi.Member{}, nil
}
func (f *fake) ResetMemberPassword(_ context.Context, in adminapi.ResetMemberPasswordInput) (*adminapi.PasswordReset, error) {
	f.rec("resetMemberPassword", in)
	return &adminapi.PasswordReset{}, nil
}
func (f *fake) RevokeMemberSessions(_ context.Context, in adminapi.RevokeMemberSessionsInput) (*adminapi.SessionsRevoked, error) {
	f.rec("revokeMemberSessions", in)
	return &adminapi.SessionsRevoked{}, nil
}
func (f *fake) UnlockMember(_ context.Context, in adminapi.UnlockMemberInput) (*adminapi.Member, error) {
	f.rec("unlockMember", in)
	return &adminapi.Member{}, nil
}
func (f *fake) ListUsers(_ context.Context, in adminapi.ListUsersInput) (*adminapi.UserList, error) {
	f.rec("listUsers", in)
	return &adminapi.UserList{}, nil
}
func (f *fake) CreateUser(_ context.Context, in adminapi.CreateUserInput) (*adminapi.UserCreated, error) {
	f.rec("createUser", in)
	return &adminapi.UserCreated{}, nil
}
func (f *fake) GetUser(_ context.Context, in adminapi.GetUserInput) (*adminapi.User, error) {
	f.rec("getUser", in)
	return &adminapi.User{}, nil
}
func (f *fake) UpdateUser(_ context.Context, in adminapi.UpdateUserInput) (*adminapi.User, error) {
	f.rec("updateUser", in)
	return &adminapi.User{}, nil
}
func (f *fake) DisableUser(_ context.Context, in adminapi.DisableUserInput) (*adminapi.User, error) {
	f.rec("disableUser", in)
	return &adminapi.User{}, nil
}
func (f *fake) EnableUser(_ context.Context, in adminapi.EnableUserInput) (*adminapi.User, error) {
	f.rec("enableUser", in)
	return &adminapi.User{}, nil
}
func (f *fake) ResetUserPassword(_ context.Context, in adminapi.ResetUserPasswordInput) (*adminapi.PasswordReset, error) {
	f.rec("resetUserPassword", in)
	return &adminapi.PasswordReset{}, nil
}
func (f *fake) RevokeUserSessions(_ context.Context, in adminapi.RevokeUserSessionsInput) (*adminapi.SessionsRevoked, error) {
	f.rec("revokeUserSessions", in)
	return &adminapi.SessionsRevoked{}, nil
}
func (f *fake) UnlockUser(_ context.Context, in adminapi.UnlockUserInput) (*adminapi.User, error) {
	f.rec("unlockUser", in)
	return &adminapi.User{}, nil
}
func (f *fake) GetMe(_ context.Context, in adminapi.GetMeInput) (*adminapi.Me, error) {
	f.rec("getMe", in)
	return &adminapi.Me{}, nil
}
func (f *fake) ListTenants(_ context.Context, in adminapi.ListTenantsInput) (*adminapi.TenantList, error) {
	f.rec("listTenants", in)
	return &adminapi.TenantList{}, nil
}
func (f *fake) CreateOrganizationTenant(_ context.Context, in adminapi.CreateOrganizationTenantInput) (*adminapi.OrganizationTenantCreated, error) {
	f.rec("createOrganizationTenant", in)
	return &adminapi.OrganizationTenantCreated{}, nil
}
func (f *fake) UpdateOrganizationTenant(_ context.Context, in adminapi.UpdateOrganizationTenantInput) (*adminapi.OrganizationTenant, error) {
	f.rec("updateOrganizationTenant", in)
	return &adminapi.OrganizationTenant{}, nil
}
func (f *fake) GetOwnOrganization(_ context.Context, in adminapi.GetOwnOrganizationInput) (*adminapi.Organization, error) {
	f.rec("getOwnOrganization", in)
	return &adminapi.Organization{}, nil
}
func (f *fake) ListOrganizationTenants(_ context.Context, in adminapi.ListOrganizationTenantsInput) (*adminapi.OrganizationTenantList, error) {
	f.rec("listOrganizationTenants", in)
	return &adminapi.OrganizationTenantList{}, nil
}
func (f *fake) GetOrganizationTenant(_ context.Context, in adminapi.GetOrganizationTenantInput) (*adminapi.OrganizationTenant, error) {
	f.rec("getOrganizationTenant", in)
	return &adminapi.OrganizationTenant{}, nil
}
func (f *fake) SuspendOrganizationTenant(_ context.Context, in adminapi.SuspendOrganizationTenantInput) (*adminapi.OrganizationTenant, error) {
	f.rec("suspendOrganizationTenant", in)
	return &adminapi.OrganizationTenant{}, nil
}
func (f *fake) ReactivateOrganizationTenant(_ context.Context, in adminapi.ReactivateOrganizationTenantInput) (*adminapi.OrganizationTenant, error) {
	f.rec("reactivateOrganizationTenant", in)
	return &adminapi.OrganizationTenant{}, nil
}
func (f *fake) RequestOrganizationTenantDeletion(_ context.Context, in adminapi.RequestOrganizationTenantDeletionInput) (*adminapi.OrganizationTenantDeletion, error) {
	f.rec("requestOrganizationTenantDeletion", in)
	return &adminapi.OrganizationTenantDeletion{}, nil
}
func (f *fake) GetOrganizationTenantDeletion(_ context.Context, in adminapi.GetOrganizationTenantDeletionInput) (*adminapi.OrganizationTenantDeletion, error) {
	f.rec("getOrganizationTenantDeletion", in)
	return &adminapi.OrganizationTenantDeletion{}, nil
}
func (f *fake) CancelOrganizationTenantDeletion(_ context.Context, in adminapi.CancelOrganizationTenantDeletionInput) (*adminapi.OrganizationTenant, error) {
	f.rec("cancelOrganizationTenantDeletion", in)
	return &adminapi.OrganizationTenant{}, nil
}
func (f *fake) ListOrganizationKeys(_ context.Context, in adminapi.ListOrganizationKeysInput) (*adminapi.OrganizationAPIKeyList, error) {
	f.rec("listOrganizationKeys", in)
	return &adminapi.OrganizationAPIKeyList{}, nil
}
func (f *fake) CreateOrganizationKey(_ context.Context, in adminapi.CreateOrganizationKeyInput) (*adminapi.OrganizationAPIKeyCreated, error) {
	f.rec("createOrganizationKey", in)
	return &adminapi.OrganizationAPIKeyCreated{}, nil
}
func (f *fake) RevokeOrganizationKey(_ context.Context, in adminapi.RevokeOrganizationKeyInput) (*adminapi.OrganizationAPIKey, error) {
	f.rec("revokeOrganizationKey", in)
	return &adminapi.OrganizationAPIKey{}, nil
}
func (f *fake) ListOrganizationAuditEvents(_ context.Context, in adminapi.ListOrganizationAuditEventsInput) (*adminapi.AuditEventList, error) {
	f.rec("listOrganizationAuditEvents", in)
	return &adminapi.AuditEventList{}, nil
}
func (f *fake) GetOrganizationAuditHead(_ context.Context, in adminapi.GetOrganizationAuditHeadInput) (*adminapi.AuditHead, error) {
	f.rec("getOrganizationAuditHead", in)
	return &adminapi.AuditHead{}, nil
}
func (f *fake) ExportOrganizationAudit(_ context.Context, in adminapi.ExportOrganizationAuditInput) (*adminapi.Stream, error) {
	f.rec("exportOrganizationAudit", in)
	return f.stream("exportOrganizationAudit", "application/x-ndjson")
}
func (f *fake) ListOrganizations(_ context.Context, in adminapi.ListOrganizationsInput) (*adminapi.OrganizationList, error) {
	f.rec("listOrganizations", in)
	return &adminapi.OrganizationList{}, nil
}
func (f *fake) CreateOrganization(_ context.Context, in adminapi.CreateOrganizationInput) (*adminapi.OrganizationCreated, error) {
	f.rec("createOrganization", in)
	return &adminapi.OrganizationCreated{}, nil
}
func (f *fake) GetOrganization(_ context.Context, in adminapi.GetOrganizationInput) (*adminapi.Organization, error) {
	f.rec("getOrganization", in)
	return &adminapi.Organization{}, nil
}
func (f *fake) UpdateOrganization(_ context.Context, in adminapi.UpdateOrganizationInput) (*adminapi.Organization, error) {
	f.rec("updateOrganization", in)
	return &adminapi.Organization{}, nil
}
func (f *fake) RequestOrganizationDeletion(_ context.Context, in adminapi.RequestOrganizationDeletionInput) (*adminapi.Organization, error) {
	f.rec("requestOrganizationDeletion", in)
	return &adminapi.Organization{}, nil
}
func (f *fake) ListOrganizationKeyVersions(_ context.Context, in adminapi.ListOrganizationKeyVersionsInput) (*adminapi.OrganizationKeyVersionList, error) {
	f.rec("listOrganizationKeyVersions", in)
	return &adminapi.OrganizationKeyVersionList{}, nil
}
func (f *fake) RotateOrganizationKey(_ context.Context, in adminapi.RotateOrganizationKeyInput) (*adminapi.OrganizationKeyVersion, error) {
	f.rec("rotateOrganizationKey", in)
	return &adminapi.OrganizationKeyVersion{}, nil
}
func (f *fake) ReactivateOrganization(_ context.Context, in adminapi.ReactivateOrganizationInput) (*adminapi.Organization, error) {
	f.rec("reactivateOrganization", in)
	return &adminapi.Organization{}, nil
}
func (f *fake) SuspendOrganization(_ context.Context, in adminapi.SuspendOrganizationInput) (*adminapi.Organization, error) {
	f.rec("suspendOrganization", in)
	return &adminapi.Organization{}, nil
}
func (f *fake) GetTenant(_ context.Context, in adminapi.GetTenantInput) (*adminapi.Tenant, error) {
	f.rec("getTenant", in)
	return &adminapi.Tenant{}, nil
}
func (f *fake) SuspendTenant(_ context.Context, in adminapi.SuspendTenantInput) (*adminapi.Tenant, error) {
	f.rec("suspendTenant", in)
	return &adminapi.Tenant{}, nil
}
func (f *fake) ReactivateTenant(_ context.Context, in adminapi.ReactivateTenantInput) (*adminapi.Tenant, error) {
	f.rec("reactivateTenant", in)
	return &adminapi.Tenant{}, nil
}
func (f *fake) ListServiceAccounts(_ context.Context, in adminapi.ListServiceAccountsInput) (*adminapi.ServiceAccountList, error) {
	f.rec("listServiceAccounts", in)
	return &adminapi.ServiceAccountList{}, nil
}
func (f *fake) CreateServiceAccount(_ context.Context, in adminapi.CreateServiceAccountInput) (*adminapi.ServiceAccount, error) {
	f.rec("createServiceAccount", in)
	return &adminapi.ServiceAccount{}, nil
}
func (f *fake) GetServiceAccount(_ context.Context, in adminapi.GetServiceAccountInput) (*adminapi.ServiceAccount, error) {
	f.rec("getServiceAccount", in)
	return &adminapi.ServiceAccount{}, nil
}
func (f *fake) UpdateServiceAccount(_ context.Context, in adminapi.UpdateServiceAccountInput) (*adminapi.ServiceAccount, error) {
	f.rec("updateServiceAccount", in)
	return &adminapi.ServiceAccount{}, nil
}
func (f *fake) DisableServiceAccount(_ context.Context, in adminapi.DisableServiceAccountInput) (*adminapi.ServiceAccount, error) {
	f.rec("disableServiceAccount", in)
	return &adminapi.ServiceAccount{}, nil
}
func (f *fake) EnableServiceAccount(_ context.Context, in adminapi.EnableServiceAccountInput) (*adminapi.ServiceAccount, error) {
	f.rec("enableServiceAccount", in)
	return &adminapi.ServiceAccount{}, nil
}
func (f *fake) ListVirtualKeys(_ context.Context, in adminapi.ListVirtualKeysInput) (*adminapi.VirtualKeyList, error) {
	f.rec("listVirtualKeys", in)
	return &adminapi.VirtualKeyList{}, nil
}
func (f *fake) CreateVirtualKey(_ context.Context, in adminapi.CreateVirtualKeyInput) (*adminapi.VirtualKeyCreated, error) {
	f.rec("createVirtualKey", in)
	return &adminapi.VirtualKeyCreated{}, nil
}
func (f *fake) GetVirtualKey(_ context.Context, in adminapi.GetVirtualKeyInput) (*adminapi.VirtualKey, error) {
	f.rec("getVirtualKey", in)
	return &adminapi.VirtualKey{}, nil
}
func (f *fake) RevokeVirtualKey(_ context.Context, in adminapi.RevokeVirtualKeyInput) (*adminapi.VirtualKey, error) {
	f.rec("revokeVirtualKey", in)
	return &adminapi.VirtualKey{}, nil
}
func (f *fake) ListPlatformKeys(_ context.Context, in adminapi.ListPlatformKeysInput) (*adminapi.PlatformKeyList, error) {
	f.rec("listPlatformKeys", in)
	return &adminapi.PlatformKeyList{}, nil
}
func (f *fake) CreatePlatformKey(_ context.Context, in adminapi.CreatePlatformKeyInput) (*adminapi.PlatformKeyCreated, error) {
	f.rec("createPlatformKey", in)
	return &adminapi.PlatformKeyCreated{}, nil
}
func (f *fake) GetPlatformKey(_ context.Context, in adminapi.GetPlatformKeyInput) (*adminapi.PlatformKey, error) {
	f.rec("getPlatformKey", in)
	return &adminapi.PlatformKey{}, nil
}
func (f *fake) RevokePlatformKey(_ context.Context, in adminapi.RevokePlatformKeyInput) (*adminapi.PlatformKey, error) {
	f.rec("revokePlatformKey", in)
	return &adminapi.PlatformKey{}, nil
}
func (f *fake) ListTenantCredentials(_ context.Context, in adminapi.ListTenantCredentialsInput) (*adminapi.CredentialList, error) {
	f.rec("listTenantCredentials", in)
	return &adminapi.CredentialList{}, nil
}
func (f *fake) GetTenantCredential(_ context.Context, in adminapi.GetTenantCredentialInput) (*adminapi.Credential, error) {
	f.rec("getTenantCredential", in)
	return &adminapi.Credential{}, nil
}
func (f *fake) DisableTenantCredential(_ context.Context, in adminapi.DisableTenantCredentialInput) (*adminapi.Credential, error) {
	f.rec("disableTenantCredential", in)
	return &adminapi.Credential{}, nil
}
func (f *fake) RevokeTenantCredential(_ context.Context, in adminapi.RevokeTenantCredentialInput) (*adminapi.Credential, error) {
	f.rec("revokeTenantCredential", in)
	return &adminapi.Credential{}, nil
}
func (f *fake) ListConnections(_ context.Context, in adminapi.ListConnectionsInput) (*adminapi.ConnectionList, error) {
	f.rec("listConnections", in)
	return &adminapi.ConnectionList{}, nil
}
func (f *fake) CreateConnection(_ context.Context, in adminapi.CreateConnectionInput) (*adminapi.Connection, error) {
	f.rec("createConnection", in)
	return &adminapi.Connection{}, nil
}
func (f *fake) GetConnection(_ context.Context, in adminapi.GetConnectionInput) (*adminapi.Connection, error) {
	f.rec("getConnection", in)
	return &adminapi.Connection{}, nil
}
func (f *fake) UpdateConnection(_ context.Context, in adminapi.UpdateConnectionInput) (*adminapi.Connection, error) {
	f.rec("updateConnection", in)
	return &adminapi.Connection{}, nil
}
func (f *fake) DeleteConnection(_ context.Context, in adminapi.DeleteConnectionInput) (*adminapi.Connection, error) {
	f.rec("deleteConnection", in)
	return &adminapi.Connection{}, nil
}
func (f *fake) WriteConnectionCredential(_ context.Context, in adminapi.WriteConnectionCredentialInput) (*adminapi.Connection, error) {
	f.rec("writeConnectionCredential", in)
	return &adminapi.Connection{}, nil
}
func (f *fake) ListOrganizationOAuthApplications(_ context.Context, in adminapi.ListOrganizationOAuthApplicationsInput) (*adminapi.OrganizationOAuthApplicationList, error) {
	f.rec("listOrganizationOAuthApplications", in)
	return &adminapi.OrganizationOAuthApplicationList{}, nil
}

func (f *fake) GetOrganizationOAuthApplication(_ context.Context, in adminapi.GetOrganizationOAuthApplicationInput) (*adminapi.OrganizationOAuthApplication, error) {
	f.rec("getOrganizationOAuthApplication", in)
	return &adminapi.OrganizationOAuthApplication{}, nil
}

func (f *fake) PutOrganizationOAuthApplication(_ context.Context, in adminapi.PutOrganizationOAuthApplicationInput) (*adminapi.OrganizationOAuthApplication, error) {
	f.rec("putOrganizationOAuthApplication", in)
	return &adminapi.OrganizationOAuthApplication{}, nil
}

func (f *fake) DeleteOrganizationOAuthApplication(_ context.Context, in adminapi.DeleteOrganizationOAuthApplicationInput) (*adminapi.NoContent, error) {
	f.rec("deleteOrganizationOAuthApplication", in)
	return &adminapi.NoContent{}, nil
}

func (f *fake) ListTenantOAuthApplications(_ context.Context, in adminapi.ListTenantOAuthApplicationsInput) (*adminapi.TenantOAuthApplicationList, error) {
	f.rec("listTenantOAuthApplications", in)
	return &adminapi.TenantOAuthApplicationList{}, nil
}

func (f *fake) StartConnectionConsent(_ context.Context, in adminapi.StartConnectionConsentInput) (*adminapi.ConnectionConsent, error) {
	f.rec("startConnectionConsent", in)
	return &adminapi.ConnectionConsent{}, nil
}

func (f *fake) RevokeConnectionConsent(_ context.Context, in adminapi.RevokeConnectionConsentInput) (*adminapi.ConnectionConsentRevoked, error) {
	f.rec("revokeConnectionConsent", in)
	return &adminapi.ConnectionConsentRevoked{ServiceRevocation: adminapi.ConnectionServiceRevocationQueued}, nil
}

func (f *fake) ListConnectionCalls(_ context.Context, in adminapi.ListConnectionCallsInput) (*adminapi.ConnectionCallList, error) {
	f.rec("listConnectionCalls", in)
	return &adminapi.ConnectionCallList{}, nil
}
func (f *fake) ListTenantConnections(_ context.Context, in adminapi.ListTenantConnectionsInput) (*adminapi.ConnectionList, error) {
	f.rec("listTenantConnections", in)
	return &adminapi.ConnectionList{}, nil
}
func (f *fake) GetTenantConnection(_ context.Context, in adminapi.GetTenantConnectionInput) (*adminapi.Connection, error) {
	f.rec("getTenantConnection", in)
	return &adminapi.Connection{}, nil
}
func (f *fake) DisableTenantConnection(_ context.Context, in adminapi.DisableTenantConnectionInput) (*adminapi.Connection, error) {
	f.rec("disableTenantConnection", in)
	return &adminapi.Connection{}, nil
}
func (f *fake) RevokeTenantConnection(_ context.Context, in adminapi.RevokeTenantConnectionInput) (*adminapi.Connection, error) {
	f.rec("revokeTenantConnection", in)
	return &adminapi.Connection{}, nil
}
func (f *fake) ListOrganizationTenantConnections(_ context.Context, in adminapi.ListOrganizationTenantConnectionsInput) (*adminapi.ConnectionList, error) {
	f.rec("listOrganizationTenantConnections", in)
	return &adminapi.ConnectionList{}, nil
}
func (f *fake) GetOrganizationTenantConnection(_ context.Context, in adminapi.GetOrganizationTenantConnectionInput) (*adminapi.Connection, error) {
	f.rec("getOrganizationTenantConnection", in)
	return &adminapi.Connection{}, nil
}
func (f *fake) DisableOrganizationTenantConnection(_ context.Context, in adminapi.DisableOrganizationTenantConnectionInput) (*adminapi.Connection, error) {
	f.rec("disableOrganizationTenantConnection", in)
	return &adminapi.Connection{}, nil
}
func (f *fake) RevokeOrganizationTenantConnection(_ context.Context, in adminapi.RevokeOrganizationTenantConnectionInput) (*adminapi.Connection, error) {
	f.rec("revokeOrganizationTenantConnection", in)
	return &adminapi.Connection{}, nil
}
func (f *fake) ListOrganizationOAuthApplicationConnections(_ context.Context, in adminapi.ListOrganizationOAuthApplicationConnectionsInput) (*adminapi.OAuthApplicationConnectionList, error) {
	f.rec("listOrganizationOAuthApplicationConnections", in)
	return &adminapi.OAuthApplicationConnectionList{}, nil
}
func (f *fake) RevokeConnectionCredential(_ context.Context, in adminapi.RevokeConnectionCredentialInput) (*adminapi.Connection, error) {
	f.rec("revokeConnectionCredential", in)
	return &adminapi.Connection{}, nil
}
func (f *fake) ListCredentials(_ context.Context, in adminapi.ListCredentialsInput) (*adminapi.CredentialList, error) {
	f.rec("listCredentials", in)
	return &adminapi.CredentialList{}, nil
}
func (f *fake) CreateCredential(_ context.Context, in adminapi.CreateCredentialInput) (*adminapi.Credential, error) {
	f.rec("createCredential", in)
	return &adminapi.Credential{}, nil
}
func (f *fake) GetCredential(_ context.Context, in adminapi.GetCredentialInput) (*adminapi.Credential, error) {
	f.rec("getCredential", in)
	return &adminapi.Credential{}, nil
}
func (f *fake) UpdateCredential(_ context.Context, in adminapi.UpdateCredentialInput) (*adminapi.Credential, error) {
	f.rec("updateCredential", in)
	return &adminapi.Credential{}, nil
}
func (f *fake) DeleteCredential(_ context.Context, in adminapi.DeleteCredentialInput) (*adminapi.Credential, error) {
	f.rec("deleteCredential", in)
	return &adminapi.Credential{}, nil
}
func (f *fake) DisableCredential(_ context.Context, in adminapi.DisableCredentialInput) (*adminapi.Credential, error) {
	f.rec("disableCredential", in)
	return &adminapi.Credential{}, nil
}
func (f *fake) EnableCredential(_ context.Context, in adminapi.EnableCredentialInput) (*adminapi.Credential, error) {
	f.rec("enableCredential", in)
	return &adminapi.Credential{}, nil
}
func (f *fake) RevokeCredential(_ context.Context, in adminapi.RevokeCredentialInput) (*adminapi.Credential, error) {
	f.rec("revokeCredential", in)
	return &adminapi.Credential{}, nil
}
func (f *fake) ReplaceCredentialSecret(_ context.Context, in adminapi.ReplaceCredentialSecretInput) (*adminapi.Credential, error) {
	f.rec("replaceCredentialSecret", in)
	return &adminapi.Credential{}, nil
}
func (f *fake) SetDefaultCredential(_ context.Context, in adminapi.SetDefaultCredentialInput) (*adminapi.Credential, error) {
	f.rec("setDefaultCredential", in)
	return &adminapi.Credential{}, nil
}

// CreatePriceOverride records its input: the body holds an array of objects (T-384).
func (f *fake) CreatePriceOverride(_ context.Context, in adminapi.CreatePriceOverrideInput) (*adminapi.PriceVersion, error) {
	f.rec("createPriceOverride", in)
	return &adminapi.PriceVersion{}, nil
}

// The token issuer operations of sprint 4.1.
func (f *fake) ListTokenIssuers(_ context.Context, in adminapi.ListTokenIssuersInput) (*adminapi.TokenIssuerList, error) {
	f.rec("listTokenIssuers", in)
	return &adminapi.TokenIssuerList{}, nil
}
func (f *fake) GetTokenIssuer(_ context.Context, in adminapi.GetTokenIssuerInput) (*adminapi.TokenIssuer, error) {
	f.rec("getTokenIssuer", in)
	return &adminapi.TokenIssuer{}, nil
}
func (f *fake) ListTenantPlatformIssuers(_ context.Context, in adminapi.ListTenantPlatformIssuersInput) (*adminapi.TenantPlatformIssuerList, error) {
	f.rec("listTenantPlatformIssuers", in)
	return &adminapi.TenantPlatformIssuerList{}, nil
}
func (f *fake) ListSubjectMappings(_ context.Context, in adminapi.ListSubjectMappingsInput) (*adminapi.SubjectMappingList, error) {
	f.rec("listSubjectMappings", in)
	return &adminapi.SubjectMappingList{}, nil
}
func (f *fake) CreateSubjectMapping(_ context.Context, in adminapi.CreateSubjectMappingInput) (*adminapi.SubjectMapping, error) {
	f.rec("createSubjectMapping", in)
	return &adminapi.SubjectMapping{}, nil
}
func (f *fake) GetSubjectMapping(_ context.Context, in adminapi.GetSubjectMappingInput) (*adminapi.SubjectMapping, error) {
	f.rec("getSubjectMapping", in)
	return &adminapi.SubjectMapping{}, nil
}
func (f *fake) DeleteSubjectMapping(_ context.Context, in adminapi.DeleteSubjectMappingInput) (*adminapi.SubjectMapping, error) {
	f.rec("deleteSubjectMapping", in)
	return &adminapi.SubjectMapping{}, nil
}
func (f *fake) ListPlatformIssuers(_ context.Context, in adminapi.ListPlatformIssuersInput) (*adminapi.PlatformIssuerList, error) {
	f.rec("listPlatformIssuers", in)
	return &adminapi.PlatformIssuerList{}, nil
}
func (f *fake) CreatePlatformIssuer(_ context.Context, in adminapi.CreatePlatformIssuerInput) (*adminapi.PlatformIssuer, error) {
	f.rec("createPlatformIssuer", in)
	return &adminapi.PlatformIssuer{}, nil
}
func (f *fake) GetPlatformIssuer(_ context.Context, in adminapi.GetPlatformIssuerInput) (*adminapi.PlatformIssuer, error) {
	f.rec("getPlatformIssuer", in)
	return &adminapi.PlatformIssuer{}, nil
}
func (f *fake) UpdatePlatformIssuer(_ context.Context, in adminapi.UpdatePlatformIssuerInput) (*adminapi.PlatformIssuer, error) {
	f.rec("updatePlatformIssuer", in)
	return &adminapi.PlatformIssuer{}, nil
}
func (f *fake) DeletePlatformIssuer(_ context.Context, in adminapi.DeletePlatformIssuerInput) (*adminapi.PlatformIssuer, error) {
	f.rec("deletePlatformIssuer", in)
	return &adminapi.PlatformIssuer{}, nil
}
func (f *fake) ListPlatformIssuerTenants(_ context.Context, in adminapi.ListPlatformIssuerTenantsInput) (*adminapi.PlatformIssuerTenantList, error) {
	f.rec("listPlatformIssuerTenants", in)
	return &adminapi.PlatformIssuerTenantList{}, nil
}
func (f *fake) DeletePlatformIssuerTenant(_ context.Context, in adminapi.DeletePlatformIssuerTenantInput) (*adminapi.PlatformIssuerTenant, error) {
	f.rec("deletePlatformIssuerTenant", in)
	return &adminapi.PlatformIssuerTenant{}, nil
}

// The limit operations of sprint 5.2.
func (f *fake) ListLimits(_ context.Context, in adminapi.ListLimitsInput) (*adminapi.LimitRuleList, error) {
	f.rec("listLimits", in)
	return &adminapi.LimitRuleList{}, nil
}
func (f *fake) CreateLimit(_ context.Context, in adminapi.CreateLimitInput) (*adminapi.LimitRule, error) {
	f.rec("createLimit", in)
	return &adminapi.LimitRule{}, nil
}
func (f *fake) GetLimit(_ context.Context, in adminapi.GetLimitInput) (*adminapi.LimitRule, error) {
	f.rec("getLimit", in)
	return &adminapi.LimitRule{}, nil
}
func (f *fake) UpdateLimit(_ context.Context, in adminapi.UpdateLimitInput) (*adminapi.LimitRule, error) {
	f.rec("updateLimit", in)
	return &adminapi.LimitRule{}, nil
}
func (f *fake) DeleteLimit(_ context.Context, in adminapi.DeleteLimitInput) (*adminapi.LimitRule, error) {
	f.rec("deleteLimit", in)
	return &adminapi.LimitRule{}, nil
}
func (f *fake) ListTenantOrganizationLimits(_ context.Context, in adminapi.ListTenantOrganizationLimitsInput) (*adminapi.AppliedCeilingList, error) {
	f.rec("listTenantOrganizationLimits", in)
	return &adminapi.AppliedCeilingList{}, nil
}
func (f *fake) ListOrganizationModelGrants(_ context.Context, in adminapi.ListOrganizationModelGrantsInput) (*adminapi.OrganizationModelGrantList, error) {
	f.rec("listOrganizationModelGrants", in)
	return &adminapi.OrganizationModelGrantList{}, nil
}
func (f *fake) GrantOrganizationModel(_ context.Context, in adminapi.GrantOrganizationModelInput) (*adminapi.ModelGrant, error) {
	f.rec("grantOrganizationModel", in)
	return &adminapi.ModelGrant{}, nil
}
func (f *fake) RevokeOrganizationModel(_ context.Context, in adminapi.RevokeOrganizationModelInput) (*adminapi.ModelGrant, error) {
	f.rec("revokeOrganizationModel", in)
	return &adminapi.ModelGrant{}, nil
}
func (f *fake) GetOrganizationLimitTimeZone(_ context.Context, in adminapi.GetOrganizationLimitTimeZoneInput) (*adminapi.OrganizationLimitTimeZone, error) {
	f.rec("getOrganizationLimitTimeZone", in)
	return &adminapi.OrganizationLimitTimeZone{}, nil
}
func (f *fake) SetOrganizationLimitTimeZone(_ context.Context, in adminapi.SetOrganizationLimitTimeZoneInput) (*adminapi.OrganizationLimitTimeZone, error) {
	f.rec("setOrganizationLimitTimeZone", in)
	return &adminapi.OrganizationLimitTimeZone{}, nil
}
func (f *fake) ListOrganizationPlatformLimits(_ context.Context, in adminapi.ListOrganizationPlatformLimitsInput) (*adminapi.PlatformLimitList, error) {
	f.rec("listOrganizationPlatformLimits", in)
	return &adminapi.PlatformLimitList{}, nil
}
func (f *fake) ListOrganizationLimits(_ context.Context, in adminapi.ListOrganizationLimitsInput) (*adminapi.OrganizationLimitList, error) {
	f.rec("listOrganizationLimits", in)
	return &adminapi.OrganizationLimitList{}, nil
}
func (f *fake) CreateOrganizationLimit(_ context.Context, in adminapi.CreateOrganizationLimitInput) (*adminapi.OrganizationLimit, error) {
	f.rec("createOrganizationLimit", in)
	return &adminapi.OrganizationLimit{}, nil
}
func (f *fake) GetOrganizationLimit(_ context.Context, in adminapi.GetOrganizationLimitInput) (*adminapi.OrganizationLimit, error) {
	f.rec("getOrganizationLimit", in)
	return &adminapi.OrganizationLimit{}, nil
}
func (f *fake) UpdateOrganizationLimit(_ context.Context, in adminapi.UpdateOrganizationLimitInput) (*adminapi.OrganizationLimit, error) {
	f.rec("updateOrganizationLimit", in)
	return &adminapi.OrganizationLimit{}, nil
}
func (f *fake) DeleteOrganizationLimit(_ context.Context, in adminapi.DeleteOrganizationLimitInput) (*adminapi.OrganizationLimit, error) {
	f.rec("deleteOrganizationLimit", in)
	return &adminapi.OrganizationLimit{}, nil
}
func (f *fake) GetOrganizationUsageReport(_ context.Context, in adminapi.GetOrganizationUsageReportInput) (*adminapi.OrganizationUsageReport, error) {
	f.rec("getOrganizationUsageReport", in)
	return &adminapi.OrganizationUsageReport{}, nil
}
func (f *fake) ExportOrganizationUsage(_ context.Context, in adminapi.ExportOrganizationUsageInput) (*adminapi.Stream, error) {
	f.rec("exportOrganizationUsage", in)
	return f.stream("exportOrganizationUsage", "application/x-ndjson")
}
func (f *fake) GetPlatformUsageReport(_ context.Context, in adminapi.GetPlatformUsageReportInput) (*adminapi.PlatformUsageReport, error) {
	f.rec("getPlatformUsageReport", in)
	return &adminapi.PlatformUsageReport{}, nil
}
func (f *fake) ExportPlatformUsage(_ context.Context, in adminapi.ExportPlatformUsageInput) (*adminapi.Stream, error) {
	f.rec("exportPlatformUsage", in)
	return f.stream("exportPlatformUsage", "application/x-ndjson")
}
func (f *fake) GetOrganizationEventWebhook(_ context.Context, in adminapi.GetOrganizationEventWebhookInput) (*adminapi.OrganizationEventWebhook, error) {
	f.rec("getOrganizationEventWebhook", in)
	return &adminapi.OrganizationEventWebhook{}, nil
}
func (f *fake) PutOrganizationEventWebhook(_ context.Context, in adminapi.PutOrganizationEventWebhookInput) (*adminapi.OrganizationEventWebhookCreated, error) {
	f.rec("putOrganizationEventWebhook", in)
	return &adminapi.OrganizationEventWebhookCreated{}, nil
}
func (f *fake) DeleteOrganizationEventWebhook(_ context.Context, in adminapi.DeleteOrganizationEventWebhookInput) (*adminapi.OrganizationEventWebhook, error) {
	f.rec("deleteOrganizationEventWebhook", in)
	return &adminapi.OrganizationEventWebhook{}, nil
}
func (f *fake) GetOrganizationSigninProvider(_ context.Context, in adminapi.GetOrganizationSigninProviderInput) (*adminapi.OrganizationSigninProvider, error) {
	f.rec("getOrganizationSigninProvider", in)
	return &adminapi.OrganizationSigninProvider{}, nil
}
func (f *fake) PutOrganizationSigninProvider(_ context.Context, in adminapi.PutOrganizationSigninProviderInput) (*adminapi.OrganizationSigninProvider, error) {
	f.rec("putOrganizationSigninProvider", in)
	return &adminapi.OrganizationSigninProvider{}, nil
}
func (f *fake) DeleteOrganizationSigninProvider(_ context.Context, in adminapi.DeleteOrganizationSigninProviderInput) (*adminapi.OrganizationSigninProvider, error) {
	f.rec("deleteOrganizationSigninProvider", in)
	return &adminapi.OrganizationSigninProvider{}, nil
}
func (f *fake) RotateOrganizationEventWebhookSecret(_ context.Context, in adminapi.RotateOrganizationEventWebhookSecretInput) (*adminapi.OrganizationEventWebhookCreated, error) {
	f.rec("rotateOrganizationEventWebhookSecret", in)
	return &adminapi.OrganizationEventWebhookCreated{}, nil
}
func (f *fake) ExportOrganizationEvents(_ context.Context, in adminapi.ExportOrganizationEventsInput) (*adminapi.Stream, error) {
	f.rec("exportOrganizationEvents", in)
	return f.stream("exportOrganizationEvents", "application/x-ndjson")
}
func (f *fake) ListLimitEvents(_ context.Context, in adminapi.ListLimitEventsInput) (*adminapi.LimitEventList, error) {
	f.rec("listLimitEvents", in)
	return &adminapi.LimitEventList{}, nil
}
func (f *fake) GetTenantTimeZone(_ context.Context, in adminapi.GetTenantTimeZoneInput) (*adminapi.TenantTimeZone, error) {
	f.rec("getTenantTimeZone", in)
	return &adminapi.TenantTimeZone{}, nil
}
func (f *fake) SetTenantTimeZone(_ context.Context, in adminapi.SetTenantTimeZoneInput) (*adminapi.TenantTimeZone, error) {
	f.rec("setTenantTimeZone", in)
	return &adminapi.TenantTimeZone{}, nil
}
func (f *fake) GetActiveCurrency(_ context.Context, in adminapi.GetActiveCurrencyInput) (*adminapi.ActiveCurrency, error) {
	f.rec("getActiveCurrency", in)
	return &adminapi.ActiveCurrency{}, nil
}
func (f *fake) SetActiveCurrency(_ context.Context, in adminapi.SetActiveCurrencyInput) (*adminapi.ActiveCurrency, error) {
	f.rec("setActiveCurrency", in)
	return &adminapi.ActiveCurrency{}, nil
}
func (f *fake) ListPriceLists(_ context.Context, in adminapi.ListPriceListsInput) (*adminapi.TenantPriceListList, error) {
	f.rec("listPriceLists", in)
	return &adminapi.TenantPriceListList{}, nil
}
func (f *fake) ListPriceListVersions(_ context.Context, in adminapi.ListPriceListVersionsInput) (*adminapi.TenantPriceVersionList, error) {
	f.rec("listPriceListVersions", in)
	return &adminapi.TenantPriceVersionList{}, nil
}
func (f *fake) CreatePriceListVersion(_ context.Context, in adminapi.CreatePriceListVersionInput) (*adminapi.TenantPriceVersion, error) {
	f.rec("createPriceListVersion", in)
	return &adminapi.TenantPriceVersion{}, nil
}
func (f *fake) GetPriceListVersion(_ context.Context, in adminapi.GetPriceListVersionInput) (*adminapi.TenantPriceVersion, error) {
	f.rec("getPriceListVersion", in)
	return &adminapi.TenantPriceVersion{}, nil
}
func (f *fake) DeletePriceListVersion(_ context.Context, in adminapi.DeletePriceListVersionInput) (*adminapi.TenantPriceVersion, error) {
	f.rec("deletePriceListVersion", in)
	return &adminapi.TenantPriceVersion{}, nil
}
func (f *fake) ListPlatformLimits(_ context.Context, in adminapi.ListPlatformLimitsInput) (*adminapi.PlatformLimitList, error) {
	f.rec("listPlatformLimits", in)
	return &adminapi.PlatformLimitList{}, nil
}
func (f *fake) CreatePlatformLimit(_ context.Context, in adminapi.CreatePlatformLimitInput) (*adminapi.PlatformLimit, error) {
	f.rec("createPlatformLimit", in)
	return &adminapi.PlatformLimit{}, nil
}
func (f *fake) GetPlatformLimit(_ context.Context, in adminapi.GetPlatformLimitInput) (*adminapi.PlatformLimit, error) {
	f.rec("getPlatformLimit", in)
	return &adminapi.PlatformLimit{}, nil
}
func (f *fake) UpdatePlatformLimit(_ context.Context, in adminapi.UpdatePlatformLimitInput) (*adminapi.PlatformLimit, error) {
	f.rec("updatePlatformLimit", in)
	return &adminapi.PlatformLimit{}, nil
}
func (f *fake) DeletePlatformLimit(_ context.Context, in adminapi.DeletePlatformLimitInput) (*adminapi.PlatformLimit, error) {
	f.rec("deletePlatformLimit", in)
	return &adminapi.PlatformLimit{}, nil
}

// The catalogue operations of sprint 2.2 (the fake used to panic on them).
func (f *fake) ListProviders(_ context.Context, in adminapi.ListProvidersInput) (*adminapi.ProviderList, error) {
	f.rec("listProviders", in)
	return &adminapi.ProviderList{}, nil
}
func (f *fake) CreateProvider(_ context.Context, in adminapi.CreateProviderInput) (*adminapi.Provider, error) {
	f.rec("createProvider", in)
	return &adminapi.Provider{}, nil
}
func (f *fake) GetProvider(_ context.Context, in adminapi.GetProviderInput) (*adminapi.Provider, error) {
	f.rec("getProvider", in)
	return &adminapi.Provider{}, nil
}
func (f *fake) UpdateProvider(_ context.Context, in adminapi.UpdateProviderInput) (*adminapi.Provider, error) {
	f.rec("updateProvider", in)
	return &adminapi.Provider{}, nil
}
func (f *fake) DeleteProvider(_ context.Context, in adminapi.DeleteProviderInput) (*adminapi.Provider, error) {
	f.rec("deleteProvider", in)
	return &adminapi.Provider{}, nil
}
func (f *fake) ListEndpoints(_ context.Context, in adminapi.ListEndpointsInput) (*adminapi.EndpointList, error) {
	f.rec("listEndpoints", in)
	return &adminapi.EndpointList{}, nil
}
func (f *fake) CreateEndpoint(_ context.Context, in adminapi.CreateEndpointInput) (*adminapi.Endpoint, error) {
	f.rec("createEndpoint", in)
	return &adminapi.Endpoint{}, nil
}
func (f *fake) GetEndpoint(_ context.Context, in adminapi.GetEndpointInput) (*adminapi.Endpoint, error) {
	f.rec("getEndpoint", in)
	return &adminapi.Endpoint{}, nil
}
func (f *fake) UpdateEndpoint(_ context.Context, in adminapi.UpdateEndpointInput) (*adminapi.Endpoint, error) {
	f.rec("updateEndpoint", in)
	return &adminapi.Endpoint{}, nil
}
func (f *fake) DeleteEndpoint(_ context.Context, in adminapi.DeleteEndpointInput) (*adminapi.Endpoint, error) {
	f.rec("deleteEndpoint", in)
	return &adminapi.Endpoint{}, nil
}
func (f *fake) ListModels(_ context.Context, in adminapi.ListModelsInput) (*adminapi.ModelList, error) {
	f.rec("listModels", in)
	return &adminapi.ModelList{}, nil
}
func (f *fake) CreateModel(_ context.Context, in adminapi.CreateModelInput) (*adminapi.Model, error) {
	f.rec("createModel", in)
	return &adminapi.Model{}, nil
}
func (f *fake) GetModel(_ context.Context, in adminapi.GetModelInput) (*adminapi.Model, error) {
	f.rec("getModel", in)
	return &adminapi.Model{}, nil
}
func (f *fake) UpdateModel(_ context.Context, in adminapi.UpdateModelInput) (*adminapi.Model, error) {
	f.rec("updateModel", in)
	return &adminapi.Model{}, nil
}
func (f *fake) DeleteModel(_ context.Context, in adminapi.DeleteModelInput) (*adminapi.Model, error) {
	f.rec("deleteModel", in)
	return &adminapi.Model{}, nil
}
func (f *fake) ClearPriceOverride(_ context.Context, in adminapi.ClearPriceOverrideInput) (*adminapi.Model, error) {
	f.rec("clearPriceOverride", in)
	return &adminapi.Model{}, nil
}
func (f *fake) ListModelGrants(_ context.Context, in adminapi.ListModelGrantsInput) (*adminapi.ModelOrganizationGrantList, error) {
	f.rec("listModelGrants", in)
	return &adminapi.ModelOrganizationGrantList{}, nil
}
func (f *fake) GrantModel(_ context.Context, in adminapi.GrantModelInput) (*adminapi.ModelOrganizationGrant, error) {
	f.rec("grantModel", in)
	return &adminapi.ModelOrganizationGrant{}, nil
}
func (f *fake) RevokeModelGrant(_ context.Context, in adminapi.RevokeModelGrantInput) (*adminapi.ModelOrganizationGrant, error) {
	f.rec("revokeModelGrant", in)
	return &adminapi.ModelOrganizationGrant{}, nil
}
func (f *fake) ListPriceVersions(_ context.Context, in adminapi.ListPriceVersionsInput) (*adminapi.PriceVersionList, error) {
	f.rec("listPriceVersions", in)
	return &adminapi.PriceVersionList{}, nil
}
func (f *fake) DeletePriceVersion(_ context.Context, in adminapi.DeletePriceVersionInput) (*adminapi.PriceVersion, error) {
	f.rec("deletePriceVersion", in)
	return &adminapi.PriceVersion{}, nil
}
func (f *fake) ListPriceImports(_ context.Context, in adminapi.ListPriceImportsInput) (*adminapi.PriceImportList, error) {
	f.rec("listPriceImports", in)
	return &adminapi.PriceImportList{}, nil
}
func (f *fake) RunPriceImport(_ context.Context, in adminapi.RunPriceImportInput) (*adminapi.PriceImport, error) {
	f.rec("runPriceImport", in)
	return &adminapi.PriceImport{}, nil
}
func (f *fake) GetPriceImport(_ context.Context, in adminapi.GetPriceImportInput) (*adminapi.PriceImport, error) {
	f.rec("getPriceImport", in)
	return &adminapi.PriceImport{}, nil
}
func (f *fake) GetModelRestriction(_ context.Context, in adminapi.GetModelRestrictionInput) (*adminapi.ModelRestriction, error) {
	f.rec("getModelRestriction", in)
	return &adminapi.ModelRestriction{}, nil
}
func (f *fake) SetModelRestriction(_ context.Context, in adminapi.SetModelRestrictionInput) (*adminapi.ModelRestriction, error) {
	f.rec("setModelRestriction", in)
	return &adminapi.ModelRestriction{}, nil
}
func (f *fake) ClearModelRestriction(_ context.Context, in adminapi.ClearModelRestrictionInput) (*adminapi.ModelRestriction, error) {
	f.rec("clearModelRestriction", in)
	return &adminapi.ModelRestriction{}, nil
}
func (f *fake) ListTenantModels(_ context.Context, in adminapi.ListTenantModelsInput) (*adminapi.TenantModelList, error) {
	f.rec("listTenantModels", in)
	return &adminapi.TenantModelList{}, nil
}

func (f *fake) GetCapability(_ context.Context, in adminapi.GetCapabilityInput) (*adminapi.Capability, error) {
	f.rec("getCapability", in)
	return &adminapi.Capability{}, nil
}

// The twelve operations of sprint 6.2. The exports answer with a small stream.
func (f *fake) stream(id, contentType string) (*adminapi.Stream, error) {
	return &adminapi.Stream{ContentType: contentType, Filename: id + ".ndjson", Write: func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, `{"line":"`+id+`"}`+"\n")
		return err
	}}, nil
}
func (f *fake) GetUsageReport(_ context.Context, in adminapi.GetUsageReportInput) (*adminapi.UsageReport, error) {
	f.rec("getUsageReport", in)
	return &adminapi.UsageReport{}, nil
}
func (f *fake) ExportUsageRecords(_ context.Context, in adminapi.ExportUsageRecordsInput) (*adminapi.Stream, error) {
	f.rec("exportUsageRecords", in)
	return f.stream("exportUsageRecords", "application/x-ndjson")
}
func (f *fake) GetLimitUsage(_ context.Context, in adminapi.GetLimitUsageInput) (*adminapi.LimitUsage, error) {
	f.rec("getLimitUsage", in)
	return &adminapi.LimitUsage{}, nil
}
func (f *fake) ListAuditEvents(_ context.Context, in adminapi.ListAuditEventsInput) (*adminapi.AuditEventList, error) {
	f.rec("listAuditEvents", in)
	return &adminapi.AuditEventList{}, nil
}
func (f *fake) GetAuditHead(_ context.Context, in adminapi.GetAuditHeadInput) (*adminapi.AuditHead, error) {
	f.rec("getAuditHead", in)
	return &adminapi.AuditHead{}, nil
}
func (f *fake) ExportAuditEvents(_ context.Context, in adminapi.ExportAuditEventsInput) (*adminapi.Stream, error) {
	f.rec("exportAuditEvents", in)
	return f.stream("exportAuditEvents", "application/x-ndjson")
}
func (f *fake) ListPlatformAuditEvents(_ context.Context, in adminapi.ListPlatformAuditEventsInput) (*adminapi.AuditEventList, error) {
	f.rec("listPlatformAuditEvents", in)
	return &adminapi.AuditEventList{}, nil
}
func (f *fake) GetPlatformAuditHead(_ context.Context, in adminapi.GetPlatformAuditHeadInput) (*adminapi.AuditHead, error) {
	f.rec("getPlatformAuditHead", in)
	return &adminapi.AuditHead{}, nil
}
func (f *fake) ExportPlatformAuditEvents(_ context.Context, in adminapi.ExportPlatformAuditEventsInput) (*adminapi.Stream, error) {
	f.rec("exportPlatformAuditEvents", in)
	return f.stream("exportPlatformAuditEvents", "application/x-ndjson")
}
func (f *fake) RequestTenantDeletion(_ context.Context, in adminapi.RequestTenantDeletionInput) (*adminapi.TenantDeletion, error) {
	f.rec("requestTenantDeletion", in)
	return &adminapi.TenantDeletion{}, nil
}
func (f *fake) GetTenantDeletion(_ context.Context, in adminapi.GetTenantDeletionInput) (*adminapi.TenantDeletion, error) {
	f.rec("getTenantDeletion", in)
	return &adminapi.TenantDeletion{}, nil
}
func (f *fake) CancelTenantDeletion(_ context.Context, in adminapi.CancelTenantDeletionInput) (*adminapi.Tenant, error) {
	f.rec("cancelTenantDeletion", in)
	return &adminapi.Tenant{}, nil
}
func (f *fake) ListTenantDeletions(_ context.Context, in adminapi.ListTenantDeletionsInput) (*adminapi.TenantDeletionList, error) {
	f.rec("listTenantDeletions", in)
	return &adminapi.TenantDeletionList{}, nil
}
func (f *fake) GetDeletedTenantAuditHead(_ context.Context, in adminapi.GetDeletedTenantAuditHeadInput) (*adminapi.AuditHead, error) {
	f.rec("getDeletedTenantAuditHead", in)
	return &adminapi.AuditHead{}, nil
}
func (f *fake) ExportDeletedTenantAuditEvents(_ context.Context, in adminapi.ExportDeletedTenantAuditEventsInput) (*adminapi.Stream, error) {
	f.rec("exportDeletedTenantAuditEvents", in)
	return f.stream("exportDeletedTenantAuditEvents", "application/x-ndjson")
}
func (f *fake) ListKEKVersions(_ context.Context, in adminapi.ListKEKVersionsInput) (*adminapi.KEKVersionList, error) {
	f.rec("listKEKVersions", in)
	return &adminapi.KEKVersionList{Items: []adminapi.KEKVersion{}}, nil
}

// The twelve operations of sprint 6.4.
func (f *fake) ListEventDestinations(_ context.Context, in adminapi.ListEventDestinationsInput) (*adminapi.EventDestinationList, error) {
	f.rec("listEventDestinations", in)
	return &adminapi.EventDestinationList{Items: []adminapi.EventDestination{}}, nil
}
func (f *fake) CreateEventDestination(_ context.Context, in adminapi.CreateEventDestinationInput) (*adminapi.EventDestinationCreated, error) {
	f.rec("createEventDestination", in)
	return &adminapi.EventDestinationCreated{}, nil
}
func (f *fake) GetEventDestination(_ context.Context, in adminapi.GetEventDestinationInput) (*adminapi.EventDestination, error) {
	f.rec("getEventDestination", in)
	return &adminapi.EventDestination{}, nil
}
func (f *fake) UpdateEventDestination(_ context.Context, in adminapi.UpdateEventDestinationInput) (*adminapi.EventDestination, error) {
	f.rec("updateEventDestination", in)
	return &adminapi.EventDestination{}, nil
}
func (f *fake) DeleteEventDestination(_ context.Context, in adminapi.DeleteEventDestinationInput) (*adminapi.NoContent, error) {
	f.rec("deleteEventDestination", in)
	return &adminapi.NoContent{}, nil
}
func (f *fake) ListEventDeadLetters(_ context.Context, in adminapi.ListEventDeadLettersInput) (*adminapi.EventDeadLetterList, error) {
	f.rec("listEventDeadLetters", in)
	return &adminapi.EventDeadLetterList{Items: []adminapi.EventDeadLetter{}}, nil
}
func (f *fake) ReplayEventDeadLetters(_ context.Context, in adminapi.ReplayEventDeadLettersInput) (*adminapi.EventDeadLetterReplayed, error) {
	f.rec("replayEventDeadLetters", in)
	return &adminapi.EventDeadLetterReplayed{}, nil
}
func (f *fake) RewindEventDestination(_ context.Context, in adminapi.RewindEventDestinationInput) (*adminapi.EventDestination, error) {
	f.rec("rewindEventDestination", in)
	return &adminapi.EventDestination{}, nil
}
func (f *fake) RotateEventDestinationSecret(_ context.Context, in adminapi.RotateEventDestinationSecretInput) (*adminapi.EventDestinationCreated, error) {
	f.rec("rotateEventDestinationSecret", in)
	return &adminapi.EventDestinationCreated{}, nil
}
func (f *fake) TestEventDestination(_ context.Context, in adminapi.TestEventDestinationInput) (*adminapi.EventDestinationTest, error) {
	f.rec("testEventDestination", in)
	return &adminapi.EventDestinationTest{}, nil
}
func (f *fake) ExportEvents(_ context.Context, in adminapi.ExportEventsInput) (*adminapi.Stream, error) {
	f.rec("exportEvents", in)
	return f.stream("exportEvents", "application/x-ndjson")
}
func (f *fake) ExportPlatformEvents(_ context.Context, in adminapi.ExportPlatformEventsInput) (*adminapi.Stream, error) {
	f.rec("exportPlatformEvents", in)
	return f.stream("exportPlatformEvents", "application/x-ndjson")
}

func (f *fake) GetMetadataKeys(_ context.Context, in adminapi.GetMetadataKeysInput) (*adminapi.MetadataKeys, error) {
	f.rec("getMetadataKeys", in)
	return &adminapi.MetadataKeys{Keys: []string{}}, nil
}
func (f *fake) SetMetadataKeys(_ context.Context, in adminapi.SetMetadataKeysInput) (*adminapi.MetadataKeys, error) {
	f.rec("setMetadataKeys", in)
	return &adminapi.MetadataKeys{Keys: in.Body.Keys}, nil
}
func (f *fake) ClearMetadataKeys(_ context.Context, in adminapi.ClearMetadataKeysInput) (*adminapi.MetadataKeys, error) {
	f.rec("clearMetadataKeys", in)
	return &adminapi.MetadataKeys{Keys: []string{}}, nil
}
func (f *fake) ListUsageRecords(_ context.Context, in adminapi.ListUsageRecordsInput) (*adminapi.UsageRecordList, error) {
	f.rec("listUsageRecords", in)
	return &adminapi.UsageRecordList{}, nil
}

func (f *fake) ListPlatformServiceAccounts(_ context.Context, in adminapi.ListPlatformServiceAccountsInput) (*adminapi.PlatformServiceAccountList, error) {
	f.rec("listPlatformServiceAccounts", in)
	return &adminapi.PlatformServiceAccountList{}, nil
}

func (f *fake) CreatePlatformServiceAccount(_ context.Context, in adminapi.CreatePlatformServiceAccountInput) (*adminapi.PlatformServiceAccount, error) {
	f.rec("createPlatformServiceAccount", in)
	return &adminapi.PlatformServiceAccount{}, nil
}

func (f *fake) GetPlatformServiceAccount(_ context.Context, in adminapi.GetPlatformServiceAccountInput) (*adminapi.PlatformServiceAccount, error) {
	f.rec("getPlatformServiceAccount", in)
	return &adminapi.PlatformServiceAccount{}, nil
}

func (f *fake) UpdatePlatformServiceAccount(_ context.Context, in adminapi.UpdatePlatformServiceAccountInput) (*adminapi.PlatformServiceAccount, error) {
	f.rec("updatePlatformServiceAccount", in)
	return &adminapi.PlatformServiceAccount{}, nil
}

func (f *fake) DisablePlatformServiceAccount(_ context.Context, in adminapi.DisablePlatformServiceAccountInput) (*adminapi.PlatformServiceAccount, error) {
	f.rec("disablePlatformServiceAccount", in)
	return &adminapi.PlatformServiceAccount{}, nil
}

func (f *fake) EnablePlatformServiceAccount(_ context.Context, in adminapi.EnablePlatformServiceAccountInput) (*adminapi.PlatformServiceAccount, error) {
	f.rec("enablePlatformServiceAccount", in)
	return &adminapi.PlatformServiceAccount{}, nil
}

func (f *fake) ListPlatformSubjectMappings(_ context.Context, in adminapi.ListPlatformSubjectMappingsInput) (*adminapi.PlatformSubjectMappingList, error) {
	f.rec("listPlatformSubjectMappings", in)
	return &adminapi.PlatformSubjectMappingList{}, nil
}

func (f *fake) CreatePlatformSubjectMapping(_ context.Context, in adminapi.CreatePlatformSubjectMappingInput) (*adminapi.PlatformSubjectMapping, error) {
	f.rec("createPlatformSubjectMapping", in)
	return &adminapi.PlatformSubjectMapping{}, nil
}

func (f *fake) GetPlatformSubjectMapping(_ context.Context, in adminapi.GetPlatformSubjectMappingInput) (*adminapi.PlatformSubjectMapping, error) {
	f.rec("getPlatformSubjectMapping", in)
	return &adminapi.PlatformSubjectMapping{}, nil
}

func (f *fake) DeletePlatformSubjectMapping(_ context.Context, in adminapi.DeletePlatformSubjectMappingInput) (*adminapi.NoContent, error) {
	f.rec("deletePlatformSubjectMapping", in)
	return &adminapi.NoContent{}, nil
}

func (f *fake) ConvertPlatformIssuer(_ context.Context, in adminapi.ConvertPlatformIssuerInput) (*adminapi.PlatformIssuerConversion, error) {
	f.rec("convertPlatformIssuer", in)
	return &adminapi.PlatformIssuerConversion{}, nil
}

func (f *fake) ListLegacyIdentities(_ context.Context, in adminapi.ListLegacyIdentitiesInput) (*adminapi.LegacyIdentityList, error) {
	f.rec("listLegacyIdentities", in)
	return &adminapi.LegacyIdentityList{}, nil
}

func (f *fake) CreateOrganizationAdministrator(_ context.Context, in adminapi.CreateOrganizationAdministratorInput) (*adminapi.OrganizationAdministratorCreated, error) {
	f.rec("createOrganizationAdministrator", in)
	return &adminapi.OrganizationAdministratorCreated{}, nil
}

func (f *fake) ListOrganizationServiceAccounts(_ context.Context, in adminapi.ListOrganizationServiceAccountsInput) (*adminapi.OrganizationServiceAccountList, error) {
	f.rec("listOrganizationServiceAccounts", in)
	return &adminapi.OrganizationServiceAccountList{}, nil
}

func (f *fake) CreateOrganizationServiceAccount(_ context.Context, in adminapi.CreateOrganizationServiceAccountInput) (*adminapi.OrganizationServiceAccount, error) {
	f.rec("createOrganizationServiceAccount", in)
	return &adminapi.OrganizationServiceAccount{}, nil
}

func (f *fake) GetOrganizationServiceAccount(_ context.Context, in adminapi.GetOrganizationServiceAccountInput) (*adminapi.OrganizationServiceAccount, error) {
	f.rec("getOrganizationServiceAccount", in)
	return &adminapi.OrganizationServiceAccount{}, nil
}

func (f *fake) UpdateOrganizationServiceAccount(_ context.Context, in adminapi.UpdateOrganizationServiceAccountInput) (*adminapi.OrganizationServiceAccount, error) {
	f.rec("updateOrganizationServiceAccount", in)
	return &adminapi.OrganizationServiceAccount{}, nil
}

func (f *fake) DisableOrganizationServiceAccount(_ context.Context, in adminapi.DisableOrganizationServiceAccountInput) (*adminapi.OrganizationServiceAccount, error) {
	f.rec("disableOrganizationServiceAccount", in)
	return &adminapi.OrganizationServiceAccount{}, nil
}

func (f *fake) EnableOrganizationServiceAccount(_ context.Context, in adminapi.EnableOrganizationServiceAccountInput) (*adminapi.OrganizationServiceAccount, error) {
	f.rec("enableOrganizationServiceAccount", in)
	return &adminapi.OrganizationServiceAccount{}, nil
}

func (f *fake) ListOrganizationIssuers(_ context.Context, in adminapi.ListOrganizationIssuersInput) (*adminapi.OrganizationIssuerList, error) {
	f.rec("listOrganizationIssuers", in)
	return &adminapi.OrganizationIssuerList{}, nil
}

func (f *fake) CreateOrganizationIssuer(_ context.Context, in adminapi.CreateOrganizationIssuerInput) (*adminapi.OrganizationIssuer, error) {
	f.rec("createOrganizationIssuer", in)
	return &adminapi.OrganizationIssuer{}, nil
}

func (f *fake) GetOrganizationIssuer(_ context.Context, in adminapi.GetOrganizationIssuerInput) (*adminapi.OrganizationIssuer, error) {
	f.rec("getOrganizationIssuer", in)
	return &adminapi.OrganizationIssuer{}, nil
}

func (f *fake) UpdateOrganizationIssuer(_ context.Context, in adminapi.UpdateOrganizationIssuerInput) (*adminapi.OrganizationIssuer, error) {
	f.rec("updateOrganizationIssuer", in)
	return &adminapi.OrganizationIssuer{}, nil
}

func (f *fake) DeleteOrganizationIssuer(_ context.Context, in adminapi.DeleteOrganizationIssuerInput) (*adminapi.NoContent, error) {
	f.rec("deleteOrganizationIssuer", in)
	return &adminapi.NoContent{}, nil
}

func (f *fake) ListOrganizationSubjectMappings(_ context.Context, in adminapi.ListOrganizationSubjectMappingsInput) (*adminapi.OrganizationSubjectMappingList, error) {
	f.rec("listOrganizationSubjectMappings", in)
	return &adminapi.OrganizationSubjectMappingList{}, nil
}

func (f *fake) CreateOrganizationSubjectMapping(_ context.Context, in adminapi.CreateOrganizationSubjectMappingInput) (*adminapi.OrganizationSubjectMapping, error) {
	f.rec("createOrganizationSubjectMapping", in)
	return &adminapi.OrganizationSubjectMapping{}, nil
}

func (f *fake) GetOrganizationSubjectMapping(_ context.Context, in adminapi.GetOrganizationSubjectMappingInput) (*adminapi.OrganizationSubjectMapping, error) {
	f.rec("getOrganizationSubjectMapping", in)
	return &adminapi.OrganizationSubjectMapping{}, nil
}

func (f *fake) DeleteOrganizationSubjectMapping(_ context.Context, in adminapi.DeleteOrganizationSubjectMappingInput) (*adminapi.NoContent, error) {
	f.rec("deleteOrganizationSubjectMapping", in)
	return &adminapi.NoContent{}, nil
}

func (f *fake) ListOrganizationUsers(_ context.Context, in adminapi.ListOrganizationUsersInput) (*adminapi.OrganizationUserList, error) {
	f.rec("listOrganizationUsers", in)
	return &adminapi.OrganizationUserList{}, nil
}

func (f *fake) CreateOrganizationUser(_ context.Context, in adminapi.CreateOrganizationUserInput) (*adminapi.OrganizationUserPassword, error) {
	f.rec("createOrganizationUser", in)
	return &adminapi.OrganizationUserPassword{}, nil
}

func (f *fake) GetOrganizationUser(_ context.Context, in adminapi.GetOrganizationUserInput) (*adminapi.OrganizationUser, error) {
	f.rec("getOrganizationUser", in)
	return &adminapi.OrganizationUser{}, nil
}

func (f *fake) UpdateOrganizationUser(_ context.Context, in adminapi.UpdateOrganizationUserInput) (*adminapi.OrganizationUser, error) {
	f.rec("updateOrganizationUser", in)
	return &adminapi.OrganizationUser{}, nil
}

func (f *fake) DisableOrganizationUser(_ context.Context, in adminapi.DisableOrganizationUserInput) (*adminapi.OrganizationUser, error) {
	f.rec("disableOrganizationUser", in)
	return &adminapi.OrganizationUser{}, nil
}

func (f *fake) EnableOrganizationUser(_ context.Context, in adminapi.EnableOrganizationUserInput) (*adminapi.OrganizationUser, error) {
	f.rec("enableOrganizationUser", in)
	return &adminapi.OrganizationUser{}, nil
}

func (f *fake) UnlockOrganizationUser(_ context.Context, in adminapi.UnlockOrganizationUserInput) (*adminapi.OrganizationUser, error) {
	f.rec("unlockOrganizationUser", in)
	return &adminapi.OrganizationUser{}, nil
}

func (f *fake) ResetOrganizationUserPassword(_ context.Context, in adminapi.ResetOrganizationUserPasswordInput) (*adminapi.OrganizationUserPassword, error) {
	f.rec("resetOrganizationUserPassword", in)
	return &adminapi.OrganizationUserPassword{}, nil
}

func (f *fake) RevokeOrganizationUserSessions(_ context.Context, in adminapi.RevokeOrganizationUserSessionsInput) (*adminapi.SessionsRevoked, error) {
	f.rec("revokeOrganizationUserSessions", in)
	return &adminapi.SessionsRevoked{}, nil
}

func (f *fake) GetOrganizationUserMembership(_ context.Context, in adminapi.GetOrganizationUserMembershipInput) (*adminapi.OrganizationUserMembership, error) {
	f.rec("getOrganizationUserMembership", in)
	return &adminapi.OrganizationUserMembership{}, nil
}

func (f *fake) PutOrganizationUserMembership(_ context.Context, in adminapi.PutOrganizationUserMembershipInput) (*adminapi.OrganizationUserMembership, error) {
	f.rec("putOrganizationUserMembership", in)
	return &adminapi.OrganizationUserMembership{}, nil
}

func (f *fake) DeleteOrganizationUserMembership(_ context.Context, in adminapi.DeleteOrganizationUserMembershipInput) (*adminapi.NoContent, error) {
	f.rec("deleteOrganizationUserMembership", in)
	return &adminapi.NoContent{}, nil
}

func (f *fake) ListOrganizationSupportActions(_ context.Context, in adminapi.ListOrganizationSupportActionsInput) (*adminapi.SupportActionList, error) {
	f.rec("listOrganizationSupportActions", in)
	return &adminapi.SupportActionList{}, nil
}

func (f *fake) OpenOrganizationSupportAction(_ context.Context, in adminapi.OpenOrganizationSupportActionInput) (*adminapi.SupportAction, error) {
	f.rec("openOrganizationSupportAction", in)
	return &adminapi.SupportAction{}, nil
}

func (f *fake) GetOrganizationSupportAction(_ context.Context, in adminapi.GetOrganizationSupportActionInput) (*adminapi.SupportAction, error) {
	f.rec("getOrganizationSupportAction", in)
	return &adminapi.SupportAction{}, nil
}

func (f *fake) CloseOrganizationSupportAction(_ context.Context, in adminapi.CloseOrganizationSupportActionInput) (*adminapi.SupportAction, error) {
	f.rec("closeOrganizationSupportAction", in)
	return &adminapi.SupportAction{}, nil
}

func (f *fake) ListOrganizationTenantCredentials(_ context.Context, in adminapi.ListOrganizationTenantCredentialsInput) (*adminapi.CredentialList, error) {
	f.rec("listOrganizationTenantCredentials", in)
	return &adminapi.CredentialList{}, nil
}

func (f *fake) GetOrganizationTenantCredential(_ context.Context, in adminapi.GetOrganizationTenantCredentialInput) (*adminapi.Credential, error) {
	f.rec("getOrganizationTenantCredential", in)
	return &adminapi.Credential{}, nil
}

func (f *fake) DisableOrganizationTenantCredential(_ context.Context, in adminapi.DisableOrganizationTenantCredentialInput) (*adminapi.Credential, error) {
	f.rec("disableOrganizationTenantCredential", in)
	return &adminapi.Credential{}, nil
}

func (f *fake) RevokeOrganizationTenantCredential(_ context.Context, in adminapi.RevokeOrganizationTenantCredentialInput) (*adminapi.Credential, error) {
	f.rec("revokeOrganizationTenantCredential", in)
	return &adminapi.Credential{}, nil
}

var _ adminapi.Server = (*fake)(nil)

// problemBody is what the test's Error hook writes: enough to see the code and the members.
type problemBody struct {
	Status int                   `json:"status"`
	Code   string                `json:"code"`
	Op     string                `json:"op"`
	Errors []adminapi.FieldError `json:"errors"`
}

type rig struct {
	f      *fake
	srv    *httptest.Server
	before func(ctx context.Context, r *http.Request, op *adminapi.Operation, params map[string]string) (context.Context, error)
}

func errorHook(w http.ResponseWriter, _ *http.Request, op *adminapi.Operation, err error) {
	pb := problemBody{Status: 500}
	if op != nil {
		pb.Op = op.ID
	}
	var re *adminapi.RequestError
	if errors.As(err, &re) {
		pb.Status, pb.Code, pb.Errors = re.Status, string(re.Code), re.Fields
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(pb.Status)
	_ = json.NewEncoder(w).Encode(pb)
}

func newRig(t *testing.T, maxBody int64) *rig {
	t.Helper()
	r := &rig{f: &fake{got: map[string]any{}}}
	h := adminapi.NewHandler(r.f, adminapi.Hooks{
		Before: func(ctx context.Context, req *http.Request, op *adminapi.Operation, params map[string]string) (context.Context, error) {
			if r.before != nil {
				return r.before(ctx, req, op, params)
			}
			return ctx, nil
		},
		Error:        errorHook,
		MaxBodyBytes: maxBody,
	})
	r.srv = httptest.NewServer(h)
	t.Cleanup(r.srv.Close)
	return r
}

func (r *rig) client() *adminapi.Client {
	return &adminapi.Client{BaseURL: r.srv.URL, HTTP: r.srv.Client(), Key: func() string { return "k" }}
}

func (r *rig) raw(t *testing.T, method, path, contentType, body string) (int, problemBody, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, r.srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := r.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var pb problemBody
	_ = json.Unmarshal(b, &pb)
	return resp.StatusCode, pb, string(b)
}

func at(h int) time.Time { return time.Date(2026, 11, 13, h, 4, 5, 0, time.UTC) }

type call struct {
	in any
	do func() error
}

// TestRouterAndClient is T-212.
func TestRouterAndClient(t *testing.T) {
	t.Run("every operation round-trips", func(t *testing.T) {
		r := newRig(t, 1<<20)
		c := r.client()
		ctx := context.Background()
		future := at(9)
		calls := map[string]call{}
		add := func(id string, in any, do func() error) { calls[id] = call{in, do} }
		{
			in := adminapi.GetMeInput{}
			add("getMe", in, func() error { _, err := c.GetMe(ctx, in); return err })
		}
		{
			in := adminapi.ListTenantsInput{Limit: 7, Cursor: "abc", Sort: adminapi.NamedSortMinusCreatedAt, State: adminapi.TenantStateActive, Name: "acme"}
			add("listTenants", in, func() error { _, err := c.ListTenants(ctx, in); return err })
		}
		{
			in := adminapi.UpdateOrganizationTenantInput{Organization: "acme-org", Tenant: "11111111-1111-4111-8111-111111111111", Body: adminapi.OrganizationTenantUpdate{DisplayName: adminapi.Some("Acme")}}
			add("updateOrganizationTenant", in, func() error { _, err := c.UpdateOrganizationTenant(ctx, in); return err })
		}
		{
			in := adminapi.CreateOrganizationTenantInput{Organization: "acme-org", Body: adminapi.OrganizationTenantCreate{Name: "acme", DisplayName: "Acme"}}
			add("createOrganizationTenant", in, func() error { _, err := c.CreateOrganizationTenant(ctx, in); return err })
		}
		{
			in := adminapi.GetTenantInput{Tenant: tid}
			add("getTenant", in, func() error { _, err := c.GetTenant(ctx, in); return err })
		}
		{
			in := adminapi.SuspendTenantInput{Tenant: tid, Body: adminapi.RequiredReason{Reason: "why"}}
			add("suspendTenant", in, func() error { _, err := c.SuspendTenant(ctx, in); return err })
		}
		{
			in := adminapi.ReactivateTenantInput{Tenant: tid, Body: adminapi.RequiredReason{Reason: "why"}}
			add("reactivateTenant", in, func() error { _, err := c.ReactivateTenant(ctx, in); return err })
		}
		{
			in := adminapi.ListServiceAccountsInput{Tenant: tid, Limit: 3, Sort: adminapi.NamedSortName, State: adminapi.ServiceAccountStateDisabled, Name: "bot"}
			add("listServiceAccounts", in, func() error { _, err := c.ListServiceAccounts(ctx, in); return err })
		}
		{
			in := adminapi.CreateServiceAccountInput{Tenant: tid, Body: adminapi.ServiceAccountCreate{Name: "bot", Description: "d", ValidFrom: &future, Roles: []string{"inference"}}}
			add("createServiceAccount", in, func() error { _, err := c.CreateServiceAccount(ctx, in); return err })
		}
		{
			in := adminapi.GetServiceAccountInput{Tenant: tid, ServiceAccount: sid}
			add("getServiceAccount", in, func() error { _, err := c.GetServiceAccount(ctx, in); return err })
		}
		{
			in := adminapi.UpdateServiceAccountInput{Tenant: tid, ServiceAccount: sid, Body: adminapi.ServiceAccountUpdate{
				Name: adminapi.Some("bot2"), Description: adminapi.Some("d2"), ValidFrom: adminapi.Null[time.Time](), ValidUntil: adminapi.Value(future), Roles: adminapi.Some([]string{"inference"})}}
			add("updateServiceAccount", in, func() error { _, err := c.UpdateServiceAccount(ctx, in); return err })
		}
		{
			in := adminapi.DisableServiceAccountInput{Tenant: tid, ServiceAccount: sid, Body: adminapi.Reason{Reason: "why"}}
			add("disableServiceAccount", in, func() error { _, err := c.DisableServiceAccount(ctx, in); return err })
		}
		{
			in := adminapi.EnableServiceAccountInput{Tenant: tid, ServiceAccount: sid}
			add("enableServiceAccount", in, func() error { _, err := c.EnableServiceAccount(ctx, in); return err })
		}
		{
			in := adminapi.ListVirtualKeysInput{Tenant: tid, Limit: 9, Sort: adminapi.SortMinusCreatedAt, State: adminapi.KeyStateRevoked, ServiceAccountID: sid}
			add("listVirtualKeys", in, func() error { _, err := c.ListVirtualKeys(ctx, in); return err })
		}
		{
			in := adminapi.CreateVirtualKeyInput{Tenant: tid, Body: adminapi.VirtualKeyCreate{ServiceAccountID: sid, Description: "d", CredentialID: cid, Scopes: []string{"model:invoke"}, ExpiresAt: &future}}
			add("createVirtualKey", in, func() error { _, err := c.CreateVirtualKey(ctx, in); return err })
		}
		{
			in := adminapi.GetVirtualKeyInput{Tenant: tid, Key: vk}
			add("getVirtualKey", in, func() error { _, err := c.GetVirtualKey(ctx, in); return err })
		}
		{
			in := adminapi.RevokeVirtualKeyInput{Tenant: tid, Key: vk, Body: adminapi.Reason{Reason: "why"}}
			add("revokeVirtualKey", in, func() error { _, err := c.RevokeVirtualKey(ctx, in); return err })
		}
		{
			in := adminapi.ListPlatformKeysInput{Limit: 2, Sort: adminapi.SortCreatedAt, State: adminapi.KeyStateActive}
			add("listPlatformKeys", in, func() error { _, err := c.ListPlatformKeys(ctx, in); return err })
		}
		{
			in := adminapi.CreatePlatformKeyInput{Body: adminapi.PlatformKeyCreate{Description: "d", ExpiresAt: &future}}
			add("createPlatformKey", in, func() error { _, err := c.CreatePlatformKey(ctx, in); return err })
		}
		{
			in := adminapi.GetPlatformKeyInput{Key: pk}
			add("getPlatformKey", in, func() error { _, err := c.GetPlatformKey(ctx, in); return err })
		}
		{
			in := adminapi.RevokePlatformKeyInput{Key: pk, Body: adminapi.Reason{Reason: "why"}}
			add("revokePlatformKey", in, func() error { _, err := c.RevokePlatformKey(ctx, in); return err })
		}
		{
			in := adminapi.ListCredentialsInput{Tenant: tid, Limit: 4, Cursor: "abc", Sort: adminapi.SortMinusCreatedAt, State: adminapi.CredentialStateDisabled, Provider: "openai"}
			add("listCredentials", in, func() error { _, err := c.ListCredentials(ctx, in); return err })
		}
		{
			in := adminapi.CreateCredentialInput{Tenant: tid, Body: adminapi.CredentialCreate{Provider: "openai", Label: "main", Secret: "synthetic-secret-1", Description: "d", ExpiresAt: &future, ValidateAtWrite: true}}
			add("createCredential", in, func() error { _, err := c.CreateCredential(ctx, in); return err })
		}
		{
			in := adminapi.GetCredentialInput{Tenant: tid, Credential: cid}
			add("getCredential", in, func() error { _, err := c.GetCredential(ctx, in); return err })
		}
		{
			in := adminapi.UpdateCredentialInput{Tenant: tid, Credential: cid, Body: adminapi.CredentialUpdate{Label: adminapi.Some("other"), Description: adminapi.Some("d2"), ExpiresAt: adminapi.Null[time.Time]()}}
			add("updateCredential", in, func() error { _, err := c.UpdateCredential(ctx, in); return err })
		}
		{
			in := adminapi.DeleteCredentialInput{Tenant: tid, Credential: cid}
			add("deleteCredential", in, func() error { _, err := c.DeleteCredential(ctx, in); return err })
		}
		{
			in := adminapi.ReplaceCredentialSecretInput{Tenant: tid, Credential: cid, Body: adminapi.CredentialSecret{Secret: "synthetic-secret-2", ExpiresAt: &future, ValidateAtWrite: true}}
			add("replaceCredentialSecret", in, func() error { _, err := c.ReplaceCredentialSecret(ctx, in); return err })
		}
		{
			in := adminapi.DisableCredentialInput{Tenant: tid, Credential: cid, Body: adminapi.Reason{Reason: "why"}}
			add("disableCredential", in, func() error { _, err := c.DisableCredential(ctx, in); return err })
		}
		{
			in := adminapi.EnableCredentialInput{Tenant: tid, Credential: cid, Body: adminapi.Reason{Reason: "why"}}
			add("enableCredential", in, func() error { _, err := c.EnableCredential(ctx, in); return err })
		}
		{
			in := adminapi.SetDefaultCredentialInput{Tenant: tid, Credential: cid, Body: adminapi.Reason{Reason: "why"}}
			add("setDefaultCredential", in, func() error { _, err := c.SetDefaultCredential(ctx, in); return err })
		}
		{
			in := adminapi.RevokeCredentialInput{Tenant: tid, Credential: cid, Body: adminapi.Reason{Reason: "why"}}
			add("revokeCredential", in, func() error { _, err := c.RevokeCredential(ctx, in); return err })
		}
		{
			in := adminapi.ListTenantCredentialsInput{Tenant: tid, Limit: 4, Sort: adminapi.SortCreatedAt, State: adminapi.CredentialStateRevoked, Provider: "anthropic"}
			add("listTenantCredentials", in, func() error { _, err := c.ListTenantCredentials(ctx, in); return err })
		}
		{
			in := adminapi.GetTenantCredentialInput{Tenant: tid, Credential: cid}
			add("getTenantCredential", in, func() error { _, err := c.GetTenantCredential(ctx, in); return err })
		}
		{
			in := adminapi.DisableTenantCredentialInput{Tenant: tid, Credential: cid, Body: adminapi.RequiredReason{Reason: "why"}}
			add("disableTenantCredential", in, func() error { _, err := c.DisableTenantCredential(ctx, in); return err })
		}
		{
			in := adminapi.RevokeTenantCredentialInput{Tenant: tid, Credential: cid, Body: adminapi.RequiredReason{Reason: "why"}}
			add("revokeTenantCredential", in, func() error { _, err := c.RevokeTenantCredential(ctx, in); return err })
		}
		{
			in := adminapi.ListProvidersInput{Limit: 5}
			add("listProviders", in, func() error { _, err := c.ListProviders(ctx, in); return err })
		}
		{
			in := adminapi.CreateProviderInput{Body: adminapi.ProviderCreate{Name: "acme", ApiFamily: adminapi.ApiFamilyAnthropic, DisplayName: "Acme", Description: "d", DatasetProvider: "acme"}}
			add("createProvider", in, func() error { _, err := c.CreateProvider(ctx, in); return err })
		}
		{
			in := adminapi.GetProviderInput{Provider: "acme"}
			add("getProvider", in, func() error { _, err := c.GetProvider(ctx, in); return err })
		}
		{
			in := adminapi.UpdateProviderInput{Provider: "acme", Body: adminapi.ProviderUpdate{Enabled: adminapi.Some(false), Description: adminapi.Some("")}}
			add("updateProvider", in, func() error { _, err := c.UpdateProvider(ctx, in); return err })
		}
		{
			in := adminapi.DeleteProviderInput{Provider: "acme"}
			add("deleteProvider", in, func() error { _, err := c.DeleteProvider(ctx, in); return err })
		}
		{
			in := adminapi.ListEndpointsInput{Provider: "acme", Limit: 2}
			add("listEndpoints", in, func() error { _, err := c.ListEndpoints(ctx, in); return err })
		}
		{
			in := adminapi.CreateEndpointInput{Provider: "acme", Body: adminapi.EndpointCreate{Name: "eu", BaseURL: "https://api.example.com/v1", Region: "eu", Private: true, IsDefault: true, Description: "d"}}
			add("createEndpoint", in, func() error { _, err := c.CreateEndpoint(ctx, in); return err })
		}
		{
			in := adminapi.GetEndpointInput{Provider: "acme", Endpoint: "eu"}
			add("getEndpoint", in, func() error { _, err := c.GetEndpoint(ctx, in); return err })
		}
		{
			in := adminapi.UpdateEndpointInput{Provider: "acme", Endpoint: "eu", Body: adminapi.EndpointUpdate{IsDefault: adminapi.Some(true), Region: adminapi.Some(""), Private: adminapi.Some(false)}}
			add("updateEndpoint", in, func() error { _, err := c.UpdateEndpoint(ctx, in); return err })
		}
		{
			in := adminapi.DeleteEndpointInput{Provider: "acme", Endpoint: "eu"}
			add("deleteEndpoint", in, func() error { _, err := c.DeleteEndpoint(ctx, in); return err })
		}
		{
			in := adminapi.ListModelsInput{Limit: 3, Sort: adminapi.SortMinusCreatedAt, Provider: "openai", Name: "gpt-4o", Status: adminapi.ModelStatusActive, Availability: adminapi.ModelAvailabilityAll}
			add("listModels", in, func() error { _, err := c.ListModels(ctx, in); return err })
		}
		{
			in := adminapi.CreateModelInput{Body: adminapi.ModelCreate{Provider: "openai", Name: "meta/m", UpstreamID: "u", DisplayName: "M", Description: "d", Status: adminapi.ModelStatusDeprecated, Availability: adminapi.ModelAvailabilitySelected, Capabilities: []string{"text", "tools"}, ContextWindow: 8192, MaxOutputTokens: 1024}}
			add("createModel", in, func() error { _, err := c.CreateModel(ctx, in); return err })
		}
		{
			in := adminapi.GetModelInput{Model: mid}
			add("getModel", in, func() error { _, err := c.GetModel(ctx, in); return err })
		}
		{
			in := adminapi.UpdateModelInput{Model: mid, Body: adminapi.ModelUpdate{Capabilities: adminapi.Some([]string{}), ContextWindow: adminapi.Some(0), Status: adminapi.Some(adminapi.ModelStatusRetired), Description: adminapi.Some("")}}
			add("updateModel", in, func() error { _, err := c.UpdateModel(ctx, in); return err })
		}
		{
			in := adminapi.DeleteModelInput{Model: mid}
			add("deleteModel", in, func() error { _, err := c.DeleteModel(ctx, in); return err })
		}
		{
			in := adminapi.ClearPriceOverrideInput{Model: mid, Body: adminapi.Reason{Reason: "why"}}
			add("clearPriceOverride", in, func() error { _, err := c.ClearPriceOverride(ctx, in); return err })
		}
		{
			in := adminapi.ListModelGrantsInput{Model: mid, Limit: 2}
			add("listModelGrants", in, func() error { _, err := c.ListModelGrants(ctx, in); return err })
		}
		{
			in := adminapi.GrantModelInput{Model: mid, Organization: "acme-org"}
			add("grantModel", in, func() error { _, err := c.GrantModel(ctx, in); return err })
		}
		{
			in := adminapi.RevokeModelGrantInput{Model: mid, Organization: "acme-org"}
			add("revokeModelGrant", in, func() error { _, err := c.RevokeModelGrant(ctx, in); return err })
		}
		{
			in := adminapi.ListPriceVersionsInput{Model: mid, Limit: 2, At: "2026-11-14T12:00:00Z"}
			add("listPriceVersions", in, func() error { _, err := c.ListPriceVersions(ctx, in); return err })
		}
		{
			in := adminapi.DeletePriceVersionInput{Model: mid, PriceVersion: pvid}
			add("deletePriceVersion", in, func() error { _, err := c.DeletePriceVersion(ctx, in); return err })
		}
		{
			in := adminapi.ListPriceImportsInput{Limit: 2}
			add("listPriceImports", in, func() error { _, err := c.ListPriceImports(ctx, in); return err })
		}
		{
			in := adminapi.RunPriceImportInput{Body: adminapi.PriceImportRun{Source: adminapi.PriceImportRunSourceRemote, DryRun: true}}
			add("runPriceImport", in, func() error { _, err := c.RunPriceImport(ctx, in); return err })
		}
		{
			in := adminapi.GetPriceImportInput{PriceImport: pvid}
			add("getPriceImport", in, func() error { _, err := c.GetPriceImport(ctx, in); return err })
		}
		{
			in := adminapi.GetModelRestrictionInput{Tenant: tid}
			add("getModelRestriction", in, func() error { _, err := c.GetModelRestriction(ctx, in); return err })
		}
		{
			in := adminapi.SetModelRestrictionInput{Tenant: tid, Body: adminapi.ModelRestrictionSet{Models: []string{"openai/gpt-4o", "ollama/meta/llama"}}}
			add("setModelRestriction", in, func() error { _, err := c.SetModelRestriction(ctx, in); return err })
		}
		{
			in := adminapi.ClearModelRestrictionInput{Tenant: tid}
			add("clearModelRestriction", in, func() error { _, err := c.ClearModelRestriction(ctx, in); return err })
		}
		{
			in := adminapi.ListTenantModelsInput{Tenant: tid, Limit: 2}
			add("listTenantModels", in, func() error { _, err := c.ListTenantModels(ctx, in); return err })
		}
		{
			in := adminapi.GetCapabilityInput{Tenant: tid, Provider: "openai", Model: "gpt-4o-mini"}
			add("getCapability", in, func() error { _, err := c.GetCapability(ctx, in); return err })
		}
		{
			in := adminapi.ListUsageRecordsInput{Tenant: tid, Limit: 2, From: "2026-11-01T00:00:00Z", Provider: "openai"}
			add("listUsageRecords", in, func() error { _, err := c.ListUsageRecords(ctx, in); return err })
		}
		{
			in := adminapi.CreatePriceOverrideInput{Model: mid, Body: adminapi.PriceOverride{Currency: "EUR", ValidFrom: &future, Note: "n",
				Rates: []adminapi.PriceRate{{Category: adminapi.PriceCategoryInput, Threshold: 0, Rate: "2.5"}, {Category: adminapi.PriceCategoryOutput, Threshold: 100000, Rate: "10.000000000001"}}}}
			add("createPriceOverride", in, func() error { _, err := c.CreatePriceOverride(ctx, in); return err })
		}
		{
			in := adminapi.ListTokenIssuersInput{Tenant: tid, Limit: 3, Sort: adminapi.NamedSortMinusName, Name: "idp", Enabled: adminapi.EnabledFilterFalse}
			add("listTokenIssuers", in, func() error { _, err := c.ListTokenIssuers(ctx, in); return err })
		}
		{
			in := adminapi.GetTokenIssuerInput{Tenant: tid, Issuer: sid}
			add("getTokenIssuer", in, func() error { _, err := c.GetTokenIssuer(ctx, in); return err })
		}
		{
			in := adminapi.ListTenantPlatformIssuersInput{Tenant: tid, Limit: 2, Sort: adminapi.SortMinusCreatedAt}
			add("listTenantPlatformIssuers", in, func() error { _, err := c.ListTenantPlatformIssuers(ctx, in); return err })
		}
		{
			in := adminapi.ListSubjectMappingsInput{Tenant: tid, Limit: 2, Sort: adminapi.SortCreatedAt, Issuer: cid, ServiceAccount: sid, Subject: "spiffe://x/y"}
			add("listSubjectMappings", in, func() error { _, err := c.ListSubjectMappings(ctx, in); return err })
		}
		{
			in := adminapi.CreateSubjectMappingInput{Tenant: tid, Body: adminapi.SubjectMappingCreate{Issuer: "idp", Subject: "workload", ServiceAccount: sid, Description: "d"}}
			add("createSubjectMapping", in, func() error { _, err := c.CreateSubjectMapping(ctx, in); return err })
		}
		{
			in := adminapi.GetSubjectMappingInput{Tenant: tid, Mapping: cid}
			add("getSubjectMapping", in, func() error { _, err := c.GetSubjectMapping(ctx, in); return err })
		}
		{
			in := adminapi.DeleteSubjectMappingInput{Tenant: tid, Mapping: cid}
			add("deleteSubjectMapping", in, func() error { _, err := c.DeleteSubjectMapping(ctx, in); return err })
		}
		{
			in := adminapi.ListPlatformIssuersInput{Limit: 4, Sort: adminapi.NamedSortName, Name: "shared", Enabled: adminapi.EnabledFilterTrue}
			add("listPlatformIssuers", in, func() error { _, err := c.ListPlatformIssuers(ctx, in); return err })
		}
		{
			in := adminapi.CreatePlatformIssuerInput{Body: adminapi.PlatformIssuerCreate{Name: "shared", Issuer: "https://idp.example.com", Audience: "pandokos", TenantClaim: "org", Algorithms: []string{"PS256"}, Enabled: true}}
			add("createPlatformIssuer", in, func() error { _, err := c.CreatePlatformIssuer(ctx, in); return err })
		}
		{
			in := adminapi.GetPlatformIssuerInput{Issuer: cid}
			add("getPlatformIssuer", in, func() error { _, err := c.GetPlatformIssuer(ctx, in); return err })
		}
		{
			in := adminapi.UpdatePlatformIssuerInput{Issuer: cid, Body: adminapi.PlatformIssuerUpdate{TenantClaim: adminapi.Some("org_id"), Enabled: adminapi.Some(true)}}
			add("updatePlatformIssuer", in, func() error { _, err := c.UpdatePlatformIssuer(ctx, in); return err })
		}
		{
			in := adminapi.DeletePlatformIssuerInput{Issuer: cid}
			add("deletePlatformIssuer", in, func() error { _, err := c.DeletePlatformIssuer(ctx, in); return err })
		}
		{
			in := adminapi.ListPlatformIssuerTenantsInput{Issuer: cid, Limit: 2, Sort: adminapi.SortCreatedAt}
			add("listPlatformIssuerTenants", in, func() error { _, err := c.ListPlatformIssuerTenants(ctx, in); return err })
		}
		{
			in := adminapi.DeletePlatformIssuerTenantInput{Issuer: cid, Tenant: tid}
			add("deletePlatformIssuerTenant", in, func() error { _, err := c.DeletePlatformIssuerTenant(ctx, in); return err })
		}
		{
			in := adminapi.ListLimitsInput{Tenant: tid, Limit: 2, Cursor: "abc", Sort: adminapi.SortCreatedAt, SubjectKind: adminapi.LimitSubjectKindKey, SubjectID: "k1",
				Metric: adminapi.LimitMetricRequestsPerDay, Provider: "openai", Model: "gpt-4o"}
			add("listLimits", in, func() error { _, err := c.ListLimits(ctx, in); return err })
		}
		{
			in := adminapi.CreateLimitInput{Tenant: tid, Body: adminapi.LimitRuleCreate{SubjectKind: adminapi.LimitSubjectKindTenant, Provider: "openai", Model: "gpt-4o",
				Metric: adminapi.LimitMetricCostPerMonth, Amount: "250.5", Currency: "EUR", Enforce: false, Thresholds: []int{80, 100}}}
			add("createLimit", in, func() error { _, err := c.CreateLimit(ctx, in); return err })
		}
		{
			in := adminapi.GetLimitInput{Tenant: tid, Rule: cid}
			add("getLimit", in, func() error { _, err := c.GetLimit(ctx, in); return err })
		}
		{
			in := adminapi.UpdateLimitInput{Tenant: tid, Rule: cid, Body: adminapi.LimitRuleUpdate{Limit: adminapi.Some(5), Enforce: adminapi.Some(true), Thresholds: adminapi.Some([]int{50})}}
			add("updateLimit", in, func() error { _, err := c.UpdateLimit(ctx, in); return err })
		}
		{
			in := adminapi.DeleteLimitInput{Tenant: tid, Rule: cid}
			add("deleteLimit", in, func() error { _, err := c.DeleteLimit(ctx, in); return err })
		}
		{
			in := adminapi.ListTenantOrganizationLimitsInput{Tenant: tid, Limit: 2, Cursor: "abc"}
			add("listTenantOrganizationLimits", in, func() error { _, err := c.ListTenantOrganizationLimits(ctx, in); return err })
		}
		{
			in := adminapi.ListLimitEventsInput{Tenant: tid, Limit: 2, Cursor: "abc", Kind: adminapi.LimitEventKindExhausted, Rule: cid}
			add("listLimitEvents", in, func() error { _, err := c.ListLimitEvents(ctx, in); return err })
		}
		{
			in := adminapi.ListPlatformLimitsInput{Limit: 2, Cursor: "abc", Sort: adminapi.SortMinusCreatedAt, AppliesTo: "default", Metric: adminapi.LimitMetricTokensPerDay}
			add("listPlatformLimits", in, func() error { _, err := c.ListPlatformLimits(ctx, in); return err })
		}
		{
			in := adminapi.CreatePlatformLimitInput{Body: adminapi.PlatformLimitCreate{Organization: "acme-org", Metric: adminapi.LimitMetricRequestsPerMonth, Limit: 100, Enforce: true}}
			add("createPlatformLimit", in, func() error { _, err := c.CreatePlatformLimit(ctx, in); return err })
		}
		{
			in := adminapi.GetPlatformLimitInput{Rule: cid}
			add("getPlatformLimit", in, func() error { _, err := c.GetPlatformLimit(ctx, in); return err })
		}
		{
			in := adminapi.UpdatePlatformLimitInput{Rule: cid, Body: adminapi.LimitRuleUpdate{Limit: adminapi.Some(7)}}
			add("updatePlatformLimit", in, func() error { _, err := c.UpdatePlatformLimit(ctx, in); return err })
		}
		{
			in := adminapi.DeletePlatformLimitInput{Rule: cid}
			add("deletePlatformLimit", in, func() error { _, err := c.DeletePlatformLimit(ctx, in); return err })
		}
		{
			in := adminapi.GetTenantTimeZoneInput{Tenant: tid}
			add("getTenantTimeZone", in, func() error { _, err := c.GetTenantTimeZone(ctx, in); return err })
		}
		{
			in := adminapi.SetTenantTimeZoneInput{Tenant: tid, Body: adminapi.TenantTimeZoneSet{TimeZone: "Europe/Rome"}}
			add("setTenantTimeZone", in, func() error { _, err := c.SetTenantTimeZone(ctx, in); return err })
		}
		{
			in := adminapi.GetActiveCurrencyInput{Tenant: tid}
			add("getActiveCurrency", in, func() error { _, err := c.GetActiveCurrency(ctx, in); return err })
		}
		{
			in := adminapi.SetActiveCurrencyInput{Tenant: tid, Body: adminapi.ActiveCurrencySet{Currency: "EUR"}}
			add("setActiveCurrency", in, func() error { _, err := c.SetActiveCurrency(ctx, in); return err })
		}
		{
			in := adminapi.ListPriceListsInput{Tenant: tid}
			add("listPriceLists", in, func() error { _, err := c.ListPriceLists(ctx, in); return err })
		}
		{
			in := adminapi.ListPriceListVersionsInput{Tenant: tid, Limit: 2, Cursor: "abc", Currency: "EUR", Provider: "openai", Model: "gpt-4o", At: "2026-11-14T12:00:00Z"}
			add("listPriceListVersions", in, func() error { _, err := c.ListPriceListVersions(ctx, in); return err })
		}
		{
			in := adminapi.CreatePriceListVersionInput{Tenant: tid, Body: adminapi.TenantPriceCreate{Provider: "openai", Model: "gpt-4o", Currency: "EUR",
				Rates: []adminapi.PriceRate{{Category: "input", Rate: "1"}}}}
			add("createPriceListVersion", in, func() error { _, err := c.CreatePriceListVersion(ctx, in); return err })
		}
		{
			in := adminapi.GetPriceListVersionInput{Tenant: tid, Price: cid}
			add("getPriceListVersion", in, func() error { _, err := c.GetPriceListVersion(ctx, in); return err })
		}
		{
			in := adminapi.DeletePriceListVersionInput{Tenant: tid, Price: cid}
			add("deletePriceListVersion", in, func() error { _, err := c.DeletePriceListVersion(ctx, in); return err })
		}
		{
			in := adminapi.GetAuthMethodsInput{}
			add("getAuthMethods", in, func() error { _, err := c.GetAuthMethods(ctx, in); return err })
		}
		{
			in := adminapi.SignInInput{Body: adminapi.SignInRequest{Username: "ada", Password: "pw"}}
			add("signIn", in, func() error { _, err := c.SignIn(ctx, in); return err })
		}
		{
			in := adminapi.StartOidcSignInInput{}
			add("startOidcSignIn", in, func() error { _, err := c.StartOidcSignIn(ctx, in); return err })
		}
		{
			in := adminapi.CompleteOidcSignInInput{Code: "c", State: "s"}
			add("completeOidcSignIn", in, func() error { _, err := c.CompleteOidcSignIn(ctx, in); return err })
		}
		{
			in := adminapi.SignOutInput{}
			add("signOut", in, func() error { _, err := c.SignOut(ctx, in); return err })
		}
		{
			in := adminapi.ChangePasswordInput{Body: adminapi.PasswordChange{CurrentPassword: "a", NewPassword: "b"}}
			add("changePassword", in, func() error { _, err := c.ChangePassword(ctx, in); return err })
		}
		{
			in := adminapi.ListOwnSessionsInput{}
			add("listOwnSessions", in, func() error { _, err := c.ListOwnSessions(ctx, in); return err })
		}
		{
			in := adminapi.DeleteOwnSessionInput{Session: sid}
			add("deleteOwnSession", in, func() error { _, err := c.DeleteOwnSession(ctx, in); return err })
		}
		{
			in := adminapi.ListUsersInput{Limit: 4, Cursor: "abc", Sort: adminapi.UserSortUsername, State: adminapi.UserStateActive, Username: "ada"}
			add("listUsers", in, func() error { _, err := c.ListUsers(ctx, in); return err })
		}
		{
			in := adminapi.CreateUserInput{IdempotencyKey: "key-1", Body: adminapi.UserCreate{SignIn: adminapi.SignInMethodLocal, Username: "ada", PlatformRoles: []string{"platform-admin"}}}
			add("createUser", in, func() error { _, err := c.CreateUser(ctx, in); return err })
		}
		{
			in := adminapi.GetUserInput{User: sid}
			add("getUser", in, func() error { _, err := c.GetUser(ctx, in); return err })
		}
		{
			in := adminapi.UpdateUserInput{User: sid, Body: adminapi.UserUpdate{DisplayName: adminapi.Some("Ada")}}
			add("updateUser", in, func() error { _, err := c.UpdateUser(ctx, in); return err })
		}
		{
			in := adminapi.DisableUserInput{User: sid, Body: adminapi.Reason{Reason: "why"}}
			add("disableUser", in, func() error { _, err := c.DisableUser(ctx, in); return err })
		}
		{
			in := adminapi.EnableUserInput{User: sid, Body: adminapi.Reason{Reason: "why"}}
			add("enableUser", in, func() error { _, err := c.EnableUser(ctx, in); return err })
		}
		{
			in := adminapi.UnlockUserInput{User: sid, Body: adminapi.Reason{Reason: "why"}}
			add("unlockUser", in, func() error { _, err := c.UnlockUser(ctx, in); return err })
		}
		{
			in := adminapi.ResetUserPasswordInput{User: sid, Body: adminapi.RequiredReason{Reason: "why"}}
			add("resetUserPassword", in, func() error { _, err := c.ResetUserPassword(ctx, in); return err })
		}
		{
			in := adminapi.RevokeUserSessionsInput{User: sid, Body: adminapi.Reason{Reason: "why"}}
			add("revokeUserSessions", in, func() error { _, err := c.RevokeUserSessions(ctx, in); return err })
		}
		{
			in := adminapi.ListMembersInput{Tenant: tid, Limit: 4, Cursor: "abc", Sort: adminapi.SortMinusCreatedAt, Username: "ada"}
			add("listMembers", in, func() error { _, err := c.ListMembers(ctx, in); return err })
		}
		{
			in := adminapi.CreateMemberInput{Tenant: tid, IdempotencyKey: "key-2", Body: adminapi.MemberCreate{Account: adminapi.MemberAccountKindNew, Username: "ada", Roles: []string{"tenant-admin"}}}
			add("createMember", in, func() error { _, err := c.CreateMember(ctx, in); return err })
		}
		{
			in := adminapi.GetMemberInput{Tenant: tid, User: sid}
			add("getMember", in, func() error { _, err := c.GetMember(ctx, in); return err })
		}
		{
			in := adminapi.UpdateMemberInput{Tenant: tid, User: sid, Body: adminapi.MemberUpdate{Roles: adminapi.Some([]string{"tenant-admin"})}}
			add("updateMember", in, func() error { _, err := c.UpdateMember(ctx, in); return err })
		}
		{
			in := adminapi.DeleteMemberInput{Tenant: tid, User: sid}
			add("deleteMember", in, func() error { _, err := c.DeleteMember(ctx, in); return err })
		}
		{
			in := adminapi.DisableMemberInput{Tenant: tid, User: sid, Body: adminapi.Reason{Reason: "why"}}
			add("disableMember", in, func() error { _, err := c.DisableMember(ctx, in); return err })
		}
		{
			in := adminapi.EnableMemberInput{Tenant: tid, User: sid, Body: adminapi.Reason{Reason: "why"}}
			add("enableMember", in, func() error { _, err := c.EnableMember(ctx, in); return err })
		}
		{
			in := adminapi.UnlockMemberInput{Tenant: tid, User: sid, Body: adminapi.Reason{Reason: "why"}}
			add("unlockMember", in, func() error { _, err := c.UnlockMember(ctx, in); return err })
		}
		{
			in := adminapi.ResetMemberPasswordInput{Tenant: tid, User: sid, Body: adminapi.RequiredReason{Reason: "why"}}
			add("resetMemberPassword", in, func() error { _, err := c.ResetMemberPassword(ctx, in); return err })
		}
		{
			in := adminapi.RevokeMemberSessionsInput{Tenant: tid, User: sid, Body: adminapi.Reason{Reason: "why"}}
			add("revokeMemberSessions", in, func() error { _, err := c.RevokeMemberSessions(ctx, in); return err })
		}
		{
			in := adminapi.ListPermissionsInput{}
			add("listPermissions", in, func() error { _, err := c.ListPermissions(ctx, in); return err })
		}
		{
			in := adminapi.ListBuiltinRolesInput{}
			add("listBuiltinRoles", in, func() error { _, err := c.ListBuiltinRoles(ctx, in); return err })
		}
		{
			in := adminapi.ListRolesInput{Tenant: tid, Limit: 50, Sort: "created_at"}
			add("listRoles", in, func() error { _, err := c.ListRoles(ctx, in); return err })
		}
		{
			in := adminapi.CreateRoleInput{Tenant: tid, Body: adminapi.RoleCreate{Name: "reader", Permissions: []string{"member:read"}}}
			add("createRole", in, func() error { _, err := c.CreateRole(ctx, in); return err })
		}
		{
			in := adminapi.GetRoleInput{Tenant: tid, Role: "reader"}
			add("getRole", in, func() error { _, err := c.GetRole(ctx, in); return err })
		}
		{
			in := adminapi.UpdateRoleInput{Tenant: tid, Role: "reader", Body: adminapi.RoleUpdate{Description: adminapi.Optional[string]{Set: true, Value: "d"}}}
			add("updateRole", in, func() error { _, err := c.UpdateRole(ctx, in); return err })
		}
		{
			in := adminapi.DeleteRoleInput{Tenant: tid, Role: "reader"}
			add("deleteRole", in, func() error { _, err := c.DeleteRole(ctx, in); return err })
		}
		{
			in := adminapi.DeactivateRoleInput{Tenant: tid, Role: "reader", Body: adminapi.RequiredReason{Reason: "why"}}
			add("deactivateRole", in, func() error { _, err := c.DeactivateRole(ctx, in); return err })
		}
		{
			in := adminapi.ActivateRoleInput{Tenant: tid, Role: "reader", Body: adminapi.RequiredReason{Reason: "why"}}
			add("activateRole", in, func() error { _, err := c.ActivateRole(ctx, in); return err })
		}
		{
			in := adminapi.ListTenantSupportActionsInput{Tenant: tid, Limit: 50, Sort: "-opened_at"}
			add("listTenantSupportActions", in, func() error { _, err := c.ListTenantSupportActions(ctx, in); return err })
		}
		{
			in := adminapi.OpenSupportActionInput{Tenant: tid, Body: adminapi.SupportActionOpen{Reason: "why", Permissions: []string{"member:read"}}}
			add("openSupportAction", in, func() error { _, err := c.OpenSupportAction(ctx, in); return err })
		}
		{
			in := adminapi.GetTenantSupportActionInput{Tenant: tid, Action: sid}
			add("getTenantSupportAction", in, func() error { _, err := c.GetTenantSupportAction(ctx, in); return err })
		}
		{
			in := adminapi.CloseSupportActionInput{Tenant: tid, Action: sid, Body: adminapi.Reason{Reason: "why"}}
			add("closeSupportAction", in, func() error { _, err := c.CloseSupportAction(ctx, in); return err })
		}
		{
			in := adminapi.ListSupportActionsInput{Tenant: tid, Limit: 50, Sort: "-opened_at"}
			add("listSupportActions", in, func() error { _, err := c.ListSupportActions(ctx, in); return err })
		}
		{
			in := adminapi.GetSupportActionInput{Tenant: tid, Action: sid}
			add("getSupportAction", in, func() error { _, err := c.GetSupportAction(ctx, in); return err })
		}
		{
			in := adminapi.EndSupportActionInput{Tenant: tid, Action: sid, Body: adminapi.Reason{Reason: "why"}}
			add("endSupportAction", in, func() error { _, err := c.EndSupportAction(ctx, in); return err })
		}
		{
			in := adminapi.GetUsageReportInput{Tenant: tid, From: "2026-10-01", To: "2026-11-01", Period: adminapi.ReportPeriodDay, GroupBy: "model,key", Provider: "openai", Model: "gpt-4o"}
			add("getUsageReport", in, func() error { _, err := c.GetUsageReport(ctx, in); return err })
		}
		{
			in := adminapi.GetLimitUsageInput{Tenant: tid, Rule: sid}
			add("getLimitUsage", in, func() error { _, err := c.GetLimitUsage(ctx, in); return err })
		}
		{
			in := adminapi.ListAuditEventsInput{Tenant: tid, Limit: 2, From: "2026-11-01T00:00:00Z", Action: "member.", ActorType: adminapi.AuditActorTypeUser, Outcome: adminapi.AuditOutcomeSuccess, SupportActionID: sid}
			add("listAuditEvents", in, func() error { _, err := c.ListAuditEvents(ctx, in); return err })
		}
		{
			in := adminapi.GetAuditHeadInput{Tenant: tid}
			add("getAuditHead", in, func() error { _, err := c.GetAuditHead(ctx, in); return err })
		}
		{
			in := adminapi.ListPlatformAuditEventsInput{Limit: 2, ResourceType: "tenant", Outcome: adminapi.AuditOutcomeFailure}
			add("listPlatformAuditEvents", in, func() error { _, err := c.ListPlatformAuditEvents(ctx, in); return err })
		}
		{
			in := adminapi.GetPlatformAuditHeadInput{}
			add("getPlatformAuditHead", in, func() error { _, err := c.GetPlatformAuditHead(ctx, in); return err })
		}
		{
			in := adminapi.GetMetadataKeysInput{Tenant: tid}
			add("getMetadataKeys", in, func() error { _, err := c.GetMetadataKeys(ctx, in); return err })
		}
		{
			in := adminapi.SetMetadataKeysInput{Tenant: tid, Body: adminapi.MetadataKeysSet{Keys: []string{"team", "project"}}}
			add("setMetadataKeys", in, func() error { _, err := c.SetMetadataKeys(ctx, in); return err })
		}
		{
			in := adminapi.ClearMetadataKeysInput{Tenant: tid}
			add("clearMetadataKeys", in, func() error { _, err := c.ClearMetadataKeys(ctx, in); return err })
		}
		// The streamed answers: the body is read to its end and holds the line the fake wrote.
		readAll := func(id string, open func() (*adminapi.StreamBody, error)) func() error {
			return func() error {
				b, err := open()
				if err != nil {
					return err
				}
				defer b.Body.Close()
				got, err := io.ReadAll(b.Body)
				if err != nil {
					return err
				}
				if b.ContentType != "application/x-ndjson" || string(got) != `{"line":"`+id+`"}`+"\n" {
					return fmt.Errorf("the stream of %s: %q %q", id, b.ContentType, got)
				}
				return nil
			}
		}
		{
			in := adminapi.ExportUsageRecordsInput{Tenant: tid, From: "2026-11-01T00:00:00Z", To: "2026-11-08T00:00:00Z", Provider: "openai", Format: adminapi.ExportFormatNdjson}
			add("exportUsageRecords", in, readAll("exportUsageRecords", func() (*adminapi.StreamBody, error) { return c.ExportUsageRecords(ctx, in) }))
		}
		{
			in := adminapi.ExportAuditEventsInput{Tenant: tid, FromSeq: 3, ToSeq: 9}
			add("exportAuditEvents", in, readAll("exportAuditEvents", func() (*adminapi.StreamBody, error) { return c.ExportAuditEvents(ctx, in) }))
		}
		{
			in := adminapi.ExportPlatformAuditEventsInput{FromSeq: 1}
			add("exportPlatformAuditEvents", in, readAll("exportPlatformAuditEvents", func() (*adminapi.StreamBody, error) { return c.ExportPlatformAuditEvents(ctx, in) }))
		}
		{
			in := adminapi.ExportVaultValuesInput{Tenant: tid, Body: adminapi.VaultValuesRequest{Scopes: []string{"c"}}}
			add("exportVaultValues", in, readAll("exportVaultValues", func() (*adminapi.StreamBody, error) { return c.ExportVaultValues(ctx, in) }))
		}
		{
			in := adminapi.RequestTenantDeletionInput{Tenant: tid, Body: adminapi.TenantDeletionRequest{Reason: "why", ConfirmName: "acme"}}
			add("requestTenantDeletion", in, func() error { _, err := c.RequestTenantDeletion(ctx, in); return err })
		}
		{
			in := adminapi.GetTenantDeletionInput{Tenant: tid}
			add("getTenantDeletion", in, func() error { _, err := c.GetTenantDeletion(ctx, in); return err })
		}
		{
			in := adminapi.CancelTenantDeletionInput{Tenant: tid, Body: adminapi.RequiredReason{Reason: "why"}}
			add("cancelTenantDeletion", in, func() error { _, err := c.CancelTenantDeletion(ctx, in); return err })
		}
		{
			in := adminapi.ListTenantDeletionsInput{Limit: 2, State: adminapi.TenantDeletionStateCompleted}
			add("listTenantDeletions", in, func() error { _, err := c.ListTenantDeletions(ctx, in); return err })
		}
		{
			in := adminapi.GetDeletedTenantAuditHeadInput{Tenant: tid}
			add("getDeletedTenantAuditHead", in, func() error { _, err := c.GetDeletedTenantAuditHead(ctx, in); return err })
		}
		{
			in := adminapi.ExportDeletedTenantAuditEventsInput{Tenant: tid, FromSeq: 2, ToSeq: 8}
			add("exportDeletedTenantAuditEvents", in, readAll("exportDeletedTenantAuditEvents", func() (*adminapi.StreamBody, error) { return c.ExportDeletedTenantAuditEvents(ctx, in) }))
		}
		{
			in := adminapi.ListKEKVersionsInput{}
			add("listKEKVersions", in, func() error { _, err := c.ListKEKVersions(ctx, in); return err })
		}
		{
			in := adminapi.ListEventDestinationsInput{Tenant: tid, Limit: 2, Cursor: "abc"}
			add("listEventDestinations", in, func() error { _, err := c.ListEventDestinations(ctx, in); return err })
		}
		{
			in := adminapi.CreateEventDestinationInput{Tenant: tid, IdempotencyKey: "idem-1", Body: adminapi.EventDestinationCreate{Name: "billing", URL: "https://hooks.example.test/in", Enabled: true,
				EventTypes: []adminapi.EventType{adminapi.EventTypeIoPandokosUsageRecordedV1}}}
			add("createEventDestination", in, func() error { _, err := c.CreateEventDestination(ctx, in); return err })
		}
		{
			in := adminapi.GetEventDestinationInput{Tenant: tid, Destination: did}
			add("getEventDestination", in, func() error { _, err := c.GetEventDestination(ctx, in); return err })
		}
		{
			in := adminapi.UpdateEventDestinationInput{Tenant: tid, Destination: did, Body: adminapi.EventDestinationUpdate{Enabled: adminapi.Optional[bool]{Set: true, Value: false}}}
			add("updateEventDestination", in, func() error { _, err := c.UpdateEventDestination(ctx, in); return err })
		}
		{
			in := adminapi.DeleteEventDestinationInput{Tenant: tid, Destination: did}
			add("deleteEventDestination", in, func() error { _, err := c.DeleteEventDestination(ctx, in); return err })
		}
		{
			in := adminapi.ListEventDeadLettersInput{Tenant: tid, Destination: did, Limit: 2, Cursor: "abc"}
			add("listEventDeadLetters", in, func() error { _, err := c.ListEventDeadLetters(ctx, in); return err })
		}
		{
			in := adminapi.ReplayEventDeadLettersInput{Tenant: tid, Destination: did, Body: adminapi.EventDeadLetterReplay{Seqs: []int{3, 5}}}
			add("replayEventDeadLetters", in, func() error { _, err := c.ReplayEventDeadLetters(ctx, in); return err })
		}
		{
			in := adminapi.RewindEventDestinationInput{Tenant: tid, Destination: did, Body: adminapi.EventDestinationRewind{After: adminapi.Optional[int]{Set: true, Value: 7}}}
			add("rewindEventDestination", in, func() error { _, err := c.RewindEventDestination(ctx, in); return err })
		}
		{
			in := adminapi.RotateEventDestinationSecretInput{Tenant: tid, Destination: did, IdempotencyKey: "idem-2", Body: adminapi.EventDestinationSecretRotate{PreviousValidForSeconds: adminapi.Optional[int]{Set: true, Value: 3600}}}
			add("rotateEventDestinationSecret", in, func() error { _, err := c.RotateEventDestinationSecret(ctx, in); return err })
		}
		{
			in := adminapi.TestEventDestinationInput{Tenant: tid, Destination: did}
			add("testEventDestination", in, func() error { _, err := c.TestEventDestination(ctx, in); return err })
		}
		{
			in := adminapi.ExportEventsInput{Tenant: tid, After: 4, Limit: 50, Type: []adminapi.EventType{adminapi.EventTypeIoPandokosUsageRecordedV1, adminapi.EventTypeIoPandokosLimitExhaustedV1}}
			add("exportEvents", in, readAll("exportEvents", func() (*adminapi.StreamBody, error) { return c.ExportEvents(ctx, in) }))
		}
		{
			in := adminapi.ExportPlatformEventsInput{After: 4, Limit: 50, Type: []adminapi.PlatformEventType{adminapi.PlatformEventTypeIoPandokosTenantDeletedV1}}
			add("exportPlatformEvents", in, readAll("exportPlatformEvents", func() (*adminapi.StreamBody, error) { return c.ExportPlatformEvents(ctx, in) }))
		}
		{
			in := adminapi.ListOrganizationsInput{Limit: 7, Cursor: "abc", Sort: adminapi.NamedSortMinusCreatedAt, State: adminapi.OrganizationStateActive, Name: "acme"}
			add("listOrganizations", in, func() error { _, err := c.ListOrganizations(ctx, in); return err })
		}
		{
			in := adminapi.CreateOrganizationInput{Body: adminapi.OrganizationCreate{Name: "acme-org", DisplayName: "Acme", MaxTenants: 3}}
			add("createOrganization", in, func() error { _, err := c.CreateOrganization(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationInput{Organization: "acme-org"}
			add("getOrganization", in, func() error { _, err := c.GetOrganization(ctx, in); return err })
		}
		{
			in := adminapi.UpdateOrganizationInput{Organization: "acme-org", Body: adminapi.OrganizationUpdate{MaxTenants: adminapi.Some(5)}}
			add("updateOrganization", in, func() error { _, err := c.UpdateOrganization(ctx, in); return err })
		}
		{
			in := adminapi.RequestOrganizationDeletionInput{Organization: "acme-org", Body: adminapi.OrganizationDeletionRequest{Reason: "why", ConfirmName: "acme-org"}}
			add("requestOrganizationDeletion", in, func() error { _, err := c.RequestOrganizationDeletion(ctx, in); return err })
		}
		{
			in := adminapi.ListOrganizationKeyVersionsInput{Organization: "acme-org"}
			add("listOrganizationKeyVersions", in, func() error { _, err := c.ListOrganizationKeyVersions(ctx, in); return err })
		}
		{
			in := adminapi.RotateOrganizationKeyInput{Organization: "acme-org"}
			add("rotateOrganizationKey", in, func() error { _, err := c.RotateOrganizationKey(ctx, in); return err })
		}
		{
			in := adminapi.ReactivateOrganizationInput{Organization: "acme-org", Body: adminapi.RequiredReason{Reason: "why"}}
			add("reactivateOrganization", in, func() error { _, err := c.ReactivateOrganization(ctx, in); return err })
		}
		{
			in := adminapi.SuspendOrganizationInput{Organization: "acme-org", Body: adminapi.RequiredReason{Reason: "why"}}
			add("suspendOrganization", in, func() error { _, err := c.SuspendOrganization(ctx, in); return err })
		}
		{
			in := adminapi.GetOwnOrganizationInput{}
			add("getOwnOrganization", in, func() error { _, err := c.GetOwnOrganization(ctx, in); return err })
		}
		{
			in := adminapi.ListOrganizationTenantsInput{Organization: "acme-org", Limit: 4, Cursor: "abc"}
			add("listOrganizationTenants", in, func() error { _, err := c.ListOrganizationTenants(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationTenantInput{Organization: "acme-org", Tenant: tid}
			add("getOrganizationTenant", in, func() error { _, err := c.GetOrganizationTenant(ctx, in); return err })
		}
		{
			in := adminapi.SuspendOrganizationTenantInput{Organization: "acme-org", Tenant: tid, Body: adminapi.RequiredReason{Reason: "why"}}
			add("suspendOrganizationTenant", in, func() error { _, err := c.SuspendOrganizationTenant(ctx, in); return err })
		}
		{
			in := adminapi.ReactivateOrganizationTenantInput{Organization: "acme-org", Tenant: tid, Body: adminapi.RequiredReason{Reason: "why"}}
			add("reactivateOrganizationTenant", in, func() error { _, err := c.ReactivateOrganizationTenant(ctx, in); return err })
		}
		{
			in := adminapi.RequestOrganizationTenantDeletionInput{Organization: "acme-org", Tenant: tid, Body: adminapi.TenantDeletionRequest{Reason: "why", ConfirmName: "acme"}}
			add("requestOrganizationTenantDeletion", in, func() error { _, err := c.RequestOrganizationTenantDeletion(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationTenantDeletionInput{Organization: "acme-org", Tenant: tid}
			add("getOrganizationTenantDeletion", in, func() error { _, err := c.GetOrganizationTenantDeletion(ctx, in); return err })
		}
		{
			in := adminapi.CancelOrganizationTenantDeletionInput{Organization: "acme-org", Tenant: tid}
			add("cancelOrganizationTenantDeletion", in, func() error { _, err := c.CancelOrganizationTenantDeletion(ctx, in); return err })
		}
		{
			in := adminapi.ListOrganizationKeysInput{Organization: "acme-org", Limit: 4, Cursor: "abc", Sort: adminapi.SortMinusCreatedAt, State: adminapi.KeyStateActive}
			add("listOrganizationKeys", in, func() error { _, err := c.ListOrganizationKeys(ctx, in); return err })
		}
		{
			in := adminapi.CreateOrganizationKeyInput{Organization: "acme-org", IdempotencyKey: "idem-3", Body: adminapi.OrganizationAPIKeyCreate{Description: "ci", ServiceAccount: "ci-bot"}}
			add("createOrganizationKey", in, func() error { _, err := c.CreateOrganizationKey(ctx, in); return err })
		}
		{
			in := adminapi.RevokeOrganizationKeyInput{Organization: "acme-org", Key: "oaaaaaaaaaaaaaaaa", Body: adminapi.Reason{Reason: "lost"}}
			add("revokeOrganizationKey", in, func() error { _, err := c.RevokeOrganizationKey(ctx, in); return err })
		}
		{
			in := adminapi.ListOrganizationAuditEventsInput{Organization: "acme-org", Limit: 4, Cursor: "abc", Action: "tenant."}
			add("listOrganizationAuditEvents", in, func() error { _, err := c.ListOrganizationAuditEvents(ctx, in); return err })
		}
		{
			in := adminapi.ListOrganizationModelGrantsInput{Organization: "acme-org", Limit: 2, Cursor: "abc"}
			add("listOrganizationModelGrants", in, func() error { _, err := c.ListOrganizationModelGrants(ctx, in); return err })
		}
		{
			in := adminapi.GrantOrganizationModelInput{Organization: "acme-org", Model: mid, Tenant: tid}
			add("grantOrganizationModel", in, func() error { _, err := c.GrantOrganizationModel(ctx, in); return err })
		}
		{
			in := adminapi.RevokeOrganizationModelInput{Organization: "acme-org", Model: mid, Tenant: tid}
			add("revokeOrganizationModel", in, func() error { _, err := c.RevokeOrganizationModel(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationLimitTimeZoneInput{Organization: "acme-org"}
			add("getOrganizationLimitTimeZone", in, func() error { _, err := c.GetOrganizationLimitTimeZone(ctx, in); return err })
		}
		{
			in := adminapi.SetOrganizationLimitTimeZoneInput{Organization: "acme-org", Body: adminapi.OrganizationLimitTimeZone{TimeZone: "Europe/Rome"}}
			add("setOrganizationLimitTimeZone", in, func() error { _, err := c.SetOrganizationLimitTimeZone(ctx, in); return err })
		}
		{
			in := adminapi.ListOrganizationPlatformLimitsInput{Organization: "acme-org", Limit: 2, Cursor: "abc"}
			add("listOrganizationPlatformLimits", in, func() error { _, err := c.ListOrganizationPlatformLimits(ctx, in); return err })
		}
		{
			in := adminapi.ListOrganizationLimitsInput{Organization: "acme-org", Limit: 2, Cursor: "abc", Sort: adminapi.SortMinusCreatedAt, AppliesTo: "default", Metric: adminapi.LimitMetricTokensPerDay}
			add("listOrganizationLimits", in, func() error { _, err := c.ListOrganizationLimits(ctx, in); return err })
		}
		{
			in := adminapi.CreateOrganizationLimitInput{Organization: "acme-org", Body: adminapi.OrganizationLimitCreate{Tenant: "acme", Metric: adminapi.LimitMetricRequestsPerMonth, Limit: 100, Enforce: true}}
			add("createOrganizationLimit", in, func() error { _, err := c.CreateOrganizationLimit(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationLimitInput{Organization: "acme-org", Rule: cid}
			add("getOrganizationLimit", in, func() error { _, err := c.GetOrganizationLimit(ctx, in); return err })
		}
		{
			in := adminapi.UpdateOrganizationLimitInput{Organization: "acme-org", Rule: cid, Body: adminapi.LimitRuleUpdate{Limit: adminapi.Some(7)}}
			add("updateOrganizationLimit", in, func() error { _, err := c.UpdateOrganizationLimit(ctx, in); return err })
		}
		{
			in := adminapi.DeleteOrganizationLimitInput{Organization: "acme-org", Rule: cid}
			add("deleteOrganizationLimit", in, func() error { _, err := c.DeleteOrganizationLimit(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationUsageReportInput{Organization: "acme-org", From: "2026-11-01T00:00:00Z", To: "2026-11-08T00:00:00Z", Period: adminapi.UsageTotalPeriodDay}
			add("getOrganizationUsageReport", in, func() error { _, err := c.GetOrganizationUsageReport(ctx, in); return err })
		}
		{
			in := adminapi.ExportOrganizationUsageInput{Organization: "acme-org", From: "2026-11-01T00:00:00Z", To: "2026-11-08T00:00:00Z", Period: adminapi.UsageTotalPeriodTotal, Format: adminapi.ExportFormatNdjson}
			add("exportOrganizationUsage", in, readAll("exportOrganizationUsage", func() (*adminapi.StreamBody, error) { return c.ExportOrganizationUsage(ctx, in) }))
		}
		{
			in := adminapi.GetPlatformUsageReportInput{From: "2026-11-01T00:00:00Z", To: "2026-11-08T00:00:00Z", Period: adminapi.UsageTotalPeriodMonth, Organization: "acme-org"}
			add("getPlatformUsageReport", in, func() error { _, err := c.GetPlatformUsageReport(ctx, in); return err })
		}
		{
			in := adminapi.ExportPlatformUsageInput{From: "2026-11-01T00:00:00Z", To: "2026-11-08T00:00:00Z", Period: adminapi.UsageTotalPeriodHour, Organization: "acme-org", Format: adminapi.ExportFormatNdjson}
			add("exportPlatformUsage", in, readAll("exportPlatformUsage", func() (*adminapi.StreamBody, error) { return c.ExportPlatformUsage(ctx, in) }))
		}
		{
			in := adminapi.GetOrganizationEventWebhookInput{Organization: "acme-org"}
			add("getOrganizationEventWebhook", in, func() error { _, err := c.GetOrganizationEventWebhook(ctx, in); return err })
		}
		{
			in := adminapi.PutOrganizationEventWebhookInput{Organization: "acme-org", Body: adminapi.OrganizationEventWebhookPut{URL: "https://hooks.example.test/in"}}
			add("putOrganizationEventWebhook", in, func() error { _, err := c.PutOrganizationEventWebhook(ctx, in); return err })
		}
		{
			in := adminapi.DeleteOrganizationEventWebhookInput{Organization: "acme-org"}
			add("deleteOrganizationEventWebhook", in, func() error { _, err := c.DeleteOrganizationEventWebhook(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationSigninProviderInput{Organization: "acme-org"}
			add("getOrganizationSigninProvider", in, func() error { _, err := c.GetOrganizationSigninProvider(ctx, in); return err })
		}
		{
			in := adminapi.PutOrganizationSigninProviderInput{Organization: "acme-org", Body: adminapi.OrganizationSigninProviderPut{Issuer: "https://idp.example.test", ClientID: "pandokos"}}
			add("putOrganizationSigninProvider", in, func() error { _, err := c.PutOrganizationSigninProvider(ctx, in); return err })
		}
		{
			in := adminapi.DeleteOrganizationSigninProviderInput{Organization: "acme-org"}
			add("deleteOrganizationSigninProvider", in, func() error { _, err := c.DeleteOrganizationSigninProvider(ctx, in); return err })
		}
		{
			in := adminapi.RotateOrganizationEventWebhookSecretInput{Organization: "acme-org", IdempotencyKey: "k-1", Body: adminapi.OrganizationEventWebhookRotate{PreviousValidForSeconds: adminapi.Some(60)}}
			add("rotateOrganizationEventWebhookSecret", in, func() error { _, err := c.RotateOrganizationEventWebhookSecret(ctx, in); return err })
		}
		{
			in := adminapi.ExportOrganizationEventsInput{Organization: "acme-org", After: 3, Limit: 10}
			add("exportOrganizationEvents", in, readAll("exportOrganizationEvents", func() (*adminapi.StreamBody, error) { return c.ExportOrganizationEvents(ctx, in) }))
		}
		{
			in := adminapi.GetOrganizationAuditHeadInput{Organization: "acme-org"}
			add("getOrganizationAuditHead", in, func() error { _, err := c.GetOrganizationAuditHead(ctx, in); return err })
		}
		{
			in := adminapi.ExportOrganizationAuditInput{Organization: "acme-org", FromSeq: 3, ToSeq: 9}
			add("exportOrganizationAudit", in, readAll("exportOrganizationAudit", func() (*adminapi.StreamBody, error) { return c.ExportOrganizationAudit(ctx, in) }))
		}
		{
			in := adminapi.ListPlatformServiceAccountsInput{Limit: 3, Cursor: "abc", Sort: adminapi.NamedSortName, State: adminapi.ServiceAccountStateActive, Name: "bot"}
			add("listPlatformServiceAccounts", in, func() error { _, err := c.ListPlatformServiceAccounts(ctx, in); return err })
		}
		{
			in := adminapi.CreatePlatformServiceAccountInput{Body: adminapi.PlatformServiceAccountCreate{Name: "bot", Description: "d", Roles: []string{"platform-auditor"}}}
			add("createPlatformServiceAccount", in, func() error { _, err := c.CreatePlatformServiceAccount(ctx, in); return err })
		}
		{
			in := adminapi.GetPlatformServiceAccountInput{ServiceAccount: "bot"}
			add("getPlatformServiceAccount", in, func() error { _, err := c.GetPlatformServiceAccount(ctx, in); return err })
		}
		{
			in := adminapi.UpdatePlatformServiceAccountInput{ServiceAccount: "bot", Body: adminapi.PlatformServiceAccountUpdate{Description: adminapi.Some("d2"), Roles: adminapi.Some([]string{"platform-admin"})}}
			add("updatePlatformServiceAccount", in, func() error { _, err := c.UpdatePlatformServiceAccount(ctx, in); return err })
		}
		{
			in := adminapi.DisablePlatformServiceAccountInput{ServiceAccount: "bot", Body: adminapi.Reason{Reason: "why"}}
			add("disablePlatformServiceAccount", in, func() error { _, err := c.DisablePlatformServiceAccount(ctx, in); return err })
		}
		{
			in := adminapi.EnablePlatformServiceAccountInput{ServiceAccount: "bot", Body: adminapi.Reason{Reason: "why"}}
			add("enablePlatformServiceAccount", in, func() error { _, err := c.EnablePlatformServiceAccount(ctx, in); return err })
		}
		{
			in := adminapi.ListPlatformSubjectMappingsInput{Limit: 2, Sort: adminapi.SortCreatedAt, Issuer: "idp", ServiceAccount: "bot", Subject: "workload"}
			add("listPlatformSubjectMappings", in, func() error { _, err := c.ListPlatformSubjectMappings(ctx, in); return err })
		}
		{
			in := adminapi.CreatePlatformSubjectMappingInput{Body: adminapi.PlatformSubjectMappingCreate{Issuer: "idp", Subject: "workload", ServiceAccount: "bot", Description: "d"}}
			add("createPlatformSubjectMapping", in, func() error { _, err := c.CreatePlatformSubjectMapping(ctx, in); return err })
		}
		{
			in := adminapi.GetPlatformSubjectMappingInput{Mapping: sid}
			add("getPlatformSubjectMapping", in, func() error { _, err := c.GetPlatformSubjectMapping(ctx, in); return err })
		}
		{
			in := adminapi.DeletePlatformSubjectMappingInput{Mapping: sid}
			add("deletePlatformSubjectMapping", in, func() error { _, err := c.DeletePlatformSubjectMapping(ctx, in); return err })
		}
		{
			in := adminapi.ConvertPlatformIssuerInput{Issuer: sid, Body: adminapi.Reason{Reason: "why"}}
			add("convertPlatformIssuer", in, func() error { _, err := c.ConvertPlatformIssuer(ctx, in); return err })
		}
		{
			in := adminapi.ListLegacyIdentitiesInput{}
			add("listLegacyIdentities", in, func() error { _, err := c.ListLegacyIdentities(ctx, in); return err })
		}
		{
			in := adminapi.CreateOrganizationAdministratorInput{Organization: "acme-org", Body: adminapi.OrganizationAdministrator{Kind: adminapi.OrganizationAdministratorKindUser, Username: "boss", DisplayName: "The Boss", Email: "boss@example.test"}}
			add("createOrganizationAdministrator", in, func() error { _, err := c.CreateOrganizationAdministrator(ctx, in); return err })
		}
		{
			in := adminapi.ListOrganizationServiceAccountsInput{Organization: "acme-org", Limit: 3, Cursor: "abc", Sort: adminapi.NamedSortName, State: adminapi.ServiceAccountStateDisabled, Name: "bot"}
			add("listOrganizationServiceAccounts", in, func() error { _, err := c.ListOrganizationServiceAccounts(ctx, in); return err })
		}
		{
			in := adminapi.CreateOrganizationServiceAccountInput{Organization: "acme-org", Body: adminapi.OrganizationServiceAccountCreate{Name: "bot", Description: "d", Roles: []string{"organization-auditor"}}}
			add("createOrganizationServiceAccount", in, func() error { _, err := c.CreateOrganizationServiceAccount(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationServiceAccountInput{Organization: "acme-org", ServiceAccount: "bot"}
			add("getOrganizationServiceAccount", in, func() error { _, err := c.GetOrganizationServiceAccount(ctx, in); return err })
		}
		{
			in := adminapi.UpdateOrganizationServiceAccountInput{Organization: "acme-org", ServiceAccount: "bot", Body: adminapi.OrganizationServiceAccountUpdate{Description: adminapi.Some("d2"), Roles: adminapi.Some([]string{"organization-admin"})}}
			add("updateOrganizationServiceAccount", in, func() error { _, err := c.UpdateOrganizationServiceAccount(ctx, in); return err })
		}
		{
			in := adminapi.DisableOrganizationServiceAccountInput{Organization: "acme-org", ServiceAccount: "bot", Body: adminapi.Reason{Reason: "why"}}
			add("disableOrganizationServiceAccount", in, func() error { _, err := c.DisableOrganizationServiceAccount(ctx, in); return err })
		}
		{
			in := adminapi.EnableOrganizationServiceAccountInput{Organization: "acme-org", ServiceAccount: "bot", Body: adminapi.Reason{Reason: "why"}}
			add("enableOrganizationServiceAccount", in, func() error { _, err := c.EnableOrganizationServiceAccount(ctx, in); return err })
		}
		{
			in := adminapi.ListOrganizationIssuersInput{Organization: "acme-org", Limit: 3, Sort: adminapi.NamedSortName, Name: "idp", Enabled: adminapi.EnabledFilterFalse}
			add("listOrganizationIssuers", in, func() error { _, err := c.ListOrganizationIssuers(ctx, in); return err })
		}
		{
			in := adminapi.CreateOrganizationIssuerInput{Organization: "acme-org", Body: adminapi.OrganizationIssuerCreate{Name: "idp", Issuer: "https://idp.example.com", Audience: "pandokos-acme", JwksUri: "https://idp.example.com/keys", Algorithms: []string{"ES256", "EdDSA"}, SubjectClaim: "azp", RequiredClaims: map[string]string{"tier": "gold"}, Enabled: true, Description: "d"}}
			add("createOrganizationIssuer", in, func() error { _, err := c.CreateOrganizationIssuer(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationIssuerInput{Organization: "acme-org", Issuer: "idp"}
			add("getOrganizationIssuer", in, func() error { _, err := c.GetOrganizationIssuer(ctx, in); return err })
		}
		{
			in := adminapi.UpdateOrganizationIssuerInput{Organization: "acme-org", Issuer: "idp", Body: adminapi.OrganizationIssuerUpdate{Audience: adminapi.Some("other"), Algorithms: adminapi.Some([]string{"RS256"}), RequiredClaims: adminapi.Some(map[string]string{}), Enabled: adminapi.Some(false), Description: adminapi.Some("")}}
			add("updateOrganizationIssuer", in, func() error { _, err := c.UpdateOrganizationIssuer(ctx, in); return err })
		}
		{
			in := adminapi.DeleteOrganizationIssuerInput{Organization: "acme-org", Issuer: "idp"}
			add("deleteOrganizationIssuer", in, func() error { _, err := c.DeleteOrganizationIssuer(ctx, in); return err })
		}
		{
			in := adminapi.ListOrganizationSubjectMappingsInput{Organization: "acme-org", Limit: 2, Sort: adminapi.SortCreatedAt, Issuer: "idp", ServiceAccount: "bot", Subject: "workload"}
			add("listOrganizationSubjectMappings", in, func() error { _, err := c.ListOrganizationSubjectMappings(ctx, in); return err })
		}
		{
			in := adminapi.CreateOrganizationSubjectMappingInput{Organization: "acme-org", Body: adminapi.OrganizationSubjectMappingCreate{Issuer: "idp", Subject: "workload", ServiceAccount: "bot", Description: "d"}}
			add("createOrganizationSubjectMapping", in, func() error { _, err := c.CreateOrganizationSubjectMapping(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationSubjectMappingInput{Organization: "acme-org", Mapping: sid}
			add("getOrganizationSubjectMapping", in, func() error { _, err := c.GetOrganizationSubjectMapping(ctx, in); return err })
		}
		{
			in := adminapi.DeleteOrganizationSubjectMappingInput{Organization: "acme-org", Mapping: sid}
			add("deleteOrganizationSubjectMapping", in, func() error { _, err := c.DeleteOrganizationSubjectMapping(ctx, in); return err })
		}
		{
			in := adminapi.ListOrganizationUsersInput{Organization: "acme-org", Limit: 3, Cursor: "abc", Sort: adminapi.UserSortUsername, State: adminapi.UserStateActive, Username: "alice"}
			add("listOrganizationUsers", in, func() error { _, err := c.ListOrganizationUsers(ctx, in); return err })
		}
		{
			in := adminapi.CreateOrganizationUserInput{Organization: "acme-org", Body: adminapi.OrganizationUserCreate{Username: "alice", DisplayName: "Alice", Email: "alice@example.test", Roles: []string{"organization-auditor"}}}
			add("createOrganizationUser", in, func() error { _, err := c.CreateOrganizationUser(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationUserInput{Organization: "acme-org", User: "alice"}
			add("getOrganizationUser", in, func() error { _, err := c.GetOrganizationUser(ctx, in); return err })
		}
		{
			in := adminapi.UpdateOrganizationUserInput{Organization: "acme-org", User: "alice", Body: adminapi.OrganizationUserUpdate{DisplayName: adminapi.Some("Alice B"), Roles: adminapi.Some([]string{"organization-admin"})}}
			add("updateOrganizationUser", in, func() error { _, err := c.UpdateOrganizationUser(ctx, in); return err })
		}
		{
			in := adminapi.DisableOrganizationUserInput{Organization: "acme-org", User: "alice", Body: adminapi.Reason{Reason: "why"}}
			add("disableOrganizationUser", in, func() error { _, err := c.DisableOrganizationUser(ctx, in); return err })
		}
		{
			in := adminapi.EnableOrganizationUserInput{Organization: "acme-org", User: "alice", Body: adminapi.Reason{Reason: "why"}}
			add("enableOrganizationUser", in, func() error { _, err := c.EnableOrganizationUser(ctx, in); return err })
		}
		{
			in := adminapi.UnlockOrganizationUserInput{Organization: "acme-org", User: "alice", Body: adminapi.Reason{Reason: "why"}}
			add("unlockOrganizationUser", in, func() error { _, err := c.UnlockOrganizationUser(ctx, in); return err })
		}
		{
			in := adminapi.ResetOrganizationUserPasswordInput{Organization: "acme-org", User: "alice", Body: adminapi.Reason{Reason: "why"}}
			add("resetOrganizationUserPassword", in, func() error { _, err := c.ResetOrganizationUserPassword(ctx, in); return err })
		}
		{
			in := adminapi.RevokeOrganizationUserSessionsInput{Organization: "acme-org", User: "alice", Body: adminapi.Reason{Reason: "why"}}
			add("revokeOrganizationUserSessions", in, func() error { _, err := c.RevokeOrganizationUserSessions(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationUserMembershipInput{Organization: "acme-org", User: "alice", Tenant: tid}
			add("getOrganizationUserMembership", in, func() error { _, err := c.GetOrganizationUserMembership(ctx, in); return err })
		}
		{
			in := adminapi.PutOrganizationUserMembershipInput{Organization: "acme-org", User: "alice", Tenant: tid, Body: adminapi.OrganizationUserMembershipPut{Roles: []string{"inference"}}}
			add("putOrganizationUserMembership", in, func() error { _, err := c.PutOrganizationUserMembership(ctx, in); return err })
		}
		{
			in := adminapi.DeleteOrganizationUserMembershipInput{Organization: "acme-org", User: "alice", Tenant: tid}
			add("deleteOrganizationUserMembership", in, func() error { _, err := c.DeleteOrganizationUserMembership(ctx, in); return err })
		}
		{
			in := adminapi.ListOrganizationSupportActionsInput{Organization: "acme-org", Tenant: tid, Limit: 2, Sort: adminapi.SupportActionSortOpenedAt, State: adminapi.SupportActionFilterOpen}
			add("listOrganizationSupportActions", in, func() error { _, err := c.ListOrganizationSupportActions(ctx, in); return err })
		}
		{
			in := adminapi.OpenOrganizationSupportActionInput{Organization: "acme-org", Tenant: tid, Body: adminapi.SupportActionOpen{Reason: "why", Permissions: []string{"member:read"}, DurationSeconds: 3600}}
			add("openOrganizationSupportAction", in, func() error { _, err := c.OpenOrganizationSupportAction(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationSupportActionInput{Organization: "acme-org", Tenant: tid, Action: sid}
			add("getOrganizationSupportAction", in, func() error { _, err := c.GetOrganizationSupportAction(ctx, in); return err })
		}
		{
			in := adminapi.CloseOrganizationSupportActionInput{Organization: "acme-org", Tenant: tid, Action: sid, Body: adminapi.Reason{Reason: "why"}}
			add("closeOrganizationSupportAction", in, func() error { _, err := c.CloseOrganizationSupportAction(ctx, in); return err })
		}
		{
			in := adminapi.ListOrganizationTenantCredentialsInput{Organization: "acme-org", Tenant: tid, Limit: 2, Sort: adminapi.SortCreatedAt, State: adminapi.CredentialStateActive, Provider: "openai"}
			add("listOrganizationTenantCredentials", in, func() error { _, err := c.ListOrganizationTenantCredentials(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationTenantCredentialInput{Organization: "acme-org", Tenant: tid, Credential: sid}
			add("getOrganizationTenantCredential", in, func() error { _, err := c.GetOrganizationTenantCredential(ctx, in); return err })
		}
		{
			in := adminapi.DisableOrganizationTenantCredentialInput{Organization: "acme-org", Tenant: tid, Credential: sid, Body: adminapi.RequiredReason{Reason: "why"}}
			add("disableOrganizationTenantCredential", in, func() error { _, err := c.DisableOrganizationTenantCredential(ctx, in); return err })
		}
		{
			in := adminapi.RevokeOrganizationTenantCredentialInput{Organization: "acme-org", Tenant: tid, Credential: sid, Body: adminapi.RequiredReason{Reason: "why"}}
			add("revokeOrganizationTenantCredential", in, func() error { _, err := c.RevokeOrganizationTenantCredential(ctx, in); return err })
		}
		{
			in := adminapi.ListConnectionsInput{Tenant: tid, Limit: 10, Sort: adminapi.NamedSortName, Status: adminapi.ConnectionStatusReady}
			add("listConnections", in, func() error { _, err := c.ListConnections(ctx, in); return err })
		}
		{
			in := adminapi.CreateConnectionInput{Tenant: tid, IdempotencyKey: "k-1", Body: adminapi.ConnectionCreate{Name: "crm", BaseURL: "https://api.example.test", Enabled: true,
				Scheme: adminapi.ConnectionScheme{Type: adminapi.ConnectionSchemeTypeBearer}, Access: &adminapi.ConnectionAccess{All: true, ServiceAccounts: []string{}}}}
			add("createConnection", in, func() error { _, err := c.CreateConnection(ctx, in); return err })
		}
		{
			in := adminapi.GetConnectionInput{Tenant: tid, Connection: "crm"}
			add("getConnection", in, func() error { _, err := c.GetConnection(ctx, in); return err })
		}
		{
			in := adminapi.UpdateConnectionInput{Tenant: tid, Connection: "crm", Body: adminapi.ConnectionUpdate{Enabled: adminapi.Some(false),
				Scheme: adminapi.Some(adminapi.ConnectionScheme{Type: adminapi.ConnectionSchemeTypeBasic, Username: "alice"})}}
			add("updateConnection", in, func() error { _, err := c.UpdateConnection(ctx, in); return err })
		}
		{
			in := adminapi.DeleteConnectionInput{Tenant: tid, Connection: "crm"}
			add("deleteConnection", in, func() error { _, err := c.DeleteConnection(ctx, in); return err })
		}
		{
			in := adminapi.WriteConnectionCredentialInput{Tenant: tid, Connection: "crm", Body: adminapi.ConnectionSecret{Secret: "value-of-the-client-test"}}
			add("writeConnectionCredential", in, func() error { _, err := c.WriteConnectionCredential(ctx, in); return err })
		}
		{
			in := adminapi.RevokeConnectionCredentialInput{Tenant: tid, Connection: "crm"}
			add("revokeConnectionCredential", in, func() error { _, err := c.RevokeConnectionCredential(ctx, in); return err })
		}
		{
			in := adminapi.ListOrganizationOAuthApplicationsInput{Organization: "acme-org"}
			add("listOrganizationOAuthApplications", in, func() error { _, err := c.ListOrganizationOAuthApplications(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationOAuthApplicationInput{Organization: "acme-org", Name: "crm-app"}
			add("getOrganizationOAuthApplication", in, func() error { _, err := c.GetOrganizationOAuthApplication(ctx, in); return err })
		}
		{
			in := adminapi.PutOrganizationOAuthApplicationInput{Organization: "acme-org", Name: "crm-app", Body: adminapi.OrganizationOAuthApplicationPut{BaseURL: "https://api.example.test", AuthorizationURL: "https://auth.example.test/authorize", TokenURL: "https://auth.example.test/token", ClientID: "c", Scopes: []string{"read"}, Enabled: true}}
			add("putOrganizationOAuthApplication", in, func() error { _, err := c.PutOrganizationOAuthApplication(ctx, in); return err })
		}
		{
			in := adminapi.DeleteOrganizationOAuthApplicationInput{Organization: "acme-org", Name: "crm-app"}
			add("deleteOrganizationOAuthApplication", in, func() error { _, err := c.DeleteOrganizationOAuthApplication(ctx, in); return err })
		}
		{
			in := adminapi.ListTenantOAuthApplicationsInput{Tenant: tid}
			add("listTenantOAuthApplications", in, func() error { _, err := c.ListTenantOAuthApplications(ctx, in); return err })
		}
		{
			in := adminapi.StartConnectionConsentInput{Tenant: tid, Connection: "crm", Body: adminapi.ConnectionConsentStart{ReturnURL: "https://app.example.test/done"}}
			add("startConnectionConsent", in, func() error { _, err := c.StartConnectionConsent(ctx, in); return err })
		}
		{
			in := adminapi.RevokeConnectionConsentInput{Tenant: tid, Connection: "crm"}
			add("revokeConnectionConsent", in, func() error { _, err := c.RevokeConnectionConsent(ctx, in); return err })
		}
		{
			in := adminapi.ListConnectionCallsInput{Tenant: tid, Limit: 5, From: "2026-01-01T00:00:00Z", To: "2026-02-01T00:00:00Z", Connection: "crm", ServiceAccount: sid, RequestID: strings.Repeat("a", 32)}
			add("listConnectionCalls", in, func() error { _, err := c.ListConnectionCalls(ctx, in); return err })
		}
		{
			in := adminapi.ListTenantConnectionsInput{Tenant: tid, Limit: 4, Sort: adminapi.NamedSortName}
			add("listTenantConnections", in, func() error { _, err := c.ListTenantConnections(ctx, in); return err })
		}
		{
			in := adminapi.GetTenantConnectionInput{Tenant: tid, Connection: "crm"}
			add("getTenantConnection", in, func() error { _, err := c.GetTenantConnection(ctx, in); return err })
		}
		{
			in := adminapi.DisableTenantConnectionInput{Tenant: tid, Connection: "crm", Body: adminapi.RequiredReason{Reason: "why"}}
			add("disableTenantConnection", in, func() error { _, err := c.DisableTenantConnection(ctx, in); return err })
		}
		{
			in := adminapi.RevokeTenantConnectionInput{Tenant: tid, Connection: "crm", Body: adminapi.RequiredReason{Reason: "why"}}
			add("revokeTenantConnection", in, func() error { _, err := c.RevokeTenantConnection(ctx, in); return err })
		}
		{
			in := adminapi.ListOrganizationTenantConnectionsInput{Organization: "acme-org", Tenant: tid, Limit: 4, Sort: adminapi.NamedSortName}
			add("listOrganizationTenantConnections", in, func() error { _, err := c.ListOrganizationTenantConnections(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationTenantConnectionInput{Organization: "acme-org", Tenant: tid, Connection: "crm"}
			add("getOrganizationTenantConnection", in, func() error { _, err := c.GetOrganizationTenantConnection(ctx, in); return err })
		}
		{
			in := adminapi.DisableOrganizationTenantConnectionInput{Organization: "acme-org", Tenant: tid, Connection: "crm", Body: adminapi.RequiredReason{Reason: "why"}}
			add("disableOrganizationTenantConnection", in, func() error { _, err := c.DisableOrganizationTenantConnection(ctx, in); return err })
		}
		{
			in := adminapi.RevokeOrganizationTenantConnectionInput{Organization: "acme-org", Tenant: tid, Connection: "crm", Body: adminapi.RequiredReason{Reason: "why"}}
			add("revokeOrganizationTenantConnection", in, func() error { _, err := c.RevokeOrganizationTenantConnection(ctx, in); return err })
		}
		{
			in := adminapi.ListOrganizationOAuthApplicationConnectionsInput{Organization: "acme-org", Name: "crm-app", Limit: 5}
			add("listOrganizationOAuthApplicationConnections", in, func() error { _, err := c.ListOrganizationOAuthApplicationConnections(ctx, in); return err })
		}
		{
			in := adminapi.ProtectTextsInput{Tenant: tid, Body: adminapi.ProtectRequest{Scope: "c", Texts: []adminapi.ProtectText{{Text: "a text"}}}}
			add("protectTexts", in, func() error { _, err := c.ProtectTexts(ctx, in); return err })
		}
		{
			in := adminapi.RestoreTextsInput{Tenant: tid, Body: adminapi.RestoreRequest{Scope: "c", Texts: []string{"a text"}, Strict: true}}
			add("restoreTexts", in, func() error { _, err := c.RestoreTexts(ctx, in); return err })
		}
		{
			in := adminapi.CheckTextsInput{Tenant: tid, Body: adminapi.CheckRequest{Scope: "c", Texts: []string{"a text"}}}
			add("checkTexts", in, func() error { _, err := c.CheckTexts(ctx, in); return err })
		}
		{
			in := adminapi.RegisterPeopleInput{Tenant: tid, Body: adminapi.RegisterRequest{Scope: "c", People: []adminapi.DeclaredPerson{{ID: "p1"}}}}
			add("registerPeople", in, func() error { _, err := c.RegisterPeople(ctx, in); return err })
		}
		{
			in := adminapi.RemovePeopleInput{Tenant: tid, Body: adminapi.RemoveRequest{Scope: "c", People: []string{"p1"}}}
			add("removePeople", in, func() error { _, err := c.RemovePeople(ctx, in); return err })
		}
		{
			in := adminapi.EraseValuesInput{Tenant: tid, Body: adminapi.EraseRequest{Scope: "c", All: true}}
			add("eraseValues", in, func() error { _, err := c.EraseValues(ctx, in); return err })
		}
		{
			in := adminapi.RetireScopeInput{Tenant: tid, Body: adminapi.RetireRequest{Scope: "c", Into: "d"}}
			add("retireScope", in, func() error { _, err := c.RetireScope(ctx, in); return err })
		}
		{
			in := adminapi.ConfigureScopeInput{Tenant: tid, Body: adminapi.ScopeConfigure{Scope: "c", SimilarWords: adminapi.Some(true)}}
			add("configureScope", in, func() error { _, err := c.ConfigureScope(ctx, in); return err })
		}
		{
			in := adminapi.DescribeScopeInput{Tenant: tid, Body: adminapi.ScopeRef{Scope: "c"}}
			add("describeScope", in, func() error { _, err := c.DescribeScope(ctx, in); return err })
		}
		{
			in := adminapi.ListScopesInput{Tenant: tid, Limit: 3}
			add("listScopes", in, func() error { _, err := c.ListScopes(ctx, in); return err })
		}
		{
			in := adminapi.GetPseudonymizationSettingsInput{Tenant: tid}
			add("getPseudonymizationSettings", in, func() error { _, err := c.GetPseudonymizationSettings(ctx, in); return err })
		}
		{
			in := adminapi.UpdatePseudonymizationSettingsInput{Tenant: tid, Body: adminapi.PseudonymizationSettingsUpdate{UnusedRetentionDays: adminapi.Null[int]()}}
			add("updatePseudonymizationSettings", in, func() error { _, err := c.UpdatePseudonymizationSettings(ctx, in); return err })
		}
		{
			in := adminapi.ListPoliciesInput{Tenant: tid, Limit: 3}
			add("listPolicies", in, func() error { _, err := c.ListPolicies(ctx, in); return err })
		}
		{
			in := adminapi.GetPolicyInput{Tenant: tid, Policy: "p"}
			add("getPolicy", in, func() error { _, err := c.GetPolicy(ctx, in); return err })
		}
		{
			in := adminapi.GetPolicyContentInput{Tenant: tid, Policy: "p"}
			add("getPolicyContent", in, func() error { _, err := c.GetPolicyContent(ctx, in); return err })
		}
		{
			in := adminapi.PutPolicyInput{Tenant: tid, Policy: "p", Body: adminapi.PseudonymizationPolicyRequest{Default: true}}
			add("putPolicy", in, func() error { _, err := c.PutPolicy(ctx, in); return err })
		}
		{
			in := adminapi.DeletePolicyInput{Tenant: tid, Policy: "p"}
			add("deletePolicy", in, func() error { _, err := c.DeletePolicy(ctx, in); return err })
		}
		{
			in := adminapi.ListPolicyBindingsInput{Tenant: tid, Limit: 3}
			add("listPolicyBindings", in, func() error { _, err := c.ListPolicyBindings(ctx, in); return err })
		}
		{
			in := adminapi.GetAccountPolicyInput{Tenant: tid, ServiceAccount: tid}
			add("getAccountPolicy", in, func() error { _, err := c.GetAccountPolicy(ctx, in); return err })
		}
		{
			in := adminapi.SetAccountPolicyInput{Tenant: tid, ServiceAccount: tid, Body: adminapi.AccountPolicyRequest{Exempt: true}}
			add("setAccountPolicy", in, func() error { _, err := c.SetAccountPolicy(ctx, in); return err })
		}
		{
			in := adminapi.ClearAccountPolicyInput{Tenant: tid, ServiceAccount: tid}
			add("clearAccountPolicy", in, func() error { _, err := c.ClearAccountPolicy(ctx, in); return err })
		}
		{
			in := adminapi.GetOrganizationPseudonymizationExportInput{Organization: "acme-org"}
			add("getOrganizationPseudonymizationExport", in, func() error { _, err := c.GetOrganizationPseudonymizationExport(ctx, in); return err })
		}
		{
			in := adminapi.PutOrganizationPseudonymizationExportInput{Organization: "acme-org", Body: adminapi.PseudonymizationOrganizationExportPut{Endpoint: "https://collector.example.test"}}
			add("putOrganizationPseudonymizationExport", in, func() error { _, err := c.PutOrganizationPseudonymizationExport(ctx, in); return err })
		}
		{
			in := adminapi.DeleteOrganizationPseudonymizationExportInput{Organization: "acme-org"}
			add("deleteOrganizationPseudonymizationExport", in, func() error { _, err := c.DeleteOrganizationPseudonymizationExport(ctx, in); return err })
		}
		if len(adminapi.Operations) != 318 {
			t.Fatalf("%d operations, want 318 (the 203 of sprint 13.1 less the five removed in sprint 13.2, plus the forty-eight of identity by level, less one and plus the twenty-one of sprint 13.3 and the three of sprint 13.4 and the seven of sprint 15.1 and the seven of sprint 15.3 and the ten of sprint 15.4 and the thirteen of pseudonymization and the nine of its policies and the three of the text export)", len(adminapi.Operations))
		}
		for _, op := range adminapi.Operations {
			tc, ok := calls[op.ID]
			if !ok {
				t.Errorf("the test has no call for operation %s", op.ID)
				continue
			}
			r.f.reset()
			if err := tc.do(); err != nil {
				t.Errorf("%s: %v", op.ID, err)
				continue
			}
			if got := r.f.last(op.ID); !reflect.DeepEqual(got, tc.in) {
				t.Errorf("%s: the server received %+v, the client sent %+v", op.ID, got, tc.in)
			}
		}
		for id := range calls {
			found := false
			for _, op := range adminapi.Operations {
				found = found || op.ID == id
			}
			if !found {
				t.Errorf("the test calls %s, which is not an operation", id)
			}
		}
	})

	t.Run("operations carry a permission and a status", func(t *testing.T) {
		for _, op := range adminapi.Operations {
			// Sprint 4.2: a public operation has no permission; a redirect answers 303.
			if (op.Permission == "") != op.Public || (op.Status != 200 && op.Status != 201 && op.Status != 202 && op.Status != 204 && op.Status != 303) || !strings.HasPrefix(op.Path, "/v1/") {
				t.Errorf("%+v", op)
			}
			// 202 for the one operation that asks for work (sprint 6.4: the test request).
			if (op.Status == 202) != (op.ID == "testEventDestination") {
				t.Errorf("%s: status %d", op.ID, op.Status)
			}
			// 201 for the operations that make a resource, and for the one that runs an import.
			if (op.Status == 201) != (op.Method == "POST" && (strings.HasPrefix(op.ID, "create") || op.ID == "runPriceImport" || op.ID == "openSupportAction" || op.ID == "openOrganizationSupportAction")) {
				t.Errorf("%s: status %d", op.ID, op.Status)
			}
		}
	})

	t.Run("bad bodies are 400 with the member named and no value quoted", func(t *testing.T) {
		r := newRig(t, 1<<20)
		const canary = "canary-value-xyz"
		cases := []struct {
			name, body, field string
		}{
			{"unknown member", `{"name":"acme","` + canary + `":1}`, canary},
			{"missing required member", `{}`, "name"},
			{"null required member", `{"name":null}`, "name"},
			{"wrong type", `{"name":5}`, "name"},
			{"rule of the document", `{"name":"` + canary + `!"}`, "name"},
			{"too long", `{"name":"acme","display_name":"` + strings.Repeat("x", 201) + `"}`, "display_name"},
			{"second JSON value", `{"name":"acme"}{"name":"` + canary + `"}`, "body"},
			{"array", `["` + canary + `"]`, "body"},
			{"string", `"` + canary + `"`, "body"},
			{"null", `null`, "body"},
			{"not JSON", `{"name":` + canary, "body"},
		}
		for _, c := range cases {
			status, pb, text := r.raw(t, "POST", "/v1/organizations/acme/tenants", "application/json", c.body)
			if status != 400 || pb.Code != "invalid_request" {
				t.Errorf("%s: status %d, code %q: %s", c.name, status, pb.Code, text)
				continue
			}
			named := false
			for _, e := range pb.Errors {
				named = named || e.Field == c.field
			}
			if !named {
				t.Errorf("%s: the member %q is not named: %s", c.name, c.field, text)
			}
			if c.name != "unknown member" && strings.Contains(text, canary) {
				t.Errorf("%s: the response quotes the value: %s", c.name, text)
			}
		}
		if got := r.f.last("createOrganizationTenant"); got != nil {
			t.Errorf("the server was called with %+v", got)
		}
	})

	t.Run("a required member of a nested object must be present", func(t *testing.T) {
		r := newRig(t, 1<<20)
		for name, c := range map[string]struct{ body, field string }{
			"threshold absent":  {`{"currency":"USD","rates":[{"category":"input","rate":"1"}]}`, "rates[0].threshold"},
			"second rate empty": {`{"currency":"USD","rates":[{"category":"input","threshold":0,"rate":"1"},{"category":"output","threshold":0}]}`, "rates[1].rate"},
			"rate null":         {`{"currency":"USD","rates":[{"category":"input","threshold":0,"rate":null}]}`, "rates[0].rate"},
		} {
			status, pb, text := r.raw(t, "POST", "/v1/models/0192f0f0-0000-7000-8000-000000000001/prices", "application/json", c.body)
			named := false
			for _, e := range pb.Errors {
				named = named || e.Field == c.field
			}
			if status != 400 || !named {
				t.Errorf("%s: status %d, %q not named: %s", name, status, c.field, text)
			}
		}
		if got := r.f.last("createPriceOverride"); got != nil {
			t.Errorf("the server was called with %+v", got)
		}
		status, _, text := r.raw(t, "POST", "/v1/models/0192f0f0-0000-7000-8000-000000000001/prices", "application/json",
			`{"currency":"USD","rates":[{"category":"input","threshold":0,"rate":"1"}]}`)
		if status != 201 {
			t.Errorf("a complete rate: %d %s", status, text)
		}
	})

	t.Run("bad queries are 400", func(t *testing.T) {
		r := newRig(t, 1<<20)
		const canary = "canary-value-xyz"
		for name, q := range map[string]string{
			"unknown parameter":  "?" + canary + "=1",
			"repeated parameter": "?limit=1&limit=2",
			"not an integer":     "?limit=" + canary,
			"limit zero":         "?limit=0",
			"limit too large":    "?limit=201",
			"bad sort":           "?sort=" + canary,
			"bad state":          "?state=" + canary,
			"empty name":         "?name=",
			"bad name":           "?name=" + url.QueryEscape("Not A Name!"),
			"bad query string":   "?%zz",
		} {
			status, pb, text := r.raw(t, "GET", "/v1/tenants"+q, "", "")
			if status != 400 || pb.Code != "invalid_request" || len(pb.Errors) == 0 {
				t.Errorf("%s: status %d: %s", name, status, text)
			}
			if name != "unknown parameter" && strings.Contains(text, canary) {
				t.Errorf("%s: the response quotes the value: %s", name, text)
			}
		}
		if got := r.f.last("listTenants"); got != nil {
			t.Errorf("the server was called with %+v", got)
		}
	})

	t.Run("media type and size", func(t *testing.T) {
		r := newRig(t, 64)
		if status, pb, text := r.raw(t, "POST", "/v1/organizations/acme/tenants", "text/plain", `{"name":"acme"}`); status != 415 || pb.Code != "unsupported_media_type" {
			t.Errorf("text/plain: %d %s", status, text)
		}
		if status, pb, text := r.raw(t, "POST", "/v1/organizations/acme/tenants", "", `{"name":"acme"}`); status != 415 || pb.Code != "unsupported_media_type" {
			t.Errorf("no content type: %d %s", status, text)
		}
		big := `{"name":"acme","display_name":"` + strings.Repeat("x", 100) + `"}`
		if status, pb, text := r.raw(t, "POST", "/v1/organizations/acme/tenants", "application/json", big); status != 413 || pb.Code != "request_too_large" {
			t.Errorf("over the limit: %d %s", status, text)
		}
		if status, _, text := r.raw(t, "POST", "/v1/organizations/acme/tenants", "application/json; charset=utf-8", `{"name":"acme"}`); status != 201 {
			t.Errorf("a charset parameter must be accepted: %d %s", status, text)
		}
	})

	t.Run("paths that are no route", func(t *testing.T) {
		r := newRig(t, 1<<20)
		for _, p := range []string{
			"/v1/tenants/", "/v1/tenants//suspend", "/v1/tenants/not-a-uuid", "/v1/tenants/" + strings.ToUpper(tid),
			"/v1/tenants/" + tid + "/", "/v1/tenants/" + tid + "/service-accounts/not-a-uuid",
			"/v1/tenants/" + tid + "/virtual-keys/" + pk, "/v1/platform-keys/" + vk, "/v1/platform-keys/" + pk + "/", "/v1", "/", "/v2/tenants", "v1/tenants",
		} {
			if op, _ := adminapi.Match("GET", p); op != nil {
				t.Errorf("Match(GET, %s) = %s", p, op.ID)
			}
			if strings.HasPrefix(p, "/") {
				status, pb, text := r.raw(t, "GET", p, "", "")
				if status != 404 || pb.Code != "not_found" || pb.Op != "" {
					t.Errorf("GET %s: %d %s", p, status, text)
				}
			}
		}
		if status, _, text := r.raw(t, "DELETE", "/v1/tenants/"+tid, "", ""); status != 404 {
			t.Errorf("DELETE: %d %s", status, text)
		}
		op, params := adminapi.Match("GET", "/v1/tenants/"+tid+"/virtual-keys/"+vk)
		if op == nil || op.ID != "getVirtualKey" || params["tenant"] != tid || params["key"] != vk {
			t.Errorf("Match = %v %v", op, params)
		}
	})

	t.Run("an optional body may be empty", func(t *testing.T) {
		r := newRig(t, 1<<20)
		status, _, text := r.raw(t, "POST", "/v1/tenants/"+tid+"/service-accounts/"+sid+"/disable", "", "")
		if status != 200 {
			t.Fatalf("%d %s", status, text)
		}
		if got := r.f.last("disableServiceAccount"); !reflect.DeepEqual(got, adminapi.DisableServiceAccountInput{Tenant: tid, ServiceAccount: sid}) {
			t.Errorf("got %+v", got)
		}
		if status, _, text := r.raw(t, "POST", "/v1/organizations/acme/tenants", "", ""); status != 400 {
			t.Errorf("a required body may not be empty: %d %s", status, text)
		}
	})

	t.Run("nullable distinguishes absent, null and a value", func(t *testing.T) {
		r := newRig(t, 1<<20)
		path := "/v1/tenants/" + tid + "/service-accounts/" + sid
		get := func(body string) adminapi.ServiceAccountUpdate {
			t.Helper()
			if status, _, text := r.raw(t, "PATCH", path, "application/json", body); status != 200 {
				t.Fatalf("%s: %d %s", body, status, text)
			}
			return r.f.last("updateServiceAccount").(adminapi.UpdateServiceAccountInput).Body
		}
		if b := get(`{"name":"bot"}`); b.ValidFrom.Set || b.ValidUntil.Set {
			t.Errorf("absent: %+v", b)
		}
		if b := get(`{"valid_until":null}`); !b.ValidUntil.Set || !b.ValidUntil.Null || b.ValidFrom.Set {
			t.Errorf("null: %+v", b)
		}
		if b := get(`{"valid_from":"2026-11-13T09:04:05Z"}`); !b.ValidFrom.Set || b.ValidFrom.Null || !b.ValidFrom.Value.Equal(at(9)) {
			t.Errorf("value: %+v", b)
		}
		if status, _, _ := r.raw(t, "PATCH", path, "application/json", `{"valid_from":"tomorrow"}`); status != 400 {
			t.Errorf("a bad date: %d", status)
		}
		out, err := json.Marshal(adminapi.ServiceAccountUpdate{ValidUntil: adminapi.Null[time.Time]()})
		if err != nil || string(out) != `{"valid_until":null}` {
			t.Errorf("Marshal = %s, %v", out, err)
		}
		out, err = json.Marshal(adminapi.ServiceAccountUpdate{})
		if err != nil || string(out) != `{}` {
			t.Errorf("Marshal of an empty update = %s, %v", out, err)
		}
	})

	t.Run("defaults of limit and sort", func(t *testing.T) {
		r := newRig(t, 1<<20)
		if status, _, text := r.raw(t, "GET", "/v1/tenants", "", ""); status != 200 {
			t.Fatalf("%d %s", status, text)
		}
		want := adminapi.ListTenantsInput{Limit: 50, Sort: adminapi.NamedSortCreatedAt}
		if got := r.f.last("listTenants"); !reflect.DeepEqual(got, want) {
			t.Errorf("tenants: got %+v, want %+v", got, want)
		}
		if status, _, _ := r.raw(t, "GET", "/v1/platform-keys", "", ""); status != 200 {
			t.Fatal(status)
		}
		if got := r.f.last("listPlatformKeys"); !reflect.DeepEqual(got, adminapi.ListPlatformKeysInput{Limit: 50, Sort: adminapi.SortCreatedAt}) {
			t.Errorf("platform keys: %+v", got)
		}
	})

	t.Run("Before runs before the body is read", func(t *testing.T) {
		f := &fake{got: map[string]any{}}
		var seen *adminapi.Operation
		var params map[string]string
		denied := errors.New("denied")
		h := adminapi.NewHandler(f, adminapi.Hooks{
			Before: func(ctx context.Context, _ *http.Request, op *adminapi.Operation, p map[string]string) (context.Context, error) {
				seen, params = op, p
				return ctx, denied
			},
			Error: func(w http.ResponseWriter, _ *http.Request, _ *adminapi.Operation, err error) {
				if !errors.Is(err, denied) {
					t.Errorf("the Error hook got %v", err)
				}
				w.WriteHeader(http.StatusForbidden)
			},
			MaxBodyBytes: 1 << 20,
		})
		body := &countingReader{r: strings.NewReader(`{"name":"acme"}`)}
		req := httptest.NewRequest("POST", "/v1/organizations/acme/tenants", body)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || body.reads != 0 {
			t.Errorf("status %d, body read %d times", rec.Code, body.reads)
		}
		if seen == nil || seen.ID != "createOrganizationTenant" || len(params) != 1 {
			t.Errorf("Before saw %v %v", seen, params)
		}
		if got := f.last("createOrganizationTenant"); got != nil {
			t.Error("the server was called")
		}
		// A bad query does not preempt authentication either.
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/tenants?bogus=1", nil))
		if rec.Code != http.StatusForbidden {
			t.Errorf("a bad query with a denied caller: %d", rec.Code)
		}
	})

	t.Run("the context of Before reaches the server", func(t *testing.T) {
		type key struct{}
		var got any
		srv := &ctxServer{fake: &fake{got: map[string]any{}}, seen: &got, key: key{}}
		h := adminapi.NewHandler(srv, adminapi.Hooks{
			Before: func(ctx context.Context, _ *http.Request, _ *adminapi.Operation, _ map[string]string) (context.Context, error) {
				return context.WithValue(ctx, key{}, "principal"), nil
			},
			Error:        func(w http.ResponseWriter, _ *http.Request, _ *adminapi.Operation, _ error) { w.WriteHeader(500) },
			MaxBodyBytes: 1024,
		})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/me", nil))
		if rec.Code != 200 || got != "principal" {
			t.Errorf("status %d, context value %v", rec.Code, got)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type %q", ct)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("Cache-Control %q", cc)
		}
	})

	t.Run("NewHandler needs every hook", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Error("NewHandler accepted missing hooks")
			}
		}()
		adminapi.NewHandler(&fake{}, adminapi.Hooks{})
	})

	t.Run("the client returns problems", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"type":"urn:pandokos:problem:not_found","title":"Not found","status":404,"code":"not_found","detail":"The resource does not exist.","request_id":"abc"}`))
		}))
		defer srv.Close()
		c := &adminapi.Client{BaseURL: srv.URL, Key: func() string { return "k" }}
		_, err := c.GetTenant(context.Background(), adminapi.GetTenantInput{Tenant: tid})
		var pe *adminapi.ProblemError
		if !errors.As(err, &pe) || pe.Problem.Code != adminapi.ProblemCodeNotFound || pe.Problem.RequestID != "abc" {
			t.Fatalf("err = %v", err)
		}
		if !strings.Contains(err.Error(), "not_found") || !strings.Contains(err.Error(), "abc") {
			t.Errorf("Error() = %q", err.Error())
		}
		// A server that is not there: the URL (which may carry a host name) is not repeated.
		srv.Close()
		_, err = c.GetTenant(context.Background(), adminapi.GetTenantInput{Tenant: tid})
		if err == nil || strings.Contains(err.Error(), srv.URL) {
			t.Errorf("unreachable: %v", err)
		}
	})
}

type countingReader struct {
	r     io.Reader
	reads int
}

func (c *countingReader) Read(p []byte) (int, error) { c.reads++; return c.r.Read(p) }

type ctxServer struct {
	*fake
	seen *any
	key  any
}

func (s *ctxServer) GetMe(ctx context.Context, in adminapi.GetMeInput) (*adminapi.Me, error) {
	*s.seen = ctx.Value(s.key)
	return s.fake.GetMe(ctx, in)
}

// TestOptionalMembers is part of T-384: an update body tells an absent member from an empty one,
// through the generated client and router.
func TestOptionalMembers(t *testing.T) {
	r := newRig(t, 1<<20)
	c := r.client()
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		body adminapi.CredentialUpdate
		wire string
	}{
		{"absent", adminapi.CredentialUpdate{Label: adminapi.Some("main")}, `{"label":"main"}`},
		{"empty", adminapi.CredentialUpdate{Description: adminapi.Some("")}, `{"description":""}`},
		{"empty with a label", adminapi.CredentialUpdate{Label: adminapi.Some("main"), Description: adminapi.Some("")}, `{"label":"main","description":""}`},
		{"a value", adminapi.CredentialUpdate{Description: adminapi.Some("d")}, `{"description":"d"}`},
	} {
		b, err := json.Marshal(&tc.body)
		if err != nil || string(b) != tc.wire {
			t.Errorf("%s: marshals to %s, %v; want %s", tc.name, b, err, tc.wire)
		}
		r.f.reset()
		in := adminapi.UpdateCredentialInput{Tenant: tid, Credential: cid, Body: tc.body}
		if _, err := c.UpdateCredential(ctx, in); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := r.f.last("updateCredential"); !reflect.DeepEqual(got, in) {
			t.Errorf("%s: the server received %+v, the client sent %+v", tc.name, got, in)
		}
	}
}

// TestOptionalNullAndValidation is part of T-384: null is refused for an optional member, and a
// member is validated only when it is present.
func TestOptionalNullAndValidation(t *testing.T) {
	r := newRig(t, 1<<20)
	path := "/v1/tenants/" + tid + "/credentials/" + cid
	for _, tc := range []struct {
		name, body string
		status     int
		field, msg string
	}{
		{"null", `{"description":null}`, 400, "description", "must not be null"},
		{"too long when present", `{"description":"` + strings.Repeat("x", 501) + `"}`, 400, "description", "length must be at most 500"},
		{"empty label when present", `{"label":""}`, 400, "label", ""},
		{"absent members are not checked", `{}`, 200, "", ""},
		{"empty description is valid", `{"description":""}`, 200, "", ""},
	} {
		status, pb, text := r.raw(t, "PATCH", path, "application/json", tc.body)
		if status != tc.status {
			t.Errorf("%s: status %d, want %d: %s", tc.name, status, tc.status, text)
			continue
		}
		if tc.field == "" {
			continue
		}
		found := false
		for _, e := range pb.Errors {
			found = found || (e.Field == tc.field && (tc.msg == "" || e.Message == tc.msg))
		}
		if !found {
			t.Errorf("%s: errors %+v do not name %s (%q)", tc.name, pb.Errors, tc.field, tc.msg)
		}
	}
}

// TestNestedRequestObjects is part of T-384: a body with an array of objects is decoded and every
// item is validated, with the item named in the field (rates[1].rate).
func TestNestedRequestObjects(t *testing.T) {
	good := adminapi.PriceOverride{Currency: "USD", Rates: []adminapi.PriceRate{
		{Category: adminapi.PriceCategoryInput, Rate: "2.5"},
		{Category: adminapi.PriceCategoryOutput, Threshold: 200000, Rate: "10"},
	}}
	if errs := good.Validate(); len(errs) != 0 {
		t.Fatalf("a valid body: %+v", errs)
	}
	bad := adminapi.PriceOverride{Currency: "usd", Rates: []adminapi.PriceRate{
		{Category: adminapi.PriceCategoryInput, Rate: "2.5"},
		{Category: adminapi.PriceCategoryOutput, Rate: "1e3"},
		{Category: "bogus", Rate: "1"},
	}}
	want := map[string]bool{"currency": true, "rates[1].rate": true, "rates[2].category": true}
	got := map[string]bool{}
	for _, e := range bad.Validate() {
		got[e.Field] = true
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("fields %v, want %v", got, want)
	}
	if errs := (&adminapi.PriceOverride{Currency: "USD", Rates: []adminapi.PriceRate{}}).Validate(); len(errs) != 1 || errs[0].Field != "rates" {
		t.Errorf("an empty list of rates: %+v", errs)
	}
	long := adminapi.PriceOverride{Currency: "USD", Rates: make([]adminapi.PriceRate, 65)}
	for i := range long.Rates {
		long.Rates[i] = adminapi.PriceRate{Category: adminapi.PriceCategoryInput, Rate: "1"}
	}
	if errs := long.Validate(); len(errs) != 1 || errs[0].Field != "rates" {
		t.Errorf("65 rates: %+v", errs)
	}
	// Through the router and the client: the nested object round-trips.
	r := newRig(t, 1<<20)
	in := adminapi.CreatePriceOverrideInput{Model: tid, Body: good}
	if _, err := r.client().CreatePriceOverride(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if got := r.f.last("createPriceOverride"); !reflect.DeepEqual(got, in) {
		t.Errorf("the server received %+v, the client sent %+v", got, in)
	}
	status, pb, text := r.raw(t, "POST", "/v1/models/"+tid+"/prices", "application/json",
		`{"currency":"USD","rates":[{"category":"input","threshold":0,"rate":"1"},{"category":"input","threshold":0,"rate":"x"}]}`)
	if status != 400 || len(pb.Errors) != 1 || pb.Errors[0].Field != "rates[1].rate" {
		t.Errorf("a bad nested member: %d %s", status, text)
	}
}
