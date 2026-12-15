package server

import (
	"time"

	"github.com/melisakumral/diskatlas/internal/dupes"
	"github.com/melisakumral/diskatlas/internal/insight"
	"github.com/melisakumral/diskatlas/internal/scan"
)

// Limits on how much of a scan the dashboard receives.
const (
	treeDepth    = 7
	treeChildren = 16
	treeMinFrac  = 0.004
	listLimit    = 60
	groupLimit   = 80
)

// Snapshot is everything the dashboard shows, built after each scan.
type Snapshot struct {
	Version   int       `json:"version"`
	Status    string    `json:"status"` // scanning, ready or error
	Error     string    `json:"error,omitempty"`
	Root      string    `json:"root"`
	Demo      bool      `json:"demo"`
	ScannedAt time.Time `json:"scannedAt"`

	Scan   ScanMeta `json:"scan"`
	Totals Totals   `json:"totals"`

	Tree       *scan.Node           `json:"tree,omitempty"`
	TopFiles   []FileRow            `json:"topFiles"`
	TopDirs    []insight.DirStat    `json:"topDirs"`
	Dupes      DupeView             `json:"dupes"`
	Types      insight.TypeReport   `json:"types"`
	Ages       []insight.AgeBucket  `json:"ages"`
	Sizes      []insight.SizeBucket `json:"sizes"`
	Stale      []FileRow            `json:"stale"`
	StaleAfter int                  `json:"staleAfterDays"`
}

// ScanMeta describes how the last scan went.
type ScanMeta struct {
	DurationMS      int64    `json:"durationMs"`
	HashMS          int64    `json:"hashMs"`
	Workers         int      `json:"workers"`
	Follow          bool     `json:"followSymlinks"`
	ErrorCount      int64    `json:"errorCount"`
	Errors          []string `json:"errors,omitempty"`
	SymlinksSkipped int64    `json:"symlinksSkipped"`
	LoopsAvoided    int64    `json:"loopsAvoided"`
	Special         int64    `json:"special"`
}

// Totals are the headline numbers.
type Totals struct {
	Bytes          int64 `json:"bytes"`
	Files          int64 `json:"files"`
	Dirs           int64 `json:"dirs"`
	Reclaimable    int64 `json:"reclaimable"`
	DuplicateFiles int   `json:"duplicateFiles"`
	StaleBytes     int64 `json:"staleBytes"`
	StaleFiles     int   `json:"staleFiles"`
}

// FileRow is a file in a list.
type FileRow struct {
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
	Kind    string    `json:"kind"`
	AgeDays int       `json:"ageDays"`
}

// DupeView is the duplicate report trimmed for the dashboard.
type DupeView struct {
	Groups []dupes.Group `json:"groups"`
	Stats  dupes.Stats   `json:"stats"`
}

// BuildSnapshot turns a scan and its duplicate report into a Snapshot.
func BuildSnapshot(res *scan.Result, rep *dupes.Report, now time.Time, staleAfter time.Duration) Snapshot {
	day := 24 * time.Hour
	row := func(f scan.File) FileRow {
		return FileRow{Path: f.Path, Size: f.Size, ModTime: f.ModTime, Kind: insight.Kind(f.Ext()), AgeDays: int(now.Sub(f.ModTime) / day)}
	}
	s := Snapshot{
		Status:     "ready",
		ScannedAt:  res.Started,
		StaleAfter: int(staleAfter / day),
		Scan: ScanMeta{
			DurationMS:      res.Duration.Milliseconds(),
			HashMS:          rep.Stats.Duration.Milliseconds(),
			Workers:         res.Workers,
			ErrorCount:      res.ErrorCount,
			Errors:          res.Errors,
			SymlinksSkipped: res.SymlinksSkipped,
			LoopsAvoided:    res.LoopsAvoided,
			Special:         res.Special,
		},
		Totals: Totals{
			Bytes:          res.Root.Size,
			Files:          res.Root.Files,
			Dirs:           res.Root.Dirs,
			Reclaimable:    rep.Stats.Reclaimable,
			DuplicateFiles: rep.Stats.Confirmed,
		},
		Tree:    scan.Prune(res.Root, treeDepth, treeChildren, treeMinFrac, true),
		TopDirs: insight.TopDirs(res.Root, listLimit, 0),
		Types:   insight.Types(res.Files),
		Ages:    insight.Ages(res.Files, now),
		Sizes:   insight.Sizes(res.Files),
	}
	s.Tree.Name = ""
	for _, f := range insight.TopFiles(res.Files, listLimit) {
		s.TopFiles = append(s.TopFiles, row(f))
	}
	stale := insight.Stale(res.Files, now, staleAfter, 0, 0)
	s.Totals.StaleFiles = len(stale)
	for i, f := range stale {
		s.Totals.StaleBytes += f.Size
		if i < listLimit {
			s.Stale = append(s.Stale, row(f.File))
		}
	}
	s.Dupes.Stats = rep.Stats
	s.Dupes.Groups = rep.Groups
	if len(s.Dupes.Groups) > groupLimit {
		s.Dupes.Groups = s.Dupes.Groups[:groupLimit]
	}
	if s.Dupes.Groups == nil {
		s.Dupes.Groups = []dupes.Group{}
	}
	return s
}
