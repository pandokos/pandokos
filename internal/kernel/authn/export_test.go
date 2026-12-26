package authn

// WaitingForKeys is how many callers wait for the read of a virtual key that is not cached.
func WaitingForKeys(a *Authenticator) int { return a.reads.Waiting() }

// WaitingForTokens is how many callers wait for a read of the token path that is not cached: of the registration of an
// issuer, and of the account of an identity.
func WaitingForTokens(a *Authenticator) (registration, account int) {
	return a.regs.reads.Waiting(), a.principals.reads.Waiting()
}

// WithSecretOf is a well-formed key with the key ID of key and the secret of other.
func WithSecretOf(key, other string) string {
	prefix := key[:22] + other[22:checksumFrom]
	return prefix + checksum(prefix)
}
