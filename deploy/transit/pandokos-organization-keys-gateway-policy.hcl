# The key of each organization: the gateway only opens what the others sealed, next to pandokos-policy.hcl.
path "transit/decrypt/pandokos-org-*" { capabilities = ["update"] }
