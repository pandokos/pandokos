package vault

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/organization"
)

// FormatOrganizationTransit is the first byte of an organization key wrapped by the transit key of its organization
// (sprint 13.4, D-12): 0x05, the version of the transit key as four bytes big endian, the payload of the service's
// ciphertext.
const FormatOrganizationTransit byte = 0x05

const (
	orgTransitHeader = 1 + 4
	// orgTransitMinPayload and orgTransitMaxPayload bound the payload: a nonce, a key and a tag at least; the column
	// holds 1024 bytes at most.
	orgTransitMinPayload = 28
	orgTransitMaxPayload = 1024 - orgTransitHeader
	// orgTransitKeyType is the only type the provider makes and accepts for the key of an organization.
	orgTransitKeyType = "aes256-gcm96"
)

// The operations of the requests for the keys of organizations, as M59 and M60 name them.
const (
	opKeyCreate           = "key_create"
	opOrganizationEncrypt = "organization_encrypt"
	opOrganizationDecrypt = "organization_decrypt"
	opKeyDestroy          = "key_destroy"
)

var reTransitOrgPrefix = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,39}$`)

// Fixed texts of the requirements on the key of an organization; they never name the key.
var (
	errOrgKeyType       = errors.New("vault: a transit key of an organization must be of type aes256-gcm96")
	errOrgKeyDerived    = errors.New("vault: a transit key of an organization must not be derived")
	errOrgKeyExportable = errors.New("vault: a transit key of an organization must not be exportable")
	errOrgKeyOperation  = errors.New("vault: a transit key of an organization must support encryption and decryption")
	errOrgKeyMissing    = errors.New("vault: the transit key of an organization does not exist")
	errOrgKeyName       = errors.New("vault: not the name of a transit key of an organization")
	errOrgForm          = errors.New("vault: not an organization key in the transit form")
)

// OrganizationKeyService is what the transit provider offers for keys named after organizations.
type OrganizationKeyService interface {
	// KeyName is the prefix and the canonical ID of the organization.
	KeyName(org organization.ID) string
	// EnsureKey makes the key when the service has none, and checks the requirements on it; created tells whether it
	// was made by this call. An existing key that does not meet the requirements is an error, never replaced.
	EnsureKey(ctx context.Context, name string) (created bool, err error)
	// WrapWith encrypts plaintext under the latest version of the key and binds aad: 0x05, the version, the payload.
	WrapWith(ctx context.Context, name string, plaintext, aad []byte) (wrapped []byte, err error)
	// UnwrapWith opens a value made by WrapWith. Other associated data, or a key that is gone, is ErrUnwrap.
	UnwrapWith(ctx context.Context, name string, wrapped, aad []byte) ([]byte, error)
	// DestroyKey allows the deletion of the key and deletes it; a key that is not there is success.
	DestroyKey(ctx context.Context, name string) error
}

// OrganizationKeys returns the service of the keys of organizations, or nil when
// vault.kek.transit.organization_keys.enabled is off.
func (p *TransitProvider) OrganizationKeys() OrganizationKeyService {
	if p == nil || p.opts.OrganizationKeyPrefix == "" {
		return nil
	}
	return orgKeys{p}
}

// orgKeys is the service of a provider.
type orgKeys struct{ p *TransitProvider }

// checkOrganizationPrefix is the check of NewTransitProvider on the prefix of the names.
func checkOrganizationPrefix(o TransitOptions) error {
	if o.OrganizationKeyPrefix == "" {
		return nil
	}
	if !reTransitOrgPrefix.MatchString(o.OrganizationKeyPrefix) {
		return errors.New("vault: vault.kek.transit.organization_keys.prefix is not a valid prefix")
	}
	if strings.HasPrefix(o.KeyName, o.OrganizationKeyPrefix) {
		return errors.New("vault: vault.kek.transit.organization_keys.prefix must not be the start of vault.kek.transit.key_name")
	}
	return nil
}

// OrganizationKeyName is the name of the transit key of an organization under a prefix. It needs no service.
func OrganizationKeyName(prefix string, org organization.ID) string {
	return prefix + org.String()
}

// KeyName returns the prefix and the canonical ID.
func (s orgKeys) KeyName(org organization.ID) string {
	return OrganizationKeyName(s.p.opts.OrganizationKeyPrefix, org)
}

// namedPath is the path under /v1/ of an operation on a named key.
func (p *TransitProvider) namedPath(kind, name string) string {
	return escapePath(p.opts.Mount) + "/" + kind + "/" + url.PathEscape(name)
}

// checkName refuses a name that is not made of the prefix and a path segment.
func (s orgKeys) checkName(name string) error {
	if !strings.HasPrefix(name, s.p.opts.OrganizationKeyPrefix) || !transitPathOK(name) || strings.Contains(name, "/") {
		return errOrgKeyName
	}
	return nil
}

// describeNamed reads the description of a named key; found is false for a key the service does not have.
func (p *TransitProvider) describeNamed(ctx context.Context, name string) (d transitDescription, found bool, err error) {
	var k transitKeyInfo
	status, err := p.send(ctx, "describe", http.MethodGet, p.namedPath("keys", name), nil, &k)
	if err != nil {
		if status == http.StatusNotFound {
			return transitDescription{}, false, nil
		}
		return transitDescription{}, false, err
	}
	d, err = describeAnswer(k)
	return d, err == nil, err
}

// checkOrganizationKey applies the requirements of ADR 0073 point 3 to a key of an organization; an exportable key
// is refused whatever vault.kek.transit.allow_exportable_key says.
func checkOrganizationKey(d transitDescription) error {
	k := d.raw
	switch {
	case d.newest < 1 || k.SoftDeleted:
		return errOrgKeyMissing
	case *k.Type != orgTransitKeyType:
		return errOrgKeyType
	case k.Derived:
		return errOrgKeyDerived
	case !*k.SupportsEncryption || !*k.SupportsDecryption:
		return errOrgKeyOperation
	case k.Exportable:
		return errOrgKeyExportable
	}
	return nil
}

// EnsureKey describes the key and makes it when the service has none (the creation of an existing name answers 200
// and keeps the key as it is, whatever type was asked), then describes it and checks the requirements.
func (s orgKeys) EnsureKey(ctx context.Context, name string) (bool, error) {
	if err := s.checkName(name); err != nil {
		return false, err
	}
	d, found, err := s.p.describeNamed(ctx, name)
	if err != nil {
		return false, err
	}
	created := false
	if !found {
		body := struct {
			Type string `json:"type"`
		}{orgTransitKeyType}
		if _, err := s.p.send(ctx, opKeyCreate, http.MethodPost, s.p.namedPath("keys", name), body, nil); err != nil {
			return false, err
		}
		created = true
		if d, found, err = s.p.describeNamed(ctx, name); err != nil {
			return false, err
		}
		if !found {
			return false, errOrgKeyMissing
		}
	}
	if err := checkOrganizationKey(d); err != nil {
		return false, err
	}
	return created, nil
}

// WrapWith encrypts under the latest version of the key.
func (s orgKeys) WrapWith(ctx context.Context, name string, plaintext, aad []byte) ([]byte, error) {
	if err := s.checkName(name); err != nil {
		return nil, err
	}
	// The body is built by hand in one buffer, as Wrap does, so that the base64 of the key is never a string.
	a := aadField(aad)
	buf := make([]byte, 0, len(`{"plaintext":"","associated_data":""}`)+base64.StdEncoding.EncodedLen(len(plaintext))+len(a))
	buf = append(buf, `{"plaintext":"`...)
	buf = buf[:len(buf)+base64.StdEncoding.EncodedLen(len(plaintext))]
	base64.StdEncoding.Encode(buf[len(buf)-base64.StdEncoding.EncodedLen(len(plaintext)):], plaintext)
	buf = append(buf, `","associated_data":"`...)
	buf = append(buf, a...)
	buf = append(buf, `"}`...)
	defer clear(buf)

	var out encryptData
	if _, err := s.p.send(ctx, opOrganizationEncrypt, http.MethodPost, s.p.namedPath("encrypt", name), buf, &out); err != nil {
		return nil, err
	}
	rejected := &TransitError{Operation: opOrganizationEncrypt, Class: "rejected"}
	if out.KeyVersion == nil || *out.KeyVersion < 1 {
		return nil, rejected
	}
	n := *out.KeyVersion
	payload, ok := transitCiphertext(out.Ciphertext, n)
	if !ok || len(payload) < orgTransitMinPayload || len(payload) > orgTransitMaxPayload {
		return nil, rejected
	}
	wrapped := make([]byte, orgTransitHeader, orgTransitHeader+len(payload))
	wrapped[0] = FormatOrganizationTransit
	binary.BigEndian.PutUint32(wrapped[1:], uint32(n)) // #nosec G115 -- a version of a key, from 1
	return append(wrapped, payload...), nil
}

// UnwrapWith opens a value made by WrapWith.
func (s orgKeys) UnwrapWith(ctx context.Context, name string, wrapped, aad []byte) ([]byte, error) {
	if err := s.checkName(name); err != nil {
		return nil, err
	}
	return s.p.unwrapNamed(ctx, name, wrapped, aad)
}

// unwrapNamed is UnwrapWith without the check of the prefix: the provider that converts the keys back to the
// installation's key (the setting is off) opens them by the name the database holds.
func (p *TransitProvider) unwrapNamed(ctx context.Context, name string, wrapped, aad []byte) ([]byte, error) {
	if !transitPathOK(name) || strings.Contains(name, "/") {
		return nil, errOrgKeyName
	}
	n, payload, err := splitOrganizationForm(wrapped)
	if err != nil {
		return nil, ErrUnwrap
	}
	in := struct {
		Ciphertext string `json:"ciphertext"`
		AAD        string `json:"associated_data"`
	}{"vault:v" + strconv.FormatUint(uint64(n), 10) + ":" + base64.StdEncoding.EncodeToString(payload), aadField(aad)}
	var out decryptData
	status, err := p.send(ctx, opOrganizationDecrypt, http.MethodPost, p.namedPath("decrypt", name), in, &out)
	defer func() { clear(out.Plaintext) }()
	if err != nil {
		if status == http.StatusBadRequest { // other data, a key that is gone, a version it lacks
			return nil, ErrUnwrap
		}
		return nil, err
	}
	dk, err := unwrapAnswer(out)
	if err != nil {
		return nil, &TransitError{Operation: opOrganizationDecrypt, Class: "rejected"}
	}
	return dk, nil
}

// splitOrganizationForm returns the version of the transit key and the payload of a value in the form 0x05.
func splitOrganizationForm(wrapped []byte) (uint32, []byte, error) {
	if len(wrapped) < orgTransitHeader+orgTransitMinPayload || len(wrapped) > 1024 || wrapped[0] != FormatOrganizationTransit {
		return 0, nil, errOrgForm
	}
	n := binary.BigEndian.Uint32(wrapped[1:orgTransitHeader])
	if n == 0 || n > 1<<31-1 {
		return 0, nil, errOrgForm
	}
	return n, wrapped[orgTransitHeader:], nil
}

// DestroyKey describes the key (a 404 is a key that is gone: success), allows its deletion and deletes it. The
// service answers 400 to the deletion of a key it does not have, so a 400 is read again by a description.
func (s orgKeys) DestroyKey(ctx context.Context, name string) error {
	if err := s.checkName(name); err != nil {
		return err
	}
	_, found, err := s.p.describeNamed(ctx, name)
	if err != nil || !found {
		return err
	}
	config := struct {
		DeletionAllowed bool `json:"deletion_allowed"`
	}{true}
	steps := []struct {
		method, path string
		in           any
	}{
		{http.MethodPost, s.p.namedPath("keys", name) + "/config", config},
		{http.MethodDelete, s.p.namedPath("keys", name), nil},
	}
	for _, st := range steps {
		status, err := s.p.send(ctx, opKeyDestroy, st.method, st.path, st.in, nil)
		if err == nil {
			continue
		}
		if status == http.StatusBadRequest {
			if _, still, derr := s.p.describeNamed(ctx, name); derr == nil && !still {
				return nil // a race with another destroy
			}
		}
		return err
	}
	return nil
}
