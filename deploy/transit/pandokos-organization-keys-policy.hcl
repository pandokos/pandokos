# The key of each organization (vault.kek.transit.organization_keys): administration and worker, next to pandokos-policy.hcl.
# A key is made with `update`: the path has no existence check, so `create` is not needed (and encrypt never makes a key).
# Limit: `update` on the key path also lets this token rotate, trim and configure a key of the prefix (configure is needed:
# deletion_allowed). A deny on .../rotate and .../trim cannot be written: OpenBao and Vault give the rule with the longest
# literal prefix the priority, `*` is only a suffix, and a `+` segment ranks below the grant. See ADR 0097 point 2.
path "transit/keys/pandokos-org-*"    { capabilities = ["update", "read", "delete"] }
path "transit/encrypt/pandokos-org-*" { capabilities = ["update"] }
path "transit/decrypt/pandokos-org-*" { capabilities = ["update"] }
