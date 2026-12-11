package vault

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// ErrKeyReplaced means the configured key-encryption key version was replaced: a newer version
// is active and this one only unwraps (ADR 0068).
var ErrKeyReplaced = errors.New("vault: the configured key-encryption key version was replaced")

// Activate retires the versions that wrap no data key, checks that the provider holds every
// active or retiring version and makes the provider's active version the active one (§5.8). It
// returns the version and what the database did with it ("activated" or "unchanged").
//
// A version that was replaced never comes back: the database refuses it and Activate answers
// ErrKeyReplaced, naming the configured version and the one that replaced it.
func Activate(ctx context.Context, admin, worker *store.DB, p KeyProvider) (version, result string, err error) {
	// 0 and 1. The provider proves itself, and a replaced version is refused, before anything is written; then an
	// unused old version is retired, so that it never blocks a start. 2. Every version the database still needs
	// is provided.
	if version, _, err = verify(ctx, admin, worker, p); err != nil {
		return "", "", err
	}
	// 3. The configured key becomes the active one.
	if result, err = ActivateVersion(ctx, admin, p, version); err != nil {
		return "", "", err
	}
	return version, result, nil
}

// activeVersion reads the active version, or "" when it cannot be read.
func activeVersion(ctx context.Context, db *store.DB) string {
	var active string
	_ = db.Platform(ctx, func(c context.Context, tx store.Tx) error {
		rows, err := queries.New(tx).ListKEKVersions(c)
		for _, r := range rows {
			if r.State == stateActive {
				active = r.ID
			}
		}
		return err
	})
	return active
}

// replacedError is ErrKeyReplaced with the two versions, which are identifiers and not keys.
type replacedError struct{ configured, active string }

func (e *replacedError) Error() string {
	if strings.HasPrefix(e.configured, "local-") && (e.active == "" || strings.HasPrefix(e.active, "local-")) {
		if e.active == "" {
			return fmt.Sprintf("the configured key-encryption key version %s was replaced; set vault.kek.local.key_file to the key of the active version", e.configured)
		}
		return fmt.Sprintf("the configured key-encryption key version %s was replaced by %s; set vault.kek.local.key_file to the key of %s", e.configured, e.active, e.active)
	}
	if e.active == "" {
		return fmt.Sprintf("the configured key-encryption key version %s was replaced; configure the provider of the active version as vault.kek.provider", e.configured)
	}
	return fmt.Sprintf("the configured key-encryption key version %s was replaced by %s; configure the provider of %s as vault.kek.provider", e.configured, e.active, e.active)
}

func (e *replacedError) Is(target error) bool { return target == ErrKeyReplaced }

// ProvidersInUse returns the names of the providers that own an active or retiring key version:
// the providers the database still needs to unwrap data keys.
func ProvidersInUse(ctx context.Context, db *store.DB) (map[string]bool, error) {
	rows, err := listVersions(ctx, db)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, r := range rows {
		if r.State != stateRetired {
			out[r.Provider] = true
		}
	}
	return out, nil
}

// Verify is the start of a process that does not activate (sprint 8.2, section 5.7): it probes the provider
// and checks, on the process's own pool, that the provider holds every active or retiring version. state is
// "not-attempted" (a process without the admin role, the version is known to the database) or "pending" (the
// version is not known to the database yet: activation is the admin's and may not have happened). A replaced
// version is ErrKeyReplaced in every role.
func Verify(ctx context.Context, db *store.DB, p KeyProvider) (version, state string, err error) {
	return verify(ctx, db, nil, p)
}

// VerifyAndRetire is Verify for a process with the worker role: between the probe and the check it retires, on
// the worker's pool, the versions that wrap no data key, as Activate does, so that an unused old version never
// blocks a start.
func VerifyAndRetire(ctx context.Context, db, worker *store.DB, p KeyProvider) (version, state string, err error) {
	return verify(ctx, db, worker, p)
}

func verify(ctx context.Context, db, worker *store.DB, p KeyProvider) (version, state string, err error) {
	if version, err = Probe(ctx, p); err != nil {
		return "", "", err
	}
	if worker != nil {
		// A replaced version is refused before anything is written, so that a refusal leaves no trace.
		rows, err := listVersions(ctx, db)
		if err != nil {
			return "", "", err
		}
		if err := replacedIn(rows, version); err != nil {
			return "", "", err
		}
		if err := retireUnused(ctx, worker); err != nil {
			return "", "", err
		}
	}
	version, known, err := checkVersionsKnown(ctx, db, p, version)
	if err != nil {
		return "", "", err
	}
	if !known {
		return version, StatePending, nil
	}
	return version, StateNotAttempted, nil
}

// The states Verify reports, as the line "vault ready" names them in kek_activation.
const (
	StateNotAttempted = "not-attempted"
	StatePending      = "pending"
)

// retireUnused is step 1 of Activate: the worker retires the versions that wrap no data key.
func retireUnused(ctx context.Context, worker *store.DB) error {
	err := worker.Platform(ctx, func(c context.Context, tx store.Tx) error {
		_, err := queries.New(tx).RetireKEKVersions(c)
		return err
	})
	if err != nil {
		return fmt.Errorf("vault: cannot retire the unused key versions: %w", err)
	}
	return nil
}

// ActivateVersion is step 3 of Activate, for a process with the admin role that did the other steps with
// Verify: the configured version becomes the active one ("activated" or "unchanged").
func ActivateVersion(ctx context.Context, admin *store.DB, p KeyProvider, version string) (result string, err error) {
	err = admin.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		result, err = queries.New(tx).ActivateKEKVersion(c, queries.ActivateKEKVersionParams{ID: version, Provider: p.Name()})
		return err
	})
	if err == nil {
		return result, nil
	}
	if store.ErrorConstraint(err) == "kek_version_replaced" {
		return "", &replacedError{configured: version, active: activeVersion(ctx, admin)}
	}
	return "", fmt.Errorf("vault: cannot activate the key-encryption key version: %w", err)
}
