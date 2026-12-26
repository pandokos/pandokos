package config

import (
	"crypto/tls"
	"time"
)

// The classes of a pair of files that a running listener does not take.
const (
	ListenerPairUnreadable  = "unreadable"     // a file is missing, cannot be read or is too large
	ListenerPairInvalid     = "invalid_pair"   // not PEM, cut short, or a key that is not the certificate's
	ListenerPairExpired     = "expired"        // the certificate's validity is over
	ListenerPairNotYetValid = "not_yet_valid"  // the certificate's validity has not begun
	ListenerPairOpen        = "open_to_others" // others can access the key file, and security.strict_secret_files is on
)

// ReadListenerPair reads the certificate and the key of a listener again, for a process that runs. It takes what
// the start takes; anything else gives no pair and the class of the refusal, which holds nothing of the files.
func (c *Config) ReadListenerPair(t *ListenerTLS) (*tls.Certificate, string) {
	certPEM, msg := readLimited(t.CertFile)
	if msg != "" {
		return nil, ListenerPairUnreadable
	}
	keyPEM, msg, open := readPrivateLimited(t.KeyFile, c.Security.StrictSecretFiles)
	switch {
	case open:
		return nil, ListenerPairOpen
	case msg != "":
		return nil, ListenerPairUnreadable
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil || pair.Leaf == nil {
		return nil, ListenerPairInvalid
	}
	switch now := time.Now(); {
	case now.Before(pair.Leaf.NotBefore):
		return nil, ListenerPairNotYetValid
	case now.After(pair.Leaf.NotAfter):
		return nil, ListenerPairExpired
	}
	return &pair, ""
}
