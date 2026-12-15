package scan

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// tree writes files (slash path -> size) under a temp folder.
func tree(t *testing.T, files map[string]int) string {
	t.Helper()
	root := t.TempDir()
	for p, size := range files {
		abs := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestScanSizesAndCounts(t *testing.T) {
	root := tree(t, map[string]int{
		"a.txt":            10,
		"photos/x.jpg":     300,
		"photos/y.jpg":     200,
		"photos/old/z.jpg": 1000,
		"code/main.go":     50,
	})
	if err := os.MkdirAll(filepath.Join(root, "empty"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, workers := range []int{1, 2, 16} {
		res, err := Scan(context.Background(), root, Options{Workers: workers})
		if err != nil {
			t.Fatal(err)
		}
		r := res.Root
		if r.Size != 1560 || r.Files != 5 || r.Dirs != 4 {
			t.Fatalf("workers=%d root size=%d files=%d dirs=%d", workers, r.Size, r.Files, r.Dirs)
		}
		if len(res.Files) != 5 {
			t.Fatalf("files: %d", len(res.Files))
		}
		photos := Find(r, "photos")
		if photos == nil || photos.Size != 1500 || photos.Files != 3 || photos.Dirs != 1 {
			t.Fatalf("photos: %+v", photos)
		}
		// Children are sorted largest first.
		if r.Children[0].Name != "photos" || photos.Children[0].Name != "old" {
			t.Errorf("order: %s, %s", r.Children[0].Name, photos.Children[0].Name)
		}
		if Find(r, "photos/old/z.jpg").Path != "photos/old/z.jpg" {
			t.Error("relative path")
		}
		if Find(r, "nope") != nil || Find(r, "") != r {
			t.Error("Find")
		}
		if res.Workers != workers || res.Duration <= 0 && res.Started.IsZero() {
			t.Error("metadata")
		}
	}
}

func TestScanDoesNotModify(t *testing.T) {
	root := tree(t, map[string]int{"a/b.bin": 64, "c.txt": 3})
	before := snapshot(t, root)
	if _, err := Scan(context.Background(), root, Options{}); err != nil {
		t.Fatal(err)
	}
	if after := snapshot(t, root); after != before {
		t.Errorf("tree changed:\n%s\n%s", before, after)
	}
}

func snapshot(t *testing.T, root string) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		lines = append(lines, p+" "+fi.ModTime().String()+" "+fi.Mode().String())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func TestScanExclude(t *testing.T) {
	root := tree(t, map[string]int{".git/objects/x": 500, "keep.txt": 5, "tmp.tmp": 7})
	res, err := Scan(context.Background(), root, Options{Exclude: []string{".git", "*.tmp"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Root.Size != 5 || res.Root.Files != 1 {
		t.Errorf("size=%d files=%d", res.Root.Size, res.Root.Files)
	}
	if _, err := Scan(context.Background(), root, Options{Exclude: []string{"["}}); err == nil {
		t.Error("bad pattern accepted")
	}
}

func TestScanRejectsFile(t *testing.T) {
	root := tree(t, map[string]int{"f": 1})
	if _, err := Scan(context.Background(), filepath.Join(root, "f"), Options{}); err == nil {
		t.Error("file accepted as root")
	}
	if _, err := Scan(context.Background(), filepath.Join(root, "missing"), Options{}); err == nil {
		t.Error("missing root accepted")
	}
}

func TestScanCancelled(t *testing.T) {
	root := tree(t, map[string]int{"a/b": 1})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Scan(ctx, root, Options{}); err == nil {
		t.Error("cancelled scan returned no error")
	}
}

// symlinkOrSkip creates a link or skips the test where links need
// privileges (Windows without developer mode).
func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func TestSymlinksSkippedByDefault(t *testing.T) {
	root := tree(t, map[string]int{"real/data.bin": 100})
	symlinkOrSkip(t, filepath.Join(root, "real"), filepath.Join(root, "alias"))
	res, err := Scan(context.Background(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Root.Size != 100 || res.SymlinksSkipped != 1 {
		t.Errorf("size=%d skipped=%d", res.Root.Size, res.SymlinksSkipped)
	}
}

func TestSymlinkLoopGuard(t *testing.T) {
	root := tree(t, map[string]int{"a/b/data.bin": 100})
	// a/b/up points back at a: following it naively never ends.
	symlinkOrSkip(t, filepath.Join(root, "a"), filepath.Join(root, "a", "b", "up"))
	// alias points at a folder that is also reached directly.
	symlinkOrSkip(t, filepath.Join(root, "a", "b"), filepath.Join(root, "alias"))
	done := make(chan struct{})
	var res *Result
	var err error
	go func() {
		res, err = Scan(context.Background(), root, Options{FollowSymlinks: true})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("scan did not finish: link loop")
	}
	if err != nil {
		t.Fatal(err)
	}
	if res.Root.Size != 100 {
		t.Errorf("size counted twice: %d", res.Root.Size)
	}
	if res.LoopsAvoided < 2 {
		t.Errorf("loops avoided: %d", res.LoopsAvoided)
	}
}

func TestProgress(t *testing.T) {
	root := tree(t, map[string]int{"a/1": 10, "a/2": 20, "b/3": 30})
	s := New(Options{Workers: 2})
	if _, err := s.Scan(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	p := s.Progress()
	if p.Files != 3 || p.Bytes != 60 || p.Dirs != 3 {
		t.Errorf("progress: %+v", p)
	}
	if DefaultWorkers() < 4 || DefaultWorkers() > 32 {
		t.Error("DefaultWorkers out of range")
	}
}

func TestExt(t *testing.T) {
	cases := map[string]string{
		"a/b/photo.JPG":  "jpg",
		"archive.tar.gz": "gz",
		".bashrc":        "",
		"Makefile":       "",
		"dir.d/file":     "",
		"trailing.":      "",
	}
	for in, want := range cases {
		if got := Ext(in); got != want {
			t.Errorf("Ext(%q) = %q, want %q", in, got, want)
		}
	}
	if (File{Path: "x.MP4"}).Ext() != "mp4" {
		t.Error("File.Ext")
	}
}

func TestPrune(t *testing.T) {
	root := tree(t, map[string]int{
		"big/a/deep/x": 600,
		"big/b":        200,
		"small/c":      10,
		"small2/d":     5,
		"loose.bin":    185,
	})
	res, err := Scan(context.Background(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	p := Prune(res.Root, 2, 10, 0.02, false)
	if p.Size != 1000 {
		t.Fatalf("size %d", p.Size)
	}
	names := map[string]*Node{}
	for _, c := range p.Children {
		names[c.Name] = c
	}
	// small (1%) and small2 (0.5%) and the loose file fold into "other".
	if names["big"] == nil || names["other"] == nil || names["small"] != nil {
		t.Fatalf("children: %v", names)
	}
	if !names["other"].Rest || names["other"].Size != 200 {
		t.Errorf("other: %+v", names["other"])
	}
	// Depth limit: big/a is kept but has no children.
	a := Find(p, "big/a")
	if a == nil || len(a.Children) != 0 {
		t.Errorf("depth limit: %+v", a)
	}
	// The original tree is untouched.
	if Find(res.Root, "big/a/deep") == nil {
		t.Error("prune modified the source")
	}
	withFiles := Prune(res.Root, 1, 1, 0, true)
	if len(withFiles.Children) != 2 || !withFiles.Children[1].Rest {
		t.Errorf("maxChildren: %+v", withFiles.Children)
	}
	var count int
	Walk(res.Root, func(n *Node) bool { count++; return n.Name != "big" })
	if count != 7 {
		t.Errorf("walk visited %d", count)
	}
}
