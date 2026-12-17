# The key of each organization (vault.kek.transit.organization_keys): administration and worker, next to pandokos-policy.hcl.
# A key is made with `update`: the path has no existence check, so `create` is not needed (and encrypt never makes a key).
path "transit/keys/pandokos-org-*"    { capabilities = ["update", "read", "delete"] }
path "transit/encrypt/pandokos-org-*" { capabilities = ["update"] }
path "transit/decrypt/pandokos-org-*" { capabilities = ["update"] }
