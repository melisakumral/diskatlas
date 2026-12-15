package demo

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/melisakumral/diskatlas/internal/dupes"
	"github.com/melisakumral/diskatlas/internal/scan"
)

var now = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func TestGenerate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), Name)
	sum, err := Generate(dir, Options{Now: now, Scale: 0.02})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Files < 200 || sum.Bytes <= 0 {
		t.Fatalf("summary: %+v", sum)
	}
	res, err := scan.Scan(context.Background(), dir, scan.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if int(res.Root.Files) != sum.Files || res.Root.Size != sum.Bytes {
		t.Errorf("scan sees %d files / %d bytes, generator wrote %d / %d", res.Root.Files, res.Root.Size, sum.Files, sum.Bytes)
	}
	for _, top := range []string{"Videos", "Photos", "Downloads", "Projects", "Music", "Documents", "Backups", ".cache"} {
		if scan.Find(res.Root, top) == nil {
			t.Errorf("missing %s", top)
		}
	}
	fi, err := os.Stat(filepath.Join(dir, "Videos", "wedding-2019", "ceremony.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	if age := now.Sub(fi.ModTime()); age < 2000*24*time.Hour {
		t.Errorf("old file looks new: %v", age)
	}

	rep, err := dupes.Find(context.Background(), res.Files, dupes.Options{})
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, g := range rep.Groups {
		for _, p := range g.Paths {
			paths[p] = true
		}
	}
	for _, p := range []string{
		"Downloads/design-tool-installer (1).dmg",
		"Projects/ml-notebook/models/model-final.onnx",
		"Documents/thesis/old/thesis-final-backup.pdf",
		"Backups/old-laptop-2021/Photos/2019/IMG_19001.jpg",
	} {
		if !paths[p] {
			t.Errorf("%s not reported as a copy", p)
		}
	}
	for _, p := range []string{"Documents/thesis/thesis-final-v2.pdf", "Projects/go-tools/testdata/fixture-b.bin"} {
		if paths[p] {
			t.Errorf("%s wrongly reported as a copy", p)
		}
	}
}

func TestGenerateIsDeterministic(t *testing.T) {
	a, b := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	for _, d := range []string{a, b} {
		if _, err := Generate(d, Options{Now: now, Scale: 0.005}); err != nil {
			t.Fatal(err)
		}
	}
	p := filepath.Join("Photos", "2022", "IMG_22001.jpg")
	x, err := os.ReadFile(filepath.Join(a, p))
	if err != nil {
		t.Fatal(err)
	}
	y, err := os.ReadFile(filepath.Join(b, p))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(x, y) {
		t.Error("two runs differ")
	}
}

func TestGenerateRefusesNonEmpty(t *testing.T) {
	dir := t.TempDir()
	keep := filepath.Join(dir, "important.txt")
	if err := os.WriteFile(keep, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Generate(dir, Options{Scale: 0.01}); err == nil {
		t.Fatal("wrote into a non-empty folder")
	}
	if data, _ := os.ReadFile(keep); string(data) != "mine" {
		t.Error("existing file touched")
	}
	// An existing empty folder is fine.
	empty := t.TempDir()
	if _, err := Generate(empty, Options{Scale: 0.005}); err != nil {
		t.Errorf("empty folder refused: %v", err)
	}
}
