package insight

import (
	"sort"
	"strings"
	"time"

	"github.com/melisakumral/diskatlas/internal/scan"
)

// TopFiles returns the n largest files, largest first. n <= 0 returns all.
func TopFiles(files []scan.File, n int) []scan.File {
	out := make([]scan.File, len(files))
	copy(out, files)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Size != out[j].Size {
			return out[i].Size > out[j].Size
		}
		return out[i].Path < out[j].Path
	})
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

// DirStat is one folder in a ranking.
type DirStat struct {
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	Files   int64     `json:"files"`
	Dirs    int64     `json:"dirs"`
	Depth   int       `json:"depth"`
	ModTime time.Time `json:"modTime"`
}

// TopDirs returns the n largest folders below root (not root itself),
// largest first. With maxDepth > 0 only folders that many levels deep or
// less are ranked.
func TopDirs(root *scan.Node, n, maxDepth int) []DirStat {
	var out []DirStat
	scan.Walk(root, func(nd *scan.Node) bool {
		if !nd.Dir {
			return false
		}
		depth := 0
		if nd.Path != "" {
			depth = strings.Count(nd.Path, "/") + 1
		}
		if maxDepth > 0 && depth > maxDepth {
			return false
		}
		if depth > 0 {
			out = append(out, DirStat{Path: nd.Path, Size: nd.Size, Files: nd.Files, Dirs: nd.Dirs, Depth: depth, ModTime: nd.ModTime})
		}
		return true
	})
	sort.Slice(out, func(i, j int) bool {
		if out[i].Size != out[j].Size {
			return out[i].Size > out[j].Size
		}
		return out[i].Path < out[j].Path
	})
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

// StaleFile is a file not modified for a long time.
type StaleFile struct {
	scan.File
	Age time.Duration `json:"age"`
}

// Stale returns files not modified for at least olderThan and at least
// minSize bytes, largest first, at most n (all when n <= 0). Modification
// time is used rather than access time: many systems mount disks with
// access times off or updated lazily, so it is the only portable signal.
func Stale(files []scan.File, now time.Time, olderThan time.Duration, minSize int64, n int) []StaleFile {
	var out []StaleFile
	for _, f := range files {
		age := now.Sub(f.ModTime)
		if age >= olderThan && f.Size >= minSize {
			out = append(out, StaleFile{File: f, Age: age})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Size != out[j].Size {
			return out[i].Size > out[j].Size
		}
		return out[i].Path < out[j].Path
	})
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

// AgeBucket is the space held by files whose age falls in a range.
type AgeBucket struct {
	Label string `json:"label"`
	Bytes int64  `json:"bytes"`
	Files int64  `json:"files"`
}

// Ages splits files into age buckets from "this month" to "5y+".
func Ages(files []scan.File, now time.Time) []AgeBucket {
	day := 24 * time.Hour
	limits := []struct {
		label string
		max   time.Duration
	}{
		{"< 1 mo", 30 * day},
		{"1-6 mo", 182 * day},
		{"6-12 mo", 365 * day},
		{"1-2 y", 730 * day},
		{"2-5 y", 1826 * day},
		{"5 y +", 1 << 62},
	}
	out := make([]AgeBucket, len(limits))
	for i, l := range limits {
		out[i].Label = l.label
	}
	for _, f := range files {
		age := now.Sub(f.ModTime)
		for i, l := range limits {
			if age < l.max {
				out[i].Bytes += f.Size
				out[i].Files++
				break
			}
		}
	}
	return out
}

// SizeBucket counts files in a power-of-sixteen size band.
type SizeBucket struct {
	Label string `json:"label"`
	Bytes int64  `json:"bytes"`
	Files int64  `json:"files"`
}

// Sizes splits files into size bands: < 4 KB, < 64 KB, < 1 MB, < 16 MB,
// < 256 MB, < 4 GB and larger.
func Sizes(files []scan.File) []SizeBucket {
	labels := []string{"< 4 KB", "< 64 KB", "< 1 MB", "< 16 MB", "< 256 MB", "< 4 GB", "4 GB +"}
	out := make([]SizeBucket, len(labels))
	for i, l := range labels {
		out[i].Label = l
	}
	for _, f := range files {
		i, limit := 0, int64(4<<10)
		for i < len(labels)-1 && f.Size >= limit {
			i++
			limit *= 16
		}
		out[i].Bytes += f.Size
		out[i].Files++
	}
	return out
}
