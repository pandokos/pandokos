package psadmin

// The settings of the export of the text of protected calls: those of a tenant, with the other settings, and the
// destination of an organization. A header is a secret: it is written and never given back, and neither an answer,
// an error, a line of the log nor a row of the audit log holds one.

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
)

// ExportGateSchema is the schema whose upgrade must be declared complete before the export is written.
const ExportGateSchema = 44

// The bounds of the headers of a destination, of which the document of the API states the first two.
const (
	headerNameBytes = 64
	headersBytes    = 8192
)

const resourceOrganizationExport = "organization_pseudonymization_export"

// ownHeaders are those the exporter and the protocol set themselves.
var ownHeaders = []string{"host", "content-type", "content-length", "content-encoding", "user-agent", "connection",
	"transfer-encoding", "te", "trailer", "upgrade", "keep-alive", "proxy-connection", "proxy-authorization"}

// checkEndpoint applies to a destination the rules of every outgoing destination; the message never quotes it. A
// secret has no place in the address, which is shown and exported: no user information and no query.
func (s *Server) checkEndpoint(field, raw string) error {
	const message = "must be an https address of a public host, or of a host that the installation lists as private, " +
		"with no user information, query or fragment"
	if err := outbox.ValidateURL(raw, s.o.PrivateHosts); err != nil {
		return invalid(field, message)
	}
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery != "" || u.ForceQuery {
		return invalid(field, message)
	}
	host := strings.ToLower(u.Hostname())
	if (host == "localhost" || strings.HasSuffix(host, ".localhost")) &&
		!slices.ContainsFunc(s.o.PrivateHosts, func(h string) bool { return strings.EqualFold(h, host) }) {
		return invalid(field, message)
	}
	return nil
}

func isTokenByte(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0
}

// checkHeaders refuses what no request can carry; its messages quote neither a name nor a value.
func checkHeaders(field string, headers map[string]string) error {
	seen, total := map[string]bool{}, 0
	for name, value := range headers {
		lower := strings.ToLower(name)
		total += len(name) + len(value)
		if name == "" || len(name) > headerNameBytes || seen[lower] || slices.Contains(ownHeaders, lower) ||
			strings.IndexFunc(name, func(r rune) bool { return r > 0x7f || !isTokenByte(byte(r)) }) >= 0 {
			return invalid(field, "hold a name that is not a header name, is given twice or is set by the exporter itself")
		}
		seen[lower] = true
		if value == "" || strings.IndexFunc(value, func(r rune) bool { return r != '\t' && (r < 0x20 || r > 0x7e) }) >= 0 {
			return invalid(field, "hold a value that is empty or not printable ASCII")
		}
	}
	if total > headersBytes {
		return invalid(field, "are longer than 8192 bytes together")
	}
	return nil
}

// exportChange is the change of the settings that the body asks of the export, once it passed the checks.
func (s *Server) exportChange(body adminapi.PseudonymizationSettingsUpdate) (c psstore.ExportChange, err error) {
	if body.ExportEnabled.Set {
		c.Enabled = &body.ExportEnabled.Value
	}
	if at := body.ExportEndpoint; at.Set {
		if at.Value != "" {
			if err := s.checkEndpoint("export_endpoint", at.Value); err != nil {
				return c, err
			}
		}
		c.Endpoint = &body.ExportEndpoint.Value
	}
	if body.ExportHeaders.Set {
		if err := checkHeaders("export_headers", body.ExportHeaders.Value); err != nil {
			return c, err
		}
		c.Headers = &body.ExportHeaders.Value
	}
	return c, nil
}

// hostOf is what a row of the audit log says of a destination: its host, never its path.
func hostOf(raw string) any {
	u, err := url.Parse(raw)
	if raw == "" || err != nil {
		return nil
	}
	return u.Host
}

func headersWord(set bool) string {
	if set {
		return "written"
	}
	return "removed"
}

// exportDetail adds to the detail of a row what a change did to the export.
func exportDetail(detail map[string]any, before, after psstore.Export) {
	if before.Enabled != after.Enabled {
		detail["export_enabled"] = admin.Change(before.Enabled, after.Enabled)
	}
	if before.Endpoint != after.Endpoint {
		detail["export_endpoint_host"] = admin.Change(hostOf(before.Endpoint), hostOf(after.Endpoint))
	}
	if after.HeadersReplaced {
		detail["export_headers"] = headersWord(after.HeadersSet)
	}
}

// organizationRun is what an operation on the destination of an organization does around its own work. The kit has
// refused a path that names another organization; the check is made again here.
func (s *Server) organizationRun(ctx context.Context, operation, ref string,
	fn func(ctx context.Context, org organization.ID) (psstore.Destination, error)) (*adminapi.PseudonymizationOrganizationExport, error) {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	p := admin.PrincipalOf(ctx)
	if p.OrganizationID.IsZero() || (ref != p.OrganizationID.String() && ref != p.OrganizationName) {
		return nil, admin.ErrNotFound
	}
	out, err := fn(ctx, p.OrganizationID)
	if err != nil {
		return nil, s.refused(ctx, operation, err)
	}
	return &adminapi.PseudonymizationOrganizationExport{Endpoint: out.Endpoint, HeadersSet: out.HeadersSet,
		UpdatedAt: out.UpdatedAt.In(time.UTC)}, nil
}

func (s *Server) recordOrganization(ctx context.Context, tx store.Tx, org organization.ID, action string, detail map[string]any) error {
	return audit.RecordOrganization(ctx, tx, org, admin.TenantEvent(ctx, resourceOrganizationExport+action,
		resourceOrganizationExport, org.String(), detail))
}

// GetOrganizationPseudonymizationExport serves getOrganizationPseudonymizationExport.
func (s *Server) GetOrganizationPseudonymizationExport(ctx context.Context, in adminapi.GetOrganizationPseudonymizationExportInput) (*adminapi.PseudonymizationOrganizationExport, error) {
	return s.organizationRun(ctx, "get_organization_export", in.Organization, s.o.Store.OrganizationExport)
}

// PutOrganizationPseudonymizationExport serves putOrganizationPseudonymizationExport.
func (s *Server) PutOrganizationPseudonymizationExport(ctx context.Context, in adminapi.PutOrganizationPseudonymizationExportInput) (*adminapi.PseudonymizationOrganizationExport, error) {
	return s.organizationRun(ctx, "put_organization_export", in.Organization, func(ctx context.Context, org organization.ID) (psstore.Destination, error) {
		if err := s.gate(ctx, ExportGateSchema, &s.exportComplete); err != nil {
			return psstore.Destination{}, err
		}
		if err := s.checkEndpoint("endpoint", in.Body.Endpoint); err != nil {
			return psstore.Destination{}, err
		}
		c := psstore.DestinationChange{Endpoint: in.Body.Endpoint}
		if in.Body.Headers != nil {
			if err := checkHeaders("headers", in.Body.Headers); err != nil {
				return psstore.Destination{}, err
			}
			c.Headers = &in.Body.Headers
		}
		out, err := s.o.Store.PutOrganizationExport(ctx, org, c, func(ctx context.Context, tx store.Tx, before, after psstore.Destination) error {
			detail := map[string]any{"endpoint_host": admin.Change(hostOf(before.Endpoint), hostOf(after.Endpoint))}
			if c.Headers != nil {
				detail["headers"] = headersWord(after.HeadersSet)
			}
			return s.recordOrganization(ctx, tx, org, ".update", detail)
		})
		var refusedBy *psstore.ExportError
		if errors.As(err, &refusedBy) {
			return psstore.Destination{}, invalidState(refusedBy.Member, refusedBy.Why)
		}
		return out, err
	})
}

// DeleteOrganizationPseudonymizationExport serves deleteOrganizationPseudonymizationExport.
func (s *Server) DeleteOrganizationPseudonymizationExport(ctx context.Context, in adminapi.DeleteOrganizationPseudonymizationExportInput) (*adminapi.PseudonymizationOrganizationExport, error) {
	return s.organizationRun(ctx, "delete_organization_export", in.Organization, func(ctx context.Context, org organization.ID) (psstore.Destination, error) {
		return s.o.Store.DeleteOrganizationExport(ctx, org, func(ctx context.Context, tx store.Tx, had psstore.Destination) error {
			return s.recordOrganization(ctx, tx, org, ".delete", map[string]any{"endpoint_host": hostOf(had.Endpoint)})
		})
	})
}
