package dupes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/melisakumral/diskatlas/internal/scan"
)

func write(t *testing.T, root, name string, data []byte) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func scanFiles(t *testing.T, root string) []scan.File {
	t.Helper()
	res, err := scan.Scan(context.Background(), root, scan.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return res.Files
}

func TestFindThreePasses(t *testing.T) {
	root := t.TempDir()
	base := bytes.Repeat([]byte("0123456789"), 10) // 100 bytes
	write(t, root, "a/copy1.bin", base)
	write(t, root, "b/copy2.bin", base)
	write(t, root, "c/copy3.bin", base)
	// Same size, different first bytes: ruled out by the quick pass.
	other := bytes.Clone(base)
	other[0] = 'X'
	write(t, root, "d/head.bin", other)
	// Same size, same head and tail, different middle: only the full
	// hash can tell it apart.
	mid := bytes.Clone(base)
	mid[50] = 'M'
	write(t, root, "e/middle.bin", mid)
	// A lone size and two empty files: never reported.
	write(t, root, "lonely.txt", []byte("hello"))
	write(t, root, "empty1", nil)
	write(t, root, "empty2", nil)
	// A small pair that the quick pass reads whole.
	write(t, root, "s1.txt", []byte("tiny"))
	write(t, root, "s2.txt", []byte("tiny"))

	rep, err := Find(context.Background(), scanFiles(t, root), Options{Partial: 8, Workers: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Groups) != 2 {
		t.Fatalf("groups: %+v", rep.Groups)
	}
	g := rep.Groups[0]
	want := sha256.Sum256(base)
	if g.Size != 100 || len(g.Paths) != 3 || g.Reclaimable != 200 || g.Hash != hex.EncodeToString(want[:]) {
		t.Errorf("big group: %+v", g)
	}
	if g.Paths[0] != "a/copy1.bin" || g.Paths[2] != "c/copy3.bin" {
		t.Errorf("paths not sorted: %v", g.Paths)
	}
	tiny := sha256.Sum256([]byte("tiny"))
	if s := rep.Groups[1]; s.Size != 4 || s.Hash != hex.EncodeToString(tiny[:]) || s.Reclaimable != 4 {
		t.Errorf("small group: %+v", s)
	}
	st := rep.Stats
	if st.Files != 8 || st.SizeMatched != 7 || st.PartialMatch != 6 || st.Confirmed != 5 || st.Groups != 2 || st.Reclaimable != 204 {
		t.Errorf("stats: %+v", st)
	}
	// Quick pass reads 2*8 bytes of five 100-byte files plus two 4-byte
	// files; the full pass reads four 100-byte files in full.
	if st.BytesRead != 5*16+2*4+4*100 {
		t.Errorf("bytes read: %d", st.BytesRead)
	}
}

func TestMinSize(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a", []byte("same"))
	write(t, root, "b", []byte("same"))
	rep, err := Find(context.Background(), scanFiles(t, root), Options{MinSize: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Groups) != 0 || rep.Stats.Files != 0 {
		t.Errorf("min size ignored: %+v", rep)
	}
}

func TestHardlinksAreNotDuplicates(t *testing.T) {
	root := t.TempDir()
	write(t, root, "orig.bin", []byte("payload"))
	if err := os.Link(filepath.Join(root, "orig.bin"), filepath.Join(root, "link.bin")); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	rep, err := Find(context.Background(), scanFiles(t, root), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Groups) != 0 || rep.Stats.HardlinksSeen != 1 {
		t.Errorf("hard link reported: %+v", rep)
	}
}

func TestUnreadableFileIsSkipped(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a", []byte("same"))
	write(t, root, "b", []byte("same"))
	files := scanFiles(t, root)
	files = append(files, scan.File{Path: "gone", Abs: filepath.Join(root, "gone"), Size: 4})
	rep, err := Find(context.Background(), files, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Groups) != 1 || len(rep.Groups[0].Paths) != 2 || rep.Stats.Unreadable != 1 {
		t.Errorf("report: %+v", rep)
	}
}

func TestFindDoesNotModify(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a", []byte("same"))
	write(t, root, "b", []byte("same"))
	files := scanFiles(t, root)
	if _, err := Find(context.Background(), files, Options{}); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f.Abs)
		if err != nil || string(data) != "same" {
			t.Errorf("%s changed: %q %v", f.Path, data, err)
		}
	}
}

func TestFindCancelled(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a", []byte("same"))
	write(t, root, "b", []byte("same"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Find(ctx, scanFiles(t, root), Options{Workers: 1}); err == nil {
		t.Error("cancelled search returned no error")
	}
}
