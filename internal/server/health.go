package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/pandokos/pandokos/internal/gateway"
)

// The health listener's limits (sprint 8.2, section 5.3): constants, not configuration.
const (
	healthReadHeaderTimeout = 10 * time.Second
	healthMaxHeaderBytes    = 8 << 10
	healthCloseTimeout      = 5 * time.Second
)

// newHealthListener builds the health listener of Config.Listeners.Health: plain HTTP, no request body read.
func (s *Server) newHealthListener(errLog *log.Logger) *listener {
	return &listener{name: "health", tls: nil, srv: &http.Server{
		Handler:           http.HandlerFunc(s.routeHealth),
		ReadHeaderTimeout: healthReadHeaderTimeout,
		MaxHeaderBytes:    healthMaxHeaderBytes,
		ErrorLog:          errLog,
	}}
}

// routeHealth serves GET and HEAD on /healthz and /readyz and, with a token file and a handler, GET /metrics
// behind the bearer token. Everything else is 404.
func (s *Server) routeHealth(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case (p == "/healthz" || p == "/readyz") && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		s.healthH.ServeHTTP(rec, r)
		s.logger.Debug("health request",
			"request_id", gateway.NewRequestID(),
			"method", r.Method,
			"operation", p[1:],
			"status", rec.code,
			"duration_ms", time.Since(start).Milliseconds())
	case p == "/metrics" && r.Method == http.MethodGet && s.healthMetrics != nil && s.healthToken != nil:
		s.healthScrape(w, r)
	default:
		http.NotFound(w, r)
	}
}

// healthScrape checks the bearer token, compared in constant time over the SHA-256 of both sides.
func (s *Server) healthScrape(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerOf(r.Header.Get("Authorization"))
	reason := "malformed"
	if ok {
		sum := sha256.Sum256([]byte(token))
		if subtle.ConstantTimeCompare(sum[:], s.healthToken[:]) == 1 {
			w.Header().Set("Cache-Control", "no-store")
			s.healthMetrics.ServeHTTP(w, r)
			return
		}
		reason = "unauthenticated"
	}
	s.logger.Warn("authentication failed", "listener", "health", "request_id", gateway.NewRequestID(), "reason", reason)
	w.Header().Set("WWW-Authenticate", "Bearer")
	http.Error(w, "authentication failed", http.StatusUnauthorized)
}

// HealthAddr returns the bound address of the health listener (sprint 8.2, section 5.3); nil while it is off.
func (s *Server) HealthAddr() net.Addr {
	if s.hlt == nil || s.hlt.ln == nil {
		return nil
	}
	return s.hlt.ln.Addr()
}

// CloseHealth closes the health listener. A caller that set Options.CallerClosesHealth calls it after its
// flush, so that the platform sees /readyz fail, and /healthz answer, for the whole stop; Serve closes it
// itself otherwise. It is safe to call more than once.
func (s *Server) CloseHealth() {
	if s.hlt == nil || s.hlt.ln == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), healthCloseTimeout)
	defer cancel()
	if s.hlt.srv.Shutdown(ctx) != nil {
		_ = s.hlt.srv.Close()
	}
}
