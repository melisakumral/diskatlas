package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sample = "../../testdata/sample"

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestUsageAndVersion(t *testing.T) {
	code, out, _ := runCLI(t)
	for _, cmd := range []string{"scan", "top", "dupes", "serve", "demo"} {
		if !strings.Contains(out, "diskatlas "+cmd) {
			t.Errorf("usage lacks %s", cmd)
		}
	}
	if code != 0 {
		t.Errorf("usage exit %d", code)
	}
	if code, out, _ := runCLI(t, "version"); code != 0 || !strings.HasPrefix(out, "diskatlas ") {
		t.Errorf("version: %d %s", code, out)
	}
	if code, _, errs := runCLI(t, "bogus"); code != 2 || !strings.Contains(errs, "unknown command") {
		t.Errorf("unknown command: %d %s", code, errs)
	}
	if code, _, _ := runCLI(t, "top", "-h"); code != 0 {
		t.Errorf("-h exit %d", code)
	}
}

func TestScanCommand(t *testing.T) {
	code, out, errs := runCLI(t, "scan", sample)
	if code != 0 {
		t.Fatalf("scan: %d %s", code, errs)
	}
	for _, want := range []string{"11.4 KB in 6 files", "photos/", "  2024/", "music/", "Largest types:"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	code, out, _ = runCLI(t, "scan", "-format", "json", "-exclude", "backup", sample)
	var sum scanSummary
	if err := json.Unmarshal([]byte(out), &sum); err != nil || code != 0 {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if sum.Files != 5 || sum.Bytes != 11632-2280 || sum.Tree == nil {
		t.Errorf("summary: %+v", sum)
	}
	if code, _, errs := runCLI(t, "scan", "a", "b"); code != 1 || !strings.Contains(errs, "one folder") {
		t.Errorf("two folders: %d %s", code, errs)
	}
	if code, _, _ := runCLI(t, "scan", "-format", "xml", sample); code != 1 {
		t.Error("bad format accepted")
	}
}

func TestTopCommand(t *testing.T) {
	code, out, _ := runCLI(t, "top", "-n", "2", sample)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != 0 || len(lines) != 5 || !strings.Contains(lines[3], "music/track-01.mp3") || !strings.Contains(lines[3], "audio") {
		t.Errorf("top: %d\n%s", code, out)
	}
	code, out, _ = runCLI(t, "top", "-dirs", "-format", "json", sample)
	var rows []topRow
	if err := json.Unmarshal([]byte(out), &rows); err != nil || code != 0 || len(rows) != 6 || rows[0].Path != "photos" {
		t.Errorf("dirs: %v %+v", err, rows)
	}
	if code, _, errs := runCLI(t, "top", "-dirs", "-older", "1y", sample); code != 1 || !strings.Contains(errs, "drop -dirs") {
		t.Errorf("-dirs with -older: %d %s", code, errs)
	}
	if code, _, _ := runCLI(t, "top", "-older", "soon", sample); code != 1 {
		t.Error("bad age accepted")
	}
	if code, out, _ := runCLI(t, "top", "-min", "1MB", "-format", "markdown", sample); code != 0 || !strings.Contains(out, "| Size |") {
		t.Errorf("markdown: %s", out)
	}
}

func TestDupesCommand(t *testing.T) {
	code, out, _ := runCLI(t, "dupes", sample)
	if code != 0 || !strings.Contains(out, "backup/phone/sunset.jpg") || !strings.Contains(out, "would free 2.23 KB") || !strings.Contains(out, "Nothing was deleted") {
		t.Errorf("dupes: %d\n%s", code, out)
	}
	code, out, _ = runCLI(t, "dupes", "-format", "json", "-min", "4KB", sample)
	var rep struct {
		Groups []any `json:"groups"`
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil || code != 0 || rep.Groups == nil || len(rep.Groups) != 0 {
		t.Errorf("min size: %v %s", err, out)
	}
}

func TestDemoThenStaleFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "home")
	code, out, errs := runCLI(t, "demo", "-scale", "0.01", dir)
	if code != 0 || !strings.Contains(out, "wrote") {
		t.Fatalf("demo: %d %s %s", code, out, errs)
	}
	code, out, _ = runCLI(t, "top", "-older", "5y", dir)
	if code != 0 || !strings.Contains(out, "Videos/wedding-2019/ceremony.mkv") || strings.Contains(out, "rec-01") {
		t.Errorf("stale: %d\n%s", code, out)
	}
	if code, _, errs := runCLI(t, "demo", dir); code != 1 || !strings.Contains(errs, "not empty") {
		t.Errorf("non-empty: %d %s", code, errs)
	}
	if code, _, _ := runCLI(t, "demo"); code != 1 {
		t.Error("missing folder accepted")
	}
	if code, _, _ := runCLI(t, "demo", "-scale", "0", dir+"2"); code != 1 {
		t.Error("zero scale accepted")
	}
}

func TestServeRefusesRemote(t *testing.T) {
	code, _, errs := runCLI(t, "serve", "-addr", "0.0.0.0:0", sample)
	if code != 1 || !strings.Contains(errs, "allow-remote") {
		t.Errorf("remote: %d %s", code, errs)
	}
	if code, _, _ := runCLI(t, "serve", "-demo", sample); code != 1 {
		t.Error("-demo with a folder accepted")
	}
}

func TestServeDemo(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serveCtx = func() (context.Context, context.CancelFunc) { return ctx, cancel }
	addrc := make(chan string, 1)
	serveListening = func(a string) { addrc <- a }
	defer func() { serveListening = func(string) {} }()

	done := make(chan int, 1)
	var out bytes.Buffer
	go func() {
		done <- run([]string{"serve", "-demo", "-demo-scale", "0.01", "-addr", "127.0.0.1:0", "-token", "t0k", "-log-level", "error"}, &out, io.Discard)
	}()
	var addr string
	select {
	case addr = <-addrc:
	case <-time.After(20 * time.Second):
		t.Fatal("server did not start")
	}
	var snap struct {
		Status string `json:"status"`
		Root   string `json:"root"`
		Demo   bool   `json:"demo"`
	}
	deadline := time.Now().Add(15 * time.Second)
	for snap.Status != "ready" && time.Now().Before(deadline) {
		req, _ := http.NewRequest("GET", "http://"+addr+"/api/state", nil)
		req.Header.Set("X-Diskatlas-Token", "t0k")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = json.NewDecoder(resp.Body).Decode(&snap)
		_ = resp.Body.Close()
		time.Sleep(50 * time.Millisecond)
	}
	if snap.Status != "ready" || snap.Root != "~/demo-home" || !snap.Demo {
		t.Errorf("snapshot: %+v", snap)
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("serve exit %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not stop")
	}
	if !strings.Contains(out.String(), "token=t0k") {
		t.Errorf("url not printed: %s", out.String())
	}
	// The temporary demo tree is gone after exit.
	matches, _ := filepath.Glob(filepath.Join(os.TempDir(), "diskatlas-demo-*", "demo-home"))
	for _, m := range matches {
		if fi, err := os.Stat(m); err == nil && time.Since(fi.ModTime()) < time.Minute {
			t.Errorf("demo tree left behind: %s", m)
		}
	}
}
