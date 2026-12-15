package server

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	old := time.Now().Add(-3 * 365 * 24 * time.Hour)
	files := map[string]string{
		"photos/a.jpg":      "same-bytes",
		"backup/a-copy.jpg": "same-bytes",
		"video/clip.mp4":    strings.Repeat("v", 4000),
		"notes.txt":         "hello",
	}
	for p, data := range files {
		abs := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(filepath.Join(root, "video", "clip.mp4"), old, old); err != nil {
		t.Fatal(err)
	}
	return root
}

func newServer(t *testing.T) *Server {
	t.Helper()
	s, err := New(Config{Root: fixture(t), Label: "fixture", Addr: "127.0.0.1:0", Token: "secret", Logger: quiet(), Progress: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCheckBind(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:7979", "[::1]:80", "localhost:1"} {
		if err := CheckBind(ok, false); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"0.0.0.0:7979", ":7979", "192.0.2.10:80", "example.com:80", "nonsense"} {
		if err := CheckBind(bad, false); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	if err := CheckBind("0.0.0.0:7979", true); err != nil {
		t.Errorf("allow-remote ignored: %v", err)
	}
}

func TestNewValidates(t *testing.T) {
	if _, err := New(Config{Addr: "127.0.0.1:0"}); err == nil {
		t.Error("missing root accepted")
	}
	if _, err := New(Config{Root: ".", Addr: "0.0.0.0:1"}); err == nil {
		t.Error("remote bind accepted")
	}
	s, err := New(Config{Root: ".", Addr: "127.0.0.1:0", Logger: quiet()})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Token()) != 32 {
		t.Errorf("token %q", s.Token())
	}
}

func TestRescanBuildsSnapshot(t *testing.T) {
	s := newServer(t)
	if st := s.Snapshot().Status; st != "scanning" {
		t.Errorf("initial status %q", st)
	}
	if !s.Rescan(context.Background()) {
		t.Fatal("rescan did not run")
	}
	snap := s.Snapshot()
	if snap.Status != "ready" || snap.Root != "fixture" || snap.Version < 2 {
		t.Fatalf("snapshot: %+v", snap)
	}
	if snap.Totals.Files != 4 || snap.Totals.Bytes != 4025 || snap.Totals.Reclaimable != 10 || snap.Totals.DuplicateFiles != 2 {
		t.Errorf("totals: %+v", snap.Totals)
	}
	if snap.Totals.StaleFiles != 1 || snap.Stale[0].Path != "video/clip.mp4" || snap.Stale[0].Kind != "video" || snap.Stale[0].AgeDays < 1000 {
		t.Errorf("stale: %+v", snap.Stale)
	}
	if snap.TopFiles[0].Path != "video/clip.mp4" || len(snap.TopDirs) != 3 || snap.Tree == nil || snap.Tree.Size != 4025 {
		t.Errorf("lists: %+v %+v", snap.TopFiles, snap.TopDirs)
	}
	if len(snap.Dupes.Groups) != 1 || snap.StaleAfter != 365 || len(snap.Ages) != 6 || len(snap.Types.Kinds) == 0 {
		t.Errorf("other: %+v", snap)
	}
}

func TestRescanReportsMissingRoot(t *testing.T) {
	s, err := New(Config{Root: filepath.Join(t.TempDir(), "gone"), Addr: "127.0.0.1:0", Logger: quiet()})
	if err != nil {
		t.Fatal(err)
	}
	s.Rescan(context.Background())
	if snap := s.Snapshot(); snap.Status != "error" || snap.Error == "" {
		t.Errorf("snapshot: %+v", snap)
	}
}

func get(t *testing.T, h http.Handler, method, target string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestTokenGuard(t *testing.T) {
	s := newServer(t)
	h := s.Handler(context.Background())
	if rec := get(t, h, "GET", "/api/state", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token: %d", rec.Code)
	}
	if rec := get(t, h, "GET", "/api/state?token=wrong", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong token: %d", rec.Code)
	}
	for _, hdr := range []map[string]string{{TokenHeader: "secret"}, {"Authorization": "Bearer secret"}} {
		rec := get(t, h, "GET", "/api/state", hdr)
		if rec.Code != http.StatusOK {
			t.Errorf("%v: %d", hdr, rec.Code)
		}
		var snap Snapshot
		if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil || snap.Root != "fixture" {
			t.Errorf("body: %s", rec.Body.String())
		}
	}
	if rec := get(t, h, "GET", "/api/state?token=secret", nil); rec.Code != http.StatusOK {
		t.Errorf("query token: %d", rec.Code)
	}
}

func TestStaticAndHeaders(t *testing.T) {
	s := newServer(t)
	rec := get(t, s.Handler(context.Background()), "GET", "/", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "diskatlas") {
		t.Fatalf("index: %d", rec.Code)
	}
	h := rec.Header()
	if h.Get("Cache-Control") != "no-cache" || h.Get("X-Frame-Options") != "DENY" || !strings.Contains(h.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Errorf("headers: %v", h)
	}
}

func TestRescanEndpointAndEvents(t *testing.T) {
	s := newServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	errc := make(chan error, 1)
	go func() { errc <- s.Serve(ctx, ln) }()
	base := "http://" + ln.Addr().String()

	req, _ := http.NewRequestWithContext(ctx, "GET", base+"/api/events?token=secret", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	events := make(chan string, 64)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			events <- sc.Text()
		}
		close(events)
	}()
	// waitFor reads events until every wanted fragment was seen, in any order.
	waitFor := func(wants ...string) {
		t.Helper()
		deadline := time.After(10 * time.Second)
		seen := map[string]bool{}
		for len(seen) < len(wants) {
			select {
			case line, ok := <-events:
				if !ok {
					t.Fatalf("stream closed before %q", wants)
				}
				for _, w := range wants {
					if strings.Contains(line, w) {
						seen[w] = true
					}
				}
			case <-deadline:
				t.Fatalf("missing events, saw %v of %q", seen, wants)
			}
		}
	}
	waitFor(`"status":"ready"`)

	post := func() int {
		r, _ := http.NewRequestWithContext(ctx, "POST", base+"/api/rescan", nil)
		r.Header.Set(TokenHeader, "secret")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	if code := post(); code != http.StatusAccepted {
		t.Fatalf("rescan: %d", code)
	}
	waitFor("event: progress", `"version":3,"status":"ready"`)
	if v := s.Snapshot().Version; v < 3 {
		t.Errorf("version after rescan: %d", v)
	}
	cancel()
	select {
	case err := <-errc:
		if err != nil {
			t.Errorf("serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("serve did not stop")
	}
}

func TestRescanSkipsWhileBusy(t *testing.T) {
	s := newServer(t)
	s.mu.Lock()
	s.scanning = true
	s.mu.Unlock()
	if s.Rescan(context.Background()) {
		t.Error("second scan started")
	}
	rec := get(t, s.Handler(context.Background()), "POST", "/api/rescan", map[string]string{TokenHeader: "secret"})
	if rec.Code != http.StatusConflict {
		t.Errorf("busy rescan: %d", rec.Code)
	}
}
