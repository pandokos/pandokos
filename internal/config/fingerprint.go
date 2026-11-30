package config

// Fingerprint returns, for every key of scope installation, the first 16 hexadecimal characters of the
// SHA-256 of the key name and its effective value: what the instances publish so that they can tell
// that they disagree (sprint 8.1, section 5.14). Values of secrets are never read.
//
// Scaffolding: it returns nothing yet.
func Fingerprint(c *Config) map[string]string {
	_ = c
	return nil
}

// FingerprintDigest returns one digest of a whole fingerprint, equal for equal maps whatever the order
// they were built in.
//
// Scaffolding: it returns nothing yet.
func FingerprintDigest(m map[string]string) string {
	_ = m
	return ""
}
