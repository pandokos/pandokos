package main

const usage = `Usage: pandokos <command> [flags]

Commands:
  serve [--config FILE] [--role LIST]
                                   Start the server; roles: gateway, admin, worker (default all)
  migrate [--config FILE]          Apply pending schema migrations, then exit
  migrate --rolling-only [--config FILE]
                                   As migrate, but apply nothing and exit 3 when a pending migration cannot
                                   roll: it needs a binary of its own schema version
  migrate status [--config FILE]   Show applied and pending migrations, then exit
  init [--config FILE] [--ttl DURATION] [--description TEXT] [--key-out FILE] [--recover] [--admin-username NAME] [--password-out FILE]
                                   Issue the bootstrap platform key, then exit; with
                                   --admin-username also create the first administrator
  user reset-password USERNAME [--config FILE] [--password-out FILE]
                                   Give a local account a new generated password, then exit
  user unlock USERNAME [--config FILE]
                                   Remove the lock of a local account, then exit
  upgrade status [--config FILE]   Show where the upgrade stands: the schema, the completed upgrade, the data keys
                                   not yet under an organization key, and the custom roles with the name of a
                                   built-in role
  upgrade complete [--config FILE] Declare that no binary of the previous release runs any more; from then on
                                   data keys are wrapped by organization keys (there is no way back)
  whoami                           Show the identity of the key in use
  tenant list|create|get|update|suspend|reactivate
  tenant delete TENANT --reason R --confirm-name NAME
  tenant deletion get|cancel|list|audit-head|audit-export|verify
  kek-version list
  kek list|rotate --organization ORG
  organization list|get|create|update|suspend|reactivate|delete|administrator
  organization grants list|grant|revoke --tenant T MODEL
  organization limits list|create|get|update|delete
  organization platform-limits list
  organization usage report|export [--from T --to T] [--period P]
  organization key list|create|revoke
  organization audit list|head|export
  organization signin-provider show|set|delete
  organization pseudonymization-export get|set|delete
  organization events export [--after N] [--limit N] [--out FILE]
  organization webhook show|set|rotate-secret|delete
  service-account list|create|get|update|disable|enable
  key list|create|get|revoke
  platform-key list|create|get|revoke
  credential list|create|get|update|replace|disable|enable|set-default|revoke|delete
  tenant-credential list|get|disable|revoke
  connection list|get|create|update|delete|set-credential|revoke-credential|consent|revoke-consent|applications
  connection calls --tenant T [--connection N] [--service-account ID] [--request-id R] [--from T --to T]
  tenant-connection list|get|disable|revoke
  pseudonymization protect|restore|check|register|remove|erase|retire [--file FILE]
  pseudonymization scope list|describe|configure
  pseudonymization settings get|update
  pseudonymization kinds
  pseudonymization policy list|get|content|apply|delete
  pseudonymization account list|get|bind|exempt|clear
  provider list|create|get|update|delete
  endpoint list|create|get|update|delete
  model list|create|get|update|delete|grants|grant|revoke
  price list|override|delete|clear-override
  price-import list|get|run
  price-list lists|list|get|set|delete|currency get|currency set
  tenant-model list
  model-restriction get|set|clear
  capability check --provider P --model M
  usage list [--from T] [--to T] [--provider P]
  usage report [--month YYYY-MM] [--period day|month|total] [--group-by DIMS]
  usage export [--from T] [--to T] [--format ndjson|csv] [--out FILE]
  metadata-keys get|set|clear
  audit list|head|export|verify
  platform-audit list|head|export|verify
  token-issuer list|get
  subject-mapping list|create|get|delete
  platform-issuer list|create|get|update|delete
  platform-service-account list|create|get|update|disable|enable
  platform-subject-mapping list|create|get|delete
  organization-service-account list|create|get|update|disable|enable
  organization-issuer list|create|get|update|delete
  organization-subject-mapping list|create|get|delete
  organization-user list|create|get|update|disable|enable|unlock|reset-password|revoke-sessions|set-membership|remove-membership
  organization-support list|open|get|close
  organization-credential list|get|disable|revoke
  organization-connection list|get|disable|revoke
  organization oauth-application list|get|set|delete|connections
  limit list|create|get|update|delete|organization|events|usage
  limit time-zone get|set --tenant T
  platform-limit list|create|get|update|delete
  platform-limit time-zone show|set --organization ORG
  platform usage report|export [--organization ORG] [--from T --to T] [--period P]
  platform-user list|create|get|update|disable|enable|reset-password|unlock|revoke-sessions
  member list|add|get|update|remove|disable|enable|reset-password|unlock|revoke-sessions
  permission list
  role builtin|list|create|get|update|deactivate|activate|delete
  event-destination list|create|get|update|delete|rotate-secret|test|rewind|dead-letters|replay
  event export --tenant ID [--after N] [--limit N] [--type T] [--out FILE]
  event schema [TYPE]              Print the JSON Schema of an event type (needs no server)
  platform-event export [--after N] [--limit N] [--type T] [--out FILE]
  tenant-support open|list|get|close
  support-action list|get|end
                                   Administer through the administration API;
                                   "pandokos <command> --help" lists the flags
  export (--platform | --organization ID | --tenant ID) [--out FILE]
                                   Write the configuration as a declarative document
  apply --file FILE (--platform | --organization ID | --tenant ID) [--dry-run] [--secrets-out DIR]
                                   Create and update what a document lists; never deletes
  tenant-export --tenant ID --out DIR [--usage-from T]
                                   Write the tenant's own data to a new directory, through the API
  tenant-export schema             Print the JSON Schema of the export (needs no server)
  organization-move export|rewrap|import|verify|release
                                   Move a suspended organization and its tenants to another cell: a bundle
                                   directory, then its removal at the source; "pandokos organization-move help"
                                   lists the flags
  import-prices [--config FILE] (--file FILE | --embedded) [--dry-run]
                                   Import a price dataset from a file or the embedded snapshot, then exit
  kek generate --out FILE          Write a new key-encryption key to a new file (mode 0600)
  kek check [--config FILE] [--organization-keys]
                                   Check the key provider of the configuration: the provider that
                                   wraps, its version, the versions the key service unwraps; writes nothing;
                                   --organization-keys also tries the key of an organization (made and destroyed)
  config check [--config FILE] [--for serve|migrate|init] [--role LIST]
                                   Load and validate the configuration, then exit
  version                          Print the version
  help                             Print this text

The configuration file is --config, else the PANDOKOS_CONFIG environment variable, else
none (defaults and environment variables only).
API commands read PANDOKOS_CLI_SERVER, PANDOKOS_CLI_KEY_FILE and PANDOKOS_CLI_CA_FILE.
`
