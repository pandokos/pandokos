package vault

import "github.com/pandokos/pandokos/internal/kernel/secret"

// The names of the providers, as the key versions record them.
const (
	providerLocal   = "local"
	providerTransit = "transit"
)

// ProviderSettings are what BuildProviders needs, as plain values the caller takes from the configuration
// (the vault imports no configuration). The transit options carry the transport the caller made through the
// egress guard.
type ProviderSettings struct {
	Active     string          // the provider that wraps: "local" or "transit"
	LocalKey   secret.Secret   // the key that wraps when Active is local
	UnwrapKeys []secret.Secret // the keys that only unwrap
	Transit    *TransitOptions // nil without a transit provider
}

// Providers are the key providers a configuration describes.
type Providers struct {
	Provider KeyProvider      // what wraps and unwraps: one provider or a router
	Transit  *TransitProvider // nil without a transit provider; the caller starts it
	Local    *LocalProvider   // nil without a key file or unwrap key files
	// UnwrapOnly is the name of the provider that only unwraps ("local", "transit" or "").
	UnwrapOnly string
}

// BuildProviders builds the providers of the settings (sprint 12.1, section 5.7), as serve does for its own.
// Nothing is started.
func BuildProviders(s ProviderSettings) (*Providers, error) {
	kp := &Providers{}
	var err error
	switch {
	case s.Active == providerLocal:
		kp.Local, err = NewLocalProvider(s.LocalKey, s.UnwrapKeys...)
	case len(s.UnwrapKeys) > 0:
		kp.Local, err = NewLocalProvider(s.UnwrapKeys[0], s.UnwrapKeys[1:]...)
	}
	if err != nil {
		return nil, err
	}
	if s.Transit != nil {
		if kp.Transit, err = NewTransitProvider(*s.Transit); err != nil {
			return nil, err
		}
	}
	var active, other KeyProvider
	if s.Active == providerTransit {
		active = kp.Transit
		if kp.Local != nil {
			other, kp.UnwrapOnly = kp.Local, providerLocal
		}
	} else {
		active = kp.Local
		if kp.Transit != nil {
			other, kp.UnwrapOnly = kp.Transit, providerTransit
		}
	}
	if other == nil {
		kp.Provider = active
		return kp, nil
	}
	if kp.Provider, err = NewRouter(active, other); err != nil {
		return nil, err
	}
	return kp, nil
}
