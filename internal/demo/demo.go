// Package demo writes a synthetic home folder for trying diskatlas and for
// screenshots: videos, photo years, downloads with copies, a project with
// node_modules, an old backup that repeats the photos, and files that look
// alike but differ. Everything is generated from a fixed seed, so two runs
// produce the same tree.
package demo

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Name is the folder name used for the demo tree.
const Name = "demo-home"

// Options tune the generated tree.
type Options struct {
	// Now anchors file ages; zero means time.Now.
	Now time.Time
	// Scale multiplies every file size (default 1, about 140 MB in all).
	// Tests use a small scale to stay fast.
	Scale float64
}

// Summary describes what Generate wrote.
type Summary struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

// entry is one file to write.
type entry struct {
	path string
	size int64
	age  int    // days since last modification
	seed string // content key: entries with the same seed and size are identical
	flip int64  // when > 0, change the byte at this offset (same head and tail, other middle)
}

const (
	kb = int64(1) << 10
	mb = int64(1) << 20
)

// Generate writes the demo tree into dir, which must be missing or empty:
// the generator never writes over existing files.
func Generate(dir string, opts Options) (Summary, error) {
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	if opts.Scale <= 0 {
		opts.Scale = 1
	}
	if err := ensureEmpty(dir); err != nil {
		return Summary{}, err
	}
	var sum Summary
	for _, e := range plan() {
		e.size = max(int64(float64(e.size)*opts.Scale), 1)
		if e.flip > 0 {
			e.flip = e.size / 2
		}
		if err := write(dir, e, opts.Now); err != nil {
			return sum, err
		}
		sum.Files++
		sum.Bytes += e.size
	}
	return sum, nil
}

func ensureEmpty(dir string) error {
	f, err := os.Open(dir) // #nosec G304 -- the folder the user asked the demo to be written to
	if errors.Is(err, os.ErrNotExist) {
		return os.MkdirAll(dir, 0o750)
	}
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	names, err := f.Readdirnames(1)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if len(names) > 0 {
		return fmt.Errorf("%s is not empty; the demo tree is only written into a new or empty folder", dir)
	}
	return nil
}

func write(root string, e entry, now time.Time) error {
	p := filepath.Join(root, filepath.FromSlash(e.path))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	// O_EXCL: never replace a file, even one created behind our back.
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- a path inside the new demo folder
	if err != nil {
		return err
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(e.seed))
	// Filler content only needs to be repeatable, not unpredictable.
	rng := rand.New(rand.NewPCG(h.Sum64(), uint64(e.size))) // #nosec G404 G115 -- deterministic filler; size is positive
	bw := bufio.NewWriterSize(f, 64<<10)
	buf := make([]byte, 8)
	for off := int64(0); off < e.size; off += 8 {
		binary.LittleEndian.PutUint64(buf, rng.Uint64())
		n := min(int64(8), e.size-off)
		if e.flip > 0 && e.flip >= off && e.flip < off+n {
			buf[e.flip-off] ^= 0xff
		}
		if _, err := bw.Write(buf[:n]); err != nil {
			_ = f.Close()
			return err
		}
	}
	if err := bw.Flush(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	t := now.Add(-time.Duration(e.age) * 24 * time.Hour)
	return os.Chtimes(p, t, t)
}

// plan lists every file of the demo tree.
func plan() []entry {
	rng := rand.New(rand.NewPCG(2026, 4)) // #nosec G404 -- a fixed seed keeps the demo tree the same on every run
	var out []entry
	add := func(path string, size int64, age int) {
		out = append(out, entry{path: path, size: size, age: age, seed: path})
	}
	// copyOf repeats the content of an earlier entry under a new path.
	copyOf := func(src, path string, age int) {
		for _, e := range out {
			if e.path == src {
				out = append(out, entry{path: path, size: e.size, age: age, seed: e.seed})
				return
			}
		}
		panic("demo: unknown source " + src)
	}
	between := func(lo, hi int64) int64 { return lo + rng.Int64N(hi-lo+1) }

	// Videos: few files, most of the space.
	add("Videos/2023-iceland/day1-glacier.mp4", 7*mb+300*kb, 560)
	add("Videos/2023-iceland/day2-waterfalls.mp4", 6*mb, 558)
	add("Videos/2023-iceland/drone-coast.mov", 5*mb+200*kb, 556)
	for i := 1; i <= 4; i++ {
		add(fmt.Sprintf("Videos/screen-recordings/rec-%02d.mp4", i), between(900*kb, 2*mb), 20+i*35)
	}
	add("Videos/wedding-2019/ceremony.mkv", 6*mb+700*kb, 2200)

	// Photos: one folder per year, older years first.
	for year := 2019; year <= 2025; year++ {
		n := 8 + rng.IntN(6)
		age := (2026-year)*365 - 60
		for i := 1; i <= n; i++ {
			add(fmt.Sprintf("Photos/%d/IMG_%d%03d.jpg", year, year%100, i), between(120*kb, 380*kb), age+rng.IntN(200))
		}
	}
	for i := 1; i <= 5; i++ {
		add(fmt.Sprintf("Photos/2021/raw/DSC_%04d.cr2", 4100+i), between(1*mb, 1500*kb), 1700)
	}

	// Downloads: installers and archives, some downloaded twice.
	add("Downloads/ubuntu-24.04-desktop-amd64.iso", 8*mb, 600)
	add("Downloads/design-tool-installer.dmg", 4*mb+512*kb, 420)
	copyOf("Downloads/design-tool-installer.dmg", "Downloads/design-tool-installer (1).dmg", 419)
	add("Downloads/dataset-export.zip", 3*mb, 150)
	copyOf("Downloads/dataset-export.zip", "Downloads/dataset-export (copy).zip", 149)
	add("Downloads/setup-x64.exe", 2*mb+100*kb, 800)
	for i := 1; i <= 6; i++ {
		add(fmt.Sprintf("Downloads/invoices/invoice-2025-%02d.pdf", i), between(60*kb, 140*kb), 330-i*30)
	}

	// Projects: a web app with node_modules, a Go tool, an ML experiment.
	pkgs := []string{"react", "lodash", "esbuild", "typescript", "date-fns", "zod", "vite", "postcss", "rollup", "chalk"}
	for _, p := range pkgs {
		files := 6 + rng.IntN(10)
		for i := 0; i < files; i++ {
			ext := []string{"js", "js", "js", "d.ts", "map", "json"}[rng.IntN(6)]
			add(fmt.Sprintf("Projects/atlas-web/node_modules/%s/dist/part%02d.%s", p, i, ext), between(8*kb, 120*kb), 90)
		}
	}
	add("Projects/atlas-web/dist/bundle.js", 1*mb+300*kb, 12)
	add("Projects/atlas-web/src/app.tsx", 18*kb, 3)
	add("Projects/atlas-web/src/charts.tsx", 26*kb, 5)
	for _, f := range []string{"main.go", "scan.go", "report.go", "scan_test.go"} {
		add("Projects/go-tools/"+f, between(4*kb, 16*kb), 7)
	}
	// Same size, different content: the quick hash tells them apart.
	add("Projects/go-tools/testdata/fixture-a.bin", 256*kb, 40)
	add("Projects/go-tools/testdata/fixture-b.bin", 256*kb, 40)
	add("Projects/ml-notebook/data/train.parquet", 5*mb+800*kb, 210)
	add("Projects/ml-notebook/models/model-v1.onnx", 3*mb+200*kb, 240)
	copyOf("Projects/ml-notebook/models/model-v1.onnx", "Projects/ml-notebook/models/model-final.onnx", 200)

	// Music.
	for i := 1; i <= 6; i++ {
		add(fmt.Sprintf("Music/Night Drive/%02d - track.flac", i), between(2*mb, 3*mb), 1300)
	}
	for i := 1; i <= 8; i++ {
		add(fmt.Sprintf("Music/Podcasts/episode-%03d.mp3", 40+i), between(700*kb, 1200*kb), 30+i*20)
	}

	// Documents, including two drafts that differ only in the middle.
	add("Documents/thesis/thesis-final.pdf", 1*mb+400*kb, 1000)
	out = append(out, entry{path: "Documents/thesis/thesis-final-v2.pdf", size: 1*mb + 400*kb, age: 990, seed: "Documents/thesis/thesis-final.pdf", flip: 1})
	copyOf("Documents/thesis/thesis-final.pdf", "Documents/thesis/old/thesis-final-backup.pdf", 1000)
	add("Documents/taxes/2024-return.pdf", 420*kb, 500)
	add("Documents/taxes/receipts.xlsx", 180*kb, 480)
	add("Documents/notes.md", 6*kb, 2)
	add("Documents/budget.csv", 40*kb, 25)

	// An old laptop backup that repeats two photo years.
	for _, e := range append([]entry(nil), out...) {
		if dir := filepath.ToSlash(filepath.Dir(e.path)); dir == "Photos/2019" || dir == "Photos/2020" {
			copyOf(e.path, "Backups/old-laptop-2021/"+e.path, 1800)
		}
	}
	add("Backups/old-laptop-2021/system-image.img", 5*mb, 1810)

	// Caches: many tiny files.
	for i := 0; i < 60; i++ {
		add(fmt.Sprintf(".cache/thumbnails/%02x/%08x.png", i%16, rng.Uint32()), between(2*kb, 14*kb), rng.IntN(60))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out
}
