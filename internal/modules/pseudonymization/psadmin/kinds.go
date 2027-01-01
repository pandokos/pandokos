package psadmin

import (
	"context"
	"maps"
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// Catalogues gives the catalogue of the recognizer in use, false when none was read. Its maps and lists are only
// read. The client of the recognizer is one.
type Catalogues interface {
	Catalogue() (recognizer.Catalogue, bool)
}

// installation is what is known of the recognizer now, and its catalogue when one is held.
func (s *Server) installation() (policy.Installation, recognizer.Catalogue) {
	var c recognizer.Catalogue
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

// languages are those of the catalogue, sorted.
func languages(c recognizer.Catalogue) []string { return slices.Sorted(maps.Keys(c.Languages)) }

// GetPseudonymizationKinds serves getPseudonymizationKinds.
func (s *Server) GetPseudonymizationKinds(ctx context.Context, in adminapi.GetPseudonymizationKindsInput) (*adminapi.PseudonymizationCatalogue, error) {
	noGate := func(context.Context) error { return nil }
	return serve(ctx, s, "get_kinds", in.Tenant, noGate, func(ctx context.Context, t tenant.ID) (*adminapi.PseudonymizationCatalogue, error) {
		inst, c := s.installation()
		out := &adminapi.PseudonymizationCatalogue{Recognizer: adminapi.PseudonymizationRecognizerStateNotConfigured,
			Digest: c.Digest, Languages: nonNil(languages(c)), Countries: nonNil(c.Countries),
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
			var measured []string
			for _, p := range info.Measured {
				measured = append(measured, p.Language+"-"+p.Country)
			}
			out.Kinds = append(out.Kinds, adminapi.PseudonymizationCatalogueKind{Kind: k,
				Level: adminapi.PseudonymizationKindLevel(info.Level), Measured: measured, Countries: info.Countries,
				Listable: findable(k, inst, settings.Country) == ""})
		}
		return out, nil
	})
}
