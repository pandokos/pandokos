package server

import (
	"context"
	"crypto/tls"
	"log/slog"
	"os"
	"slices"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/config"
)

const (
	// certificateInterval is how often the files of a listener's certificate are looked at.
	certificateInterval = 60 * time.Second
	// certificateWarnAfter is how many looks in a row fail before the log says so: the two files are often written
	// one after the other, and a look between them sees a pair that does not match.
	certificateWarnAfter = 3
	// certificateChanging is the class of files that changed while they were read.
	certificateChanging = "changing"
)

// CertificateState is the certificate a listener serves: its end, and how often its files were read again since the
// start, by result.
type CertificateState struct {
	NotAfter         time.Time
	Reloaded, Failed int64
}

// certHolder holds the certificate of one listener and replaces it when its files hold another valid pair. A
// handshake reads the certificate once, so it sees one whole pair, before or after a replacement. The held
// certificate is never changed in place.
type certHolder struct {
	cfg    *config.Config
	name   string
	files  *config.ListenerTLS
	logger *slog.Logger
	every  time.Duration

	served                   atomic.Pointer[tls.Certificate]
	reloaded, failed, looked atomic.Int64

	// What follows belongs to look, which one goroutine calls.
	loaded   pairStat // the files the served certificate is known to be in; zero before the first look
	tried    pairStat // the files of the last look that failed
	failures int      // looks in a row that failed on the files of tried
	warned   bool     // the log has said so
}

func newCertHolder(cfg *config.Config, name string, files *config.ListenerTLS, logger *slog.Logger) *certHolder {
	h := &certHolder{cfg: cfg, name: name, files: files, logger: logger, every: certificateInterval}
	h.served.Store(files.Certificate)
	return h
}

func (h *certHolder) current() *tls.Certificate { return h.served.Load() }

// getCertificate is the GetCertificate of the listener's TLS configuration.
func (h *certHolder) getCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	return h.current(), nil
}

func (h *certHolder) state() CertificateState {
	s := CertificateState{Reloaded: h.reloaded.Load(), Failed: h.failed.Load()}
	if leaf := h.current().Leaf; leaf != nil {
		s.NotAfter = leaf.NotAfter
	}
	return s
}

// run looks at the files until ctx is done.
func (h *certHolder) run(ctx context.Context) {
	t := time.NewTicker(h.every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			h.look()
		}
	}
}

// look reads the files again when they are not the ones the served certificate came from. A failure keeps the
// served certificate and is tried again at the next look, whether or not the files change.
func (h *certHolder) look() {
	defer h.looked.Add(1)
	// The files are described before they are read: a change after this is a difference at the next look.
	now := statPair(h.files)
	if now.present() && now.same(h.loaded) {
		h.tried, h.failures, h.warned = pairStat{}, 0, false
		return
	}
	if !now.same(h.tried) {
		h.tried, h.failures, h.warned = now, 0, false
	}
	pair, class := h.cfg.ReadListenerPair(h.files)
	if class == "" && !statPair(h.files).same(now) {
		class = certificateChanging
	}
	if class != "" {
		h.failed.Add(1)
		h.failures++
		if h.failures >= certificateWarnAfter && !h.warned {
			h.warned = true
			h.logger.Warn("listener certificate not reloaded", "listener", h.name, "error_class", class)
		}
		return
	}
	h.loaded, h.tried, h.failures, h.warned = now, pairStat{}, 0, false
	if slices.EqualFunc(pair.Certificate, h.current().Certificate, slices.Equal[[]byte]) {
		return // written again with the same content, or the first look after the start
	}
	h.served.Store(pair)
	h.reloaded.Add(1)
	h.logger.Info("listener certificate reloaded", "listener", h.name, "not_after", pair.Leaf.NotAfter.UTC().Format(time.RFC3339))
}

// pairStat describes the two files that the paths of a listener lead to, links followed; nil for a file that is
// not there.
type pairStat struct{ cert, key os.FileInfo }

func statPair(t *config.ListenerTLS) pairStat {
	stat := func(path string) os.FileInfo {
		fi, err := os.Stat(path)
		if err != nil {
			return nil
		}
		return fi
	}
	return pairStat{cert: stat(t.CertFile), key: stat(t.KeyFile)}
}

func (p pairStat) present() bool { return p.cert != nil && p.key != nil }

// same reports whether both describe the same files, unchanged: the identity counts too, because a replaced file
// can have the size and the time of the old one.
func (p pairStat) same(o pairStat) bool {
	eq := func(a, b os.FileInfo) bool {
		if a == nil || b == nil {
			return a == nil && b == nil
		}
		return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
	}
	return eq(p.cert, o.cert) && eq(p.key, o.key)
}
