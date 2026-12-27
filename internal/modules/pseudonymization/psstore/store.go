package psstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/queries"
)

const (
	// tries is how often a read, or a set of locks, is tried when what it reads changes under it.
	tries = 3
	// writeTries is how often a write is run when a unique constraint refuses it.
	writeTries = 2
	// maxScopes is the number of scope rows a tenant may hold, erased ones included.
	maxScopes         = 1_000_000
	defaultDataKeyTTL = 5 * time.Minute
)

// The refusals of the store. None of them holds a text of the caller.
var (
	// ErrBusy is a scope that another transaction keeps changing or locking: the caller repeats the call.
	ErrBusy = errors.New("psstore: the scope is busy")
	// ErrChanged is an entry that a call used and that was deleted meanwhile: the call is computed again.
	ErrChanged = errors.New("psstore: an entry the call used was deleted")
	// ErrNotFound is a name with no scope, where one is needed.
	ErrNotFound = errors.New("psstore: no such scope")
	// ErrTenantLimit is a tenant that holds its maximum number of scopes.
	ErrTenantLimit = errors.New("psstore: the tenant holds its maximum number of scopes")
	// ErrGroupLimit is a retirement that would make a group of more than MaxGroup scopes.
	ErrGroupLimit = errors.New("psstore: the group would hold too many scopes")
	// ErrInvalidState is a change that the state of the scope or of the settings does not allow.
	ErrInvalidState = errors.New("psstore: not allowed in this state")
	// ErrIntegrity is a stored value that does not open, or that is not the value of the row that holds it.
	ErrIntegrity = errors.New("psstore: a stored value is not readable")
	// ErrUnavailable is a data key or a key service that cannot be used now.
	ErrUnavailable = errors.New("psstore: the keys are not available")

	errStale = errors.New("psstore: changed since it was read")
)

// RetiredError is a write under the name of a retired scope. Successor is the name to use instead.
type RetiredError struct{ Successor string }

// Error holds no name.
func (*RetiredError) Error() string { return "psstore: the scope is retired" }

// Options are what a Store is built from. A process without the worker's retention leaves nothing out; the worker
// needs DB alone.
type Options struct {
	DB   *store.DB
	Keys *vault.Keyring
	// Lists are the name lists of the states the store builds; nil loads the built-in ones when the first is built.
	Lists  *names.Lists
	Logger *slog.Logger // discards when nil
	// DataKeyTTL is the lifetime of an opened data key in the cache; 5 minutes when zero.
	DataKeyTTL time.Duration
	// LockWait, when set, is told how long each wait for the lock of a scope took.
	LockWait func(context.Context, time.Duration)
}

// Store keeps the vault.
type Store struct {
	db       *store.DB
	lists    *names.Lists
	log      *slog.Logger
	lockWait func(context.Context, time.Duration)

	sealer   *vault.Sealer
	unsealer *vault.Unsealer
	// Those of the headers of the export, which have a domain of their own.
	exportSealer   *vault.Sealer
	exportUnsealer *vault.Unsealer
	keys           *vault.Keyring // for the secrets of organizations; nil without keys
	keysErr        error          // why the store can neither seal nor open

	// The seams of the tests of this package.
	afterRows func() // between the statements of a read
	noLock    bool
}

// domain is the key domain of the vault.
func domain() (vault.Domain, error) { return vault.NewDomain("pseudonymization", "token-vault") }

// New returns a Store. Without keys it can neither seal nor open, and serves the retention and the settings.
func New(o Options) *Store {
	s := &Store{db: o.DB, lists: o.Lists, log: o.Logger, lockWait: o.LockWait}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	ttl := o.DataKeyTTL
	if ttl == 0 {
		ttl = defaultDataKeyTTL
	}
	d, err := domain()
	if err == nil {
		s.sealer, err = vault.NewSealer(o.Keys, d)
	}
	if err == nil {
		s.unsealer, err = vault.NewUnsealer(vault.UnsealerOptions{Domain: d, DB: o.DB, Keyring: o.Keys, Logger: s.log, DataKeyTTL: ttl})
	}
	var headers vault.Domain
	if err == nil {
		headers, err = headersDomain()
	}
	if err == nil {
		s.exportSealer, err = vault.NewSealer(o.Keys, headers)
	}
	if err == nil {
		s.exportUnsealer, err = vault.NewUnsealer(vault.UnsealerOptions{Domain: headers, DB: o.DB, Keyring: o.Keys, Logger: s.log, DataKeyTTL: ttl})
	}
	if err != nil {
		s.sealer, s.unsealer, s.keysErr = nil, nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
		s.exportSealer, s.exportUnsealer = nil, nil
	} else {
		s.keys = o.Keys
	}
	return s
}

// Invalidate forgets what a notification of the database says is stale: the key of a tenant, or every key.
func (s *Store) Invalidate(payload string) {
	switch {
	case s.unsealer == nil, payload == "platform", payload == "issuers", strings.HasPrefix(payload, "probe:"),
		payload == "catalog", strings.HasPrefix(payload, "catalog:"), payload == "limits", strings.HasPrefix(payload, "limits:"),
		strings.HasPrefix(payload, "pseudonymization:"), // a policy or a binding changed: no key did
		strings.HasPrefix(payload, "organization:"):     // nor did a data key: the keyring has the keys of an organization
		return
	case strings.HasPrefix(payload, "vault:"), strings.HasPrefix(payload, "tenant:"):
		_, id, _ := strings.Cut(payload, ":")
		if tid, err := tenant.ParseID(id); err == nil {
			s.unsealer.Invalidate(tid)
			s.exportUnsealer.Invalidate(tid)
			return
		}
	}
	s.Flush()
}

// Flush forgets every key.
func (s *Store) Flush() {
	if s.unsealer != nil {
		s.unsealer.Flush()
		s.exportUnsealer.Flush()
	}
}

// Warm loads the key of the tenant into the cache, so that no transaction that holds a lock waits for the key
// service. A tenant with no data key has nothing to load, and a failure shows where the key is used.
func (s *Store) Warm(ctx context.Context, t tenant.ID) {
	if s.unsealer != nil {
		_, _ = s.unsealer.Fingerprint(ctx, t, 1, secret.New("warm"))
	}
}

// Meta is what a read says about a scope besides its content.
type Meta struct {
	ID      string
	Version int64
	Exists  bool
	// Erased is a scope that was erased whole and not used again: it has no clear name.
	Erased bool
	// RetiredInto is the identifier of the successor of a retired scope, and Successor its name.
	RetiredInto, Successor string
	Entries, People        int
	// Name is empty for an erased scope.
	Name string
	// Labels are those of the values of the kind "other"; Restore and Check give them.
	Labels []string

	loaded *loaded
}

// Retired is the refusal of a write under the name of the scope, nil when it is not retired.
func (m Meta) Retired() error {
	if m.RetiredInto == "" {
		return nil
	}
	return &RetiredError{Successor: m.Successor}
}

type scopeRow = queries.FindScopesRow

func metaOf(r scopeRow) Meta {
	m := Meta{ID: r.ID.String(), Version: r.Version, Exists: true, Erased: r.Name == nil,
		Entries: int(r.Entries), People: int(r.People)}
	if r.Name != nil {
		m.Name = *r.Name
	}
	if r.RetiredInto.Valid {
		m.RetiredInto = r.RetiredInto.String()
		if r.Successor != nil {
			m.Successor = *r.Successor
		}
	}
	return m
}

func modeOf(restore string) canon.Mode {
	if restore == "exact" {
		return canon.Exact
	}
	return canon.Normalized
}

func restoreOf(m canon.Mode) string {
	if m == canon.Exact {
		return "exact"
	}
	return "normalized"
}

func uuidOf(s string) queries.UUID {
	var u queries.UUID
	_ = u.Scan(s) // a text that is no identifier gives the null one, which names no row
	return u
}

// translate gives the errors of a transaction the store's own.
func translate(err error) error {
	switch store.SQLState(err) {
	case "55P03", "40P01": // a lock not obtained in time; a deadlock, of which nothing was written
		return fmt.Errorf("%w: %w", ErrBusy, err)
	}
	return err
}

// repeatedly runs a transaction of a tenant again while what it read changed under it, and once more when a unique
// constraint refused it.
func (s *Store) repeatedly(ctx context.Context, run func() error) error {
	stale, unique := 0, 0
	for {
		err := run()
		if errors.Is(err, errStale) {
			if stale++; stale < tries {
				continue
			}
			return ErrBusy
		}
		if kind, constraint, ok := store.ConstraintViolation(err); ok && kind == "unique" {
			if unique++; unique < writeTries {
				continue
			}
			s.log.WarnContext(ctx, "pseudonymization write repeated", "request_id", admin.RequestID(ctx), "constraint", constraint)
			return ErrBusy
		}
		return translate(err)
	}
}
