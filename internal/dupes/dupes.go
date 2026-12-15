// Package dupes finds files with identical content in three passes: files
// are first grouped by size, then by a hash of their first and last bytes,
// and only the survivors are hashed in full with SHA-256. Most files are
// ruled out without being read at all.
package dupes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/melisakumral/diskatlas/internal/scan"
)

// DefaultPartial is how many bytes the quick pass reads from each end.
const DefaultPartial = 16 << 10

// Options tune the search.
type Options struct {
	// MinSize ignores files smaller than this many bytes (default 1, so
	// empty files are never reported as copies of each other).
	MinSize int64
	// Workers bounds concurrent file reads; zero means scan.DefaultWorkers.
	Workers int
	// Partial is the number of bytes hashed from the start and from the
	// end of a file in the quick pass (default DefaultPartial).
	Partial int64
}

// Group is a set of files with the same content.
type Group struct {
	Size  int64    `json:"size"`
	Hash  string   `json:"sha256"`
	Paths []string `json:"paths"`
	// Reclaimable is the space freed by keeping one copy.
	Reclaimable int64 `json:"reclaimable"`
}

// Stats describes how much work each pass did.
type Stats struct {
	Files         int           `json:"files"`         // files considered
	SizeMatched   int           `json:"sizeMatched"`   // files sharing a size with another
	PartialMatch  int           `json:"partialMatch"`  // files that also share a quick hash
	Confirmed     int           `json:"confirmed"`     // files in a confirmed group
	Groups        int           `json:"groups"`        // groups of identical files
	Reclaimable   int64         `json:"reclaimable"`   // bytes freed by keeping one per group
	BytesRead     int64         `json:"bytesRead"`     // bytes read while hashing
	Unreadable    int           `json:"unreadable"`    // files that could not be opened
	HardlinksSeen int           `json:"hardlinksSeen"` // paths dropped as links to the same file
	Duration      time.Duration `json:"duration"`
}

// Report is the result of Find.
type Report struct {
	Groups []Group `json:"groups"`
	Stats  Stats   `json:"stats"`
}

// Find looks for duplicate files among files. It only opens files for
// reading.
func Find(ctx context.Context, files []scan.File, opts Options) (*Report, error) {
	start := time.Now()
	if opts.MinSize < 1 {
		opts.MinSize = 1
	}
	if opts.Workers <= 0 {
		opts.Workers = scan.DefaultWorkers()
	}
	if opts.Partial <= 0 {
		opts.Partial = DefaultPartial
	}
	f := &finder{ctx: ctx, opts: opts}
	rep := &Report{}

	// Pass 1: size. Free, the scan already knows it.
	bySize := map[int64][]scan.File{}
	for _, file := range files {
		if file.Size < opts.MinSize {
			continue
		}
		rep.Stats.Files++
		bySize[file.Size] = append(bySize[file.Size], file)
	}
	var sizeGroups [][]scan.File
	for _, g := range bySize {
		if len(g) > 1 {
			sizeGroups = append(sizeGroups, g)
			rep.Stats.SizeMatched += len(g)
		}
	}

	// Pass 2: hash of the head and tail of each candidate.
	partial, err := f.split(sizeGroups, f.partialHash)
	if err != nil {
		return nil, err
	}
	for _, g := range partial {
		rep.Stats.PartialMatch += len(g)
	}

	// Pass 3: full SHA-256, skipped for files the quick pass read whole.
	var small, large [][]scan.File
	for _, g := range partial {
		if g[0].Size <= 2*opts.Partial {
			small = append(small, g)
		} else {
			large = append(large, g)
		}
	}
	full, err := f.split(large, f.fullHash)
	if err != nil {
		return nil, err
	}
	// Small files were read completely; label them with a full digest.
	smallFull, err := f.split(small, f.fullHash)
	if err != nil {
		return nil, err
	}
	full = append(full, smallFull...)

	for _, g := range full {
		g = dropHardlinks(g, &rep.Stats)
		if len(g) < 2 {
			continue
		}
		paths := make([]string, len(g))
		for i, file := range g {
			paths[i] = file.Path
		}
		sort.Strings(paths)
		grp := Group{Size: g[0].Size, Hash: f.digest(g[0]), Paths: paths, Reclaimable: g[0].Size * int64(len(g)-1)}
		rep.Groups = append(rep.Groups, grp)
		rep.Stats.Confirmed += len(g)
		rep.Stats.Reclaimable += grp.Reclaimable
	}
	sort.Slice(rep.Groups, func(i, j int) bool {
		a, b := rep.Groups[i], rep.Groups[j]
		if a.Reclaimable != b.Reclaimable {
			return a.Reclaimable > b.Reclaimable
		}
		if a.Size != b.Size {
			return a.Size > b.Size
		}
		return a.Paths[0] < b.Paths[0]
	})
	rep.Stats.Groups = len(rep.Groups)
	rep.Stats.BytesRead = f.read.Load()
	rep.Stats.Unreadable = int(f.unreadable.Load())
	rep.Stats.Duration = time.Since(start)
	return rep, nil
}

type finder struct {
	ctx  context.Context
	opts Options

	read, unreadable atomic.Int64
	digests          sync.Map // abs path -> full hex digest
}

func (f *finder) digest(file scan.File) string {
	if v, ok := f.digests.Load(file.Abs); ok {
		return v.(string)
	}
	return ""
}

// split hashes every file of every group with hash, in parallel, and
// regroups them by (size, hash). Groups that shrink below two are dropped,
// as are files that cannot be read.
func (f *finder) split(groups [][]scan.File, hash func(scan.File) (string, error)) ([][]scan.File, error) {
	type job struct {
		g, i int
	}
	keys := make([][]string, len(groups))
	jobs := make(chan job)
	var wg sync.WaitGroup
	for range f.opts.Workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				h, err := hash(groups[j.g][j.i])
				if err != nil {
					f.unreadable.Add(1)
					h = ""
				}
				keys[j.g][j.i] = h
			}
		}()
	}
	var cancelled error
feed:
	for gi, g := range groups {
		keys[gi] = make([]string, len(g))
		for i := range g {
			if err := f.ctx.Err(); err != nil {
				cancelled = err
				break feed
			}
			select {
			case <-f.ctx.Done():
				cancelled = f.ctx.Err()
				break feed
			case jobs <- job{gi, i}:
			}
		}
	}
	close(jobs)
	wg.Wait()
	if cancelled != nil {
		return nil, cancelled
	}
	var out [][]scan.File
	for gi, g := range groups {
		byKey := map[string][]scan.File{}
		var order []string
		for i, file := range g {
			k := keys[gi][i]
			if k == "" {
				continue
			}
			if _, ok := byKey[k]; !ok {
				order = append(order, k)
			}
			byKey[k] = append(byKey[k], file)
		}
		for _, k := range order {
			if len(byKey[k]) > 1 {
				out = append(out, byKey[k])
			}
		}
	}
	return out, nil
}

func (f *finder) partialHash(file scan.File) (string, error) {
	fh, err := os.Open(file.Abs)
	if err != nil {
		return "", err
	}
	defer func() { _ = fh.Close() }()
	h := sha256.New()
	n := f.opts.Partial
	if file.Size <= 2*n {
		w, err := io.Copy(h, io.LimitReader(fh, file.Size))
		f.read.Add(w)
		if err != nil {
			return "", err
		}
		if w != file.Size {
			return "", errors.New("file changed size during the scan")
		}
		f.digests.Store(file.Abs, hex.EncodeToString(h.Sum(nil)))
		return hex.EncodeToString(h.Sum(nil)), nil
	}
	head, err := io.Copy(h, io.LimitReader(fh, n))
	f.read.Add(head)
	if err != nil {
		return "", err
	}
	if _, err := fh.Seek(file.Size-n, io.SeekStart); err != nil {
		return "", err
	}
	tail, err := io.Copy(h, io.LimitReader(fh, n))
	f.read.Add(tail)
	if err != nil {
		return "", err
	}
	if head+tail != 2*n {
		return "", errors.New("file changed size during the scan")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (f *finder) fullHash(file scan.File) (string, error) {
	if d := f.digest(file); d != "" {
		return d, nil // the quick pass already read the whole file
	}
	fh, err := os.Open(file.Abs)
	if err != nil {
		return "", err
	}
	defer func() { _ = fh.Close() }()
	h := sha256.New()
	w, err := io.Copy(h, fh)
	f.read.Add(w)
	if err != nil {
		return "", err
	}
	if w != file.Size {
		return "", errors.New("file changed size during the scan")
	}
	d := hex.EncodeToString(h.Sum(nil))
	f.digests.Store(file.Abs, d)
	return d, nil
}

// dropHardlinks removes paths that are other names for a file already in
// the group: deleting one would free nothing.
func dropHardlinks(g []scan.File, st *Stats) []scan.File {
	out := g[:0:0]
	var infos []os.FileInfo
	for _, file := range g {
		fi, err := os.Stat(file.Abs)
		if err != nil {
			continue
		}
		linked := false
		for _, prev := range infos {
			if os.SameFile(prev, fi) {
				linked = true
				break
			}
		}
		if linked {
			st.HardlinksSeen++
			continue
		}
		infos = append(infos, fi)
		out = append(out, file)
	}
	return out
}
