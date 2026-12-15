// Package server hosts the diskatlas dashboard: the embedded UI, a JSON
// API and a server-sent event stream with scan progress, behind a token
// guard. It scans in the background and never changes a file.
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/melisakumral/diskatlas/internal/dupes"
	"github.com/melisakumral/diskatlas/internal/scan"
)

// TokenHeader carries the access token on API requests.
const TokenHeader = "X-Diskatlas-Token" // #nosec G101 -- a header name, not a secret

// Config configures a Server.
type Config struct {
	Root        string // folder to scan
	Label       string // name shown for the root; defaults to Root
	Demo        bool   // the root is a synthetic demo tree
	Addr        string
	Token       string // random when empty
	AllowRemote bool
	Scan        scan.Options
	Dupes       dupes.Options
	StaleAfter  time.Duration // default one year
	Every       time.Duration // rescan interval; zero scans only on start and on request
	Progress    time.Duration // progress event interval (default 250ms)
	Now         func() time.Time
	Logger      *slog.Logger
}

// Server is the dashboard server.
type Server struct {
	cfg Config

	mu       sync.RWMutex
	snap     Snapshot
	body     []byte // snap encoded once per scan
	scanning bool
	phase    string
	scanner  *scan.Scanner
	subs     map[chan string]struct{}
}

// New validates the configuration. Call Serve to start scanning.
func New(cfg Config) (*Server, error) {
	if cfg.Root == "" {
		return nil, errors.New("server: no folder to scan")
	}
	if err := CheckBind(cfg.Addr, cfg.AllowRemote); err != nil {
		return nil, err
	}
	if cfg.Token == "" {
		t, err := NewToken()
		if err != nil {
			return nil, err
		}
		cfg.Token = t
	}
	if cfg.Label == "" {
		cfg.Label = cfg.Root
	}
	if cfg.StaleAfter <= 0 {
		cfg.StaleAfter = 365 * 24 * time.Hour
	}
	if cfg.Progress <= 0 {
		cfg.Progress = 250 * time.Millisecond
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	s := &Server{cfg: cfg, subs: map[chan string]struct{}{}, scanner: scan.New(cfg.Scan)}
	s.setSnapshot(Snapshot{Status: "scanning", Root: cfg.Label, Demo: cfg.Demo})
	return s, nil
}

// Token returns the access token.
func (s *Server) Token() string { return s.cfg.Token }

// NewToken returns a random 128-bit hex token.
func NewToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// CheckBind refuses non-loopback listen addresses unless allowRemote is set.
func CheckBind(addr string, allowRemote bool) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("listen address %q: %w", addr, err)
	}
	if allowRemote || host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("refusing to listen on %q: the dashboard binds to loopback only; pass -allow-remote to expose it", addr)
	}
	return nil
}

func (s *Server) setSnapshot(snap Snapshot) {
	s.mu.Lock()
	snap.Version = s.snap.Version + 1
	snap.Root, snap.Demo = s.cfg.Label, s.cfg.Demo
	s.snap = snap
	s.body, _ = json.Marshal(snap)
	s.mu.Unlock()
	s.broadcast(fmt.Sprintf("event: state\ndata: {\"version\":%d,\"status\":%q}\n\n", snap.Version, snap.Status))
}

// Snapshot returns the current dashboard state.
func (s *Server) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snap
}

// Rescan scans the root again unless a scan is running. It reports
// whether a new scan started and blocks until it ends.
func (s *Server) Rescan(ctx context.Context) bool {
	s.mu.Lock()
	if s.scanning {
		s.mu.Unlock()
		return false
	}
	s.scanning, s.phase = true, "walking"
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.scanning, s.phase = false, ""
		s.mu.Unlock()
	}()

	done := make(chan struct{})
	go s.reportProgress(done)
	defer close(done)

	log := s.cfg.Logger
	log.Info("scan started", "root", s.cfg.Label)
	res, err := s.scanner.Scan(ctx, s.cfg.Root)
	if err != nil {
		s.fail(err)
		return true
	}
	s.mu.Lock()
	s.phase = "hashing"
	s.mu.Unlock()
	rep, err := dupes.Find(ctx, res.Files, s.cfg.Dupes)
	if err != nil {
		s.fail(err)
		return true
	}
	snap := BuildSnapshot(res, rep, s.cfg.Now(), s.cfg.StaleAfter)
	snap.Scan.Follow = s.cfg.Scan.FollowSymlinks
	s.setSnapshot(snap)
	log.Info("scan finished", "files", res.Root.Files, "bytes", res.Root.Size,
		"duplicates", rep.Stats.Groups, "took", res.Duration+rep.Stats.Duration)
	return true
}

func (s *Server) fail(err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	s.cfg.Logger.Warn("scan failed", "err", err)
	prev := s.Snapshot()
	prev.Status, prev.Error = "error", err.Error()
	s.setSnapshot(prev)
}

func (s *Server) reportProgress(done <-chan struct{}) {
	t := time.NewTicker(s.cfg.Progress)
	defer t.Stop()
	send := func() {
		p := s.scanner.Progress()
		s.mu.RLock()
		phase := s.phase
		s.mu.RUnlock()
		s.broadcast(fmt.Sprintf("event: progress\ndata: {\"phase\":%q,\"files\":%d,\"dirs\":%d,\"bytes\":%d}\n\n", phase, p.Files, p.Dirs, p.Bytes))
	}
	send()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			send()
		}
	}
}

func (s *Server) broadcast(msg string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for ch := range s.subs {
		select {
		case ch <- msg:
		default: // a slow client misses an event and catches up on the next
		}
	}
}

// Handler returns the HTTP handler.
func (s *Server) Handler(ctx context.Context) http.Handler {
	mux := http.NewServeMux()
	sub, err := fs.Sub(uiFS, "ui")
	if err != nil {
		panic(err) // the embedded tree is fixed at build time
	}
	mux.Handle("GET /", http.FileServer(http.FS(sub)))
	mux.Handle("GET /api/state", s.guard(http.HandlerFunc(s.handleState)))
	mux.Handle("GET /api/events", s.guard(http.HandlerFunc(s.handleEvents)))
	mux.Handle("POST /api/rescan", s.guard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.mu.RLock()
		busy := s.scanning
		s.mu.RUnlock()
		if busy {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "a scan is already running"})
			return
		}
		go s.Rescan(ctx)
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "scanning"})
	})))
	return headers(mux)
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

// guard accepts the token from the header or, for EventSource which
// cannot set headers, from the token query parameter.
func (s *Server) guard(next http.Handler) http.Handler {
	want := []byte(s.cfg.Token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get(TokenHeader)
		if got == "" {
			got = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		}
		if got == "" {
			got = r.URL.Query().Get("token")
		}
		if subtle.ConstantTimeCompare([]byte(got), want) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing or wrong token"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleState(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	body := s.body
	s.mu.RUnlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(body)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Connection", "keep-alive")
	ch := make(chan string, 8)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	v, status := s.snap.Version, s.snap.Status
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}()
	_, _ = fmt.Fprintf(w, "retry: 3000\nevent: state\ndata: {\"version\":%d,\"status\":%q}\n\n", v, status)
	fl.Flush()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			_, _ = fmt.Fprint(w, msg)
		case <-ping.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
		}
		fl.Flush()
	}
}

// Serve scans the root in the background and serves on ln until ctx is
// cancelled.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	srv := &http.Server{
		Handler:           s.Handler(ctx),
		ReadHeaderTimeout: 5 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	go s.loop(ctx)
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		shut, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shut)
		return nil
	}
}

// loop runs the first scan and, with Every set, the periodic ones.
func (s *Server) loop(ctx context.Context) {
	s.Rescan(ctx)
	if s.cfg.Every <= 0 {
		return
	}
	t := time.NewTicker(s.cfg.Every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Rescan(ctx)
		}
	}
}
