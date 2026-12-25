package tenantexport

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

const (
	// ManifestFormat is the value of the manifest's format member.
	ManifestFormat = "pandokos-tenant-export"
	// ManifestVersion is the version of the format; it changes when a member is removed or changes
	// meaning, not when a member is added.
	ManifestVersion = 1
	// UsageWindow is the longest window of one request for the usage ledger.
	UsageWindow = 31 * 24 * time.Hour
	// DefaultUsageMonths is how far back the ledger is read when no start is given.
	DefaultUsageMonths = 60
)

// ReadError says what an operation that failed was reading; a refusal names the permission.
func ReadError(opID string, err error) error {
	var pe *adminapi.ProblemError
	if errors.As(err, &pe) && pe.Problem.Status == http.StatusForbidden {
		for _, op := range adminapi.Operations {
			if op.ID == opID {
				return fmt.Errorf("tenantexport: %s was refused: the key or session needs the permission %s", opID, op.Permission)
			}
		}
	}
	return fmt.Errorf("tenantexport: %s: %w", opID, err)
}

// PathOf is the path of an operation of a tenant.
func PathOf(opID, tenant string) (string, error) {
	for _, op := range adminapi.Operations {
		if op.ID == opID {
			return strings.ReplaceAll(op.Path, "{tenant}", url.PathEscape(tenant)), nil
		}
	}
	return "", fmt.Errorf("tenantexport: unknown operation %s", opID)
}

// File is a file being written: its hash and its lines are counted as it goes.
type File struct {
	f       *os.File
	hash    hash.Hash
	records int64
}

func (w *File) write(p []byte) error {
	if _, err := w.hash.Write(p); err != nil {
		return err
	}
	_, err := w.f.Write(p)
	return err
}

// Line writes one compact JSON value and a newline.
func (w *File) Line(raw []byte) error {
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return fmt.Errorf("the answer is not JSON: %w", err)
	}
	b.WriteByte('\n')
	if err := w.write(b.Bytes()); err != nil {
		return err
	}
	w.records++
	return nil
}

type page struct {
	Items      []json.RawMessage `json:"items"`
	NextCursor string            `json:"next_cursor"`
}

// Write reads the tenant's data through c and writes the export to dir (through dir.partial,
// renamed at the end). dir and dir.partial must not exist. A failure leaves dir.partial without a
// manifest.
func Write(ctx context.Context, c *adminapi.Client, tenant, dir string, opts Options) (Manifest, error) {
	// v0.4 always wrote its sixteen files: a list that is empty, or lacks a kind of the kernel's, is a defect of
	// the caller and is refused, not exported as a smaller bundle that looks whole.
	have := map[string]bool{}
	for _, k := range opts.Kinds {
		have[k.Name] = true
	}
	for _, k := range Kinds {
		if !have[k.Name] {
			return Manifest{}, fmt.Errorf("tenantexport: the list of kinds lacks %s: the export would not be whole", k.Name)
		}
	}
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	created := now().UTC()
	usageFrom := opts.UsageFrom.UTC()
	if opts.UsageFrom.IsZero() {
		usageFrom = created.AddDate(0, -DefaultUsageMonths, 0)
	}
	dir = filepath.Clean(dir)
	partial := dir + ".partial"
	for _, p := range []string{dir, partial} {
		if _, err := os.Lstat(p); err == nil {
			return Manifest{}, fmt.Errorf("tenantexport: %s exists: the export does not write into it, remove it or choose another directory", p)
		} else if !errors.Is(err, os.ErrNotExist) {
			return Manifest{}, fmt.Errorf("tenantexport: %w", err)
		}
	}
	if err := os.Mkdir(partial, 0o700); err != nil {
		return Manifest{}, fmt.Errorf("tenantexport: %w", err)
	}

	m := Manifest{Format: ManifestFormat, Version: ManifestVersion, TenantID: tenant, CreatedAt: created, PandokosVersion: opts.PandokosVersion,
		UsageFrom: usageFrom, UsageTo: created}
	kinds := slices.Clone(opts.Kinds)
	slices.SortStableFunc(kinds, func(a, b Kind) int { return a.Order - b.Order })
	for _, k := range kinds {
		if k.Option != "" && !slices.Contains(opts.With, k.Option) {
			continue
		}
		f, err := os.OpenFile(filepath.Join(partial, k.File), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the name is a constant of a kind
		if err != nil {
			return Manifest{}, fmt.Errorf("tenantexport: %w", err)
		}
		w := &File{f: f, hash: sha256.New()}
		err = writeKind(ctx, c, tenant, k, w, &m, Window{From: usageFrom, To: created})
		if cerr := w.f.Sync(); err == nil {
			err = cerr
		}
		if cerr := w.f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return Manifest{}, err
		}
		m.Files = append(m.Files, ManifestFile{Name: k.File, Kind: k.Name, Records: w.records, SHA256: hex.EncodeToString(w.hash.Sum(nil))})
	}

	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return Manifest{}, err
	}
	if err := os.WriteFile(filepath.Join(partial, "manifest.json"), append(raw, '\n'), 0o600); err != nil {
		return Manifest{}, fmt.Errorf("tenantexport: %w", err)
	}
	if err := os.Rename(partial, dir); err != nil {
		return Manifest{}, fmt.Errorf("tenantexport: %w", err)
	}
	return m, nil
}

func writeKind(ctx context.Context, c *adminapi.Client, tenant string, k Kind, w *File, m *Manifest, win Window) error {
	if k.Write != nil {
		return k.Write(ctx, c, tenant, w, m, win)
	}
	opID := k.List
	if opID == "" {
		return fmt.Errorf("tenantexport: no operation reads the kind %s", k.Name)
	}
	path, err := PathOf(opID, tenant)
	if err != nil {
		return err
	}
	cursor := ""
	for {
		q := url.Values{}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		raw, err := c.GetRaw(ctx, path, q)
		if err != nil {
			return ReadError(opID, err)
		}
		var p page
		if err := json.Unmarshal(raw, &p); err != nil {
			return fmt.Errorf("tenantexport: %s: %w", opID, err)
		}
		for _, item := range p.Items {
			if err := w.Line(item); err != nil {
				return fmt.Errorf("tenantexport: %s: %w", opID, err)
			}
		}
		if p.NextCursor == "" || p.NextCursor == cursor {
			return nil
		}
		cursor = p.NextCursor
	}
}

// CopyLines copies the lines of a stream to the file; a body that ends early is an error.
func CopyLines(body *adminapi.StreamBody, w *File, opID string) error {
	defer body.Body.Close()
	r := bufio.NewReaderSize(body.Body, 64<<10)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("tenantexport: %s: the transfer was cut: %w", opID, err)
		}
		if len(bytes.TrimSpace(line)) > 0 {
			if err == io.EOF {
				return fmt.Errorf("tenantexport: %s: the transfer ended in the middle of a line", opID)
			}
			if werr := w.Line(line); werr != nil {
				return fmt.Errorf("tenantexport: %s: %w", opID, werr)
			}
		}
		if err != nil {
			return nil
		}
	}
}

// CopyStream is CopyLines of the stream that open asks for, with a limit on silence and none on the whole: it
// fails when nothing was received for idle, before the answer or in one read of it. The context that open gets ends
// the request, and the client that open uses must have no time limit of its own.
func CopyStream(ctx context.Context, w *File, opID string, idle time.Duration,
	open func(context.Context) (*adminapi.StreamBody, error)) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	silent := fmt.Errorf("tenantexport: %s: nothing was received for %s", opID, idle)
	timer := time.AfterFunc(idle, func() { cancel(silent) })
	defer timer.Stop()
	body, err := open(ctx)
	timer.Stop()
	if err != nil {
		err = ReadError(opID, err)
	} else {
		body.Body = &idleBody{ReadCloser: body.Body, timer: timer, idle: idle}
		err = CopyLines(body, w, opID)
	}
	if err != nil && errors.Is(context.Cause(ctx), silent) {
		return silent
	}
	return err
}

// idleBody runs the timer while a read waits, and only then: writing what was read does not count.
type idleBody struct {
	io.ReadCloser
	timer *time.Timer
	idle  time.Duration
}

func (b *idleBody) Read(p []byte) (int, error) {
	b.timer.Reset(b.idle)
	defer b.timer.Stop()
	return b.ReadCloser.Read(p)
}

// writeAudit reads the head, then the log up to it, and records the head in the manifest.
func writeAudit(ctx context.Context, c *adminapi.Client, tenant string, w *File, m *Manifest, _ Window) error {
	head, err := c.GetAuditHead(ctx, adminapi.GetAuditHeadInput{Tenant: tenant})
	if err != nil {
		return ReadError("getAuditHead", err)
	}
	m.AuditHead = ManifestAuditHead{Seq: int64(head.Seq), Hash: head.Hash, AnchorSeq: int64(head.AnchorSeq)}
	body, err := c.ExportAuditEvents(ctx, adminapi.ExportAuditEventsInput{Tenant: tenant, ToSeq: head.Seq})
	if err != nil {
		return ReadError("exportAuditEvents", err)
	}
	return CopyLines(body, w, "exportAuditEvents")
}
