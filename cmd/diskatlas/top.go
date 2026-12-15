package main

import (
	"fmt"
	"io"
	"time"

	"github.com/melisakumral/diskatlas/internal/insight"
	"github.com/melisakumral/diskatlas/internal/report"
	"github.com/melisakumral/diskatlas/internal/scan"
	"github.com/melisakumral/diskatlas/internal/units"
)

func init() {
	register(command{
		name:    "top",
		usage:   "top [flags] [folder]",
		summary: "largest files or folders, optionally only old ones",
		run:     runTop,
	})
}

type topRow struct {
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
	Kind    string    `json:"kind,omitempty"`
	Files   int64     `json:"files,omitempty"`
}

func runTop(args []string, stdout, stderr io.Writer) error {
	var c common
	fs := newFlagSet("top", stderr)
	c.bind(fs, true)
	n := fs.Int("n", 20, "how many entries to list")
	dirs := fs.Bool("dirs", false, "rank folders instead of files")
	depth := fs.Int("depth", 0, "with -dirs, rank only folders this many levels deep or less (0: any)")
	olderStr := fs.String("older", "", "only files not modified for this long, e.g. 180d, 2y")
	minStr := fs.String("min", "0", "only files at least this large, e.g. 100MB")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	dir, err := root(pos)
	if err != nil {
		return err
	}
	f, err := c.outFormat()
	if err != nil {
		return err
	}
	older, err := units.ParseAge(*olderStr)
	if err != nil {
		return err
	}
	minSize, err := units.ParseSize(*minStr)
	if err != nil {
		return err
	}
	if *dirs && (older > 0 || minSize > 0) {
		return fmt.Errorf("-older and -min apply to files; drop -dirs")
	}
	ctx, stop := interruptible()
	defer stop()
	res, err := scan.Scan(ctx, dir, c.scanOptions())
	if err != nil {
		return err
	}
	now := time.Now()
	var rows []topRow
	g := &report.Grid{}
	if *dirs {
		g.Title = fmt.Sprintf("Largest folders in %s", res.RootPath)
		g.Columns = []report.Column{{Name: "Size", Right: true}, {Name: "Share", Right: true}, {Name: "Files", Right: true}, {Name: "Folder"}}
		for _, d := range insight.TopDirs(res.Root, *n, *depth) {
			rows = append(rows, topRow{Path: d.Path, Size: d.Size, ModTime: d.ModTime, Files: d.Files})
			g.Rows = append(g.Rows, []string{units.FormatSize(d.Size), fmt.Sprintf("%.1f%%", units.Percent(d.Size, res.Root.Size)), fmt.Sprint(d.Files), d.Path + "/"})
		}
	} else {
		g.Title = fmt.Sprintf("Largest files in %s", res.RootPath)
		if older > 0 {
			g.Title = fmt.Sprintf("Largest files in %s untouched for %s", res.RootPath, units.FormatAge(older))
		}
		g.Columns = []report.Column{{Name: "Size", Right: true}, {Name: "Modified", Right: true}, {Name: "Kind"}, {Name: "Path"}}
		var total int64
		for _, s := range insight.Stale(res.Files, now, older, minSize, 0) {
			total += s.Size
			if len(rows) >= *n && *n > 0 {
				continue
			}
			kind := insight.Kind(s.Ext())
			rows = append(rows, topRow{Path: s.Path, Size: s.Size, ModTime: s.ModTime, Kind: kind})
			g.Rows = append(g.Rows, []string{units.FormatSize(s.Size), units.FormatAge(s.Age) + " ago", kind, s.Path})
		}
		if older > 0 {
			g.Notes = append(g.Notes, fmt.Sprintf("%s in files untouched for %s or more.", units.FormatSize(total), units.FormatAge(older)))
		}
	}
	if rows == nil {
		rows = []topRow{}
	}
	return report.Write(stdout, f, g, rows)
}
