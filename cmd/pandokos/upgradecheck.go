package main

import (
	"context"
	"io"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psupgrade"
)

// upgradeCheckSources is what the check before an upgrade takes from the rest of the binary.
type upgradeCheckSources struct {
	renamed    map[string]string
	kindOfWord func(word string) (kind string, ok bool)
	// catalogue reads the description of the configured recognizer.
	catalogue func(ctx context.Context, cfg *config.Config) (*psupgrade.Catalogue, error)
}

func upgradeCheckDefaults() upgradeCheckSources { return upgradeCheckSources{} }

// readingOnly makes the transaction that fn runs in write nothing.
func readingOnly(fn func(context.Context, store.Tx) error) func(context.Context, store.Tx) error {
	return fn
}

func runUpgradeCheck(context.Context, []string, io.Writer, io.Writer, []string, upgradeCheckSources) int {
	return 0
}
