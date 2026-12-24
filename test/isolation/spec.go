// Package isolation holds the tenant-isolation harness: a schema lint, the registry of fixtures
// that says how to test each tenant-scoped table, and the negative tests that run unfiltered SQL
// as every runtime role (sprint 1.2, section 6).
package isolation

// Finding is one violation reported by Lint.
type Finding struct {
	Rule   string // "L-07"
	Object string // "pandokos.service_account"
	Detail string
}

// Spec is what the schema is expected to be.
type Spec struct {
	Global          map[string]GlobalTable         // table name -> why it is global
	Grants          map[string]map[string][]string // table -> privilege role -> privileges
	Fixtures        map[string]Fixture             // tenant-scoped table -> how to test it
	SecurityDefiner []string                       // functions allowed to be SECURITY DEFINER
	Views           []string                       // views allowed to exist
	AppendOnly      []string                       // tables whose rows are never changed or removed
	Organization    []OrganizationTable            // organization-scoped tables (sprint 13.1)
}

// OrganizationTable describes a table that is scoped to an organization: it has a column organization_id and,
// but for the one that lists NoPolicy, a policy organization_isolation (L-25). It is not tenant-scoped, even
// when it has a column tenant_id (L-26).
type OrganizationTable struct {
	Table string
	// Insert is one INSERT with $1 = organization id that creates one valid row and ends with
	// RETURNING <Key>::text; the isolation tests run it for two organizations.
	Insert string
	Key    string // column that identifies the row; "id" when empty
	Update string // a SET clause that changes one ordinary column
	// Access is what a runtime role does with the table in a scope, from the table of sprint 13.1, section 5.2:
	// the key is "<role>/<scope>" (role without the prefix pandokos_; scope platform, organization or tenant,
	// the last being the session of one tenant) and the value is the commands the role may run on the rows
	// of its own organization (or tenant): S select, I insert, U update, D delete. A role and scope that are
	// not listed see no row and change none.
	Access map[string]string
	// NoPolicy, when not empty, is the reason why the table has no organization policy: no organization session
	// reads it and the rule L-25 checks that none of its policies names the organization scope.
	NoPolicy string
}

// GlobalTable explains why a table has no tenant_id.
type GlobalTable struct {
	Reason     string
	Restricted bool // true: must have forced row-level security and at least one policy
	// OrganizationPolicy, when not empty, is the reason why a policy of this table names the organization scope
	// or the organization of the transaction; without it L-26 finds such a policy.
	OrganizationPolicy string
}

// Fixture says how the negative tests create and change a row of a tenant-scoped table.
type Fixture struct {
	Insert string // one INSERT with $1 = tenant id that creates one valid row and ends with RETURNING <Key>::text
	Key    string // column that identifies the row; "id" when empty
	Update string // a SET clause that changes one ordinary column, e.g. "description = 'changed'"
	// Referenced says that rows of other tables point at these without a cascade, so deleting all may be refused.
	Referenced bool
}

// DefaultSpec returns the expected schema after the migrations of this repository.
func DefaultSpec() Spec {
	return Spec{
		Global: map[string]GlobalTable{
			"schema_migration":            {Reason: "describes the installation, holds no tenant information"},
			"tenant":                      {Reason: "the list of tenants; protected by its own policies", Restricted: true},
			"virtual_key_directory":       {Reason: "Key ID to tenant, for the lookup function; no runtime role has any privilege on it"},
			"platform_key":                {Reason: "Credentials of the platform; protected by its own policies", Restricted: true},
			"platform_audit_event":        {Reason: "Audit log of the platform; protected by its own policies", Restricted: true},
			"platform_audit_chain":        {Reason: "the head and anchor of the platform's audit chain; read by the admin role in platform scope, written by the seal and retention functions only", Restricted: true},
			"kek_version":                 {Reason: "identifiers of key-encryption key versions; describes the installation, holds no key and no tenant information"},
			"provider":                    {Reason: "providers of the catalogue; read by every runtime role, written in platform scope", Restricted: true},
			"provider_endpoint":           {Reason: "endpoints of providers; read by the gateway and the admin role, written in platform scope", Restricted: true},
			"model":                       {Reason: "models of the catalogue; read by every runtime role, written in platform scope", Restricted: true},
			"model_tenant_grant":          {Reason: "which tenants a model is granted to; a tenant's session sees its own rows; protected by its own policies", Restricted: true},
			"price_import":                {Reason: "runs of the price importer; platform scope only", Restricted: true},
			"price_version":               {Reason: "price versions; read by every runtime role, inserted in platform scope", Restricted: true},
			"price_rate":                  {Reason: "rates of price versions; read by every runtime role, inserted in platform scope", Restricted: true},
			"platform_issuer":             {Reason: "platform-level token issuers; read by the gateway and the admin role, written in platform scope", Restricted: true},
			"platform_issuer_tenant":      {Reason: "the tenants a platform-level token issuer may act for; a tenant's session sees its own rows, the platform scope all of them; protected by its own policies", Restricted: true},
			"issuer_directory":            {Reason: "which registration an issuer and audience select, for the lookup function; no runtime role has any privilege on it"},
			"platform_limit_rule":         {Reason: "ceilings the platform sets for tenants; a tenant's session sees the defaults and its own rows, the platform scope all of them; protected by its own policies", Restricted: true},
			"app_user":                    {Reason: "people; the platform scope sees them all, a tenant's session the users it manages and its members; protected by its own policies", Restricted: true},
			"local_account":               {Reason: "usernames and password hashes of local accounts; visible as app_user is; protected by its own policies", Restricted: true},
			"user_identity":               {Reason: "issuer and subject of federated users; platform scope only", Restricted: true},
			"user_session":                {Reason: "sessions of users; the platform scope sees them all, a tenant's session those of the users it manages; protected by its own policies", Restricted: true},
			"platform_role_assignment":    {Reason: "platform roles of users; platform scope only", Restricted: true},
			"signin_throttle":             {Reason: "failed sign-ins per username and source; platform scope only", Restricted: true},
			"oidc_login":                  {Reason: "sign-in transactions of the identity provider; platform scope only", Restricted: true},
			"idempotency_key":             {Reason: "idempotency keys of create operations; a tenant's session sees its own, an organization's session those of its organization (rows without a tenant that name it), the platform scope all rows without a tenant, the platform's and the organizations'; protected by its own policies", Restricted: true, OrganizationPolicy: "the rows of an organization's create operations"},
			"support_action":              {Reason: "Support actions inside tenants, of the platform and of an organization; an organization's session sees those it opened in its tenants; protected by its own policies", Restricted: true, OrganizationPolicy: "the support actions an organization opened"},
			"tenant_deletion":             {Reason: "the request and the progress of the deletion of a tenant; platform scope only; written by the erasure function", Restricted: true},
			"event_destination_directory": {Reason: "which tenants have destinations, for the claim of the relay; identifiers only; no runtime role has any privilege on it"},
			"platform_outbox_stream":      {Reason: "the sequence of the platform's event log; written by the functions that append events; no runtime role has any privilege on it"},
			"platform_outbox_event":       {Reason: "the platform's events (tenant deletion, key versions); read by the admin role in platform scope, never changed and not removed; protected by its own policies", Restricted: true},
			"tenant_closed":               {Reason: "the tenants that take no new row; a session reads its own tenant's row, the platform scope all; written by the erasure function", Restricted: true},
			"organization":                {Reason: "organizations; the platform scope reads and writes them (the state through functions only), the organization scope reads its own row; protected by its own policies", Restricted: true, OrganizationPolicy: "the organization scope reads the row of its own organization"},
			"governance_state":            {Reason: "one row: the record of the conversion", Restricted: true},
			"upgrade_completed":           {Reason: "the schema versions the operator declared complete; read by every runtime role, written by upgrade_complete only"},
			"membership_directory":        {Reason: "which tenants a user is a member of, for the lookup function; no runtime role has any privilege on it"},
			"platform_service_account":    {Reason: "service accounts of the platform and the roles they hold; platform scope only", Restricted: true},
			"platform_key_account":        {Reason: "which platform service account a platform key belongs to; platform scope only", Restricted: true},
			"platform_subject_mapping":    {Reason: "which platform service account an identity of a platform issuer is; platform scope only", Restricted: true},
		},
		Grants: map[string]map[string][]string{
			"schema_migration": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"SELECT"},
				"pandokos_worker":  {"SELECT"},
			},
			"tenant": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"INSERT(display_name,external_reference,name,time_zone)", "SELECT", "UPDATE(active_currency,active_currency_effective_from,active_currency_previous,display_name,external_reference,name,state,time_zone,time_zone_effective_from,time_zone_previous)"},
				"pandokos_worker":  {"SELECT"},
			},
			"service_account": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin": {
					"INSERT(description,name,state,tenant_id,valid_from,valid_until)",
					"SELECT",
					"UPDATE(description,name,state,valid_from,valid_until)",
				},
			},
			"role_assignment": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT(role,service_account_id,tenant_id)", "SELECT"},
			},
			"kek_version": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"SELECT"},
				"pandokos_worker":  {"SELECT"},
			},
			"tenant_data_key": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"INSERT(kek_version,tenant_id,version,wrapped_key)", "SELECT"},
				"pandokos_worker":  {"SELECT", "UPDATE(kek_version,wrapped_key)"},
			},
			"tenant_closed": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"SELECT"},
				"pandokos_worker":  {"SELECT"},
			},
			"tenant_deletion": {
				"pandokos_admin": {
					"DELETE",
					"INSERT(not_before,reason,request_id,requested_by_id,requested_by_name,requested_by_type,tenant_id)",
					"SELECT(audit,completed_at,completion_seq,external_reference,kek_versions,not_before,passes,reason,removed,request_id,requested_at,requested_by_id,requested_by_name,requested_by_type,settle_at,started_at,state,step,tenant_id)",
				},
				"pandokos_worker": {"SELECT(kek_versions,not_before,request_id,started_at,state,step,tenant_id)"},
			},
			"provider_credential": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin": {
					"DELETE",
					"INSERT(description,expires_at,fingerprint,hint,id,is_default,key_version,label,provider,secret,tenant_id,validated_at)",
					"SELECT(created_at,description,expires_at,fingerprint,hint,id,is_default,key_version,label,provider,rotated_at,state,state_changed_at,state_changed_by,state_reason,tenant_id,updated_at,validated_at)",
					"UPDATE(description,expires_at,fingerprint,hint,is_default,key_version,label,secret,state,state_changed_by,state_reason,validated_at)",
				},
			},
			"provider_credential_metadata": {
				"pandokos_admin": {"SELECT"},
			},
			"connection": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin": {
					"DELETE",
					"INSERT(application_id,base_url,client_auth,client_id,description,enabled,header_name,name,private,scheme,scopes,tenant_id,token_url,use_all,username)",
					"SELECT",
					"UPDATE(application_id,base_url,client_auth,client_id,description,enabled,header_name,private,scheme,scopes,stopped_at,stopped_by,stopped_reason,token_url,use_all,username)",
				},
				"pandokos_worker": {"DELETE", "SELECT"},
			},
			"connection_call": {
				"pandokos_gateway": {"INSERT(actor_id,actor_name,connection_id,connection_name,key_id,method,request_id,tenant_id)"},
				"pandokos_admin":   {"SELECT"},
				"pandokos_worker":  {"DELETE", "SELECT"},
			},
			"connection_credential": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin": {
					"DELETE",
					"INSERT(connection_id,fingerprint,hint,id,key_version,sealed,tenant_id)",
					"SELECT(connection_id,created_at,fingerprint,hint,id,key_version,tenant_id)",
				},
			},
			"connection_grant": {
				"pandokos_gateway": {"DELETE", "INSERT", "SELECT", "UPDATE"},
				"pandokos_admin": {
					"DELETE",
					"SELECT(access_expires_at,access_id,access_obtained_at,application_version,connection_id,consented_at,failed_at,failure,failures,key_version,lease_token,lease_until,refresh_id,retry_at,scope,settings_version,tenant_id,updated_at)",
					"UPDATE(failed_at,failure,failures,retry_at)",
				},
			},
			"connection_consent": {
				"pandokos_gateway": {"DELETE", "SELECT"},
				"pandokos_admin": {
					"DELETE",
					"INSERT(application_version,connection_id,expires_at,id,key_version,redirect_uri,return_url,settings_version,state_hash,tenant_id,verifier_sealed)",
					"SELECT(application_version,connection_id,created_at,expires_at,id,key_version,redirect_uri,return_url,settings_version,state_hash,tenant_id)",
				},
			},
			"connection_revocation": {
				"pandokos_gateway": {"DELETE", "SELECT", "UPDATE(attempts,lease_until,next_at)"},
				"pandokos_admin":   {"DELETE", "SELECT(application_id,connection_id,id,tenant_id)"},
				"pandokos_worker":  {"DELETE"},
			},
			"organization_oauth_application": {
				"pandokos_admin": {
					"DELETE",
					"INSERT(authorization_params,authorization_url,base_url,client_auth,client_id,description,enabled,id,name,organization_id,revocation_url,scopes,token_url)",
					"SELECT",
					"UPDATE(authorization_params,authorization_url,base_url,client_auth,client_id,description,enabled,revocation_url,scopes,secret_version,token_url)",
				},
				"pandokos_worker": {"SELECT"},
			},
			"pseudonymization_organization_export": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin": {
					"DELETE",
					"INSERT(endpoint,headers_set,id,organization_id)",
					"SELECT",
					"UPDATE(endpoint,headers_set,updated_at)",
				},
				"pandokos_worker": {"SELECT"},
			},
			"connection_service_account": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT(connection_id,service_account_id,tenant_id)", "SELECT"},
			},
			"virtual_key": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin": {
					"INSERT(credential_id,description,expires_at,key_id,models,scopes,secret_hash,service_account_id,tenant_id)",
					"SELECT",
					"UPDATE(revoked_at)",
				},
			},
			"platform_key": {
				"pandokos_admin": {
					"INSERT(bootstrap,description,expires_at,key_id,role,secret_hash)",
					"SELECT",
					"UPDATE(revoked_at)",
				},
			},
			"audit_event": {
				"pandokos_admin": {"INSERT(action,actor_id,actor_name,actor_type,detail,key_id,outcome,reason,request_id,resource_id,resource_type,support_action_id,tenant_id)", "SELECT"},
			},
			"audit_chain": {
				"pandokos_admin": {"SELECT"},
			},
			"platform_audit_chain": {
				"pandokos_admin": {"SELECT"},
			},
			"usage_rollup": {
				"pandokos_admin":  {"SELECT"},
				"pandokos_worker": {"DELETE", "INSERT", "SELECT", "UPDATE"},
			},
			"usage_rollup_state": {
				"pandokos_admin":  {"SELECT"},
				"pandokos_worker": {"INSERT(tenant_id,watermark)", "SELECT", "UPDATE(updated_at,watermark)"},
			},
			"metadata_key_policy": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT(keys,tenant_id)", "SELECT", "UPDATE(keys)"},
			},
			"tenant_role": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT(description,name,permissions,tenant_id)", "SELECT", "UPDATE(description,permissions,state)"},
			},
			"support_action": {
				"pandokos_admin": {"INSERT(actor_id,actor_name,actor_type,expires_at,key_id,permissions,reason,request_id,tenant_id)", "SELECT", "UPDATE(close_reason,closed_at,closed_by,closed_by_id)"},
			},
			"platform_audit_event": {
				"pandokos_admin":  {"INSERT(action,actor_id,actor_name,actor_type,detail,key_id,outcome,reason,request_id,resource_id,resource_type)", "SELECT"},
				"pandokos_worker": {"INSERT(action,actor_id,actor_name,actor_type,detail,key_id,outcome,reason,request_id,resource_id,resource_type)"},
			},
			"provider": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin": {
					"DELETE",
					"INSERT(api_family,dataset_provider,description,display_name,enabled,name,stream_usage_option)",
					"SELECT",
					"UPDATE(dataset_provider,description,display_name,enabled,stream_usage_option)",
				},
				"pandokos_worker": {"SELECT"},
			},
			"provider_endpoint": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin": {
					"DELETE",
					"INSERT(base_url,description,enabled,is_default,name,private,provider_id,region)",
					"SELECT",
					"UPDATE(base_url,description,enabled,is_default,private,region)",
				},
			},
			"model": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin": {
					"DELETE",
					"INSERT(availability,capabilities,context_window,default_output_tokens,description,display_name,max_output_tokens,name,provider_id,status,upstream_id)",
					"SELECT",
					"UPDATE(availability,capabilities,context_window,default_output_tokens,description,display_name,max_output_tokens,price_override,status,upstream_id)",
				},
				"pandokos_worker": {"SELECT"},
			},
			"model_tenant_grant": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT(model_id,tenant_id)", "SELECT"},
			},
			"tenant_model_restriction": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT(models,tenant_id)", "SELECT", "UPDATE(models)"},
			},
			"price_import": {
				"pandokos_admin":  {"INSERT(actor_id,actor_type,dataset_format,digest,error_class,models_seen,outcome,overridden,report,skipped,source,source_ref,started_at,unchanged,unmatched,versions_created)", "SELECT"},
				"pandokos_worker": {"INSERT(actor_id,actor_type,dataset_format,digest,error_class,models_seen,outcome,overridden,report,skipped,source,source_ref,started_at,unchanged,unmatched,versions_created)", "SELECT"},
			},
			"price_version": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT(currency,import_id,model_id,note,source,valid_from)", "SELECT"},
				"pandokos_worker":  {"INSERT(currency,import_id,model_id,note,source,valid_from)", "SELECT"},
			},
			"tenant_price_version": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT(currency,kind,model_id,note,tenant_id,valid_from)", "SELECT"},
			},
			"tenant_price_rate": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"INSERT(category,price_version_id,rate,tenant_id,threshold)", "SELECT"},
			},
			"usage_record": {
				"pandokos_gateway": {"INSERT(api_family,cache_read_tokens,cache_write_tokens,certificate_bound,cost,cost_fallbacks,cost_reason,cost_status,credential_id,currency,duration_ms,endpoint,error_code,estimated_input_tokens,estimated_output_tokens,id,input_source,input_tokens,key_id,limit_state,metadata,metadata_dropped,model,model_id,operation,other_units,outcome,output_source,output_tokens,price_source,price_version_id,principal_id,principal_kind,protection,provider,provider_usage,reasoning_tokens,request_bytes,request_id,response_bytes,restoration_audited,started_at,stream,tenant_id,tokens_not_restored,tokens_restored,trace_id,ttfb_ms,upstream_model,upstream_status,values_protected)"},
				"pandokos_admin":   {"SELECT"},
				"pandokos_worker":  {"SELECT"},
			},
			"price_rate": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"INSERT(category,price_version_id,rate,threshold)", "SELECT"},
				"pandokos_worker":  {"INSERT(category,price_version_id,rate,threshold)", "SELECT"},
			},
			"trusted_issuer": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin": {
					"DELETE",
					"INSERT(algorithms,audience,client_certificate_authorities,description,enabled,issuer,jwks_uri,name,require_certificate_binding,required_claims,subject_claim,tenant_id)",
					"SELECT",
					"UPDATE(algorithms,audience,client_certificate_authorities,description,enabled,issuer,jwks_uri,name,require_certificate_binding,required_claims,subject_claim)",
				},
			},
			"platform_issuer": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin": {
					"DELETE",
					"INSERT(algorithms,audience,client_certificate_authorities,description,enabled,issuer,jwks_uri,name,require_certificate_binding,required_claims,subject_claim,tenant_claim)",
					"SELECT",
					"UPDATE(algorithms,audience,client_certificate_authorities,description,enabled,issuer,jwks_uri,name,require_certificate_binding,required_claims,subject_claim,tenant_claim)",
				},
			},
			"platform_issuer_tenant": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT(claim_value,issuer_id,tenant_id)", "SELECT", "UPDATE(claim_value)"},
			},
			"subject_mapping": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT(description,platform_issuer_id,service_account_id,subject,tenant_id,trusted_issuer_id)", "SELECT"},
			},
			"limit_rule": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin": {"DELETE", "INSERT(currency,enforce,limit_value,metric,model_id,provider_id,service_account_id,subject_kind,subject_mapping_id,tenant_id,thresholds,virtual_key_id)",
					"SELECT", "UPDATE(enforce,limit_value,thresholds)"},
			},
			"platform_limit_rule": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin": {"DELETE", "INSERT(currency,enforce,limit_value,metric,model_id,provider_id,tenant_id,thresholds)",
					"SELECT", "UPDATE(enforce,limit_value,thresholds)"},
			},
			"app_user": {
				"pandokos_admin": {"INSERT(display_name,email,sign_in,tenant_id)", "SELECT", "UPDATE(display_name,email,state)"},
			},
			"membership": {
				"pandokos_admin": {"DELETE", "INSERT(source,tenant_id,user_id)", "SELECT", "UPDATE(source)"},
			},
			"membership_role": {
				"pandokos_admin": {"DELETE", "INSERT(role,source,tenant_id,user_id)", "SELECT"},
			},
			"local_account": {
				"pandokos_admin": {"INSERT(must_change,password_expires_at,password_hash,user_id,username)", "SELECT", "UPDATE(must_change,password_changed_at,password_expires_at,password_hash)"},
			},
			"user_identity": {
				"pandokos_admin": {"INSERT(issuer,subject,user_id)", "SELECT"},
			},
			"user_session": {
				"pandokos_admin": {"DELETE", "INSERT(expires_at,method,token_hash,user_id)", "SELECT", "UPDATE(last_used_at)"},
			},
			"platform_role_assignment": {
				"pandokos_admin": {"DELETE", "INSERT(role,source,user_id)", "SELECT"},
			},
			"signin_throttle": {
				"pandokos_admin": {"DELETE", "INSERT(failures,key,kind,last_failure_at,locked_until,window_started_at)", "SELECT", "UPDATE(failures,last_failure_at,locked_until,window_started_at)"},
			},
			"oidc_login": {
				"pandokos_admin": {"DELETE", "INSERT(expires_at,organization_id,state_hash)", "SELECT"},
			},
			"idempotency_key": {
				"pandokos_admin": {"DELETE", "INSERT(expires_at,key,locked_until,operation,organization_id,principal_id,principal_kind,request_hash,salt,tenant_id)", "SELECT",
					"UPDATE(attempt,committed_at,completed_at,locked_until,resource_id,resource_type,response_body,response_status)"},
			},
			"outbox_stream": {
				"pandokos_admin":  {"SELECT"},
				"pandokos_worker": {"SELECT"},
			},
			"outbox_event": {
				"pandokos_admin":  {"SELECT"},
				"pandokos_worker": {"SELECT"},
			},
			"event_destination": {
				"pandokos_admin": {
					"DELETE",
					"INSERT(description,enabled,event_types,id,name,secret,secret_key_version,tenant_id,url)",
					"SELECT(created_at,cursor_seq,description,enabled,event_types,expired_events,failing_since,failures,id,last_error,last_failure_at,last_status,last_success_at,lease_token,lease_until,name,next_attempt_at,previous_secret_expires_at,previous_secret_key_version,secret_created_at,secret_key_version,tenant_id,test_completed_at,test_event_id,test_outcome,test_requested_at,test_status,updated_at,url)",
					"UPDATE(cursor_seq,description,enabled,event_types,failing_since,failures,lease_token,lease_until,name,next_attempt_at,previous_secret_expires_at,secret,secret_key_version,test_event_id,test_requested_at,updated_at,url)",
				},
				"pandokos_worker": {"SELECT", "UPDATE(cursor_seq,failing_since,failures,last_error,last_failure_at,last_status,last_success_at,lease_token,lease_until,next_attempt_at,test_completed_at,test_outcome,test_status)"},
			},
			"outbox_dead_letter": {
				"pandokos_admin":  {"SELECT", "UPDATE(replay_requested_at,state)"},
				"pandokos_worker": {"DELETE", "INSERT(attempts,destination_id,event_id,reason,seq,status,tenant_id,type)", "SELECT", "UPDATE(attempts,parked_at,reason,state,status)"},
			},
			"platform_outbox_event": {
				"pandokos_admin": {"SELECT"},
			},
			"organization": {
				"pandokos_admin":  {"INSERT(billing_currency,display_name,max_tenants,name)", "SELECT", "UPDATE(billing_currency,display_name,max_tenants,name)"},
				"pandokos_worker": {"SELECT"},
			},
			"organization_tenant": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"SELECT", "UPDATE(organization_suspended_at)"},
				"pandokos_worker":  {"SELECT"},
			},
			"organization_audit_event": {
				"pandokos_admin":  {"INSERT(action,actor_id,actor_name,actor_type,detail,key_id,organization_id,outcome,reason,request_id,resource_id,resource_type)", "SELECT"},
				"pandokos_worker": {"INSERT(action,actor_id,actor_name,actor_type,detail,key_id,organization_id,outcome,reason,request_id,resource_id,resource_type)"},
			},
			"organization_audit_chain": {
				"pandokos_admin": {"SELECT"},
			},
			"organization_key": {
				"pandokos_admin": {"INSERT(description,expires_at,key_id,organization_id,secret_hash,service_account_id)", "SELECT", "UPDATE(revoked_at)"},
			},
			"platform_service_account": {
				"pandokos_admin": {"INSERT(description,name,roles)", "SELECT", "UPDATE(description,roles,state)"},
			},
			"platform_key_account": {
				"pandokos_admin": {"INSERT(key_id,service_account_id)", "SELECT"},
			},
			"platform_subject_mapping": {
				"pandokos_admin": {"DELETE", "INSERT(description,issuer_id,service_account_id,subject)", "SELECT"},
			},
			"organization_service_account": {
				"pandokos_admin": {"INSERT(description,name,organization_id,roles)", "SELECT", "UPDATE(description,roles,state)"},
			},
			"organization_issuer": {
				"pandokos_admin": {
					"DELETE",
					"INSERT(algorithms,audience,client_certificate_authorities,description,enabled,issuer,jwks_uri,name,organization_id,require_certificate_binding,required_claims,subject_claim)",
					"SELECT",
					"UPDATE(algorithms,audience,client_certificate_authorities,description,enabled,issuer,jwks_uri,name,require_certificate_binding,required_claims,subject_claim)",
				},
			},
			"identity_mapping": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT(description,issuer_id,organization_id,organization_service_account_id,service_account_id,subject,tenant_id)", "SELECT", "UPDATE(description)"},
			},
			"organization_user": {
				"pandokos_admin": {"SELECT", "UPDATE(roles)"},
			},
			"organization_local_account": {
				"pandokos_admin": {"INSERT(must_change,organization_id,password_expires_at,password_hash,user_id,username)", "SELECT", "UPDATE(must_change,password_changed_at,password_expires_at,password_hash)"},
			},
			"organization_signin_provider": {
				"pandokos_admin": {
					"DELETE",
					"INSERT(algorithms,auto_provision,client_auth,client_id,client_secret,client_secret_key_version,display_name,email_claim,enabled,group_rules,groups_claim,issuer,name_claim,organization_id,scopes)",
					"SELECT",
					"UPDATE(algorithms,auto_provision,client_auth,client_id,client_secret,client_secret_key_version,display_name,email_claim,enabled,group_rules,groups_claim,issuer,name_claim,scopes)",
				},
				"pandokos_worker": {"SELECT", "UPDATE(client_secret,client_secret_key_version,resealed_at)"},
			},
			"organization_secret": {
				"pandokos_admin": {
					"DELETE",
					"INSERT(id,key_version,organization_id,purpose,sealed)",
					"SELECT(id,key_version,organization_id,purpose,resealed_at,set_at)",
					"UPDATE(key_version,sealed)",
				},
				"pandokos_worker": {"SELECT", "UPDATE(key_version,resealed_at,sealed)"},
			},
			"organization_user_identity": {
				"pandokos_admin": {"SELECT"},
			},
			"organization_kek": {
				"pandokos_admin":  {"INSERT(kek_version,organization_id,version,wrapped_key)", "SELECT", "UPDATE(kek_version,state,wrapped_key)"},
				"pandokos_worker": {"INSERT(kek_version,organization_id,version,wrapped_key)", "SELECT", "UPDATE(kek_version,state,wrapped_key)"},
			},
			"organization_transit_key": {
				"pandokos_admin":  {"INSERT(name,organization_id)", "SELECT"},
				"pandokos_worker": {"INSERT(name,organization_id)", "SELECT", "UPDATE(destroyed_at)"},
			},
			"upgrade_completed": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"SELECT"},
				"pandokos_worker":  {"SELECT"},
			},
			"governance_state": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"SELECT"},
				"pandokos_worker":  {"SELECT"},
			},
			"model_organization_grant": {
				"pandokos_admin": {"INSERT(model_id,organization_id)", "SELECT"},
			},
			"platform_organization_limit": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT(currency,enforce,limit_value,metric,model_id,organization_id,provider_id,thresholds)", "SELECT", "UPDATE(enforce,limit_value,thresholds)"},
				"pandokos_worker":  {"SELECT"},
			},
			"organization_limit_setting": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT(organization_id,time_zone)", "SELECT", "UPDATE(time_zone,updated_at)"},
				"pandokos_worker":  {"SELECT"},
			},
			"organization_limit_rule": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT(currency,enforce,limit_value,metric,model_id,organization_id,provider_id,tenant_id,thresholds)", "SELECT", "UPDATE(enforce,limit_value,thresholds)"},
				"pandokos_worker":  {"DELETE", "SELECT"},
			},
			"organization_outbox_stream": {
				"pandokos_admin":  {"SELECT"},
				"pandokos_worker": {"SELECT"},
			},
			"organization_outbox_event": {
				"pandokos_admin":  {"SELECT"},
				"pandokos_worker": {"SELECT"},
			},
			"organization_event_webhook": {
				"pandokos_admin": {
					"DELETE",
					"INSERT(enabled,organization_id,secret,secret_key_version,url)",
					"SELECT(created_at,cursor_seq,enabled,failing_since,failures,last_error,last_failure_at,last_skipped_seq,last_status,last_success_at,lease_token,lease_until,next_attempt_at,organization_id,previous_secret_expires_at,previous_secret_key_version,resealed_at,secret_created_at,secret_key_version,skipped_events,updated_at,url)",
					"UPDATE(enabled,failing_since,failures,lease_token,lease_until,next_attempt_at,previous_secret_expires_at,secret,secret_key_version,updated_at,url)",
				},
				"pandokos_worker": {
					"SELECT",
					"UPDATE(cursor_seq,failing_since,failures,last_error,last_failure_at,last_skipped_seq,last_status,last_success_at,lease_token,lease_until,next_attempt_at,previous_secret,previous_secret_key_version,resealed_at,secret,secret_key_version,skipped_events)",
				},
			},
			"limit_event": {
				"pandokos_gateway": {"INSERT(currency,kind,limit_value,metric,model,observed,percent,period_end,period_start,provider,rule_id,rule_level,subject_id,subject_kind,tenant_id)"},
				"pandokos_admin":   {"SELECT"},
			},
			"pseudonymization_policy": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT", "SELECT", "UPDATE(allowed,analyse,content_lost,description,exempt_models,is_default,key_version,kinds,labels,ordinary_words,patterns,scope_required,sealed,terms,unreadable,updated_at,version)"},
				"pandokos_worker":  {"DELETE", "SELECT(allowed,analyse,content_lost,created_at,description,exempt_models,id,is_default,key_version,kinds,labels,name,ordinary_words,patterns,scope_required,tenant_id,terms,unreadable,updated_at,version)"},
			},
			"pseudonymization_binding": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT", "SELECT", "UPDATE(exempt,policy_id,updated_at)"},
				"pandokos_worker":  {"DELETE", "SELECT"},
			},
			"pseudonymization_settings": {
				"pandokos_gateway": {"INSERT", "SELECT", "UPDATE(scopes,updated_at)"},
				"pandokos_admin": {
					"INSERT",
					// Not the sealed headers of the text export.
					"SELECT(default_restore,default_similar_words,export_enabled,export_endpoint,export_headers_key_version,name_key_version,scopes,tenant_id,unused_retention_days,updated_at)",
					"UPDATE(default_restore,default_similar_words,export_enabled,export_endpoint,export_headers,export_headers_key_version,name_key_version,scopes,unused_retention_days,updated_at)",
				},
				// Its retention and the other defaults; nothing of the text export.
				"pandokos_worker": {"DELETE", "SELECT(default_restore,default_similar_words,name_key_version,scopes,tenant_id,unused_retention_days)"},
			},
			"pseudonymization_scope": {
				"pandokos_gateway": {"INSERT", "SELECT", "UPDATE(entries,name,name_lookup,people,version)"},
				"pandokos_admin":   {"DELETE", "INSERT", "SELECT", "UPDATE(entries,erased_at,name,name_lookup,people,restore,retired_into,similar_words,version)"},
				"pandokos_worker":  {"DELETE", "SELECT", "UPDATE(entries,version)"},
			},
			"pseudonymization_counter": {
				"pandokos_gateway": {"INSERT", "SELECT", "UPDATE(last)"},
				"pandokos_admin":   {"INSERT", "SELECT", "UPDATE(last)"},
				"pandokos_worker":  {"DELETE", "SELECT"},
			},
			"pseudonymization_entry": {
				"pandokos_gateway": {"DELETE", "INSERT", "SELECT", "UPDATE(alias_of,last_used_on)"},
				"pandokos_admin":   {"DELETE", "INSERT", "SELECT", "UPDATE(alias_of,last_used_on,role)"},
				"pandokos_worker":  {"DELETE", "SELECT(alias_of,as_number,created_at,id,key_version,kind,label,last_used_on,lookup,number,part,role,scope_id,tenant_id)", "UPDATE(last_used_on)"},
			},
			"pseudonymization_person": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT", "SELECT", "UPDATE(active)"},
				"pandokos_worker":  {"DELETE", "SELECT"},
			},
			"pseudonymization_exempt_day": {
				"pandokos_worker": {"DELETE", "SELECT"},
			},
			"pseudonymization_person_entry": {
				"pandokos_gateway": {"SELECT"},
				"pandokos_admin":   {"DELETE", "INSERT", "SELECT", "UPDATE(form,position)"},
				"pandokos_worker":  {"DELETE", "SELECT", "UPDATE(form,position)"},
			},
		},
		Fixtures: map[string]Fixture{
			"pseudonymization_policy": {
				Insert: `INSERT INTO pandokos.pseudonymization_policy (tenant_id, name, kinds)
VALUES ($1::uuid, 'p-' || substr(md5(random()::text), 1, 12), '{email}') RETURNING id::text`,
				Update:     `description = 'changed'`,
				Referenced: true,
			},
			"pseudonymization_binding": {
				Insert: `WITH sa AS (INSERT INTO pandokos.service_account (tenant_id, name)
            VALUES ($1::uuid, 'sa-' || substr(md5(random()::text), 1, 12)) RETURNING id),
     p AS (INSERT INTO pandokos.pseudonymization_policy (tenant_id, name, kinds)
            VALUES ($1::uuid, 'p-' || substr(md5(random()::text), 1, 12), '{email}') RETURNING id)
INSERT INTO pandokos.pseudonymization_binding (tenant_id, service_account_id, policy_id)
SELECT $1::uuid, sa.id, p.id FROM sa, p RETURNING service_account_id::text`,
				Key:    "service_account_id",
				Update: `updated_at = now()`,
			},
			"pseudonymization_exempt_day": {
				Insert: `INSERT INTO pandokos.pseudonymization_exempt_day (tenant_id, account, provider, model, day)
VALUES ($1::uuid, 'sa-' || substr(md5(random()::text), 1, 12), 'openai', 'gpt-4o', CURRENT_DATE) RETURNING account`,
				Key:    "account",
				Update: `day = CURRENT_DATE - 1`,
			},
			"pseudonymization_settings": {
				Insert: `INSERT INTO pandokos.pseudonymization_settings (tenant_id) VALUES ($1::uuid) RETURNING tenant_id::text`,
				Key:    "tenant_id",
				Update: `scopes = 1`,
			},
			"pseudonymization_scope": {
				Insert: `INSERT INTO pandokos.pseudonymization_scope (tenant_id, name, restore)
VALUES ($1::uuid, 's-' || substr(md5(random()::text), 1, 12), 'normalized') RETURNING id::text`,
				Update:     `similar_words = true`,
				Referenced: true,
			},
			"pseudonymization_counter": {
				Insert: `WITH s AS (INSERT INTO pandokos.pseudonymization_scope (tenant_id, name, restore)
            VALUES ($1::uuid, 's-' || substr(md5(random()::text), 1, 12), 'normalized') RETURNING id)
INSERT INTO pandokos.pseudonymization_counter (tenant_id, scope_id, series, last)
SELECT $1::uuid, s.id, 'name', 1 FROM s RETURNING scope_id::text`,
				Key:    "scope_id",
				Update: `last = 2`,
			},
			"pseudonymization_entry": {
				Insert: `WITH s AS (INSERT INTO pandokos.pseudonymization_scope (tenant_id, name, restore)
            VALUES ($1::uuid, 's-' || substr(md5(random()::text), 1, 12), 'normalized') RETURNING id),
     e AS (INSERT INTO pandokos.pseudonymization_entry (tenant_id, id, scope_id, kind, number, lookup, key_version, sealed)
            SELECT $1::uuid, pandokos.uuid_v7(), s.id, 'email', 1, decode(md5(random()::text), 'hex'), 1, decode(repeat('00', 61), 'hex') FROM s RETURNING id, scope_id)
SELECT id::text FROM e`,
				Update: `last_used_on = CURRENT_DATE - 1`,
			},
			"pseudonymization_person": {
				Insert: `WITH s AS (INSERT INTO pandokos.pseudonymization_scope (tenant_id, name, restore)
            VALUES ($1::uuid, 's-' || substr(md5(random()::text), 1, 12), 'normalized') RETURNING id),
     e AS (INSERT INTO pandokos.pseudonymization_entry (tenant_id, id, scope_id, kind, number, lookup, key_version, sealed)
            SELECT $1::uuid, pandokos.uuid_v7(), s.id, 'email', 1, decode(md5(random()::text), 'hex'), 1, decode(repeat('00', 61), 'hex') FROM s RETURNING id, scope_id)
INSERT INTO pandokos.pseudonymization_person (tenant_id, scope_id, external_id, number)
            SELECT $1::uuid, e.scope_id, 'p', 1 FROM e RETURNING id::text`,
				Update: `active = false`,
			},
			"pseudonymization_person_entry": {
				Insert: `WITH s AS (INSERT INTO pandokos.pseudonymization_scope (tenant_id, name, restore)
            VALUES ($1::uuid, 's-' || substr(md5(random()::text), 1, 12), 'normalized') RETURNING id),
     e AS (INSERT INTO pandokos.pseudonymization_entry (tenant_id, id, scope_id, kind, number, lookup, key_version, sealed)
            SELECT $1::uuid, pandokos.uuid_v7(), s.id, 'email', 1, decode(md5(random()::text), 'hex'), 1, decode(repeat('00', 61), 'hex') FROM s RETURNING id, scope_id),
     p AS (INSERT INTO pandokos.pseudonymization_person (tenant_id, scope_id, external_id, number)
            SELECT $1::uuid, e.scope_id, 'p', 1 FROM e RETURNING id)
INSERT INTO pandokos.pseudonymization_person_entry (tenant_id, person_id, form, position, entry_id)
SELECT $1::uuid, p.id, 0, 0, e.id FROM p, e RETURNING person_id::text`,
				Key:    "person_id",
				Update: `position = 1`,
			},
			"service_account": {
				Insert: `INSERT INTO pandokos.service_account (tenant_id, name) VALUES ($1::uuid, 'sa-' || substr(md5(random()::text), 1, 12)) RETURNING id::text`,
				Update: `description = 'changed'`,
			},
			"role_assignment": {
				Insert: `WITH sa AS (INSERT INTO pandokos.service_account (tenant_id, name)
            VALUES ($1::uuid, 'sa-' || substr(md5(random()::text), 1, 12)) RETURNING id)
INSERT INTO pandokos.role_assignment (tenant_id, service_account_id, role)
SELECT $1::uuid, sa.id, 'inference' FROM sa RETURNING id::text`,
				Update: `role = 'changed'`,
			},
			"virtual_key": {
				Insert: `WITH sa AS (INSERT INTO pandokos.service_account (tenant_id, name)
            VALUES ($1::uuid, 'sa-' || substr(md5(random()::text), 1, 12)) RETURNING id)
INSERT INTO pandokos.virtual_key (tenant_id, service_account_id, key_id, secret_hash)
SELECT $1::uuid, sa.id, 't' || translate(substr(md5(random()::text), 1, 16), '0189', 'ghij'),
       sha256(random()::text::bytea) FROM sa RETURNING id::text`,
				Update: `description = 'changed'`,
			},
			"tenant_data_key": {
				Insert: `INSERT INTO pandokos.tenant_data_key (tenant_id, kek_version, wrapped_key)
SELECT $1::uuid, v.id, decode(repeat('00', 61), 'hex') FROM pandokos.kek_version v WHERE v.state = 'active' RETURNING id::text`,
				Update: `wrapped_key = decode(repeat('11', 61), 'hex')`,
			},
			"provider_credential": {
				Insert: `INSERT INTO pandokos.provider_credential (tenant_id, provider, label, key_version, secret, fingerprint)
VALUES ($1::uuid, 'openai', 'c-' || substr(md5(random()::text), 1, 12), 1, decode(repeat('00', 61), 'hex'), md5(random()::text)) RETURNING id::text`,
				Update: `description = 'changed'`,
			},
			"connection": {
				Insert: `INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme)
VALUES ($1::uuid, 'c-' || substr(md5(random()::text), 1, 12), 'https://api.example.test', 'bearer') RETURNING id::text`,
				Update: `description = 'changed'`,
			},
			"connection_call": {
				Insert: `INSERT INTO pandokos.connection_call (tenant_id, request_id, connection_id, connection_name, actor_id, actor_name, key_id, method)
VALUES ($1::uuid, md5(random()::text), pandokos.uuid_v7(), 'crm', 'account', 'caller', 'key', 'GET') RETURNING id::text`,
				Update: `method = 'PUT'`,
			},
			"connection_credential": {
				Insert: `WITH c AS (INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme)
            VALUES ($1::uuid, 'c-' || substr(md5(random()::text), 1, 12), 'https://api.example.test', 'bearer') RETURNING id)
INSERT INTO pandokos.connection_credential (tenant_id, id, connection_id, key_version, sealed, fingerprint)
SELECT $1::uuid, pandokos.uuid_v7(), c.id, 1, decode(repeat('00', 61), 'hex'), md5(random()::text) FROM c RETURNING id::text`,
				Update: `hint = 'x'`,
			},
			"connection_grant": {
				Insert: `WITH c AS (INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme)
            VALUES ($1::uuid, 'c-' || substr(md5(random()::text), 1, 12), 'https://api.example.test', 'bearer') RETURNING id)
INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version)
SELECT $1::uuid, c.id, 1 FROM c RETURNING connection_id::text`,
				Key:    "connection_id",
				Update: `scope = 'x'`,
			},
			"connection_consent": {
				Insert: `WITH c AS (INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme)
            VALUES ($1::uuid, 'c-' || substr(md5(random()::text), 1, 12), 'https://api.example.test', 'bearer') RETURNING id)
INSERT INTO pandokos.connection_consent (tenant_id, connection_id, id, settings_version, application_version, state_hash, key_version, verifier_sealed, redirect_uri, expires_at)
SELECT $1::uuid, c.id, pandokos.uuid_v7(), 1, 1, sha256(random()::text::bytea), 1, decode(repeat('00', 61), 'hex'), 'https://broker.example.test/-/oauth/callback', now() FROM c RETURNING connection_id::text`,
				Key:    "connection_id",
				Update: `return_url = ''`,
			},
			"connection_revocation": {
				// A queued revocation names an application, which needs an organization with a key and a secret.
				Insert: `WITH o AS (INSERT INTO pandokos.organization (name, max_tenants) VALUES ('fx-' || substr(md5(random()::text), 1, 12), 10) RETURNING id),
     k AS (INSERT INTO pandokos.organization_kek (organization_id, version, kek_version, wrapped_key)
           SELECT o.id, 1, v.id, decode(repeat('ab', 61), 'hex') FROM o, pandokos.kek_version v WHERE v.state = 'active' RETURNING organization_id),
     s AS (INSERT INTO pandokos.organization_secret (organization_id, id, purpose, sealed, key_version)
           SELECT k.organization_id, gen_random_uuid(), 'fixture/secret', decode(repeat('00', 40), 'hex'), 1 FROM k RETURNING organization_id, id),
     a AS (INSERT INTO pandokos.organization_oauth_application (organization_id, id, name, base_url, authorization_url, token_url, client_id)
           SELECT s.organization_id, s.id, 'fixture', 'https://api.example.test', 'https://auth.example.test/a', 'https://auth.example.test/t', 'fixture' FROM s RETURNING id)
INSERT INTO pandokos.connection_revocation (tenant_id, id, connection_id, connection_name, application_id, application_version, key_version, token_id, token_sealed, refresh)
SELECT $1::uuid, pandokos.uuid_v7(), pandokos.uuid_v7(), 'crm', a.id, 1, 1, pandokos.uuid_v7(), decode(repeat('00', 61), 'hex'), true FROM a RETURNING id::text`,
				Update: `next_at = now()`,
			},
			"connection_service_account": {
				Insert: `WITH c AS (INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme)
            VALUES ($1::uuid, 'c-' || substr(md5(random()::text), 1, 12), 'https://api.example.test', 'bearer') RETURNING id),
     sa AS (INSERT INTO pandokos.service_account (tenant_id, name)
            VALUES ($1::uuid, 'sa-' || substr(md5(random()::text), 1, 12)) RETURNING id)
INSERT INTO pandokos.connection_service_account (tenant_id, connection_id, service_account_id)
SELECT $1::uuid, c.id, sa.id FROM c, sa RETURNING service_account_id::text`,
				Key:    "service_account_id",
				Update: `created_at = now()`,
			},
			"tenant_role": {
				Insert: `INSERT INTO pandokos.tenant_role (tenant_id, name, permissions) VALUES ($1::uuid, 'fixture-' || substr(md5(random()::text), 1, 12), ARRAY['member:read']) RETURNING id::text`,
				Update: `description = 'changed'`,
			},
			"audit_event": {
				Insert: `INSERT INTO pandokos.audit_event (tenant_id, actor_type, action, resource_type, outcome)
VALUES ($1::uuid, 'platform', 'test.fixture', 'test', 'success') RETURNING id::text`,
				Update: `reason = 'changed'`,
			},
			"audit_chain": {
				Insert: `INSERT INTO pandokos.audit_chain (tenant_id) VALUES ($1::uuid) RETURNING tenant_id::text`,
				Key:    "tenant_id",
				Update: `anchor_seq = 1`,
			},
			"usage_rollup": {
				Insert: `INSERT INTO pandokos.usage_rollup (tenant_id, hour, principal_kind, principal_id, key_id, provider, model, model_id,
                                       currency, price_source, outcome, credential, requests, input_tokens, output_tokens,
                                       cache_read_tokens, cache_write_tokens, reasoning_tokens, estimated_input_tokens,
                                       estimated_output_tokens, cost, cost_known, cost_unknown)
VALUES ($1::uuid, date_bin('1 hour', now(), '2000-01-01 00:00:00+00'), '', '', '', '', '', '', '', '', '', true,
        1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0) RETURNING tenant_id::text`,
				Key:    "tenant_id",
				Update: `requests = 2`,
			},
			"usage_rollup_state": {
				Insert: `INSERT INTO pandokos.usage_rollup_state (tenant_id, watermark) VALUES ($1::uuid, now()) RETURNING tenant_id::text`,
				Key:    "tenant_id",
				Update: `watermark = now()`,
			},
			"metadata_key_policy": {
				Insert: `INSERT INTO pandokos.metadata_key_policy (tenant_id, keys) VALUES ($1::uuid, ARRAY['team']) RETURNING id::text`,
				Update: `keys = ARRAY['project']`,
			},
			"usage_record": {
				Insert: `INSERT INTO pandokos.usage_record (tenant_id, id, started_at, request_id, principal_kind, principal_id,
                                   provider, api_family, operation, outcome, duration_ms, input_source,
                                   output_source, cost_status)
VALUES ($1, pandokos.uuid_v7(), now(), md5(random()::text), 'service_account', gen_random_uuid()::text,
        'openai', 'openai', 'chat.completions', 'ok', 1, 'none', 'none', 'none') RETURNING id::text`,
				Update: `model = 'changed'`,
			},
			"trusted_issuer": {
				Insert: `INSERT INTO pandokos.trusted_issuer (tenant_id, name, issuer, audience)
VALUES ($1::uuid, 'ti-' || substr(md5(random()::text), 1, 12),
        'https://' || substr(md5(random()::text), 1, 16) || '.example.test', 'aud-' || $1::uuid::text) RETURNING id::text`,
				Update: `description = 'changed'`,
			},
			"subject_mapping": {
				Insert: `WITH sa AS (INSERT INTO pandokos.service_account (tenant_id, name)
            VALUES ($1::uuid, 'sa-' || substr(md5(random()::text), 1, 12)) RETURNING id),
     ti AS (INSERT INTO pandokos.trusted_issuer (tenant_id, name, issuer, audience)
            VALUES ($1::uuid, 'ti-' || substr(md5(random()::text), 1, 12),
                    'https://' || substr(md5(random()::text), 1, 16) || '.example.test', 'aud-' || $1::uuid::text) RETURNING id)
INSERT INTO pandokos.subject_mapping (tenant_id, trusted_issuer_id, subject, service_account_id)
SELECT $1::uuid, ti.id, 'sub-' || substr(md5(random()::text), 1, 12), sa.id FROM sa, ti RETURNING id::text`,
				Update: `subject = 'changed'`,
			},
			"tenant_model_restriction": {
				Insert: `INSERT INTO pandokos.tenant_model_restriction (tenant_id, models) VALUES ($1::uuid, ARRAY['openai/gpt-4o']) RETURNING id::text`,
				Update: `models = ARRAY['openai/gpt-4o-mini']`,
			},
			"limit_rule": {
				Insert: `INSERT INTO pandokos.limit_rule (tenant_id, subject_kind, metric, limit_value)
VALUES ($1::uuid, 'tenant', 'requests_per_minute', 10) RETURNING id::text`,
				Update: `limit_value = 11`,
			},
			"limit_event": {
				Insert: `INSERT INTO pandokos.limit_event (tenant_id, kind, rule_id, rule_level, subject_kind, metric, period_start, period_end, percent, limit_value, observed)
VALUES ($1::uuid, 'threshold_reached', pandokos.uuid_v7(), 'tenant', 'tenant', 'tokens_per_day', date_trunc('day', now()), date_trunc('day', now()) + interval '1 day', 80, 10, 8) RETURNING id::text`,
				Update: `percent = 81`,
			},
			"tenant_price_version": {
				Insert: `WITH v AS (INSERT INTO pandokos.tenant_price_version (tenant_id, model_id, valid_from, currency)
           SELECT $1::uuid, m.id, now() + interval '1 hour' + random() * interval '1 hour', 'EUR'
             FROM pandokos.model m ORDER BY m.id LIMIT 1 RETURNING tenant_id, id),
     r AS (INSERT INTO pandokos.tenant_price_rate (tenant_id, price_version_id, category, rate)
           SELECT v.tenant_id, v.id, 'input', 1 FROM v RETURNING price_version_id)
SELECT r.price_version_id::text FROM r`,
				Update: `note = 'changed'`,
			},
			"membership": {
				Insert: `WITH u AS (INSERT INTO pandokos.app_user (sign_in, tenant_id) VALUES ('local', $1::uuid) RETURNING id)
INSERT INTO pandokos.membership (tenant_id, user_id) SELECT $1::uuid, u.id FROM u RETURNING id::text`,
				Update: `source = 'idp'`,
			},
			"membership_role": {
				Insert: `WITH u AS (INSERT INTO pandokos.app_user (sign_in, tenant_id) VALUES ('local', $1::uuid) RETURNING id),
     m AS (INSERT INTO pandokos.membership (tenant_id, user_id) SELECT $1::uuid, u.id FROM u RETURNING user_id)
INSERT INTO pandokos.membership_role (tenant_id, user_id, role) SELECT $1::uuid, m.user_id, 'tenant-admin' FROM m RETURNING id::text`,
				Update: `source = 'idp'`,
			},
			"outbox_stream": {
				Insert: `INSERT INTO pandokos.outbox_stream (tenant_id, last_seq) VALUES ($1::uuid, 1)
ON CONFLICT (tenant_id) DO UPDATE SET last_seq = pandokos.outbox_stream.last_seq + 1 RETURNING tenant_id::text`,
				Key:    "tenant_id",
				Update: `last_seq = 99`,
			},
			"outbox_event": {
				Insert: `INSERT INTO pandokos.outbox_event (tenant_id, seq, id, type, occurred_at, data)
SELECT $1::uuid, COALESCE(max(e.seq), 0) + 1, pandokos.uuid_v7(), 'io.pandokos.usage.recorded.v1', now(), '{}'::jsonb
  FROM pandokos.outbox_event e WHERE e.tenant_id = $1::uuid RETURNING id::text`,
				Update: `subject = 'changed'`,
			},
			"event_destination": {
				Insert: `INSERT INTO pandokos.event_destination (tenant_id, name, url, secret, secret_key_version)
VALUES ($1::uuid, 'ed-' || substr(md5(random()::text), 1, 12), 'https://hooks.example.test/in', decode(repeat('ab', 40), 'hex'), 1) RETURNING id::text`,
				Update: `description = 'changed'`,
			},
			"outbox_dead_letter": {
				Insert: `WITH d AS (INSERT INTO pandokos.event_destination (tenant_id, name, url, secret, secret_key_version)
           VALUES ($1::uuid, 'ed-' || substr(md5(random()::text), 1, 12), 'https://hooks.example.test/in', decode(repeat('ab', 40), 'hex'), 1) RETURNING id)
INSERT INTO pandokos.outbox_dead_letter (tenant_id, destination_id, seq, event_id, type, attempts, reason)
SELECT $1::uuid, d.id, 1, pandokos.uuid_v7(), 'io.pandokos.usage.recorded.v1', 1, 'status' FROM d RETURNING destination_id::text`,
				Key:    "destination_id",
				Update: `attempts = 2`,
			},
			"tenant_price_rate": {
				Insert: `WITH v AS (INSERT INTO pandokos.tenant_price_version (tenant_id, model_id, valid_from, currency)
           SELECT $1::uuid, m.id, now() + interval '1 hour' + random() * interval '1 hour', 'EUR'
             FROM pandokos.model m ORDER BY m.id LIMIT 1 RETURNING tenant_id, id),
     r AS (INSERT INTO pandokos.tenant_price_rate (tenant_id, price_version_id, category, rate)
           SELECT v.tenant_id, v.id, 'input', 1 FROM v RETURNING price_version_id)
SELECT r.price_version_id::text FROM r`,
				Key:    "price_version_id",
				Update: `rate = 2`,
			},
		},
		Organization: []OrganizationTable{
			{
				Table: "organization_tenant",
				Insert: `WITH t AS (INSERT INTO pandokos.tenant (name) VALUES ('fx-' || substr(md5(random()::text), 1, 12)) RETURNING id)
INSERT INTO pandokos.organization_tenant (tenant_id, organization_id) SELECT t.id, $1::uuid FROM t RETURNING tenant_id::text`,
				Key:    "tenant_id",
				Update: `organization_suspended_at = now()`,
				Access: map[string]string{
					"admin/platform": "SU", "worker/platform": "S",
					"admin/organization": "S", "worker/organization": "S",
					"gateway/tenant": "S", "admin/tenant": "S", "worker/tenant": "S",
				},
			},
			{
				Table: "organization_audit_event",
				Insert: `INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, action, resource_type, outcome)
VALUES ($1::uuid, 'platform', 'test.fixture', 'test', 'success') RETURNING id::text`,
				Update: `reason = 'changed'`,
				Access: map[string]string{"admin/platform": "I", "admin/organization": "SI"},
			},
			{
				Table:  "organization_audit_chain",
				Insert: `INSERT INTO pandokos.organization_audit_chain (organization_id) VALUES ($1::uuid) ON CONFLICT (organization_id) DO UPDATE SET organization_id = EXCLUDED.organization_id RETURNING organization_id::text`,
				Key:    "organization_id",
				Update: `anchor_seq = 1`,
				Access: map[string]string{"admin/organization": "S"},
			},
			{
				Table: "organization_key",
				Insert: `WITH a AS (INSERT INTO pandokos.organization_service_account (organization_id, name, roles)
VALUES ($1::uuid, 'fx-' || substr(md5(random()::text), 1, 12), ARRAY['organization-admin']) RETURNING id)
INSERT INTO pandokos.organization_key (organization_id, key_id, service_account_id, secret_hash)
SELECT $1::uuid, 'o' || translate(substr(md5(random()::text), 1, 16), '0189', 'ghij'), a.id, sha256(random()::text::bytea) FROM a RETURNING id::text`,
				Update: `revoked_at = now()`,
				Access: map[string]string{"admin/platform": "SI", "admin/organization": "SIU"},
			},
			{
				Table: "organization_service_account",
				Insert: `INSERT INTO pandokos.organization_service_account (organization_id, name, roles)
VALUES ($1::uuid, 'fx-' || substr(md5(random()::text), 1, 12), ARRAY['organization-auditor']) RETURNING id::text`,
				Update: `description = 'changed'`,
				Access: map[string]string{"admin/platform": "SI", "admin/organization": "SIU"},
			},
			{
				Table: "organization_issuer",
				Insert: `INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience)
VALUES ($1::uuid, 'fx-' || substr(md5(random()::text), 1, 12), 'https://fx-' || substr(md5(random()::text), 1, 12) || '.example', 'fixture') RETURNING id::text`,
				Update: `description = 'changed'`,
				Access: map[string]string{"admin/organization": "SIUD"},
			},
			{
				// One row of the organization (tenant_id null); the rows of a tenant are read in the session of the
				// tenant and are tested apart.
				Table: "identity_mapping",
				Insert: `WITH i AS (INSERT INTO pandokos.organization_issuer (organization_id, name, issuer, audience)
    VALUES ($1::uuid, 'fx-' || substr(md5(random()::text), 1, 12), 'https://fx-' || substr(md5(random()::text), 1, 12) || '.example', 'fixture') RETURNING id),
 a AS (INSERT INTO pandokos.organization_service_account (organization_id, name, roles)
    VALUES ($1::uuid, 'fx-' || substr(md5(random()::text), 1, 12), ARRAY['organization-auditor']) RETURNING id)
INSERT INTO pandokos.identity_mapping (organization_id, issuer_id, subject, organization_service_account_id)
SELECT $1::uuid, i.id, 'fx-' || substr(md5(random()::text), 1, 12), a.id FROM i, a RETURNING id::text`,
				Update: `description = 'changed'`,
				Access: map[string]string{"admin/organization": "SIUD"},
			},
			{
				Table: "organization_user",
				Insert: `WITH u AS (INSERT INTO pandokos.app_user (sign_in) VALUES ('local') RETURNING id)
INSERT INTO pandokos.organization_user (organization_id, user_id) SELECT $1::uuid, u.id FROM u RETURNING user_id::text`,
				Key:    "user_id",
				Update: `roles = ARRAY['organization-auditor']`,
				Access: map[string]string{"admin/platform": "S", "admin/organization": "SU"},
			},
			{
				Table: "organization_local_account",
				Insert: `WITH u AS (INSERT INTO pandokos.app_user (sign_in) VALUES ('local') RETURNING id),
 o AS (INSERT INTO pandokos.organization_user (organization_id, user_id) SELECT $1::uuid, u.id FROM u RETURNING user_id)
INSERT INTO pandokos.organization_local_account (organization_id, user_id, username, password_hash)
SELECT $1::uuid, o.user_id, 'fx-' || substr(md5(random()::text), 1, 12),
       '$argon2id$v=19$m=19456,t=2,p=1$' || repeat('A', 22) || '$' || repeat('A', 43) FROM o RETURNING user_id::text`,
				Key:    "user_id",
				Update: `must_change = false`,
				Access: map[string]string{"admin/platform": "SU", "admin/organization": "SU"},
			},
			{
				Table: "organization_kek",
				Insert: `INSERT INTO pandokos.organization_kek (organization_id, version, kek_version, wrapped_key)
SELECT $1::uuid, 1, v.id, decode(repeat('00', 61), 'hex') FROM pandokos.kek_version v WHERE v.state = 'active' RETURNING organization_id::text`,
				Key:      "organization_id",
				Update:   `state = 'retiring'`,
				Access:   map[string]string{"admin/platform": "SIU", "worker/platform": "SIU"},
				NoPolicy: "the platform holds the key: it is read and written in platform scope by the admin and worker roles, and a tenant's session gets its own organization's row through tenant_organization_kek",
			},
			{
				// Listed after organization_kek: the version 1 of the key of the organization is the one its fixture creates.
				Table: "organization_signin_provider",
				Insert: `INSERT INTO pandokos.organization_signin_provider (organization_id, issuer, client_id, client_secret, client_secret_key_version)
VALUES ($1::uuid, 'https://fixture.example', 'fixture', decode(repeat('00', 40), 'hex'), 1)
ON CONFLICT (organization_id) DO NOTHING RETURNING organization_id::text`,
				Key:    "organization_id",
				Update: `client_secret_key_version = 1`,
				Access: map[string]string{"admin/organization": "SIUD", "worker/organization": "SU"},
			},
			{
				// Listed after organization_kek: the version 1 of the key of the organization is the one its fixture creates.
				Table: "organization_secret",
				Insert: `INSERT INTO pandokos.organization_secret (organization_id, id, purpose, sealed, key_version)
VALUES ($1::uuid, gen_random_uuid(), 'fixture/secret', decode(repeat('00', 40), 'hex'), 1) RETURNING id::text`,
				Update: `key_version = 1`,
				Access: map[string]string{"admin/organization": "SIUD", "worker/organization": "SU"},
			},
			{
				// Listed after organization_secret: an application is under the id of its secret's record.
				Table: "organization_oauth_application",
				Insert: `WITH s AS (INSERT INTO pandokos.organization_secret (organization_id, id, purpose, sealed, key_version)
           VALUES ($1::uuid, gen_random_uuid(), 'fixture/secret', decode(repeat('00', 40), 'hex'), 1) RETURNING organization_id, id)
INSERT INTO pandokos.organization_oauth_application (organization_id, id, name, base_url, authorization_url, token_url, client_id)
SELECT s.organization_id, s.id, 'a-' || substr(md5(random()::text), 1, 12), 'https://api.example.test', 'https://auth.example.test/a', 'https://auth.example.test/t', 'fixture' FROM s RETURNING id::text`,
				Update: `description = 'changed'`,
				Access: map[string]string{"admin/organization": "SIUD", "worker/organization": "S"},
			},
			{
				// Listed after organization_secret: the destination is under the id of its secret's record.
				Table: "pseudonymization_organization_export",
				Insert: `WITH s AS (INSERT INTO pandokos.organization_secret (organization_id, id, purpose, sealed, key_version)
           VALUES ($1::uuid, gen_random_uuid(), 'fixture/secret', decode(repeat('00', 40), 'hex'), 1) RETURNING organization_id, id)
INSERT INTO pandokos.pseudonymization_organization_export (organization_id, id, endpoint, headers_set)
SELECT s.organization_id, s.id, 'https://collector.example.test', false FROM s ON CONFLICT (organization_id) DO NOTHING
RETURNING organization_id::text`,
				Key:    "organization_id",
				Update: `headers_set = true`,
				Access: map[string]string{"admin/organization": "SIUD", "worker/organization": "S", "gateway/tenant": "S", "admin/tenant": "S"},
			},
			{
				Table: "organization_user_identity",
				Insert: `WITH u AS (INSERT INTO pandokos.app_user (sign_in) VALUES ('oidc') RETURNING id),
 o AS (INSERT INTO pandokos.organization_user (organization_id, user_id) SELECT $1::uuid, u.id FROM u RETURNING user_id)
INSERT INTO pandokos.organization_user_identity (organization_id, user_id, issuer, subject)
SELECT $1::uuid, o.user_id, 'https://fixture.example', 'fx-' || substr(md5(random()::text), 1, 12) FROM o RETURNING user_id::text`,
				Key:    "user_id",
				Update: `subject = 'changed'`,
				Access: map[string]string{"admin/organization": "S"},
			},
			{
				Table: "organization_transit_key",
				Insert: `INSERT INTO pandokos.organization_transit_key (organization_id, name)
VALUES ($1::uuid, 'fx-' || substr(md5(random()::text), 1, 12)) RETURNING organization_id::text`,
				Key:      "organization_id",
				Update:   `destroyed_at = now()`,
				Access:   map[string]string{"admin/platform": "SI", "worker/platform": "SIU"},
				NoPolicy: "the platform holds the keys of the organizations in the key service: the record is read and written in platform scope by the admin and worker roles, and no organization's session reads it",
			},
			{
				Table: "model_organization_grant",
				Insert: `INSERT INTO pandokos.model_organization_grant (model_id, organization_id)
SELECT m.id, $1::uuid FROM pandokos.model m ORDER BY m.id LIMIT 1 RETURNING organization_id::text`,
				Key:    "organization_id",
				Update: `created_at = now()`,
				Access: map[string]string{"admin/platform": "SI", "admin/organization": "S"},
			},
			{
				Table: "platform_organization_limit",
				Insert: `INSERT INTO pandokos.platform_organization_limit (organization_id, metric, limit_value)
VALUES ($1::uuid, 'requests_per_day', 1000) RETURNING id::text`,
				Update: `limit_value = 2000`,
				Access: map[string]string{
					"admin/platform": "SIUD", "admin/organization": "S",
					"gateway/tenant": "S", "admin/tenant": "S", "worker/tenant": "S",
				},
			},
			{
				Table: "organization_limit_setting",
				Insert: `INSERT INTO pandokos.organization_limit_setting (organization_id, time_zone)
VALUES ($1::uuid, 'Europe/Rome') RETURNING organization_id::text`,
				Key:    "organization_id",
				Update: `time_zone = 'UTC'`,
				Access: map[string]string{
					"admin/platform": "SIUD", "admin/organization": "S", "worker/organization": "S",
					"gateway/tenant": "S", "admin/tenant": "S", "worker/tenant": "S",
				},
			},
			{
				// The rows of the fixture are defaults for the tenants of the organization (tenant_id null); the
				// erasure of a tenant removes the rows that name it, in the tenant's session, and is tested apart.
				Table: "organization_limit_rule",
				Insert: `INSERT INTO pandokos.organization_limit_rule (organization_id, metric, limit_value)
VALUES ($1::uuid, 'requests_per_day', 1000) ON CONFLICT DO NOTHING RETURNING id::text`,
				Update: `limit_value = 2000`,
				Access: map[string]string{
					"admin/organization": "SIUD",
					"gateway/tenant":     "S", "admin/tenant": "S", "worker/tenant": "S",
				},
			},
			{
				Table:  "organization_outbox_stream",
				Insert: `INSERT INTO pandokos.organization_outbox_stream (organization_id) VALUES ($1::uuid) ON CONFLICT (organization_id) DO UPDATE SET organization_id = EXCLUDED.organization_id RETURNING organization_id::text`,
				Key:    "organization_id",
				Update: `last_seq = 1`,
				Access: map[string]string{"admin/organization": "S", "worker/organization": "S"},
			},
			{
				Table: "organization_outbox_event",
				Insert: `INSERT INTO pandokos.organization_outbox_event (organization_id, type, data)
VALUES ($1::uuid, 'io.pandokos.organization.fixture.v1', '{}') RETURNING id::text`,
				Update: `subject = 'changed'`,
				Access: map[string]string{"admin/organization": "S", "worker/organization": "S"},
			},
			{
				// Listed after organization_kek: the version 1 of the key of the organization is the one its fixture creates.
				Table: "organization_event_webhook",
				Insert: `INSERT INTO pandokos.organization_event_webhook (organization_id, url, secret, secret_key_version)
VALUES ($1::uuid, 'https://fixture.example/events', decode(repeat('00', 40), 'hex'), 1)
ON CONFLICT (organization_id) DO NOTHING RETURNING organization_id::text`,
				Key:    "organization_id",
				Update: `next_attempt_at = now()`,
				Access: map[string]string{"admin/organization": "SIUD", "worker/organization": "SU"},
			},
		},
		SecurityDefiner: []string{"virtual_key_lookup", "virtual_key_directory_add", "record_auth_failure", "ensure_usage_partitions",
			"issuer_lookup", "platform_issuer_tenant_lookup", "record_token_auth_failure", "issuer_directory_sync", "platform_issuer_mapping_count",
			"delete_platform_issuer_limit_rules", "record_unlimited_traffic",
			"audit_seal_tenant", "audit_seal_platform", "platform_retention", "tenant_retention",
			"membership_guard", "membership_directory_sync", "user_tenants", "platform_role_assignment_guard", "platform_user_lookup",
			"kek_activate", "kek_retire", "tenant_deletion_holds", "tenant_erasure_step", "deleted_tenant_retention",
			"usage_record_outbox", "limit_event_outbox", "tenant_deletion_outbox", "kek_version_outbox", "event_destination_directory_sync",
			"connection_grant_event",
			"tenant_oauth_applications", "tenant_oauth_application", "oauth_application_client",
			"connection_consent_record", "connection_grant_revoke", "connection_revocation_take", "connection_revocation_finish", "connection_hygiene",
			"organization_oauth_application_connections",
			"pseudonymization_organization_export_changed",
			"outbox_relay_claim", "outbox_relay_state", "tenant_outbox_retention",
			"cell_other_tenants", "cell_organization_of", "cell_organization_holds", "cell_outside_organization",
			"organization_signin_user", "organization_signin_adopt_users",
			"audit_seal_organization", "organization_retention", "organization_key_lookup", "record_organization_auth_failure",
			"tenant_organization_kek", "tenant_organization_secret", "organization_kek_hold", "organization_kek_open", "organization_kek_stale", "organization_kek_usage", "organization_kek_retire",
			"organization_adopt_tenants", "organization_tenant_create", "organization_tenant_update", "organization_tenant_set_state",
			"organization_tenant_request_deletion", "organization_tenant_cancel_deletion", "organization_tenants",
			"organization_set_state", "organization_erase", "upgrade_complete",
			"platform_key_account_sync", "platform_keys_adopt", "organization_issuer_directory", "issuer_resolve", "organization_issuer_registration",
			"tenant_organization_issuers", "identity_mapping_guard", "identity_lookup", "record_organization_token_failure", "organization_support_open",
			"platform_issuer_convert", "organization_user_create", "organization_user_update", "organization_user_release", "organization_users",
			"organization_user_tenants", "identity_convert", "identity_legacy", "identity_split_pending",
			"organization_issuer_mapping_count", "limit_rule_identity", "limit_rule_identity_check",
			"tenant_organization", "organization_time_zones", "organization_known", "organization_outbox_sequence", "organization_outbox_retention",
			"organization_tenant_outbox", "organization_tenant_event", "organization_webhooks_due", "organization_session_kek",
			"tenant_is_closed", "platform_grant_revoke", "organization_grant_set", "organization_tenant_grants", "organization_usage_for_limits",
			"organization_usage_report", "platform_usage_report", "organization_ceiling_event", "governance_convert", "governance_purge",
			"pseudonymization_record_gateway_restoration", "pseudonymization_record_exempt_traffic"},
		Views:      []string{"provider_credential_metadata"},
		AppendOnly: []string{"audit_event", "platform_audit_event", "price_import", "usage_record", "limit_event", "outbox_event", "platform_outbox_event", "organization_audit_event"},
	}
}
