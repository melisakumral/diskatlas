package insight

import (
	"testing"
	"time"

	"github.com/melisakumral/diskatlas/internal/scan"
)

var now = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

func ago(days int) time.Time { return now.Add(-time.Duration(days) * 24 * time.Hour) }

func sample() []scan.File {
	return []scan.File{
		{Path: "videos/trip.mp4", Size: 5000, ModTime: ago(900)},
		{Path: "videos/clip.MOV", Size: 3000, ModTime: ago(10)},
		{Path: "photos/a.jpg", Size: 400, ModTime: ago(400)},
		{Path: "photos/b.jpeg", Size: 300, ModTime: ago(2000)},
		{Path: "code/main.go", Size: 20, ModTime: ago(1)},
		{Path: "README", Size: 10, ModTime: ago(100)},
		{Path: "dl/ubuntu.iso", Size: 4000, ModTime: ago(250)},
	}
}

func TestKind(t *testing.T) {
	cases := map[string]string{"mp4": Video, "heic": Image, "flac": Audio, "7z": Archive, "dmg": DiskImage, "pdf": Document, "go": Code, "sqlite": Data, "xyz": Other, "": Other}
	for ext, want := range cases {
		if got := Kind(ext); got != want {
			t.Errorf("Kind(%q) = %q, want %q", ext, got, want)
		}
	}
	if len(CategoryOrder()) != 9 {
		t.Error("CategoryOrder")
	}
}

func TestTypes(t *testing.T) {
	rep := Types(sample())
	if len(rep.Kinds) != 5 {
		t.Fatalf("kinds: %+v", rep.Kinds)
	}
	v := rep.Kinds[0]
	if v.Kind != Video || v.Bytes != 8000 || v.Files != 2 || len(v.Top) != 2 || v.Top[0].Ext != "mp4" {
		t.Errorf("video: %+v", v)
	}
	if rep.Kinds[1].Kind != DiskImage || rep.Kinds[len(rep.Kinds)-1].Kind != Other {
		t.Errorf("order: %+v", rep.Kinds)
	}
	if rep.Extensions[0].Ext != "mp4" || rep.Extensions[len(rep.Extensions)-1].Ext != "" {
		t.Errorf("extensions: %+v", rep.Extensions)
	}
	if len(Types(nil).Kinds) != 0 {
		t.Error("empty input")
	}
}

func TestTopFiles(t *testing.T) {
	files := sample()
	top := TopFiles(files, 2)
	if len(top) != 2 || top[0].Path != "videos/trip.mp4" || top[1].Path != "dl/ubuntu.iso" {
		t.Errorf("top: %+v", top)
	}
	if files[0].Path != "videos/trip.mp4" || files[1].Path != "videos/clip.MOV" {
		t.Error("input reordered")
	}
	if len(TopFiles(files, 0)) != len(files) {
		t.Error("n=0 should return all")
	}
}

func TestTopDirs(t *testing.T) {
	root := &scan.Node{Dir: true, Size: 100, Children: []*scan.Node{
		{Name: "a", Path: "a", Dir: true, Size: 70, Children: []*scan.Node{
			{Name: "deep", Path: "a/deep", Dir: true, Size: 60},
			{Name: "f", Path: "a/f", Size: 10},
		}},
		{Name: "b", Path: "b", Dir: true, Size: 30},
	}}
	all := TopDirs(root, 0, 0)
	if len(all) != 3 || all[0].Path != "a" || all[1].Path != "a/deep" || all[1].Depth != 2 {
		t.Errorf("all: %+v", all)
	}
	shallow := TopDirs(root, 10, 1)
	if len(shallow) != 2 || shallow[1].Path != "b" {
		t.Errorf("depth 1: %+v", shallow)
	}
	if len(TopDirs(root, 1, 0)) != 1 {
		t.Error("limit")
	}
}

func TestStale(t *testing.T) {
	out := Stale(sample(), now, 365*24*time.Hour, 0, 0)
	if len(out) != 3 || out[0].Path != "videos/trip.mp4" || out[2].Path != "photos/b.jpeg" {
		t.Fatalf("stale: %+v", out)
	}
	if out[0].Age != 900*24*time.Hour {
		t.Errorf("age %v", out[0].Age)
	}
	if got := Stale(sample(), now, 365*24*time.Hour, 350, 1); len(got) != 1 {
		t.Errorf("min size + limit: %+v", got)
	}
}

func TestAges(t *testing.T) {
	b := Ages(sample(), now)
	want := []int64{3020, 10, 4000, 400, 5000, 300}
	for i, w := range want {
		if b[i].Bytes != w {
			t.Errorf("bucket %s: %d, want %d", b[i].Label, b[i].Bytes, w)
		}
	}
}

func TestSizes(t *testing.T) {
	files := []scan.File{{Size: 0}, {Size: 4095}, {Size: 4096}, {Size: 2 << 20}, {Size: 5 << 30}}
	b := Sizes(files)
	if b[0].Files != 2 || b[1].Files != 1 || b[3].Files != 1 || b[6].Files != 1 || b[6].Label != "4 GB +" {
		t.Errorf("sizes: %+v", b)
	}
}
