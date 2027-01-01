package psadmin

import (
	"context"
	"maps"
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
)

// Catalogue is what the recognizer in use says it finds. Its maps and lists are only read.
type Catalogue struct {
	Digest               string // of everything an answer depends on
	Languages, Countries []string
	Kinds                map[string]KindInfo
}

// KindInfo says how well a kind is found, and where.
type KindInfo struct {
	Level     string   // "measured" or "declared"
	Measured  []string // pairs as it-IT
	Countries []string // none for a kind that is not national
}

// Catalogues gives the catalogue of the recognizer in use, false when none was read.
type Catalogues interface{ Catalogue() (Catalogue, bool) }

// installation is what is known of the recognizer now, and its catalogue when one is held.
func (s *Server) installation() (policy.Installation, Catalogue) {
	var c Catalogue
	in := policy.Installation{Configured: s.o.Catalogues != nil}
	if in.Configured {
		c, in.Held = s.o.Catalogues.Catalogue()
	}
	in.Kinds = make(map[string]bool, len(c.Kinds))
	for k, info := range c.Kinds {
		in.Kinds[k] = len(info.Countries) > 0
	}
	return in, c
}

// findable is why a policy cannot list the kind for a tenant of the country, "" when it can.
func findable(kind string, in policy.Installation, country string) string {
	return policy.Usable(&policy.Compiled{Kinds: []canon.Kind{canon.Kind(kind)}}, in, country)
}

// GetPseudonymizationKinds serves getPseudonymizationKinds.
func (s *Server) GetPseudonymizationKinds(ctx context.Context, in adminapi.GetPseudonymizationKindsInput) (*adminapi.PseudonymizationCatalogue, error) {
	noGate := func(context.Context) error { return nil }
	return serve(ctx, s, "get_kinds", in.Tenant, noGate, func(ctx context.Context, t tenant.ID) (*adminapi.PseudonymizationCatalogue, error) {
		inst, c := s.installation()
		out := &adminapi.PseudonymizationCatalogue{Recognizer: adminapi.PseudonymizationRecognizerStateNotConfigured,
			Digest: c.Digest, Languages: nonNil(c.Languages), Countries: nonNil(c.Countries),
			Kinds: []adminapi.PseudonymizationCatalogueKind{}}
		switch {
		case !inst.Configured:
			return out, nil
		case !inst.Held:
			out.Recognizer = adminapi.PseudonymizationRecognizerStateUnavailable
			return out, nil
		}
		out.Recognizer = adminapi.PseudonymizationRecognizerStateAvailable
		settings, err := s.o.Store.Settings(ctx, t)
		if err != nil {
			return nil, err
		}
		for _, k := range slices.Sorted(maps.Keys(c.Kinds)) {
			info := c.Kinds[k]
			out.Kinds = append(out.Kinds, adminapi.PseudonymizationCatalogueKind{Kind: k,
				Level: adminapi.PseudonymizationKindLevel(info.Level), Measured: info.Measured, Countries: info.Countries,
				Listable: findable(k, inst, settings.Country) == ""})
		}
		return out, nil
	})
}
