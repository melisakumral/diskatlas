package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/melisakumral/diskatlas/internal/insight"
	"github.com/melisakumral/diskatlas/internal/report"
	"github.com/melisakumral/diskatlas/internal/scan"
	"github.com/melisakumral/diskatlas/internal/units"
)

func init() {
	register(command{
		name:    "scan",
		usage:   "scan [flags] [folder]",
		summary: "size of every folder, as a tree with share bars",
		run:     runScan,
	})
}

type scanSummary struct {
	Root     string              `json:"root"`
	Bytes    int64               `json:"bytes"`
	Files    int64               `json:"files"`
	Dirs     int64               `json:"dirs"`
	Duration string              `json:"duration"`
	Workers  int                 `json:"workers"`
	Errors   int64               `json:"errors"`
	Tree     *scan.Node          `json:"tree"`
	Kinds    []insight.KindStat  `json:"kinds"`
	Ages     []insight.AgeBucket `json:"ages"`
}

func runScan(args []string, stdout, stderr io.Writer) error {
	var c common
	fs := newFlagSet("scan", stderr)
	c.bind(fs, true)
	depth := fs.Int("depth", 2, "folder levels to show")
	limit := fs.Int("n", 12, "entries to show per folder")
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
	ctx, stop := interruptible()
	defer stop()
	res, err := scan.Scan(ctx, dir, c.scanOptions())
	if err != nil {
		return err
	}
	tree := scan.Prune(res.Root, max(*depth, 1), max(*limit, 1), 0, true)
	sum := scanSummary{
		Root: res.RootPath, Bytes: res.Root.Size, Files: res.Root.Files, Dirs: res.Root.Dirs,
		Duration: res.Duration.Round(time.Millisecond).String(), Workers: res.Workers, Errors: res.ErrorCount,
		Tree: tree, Kinds: insight.Types(res.Files).Kinds, Ages: insight.Ages(res.Files, time.Now()),
	}
	g := &report.Grid{
		Title:   fmt.Sprintf("%s  %s in %d files, %d folders", res.RootPath, units.FormatSize(res.Root.Size), res.Root.Files, res.Root.Dirs),
		Columns: []report.Column{{Name: "Size", Right: true}, {Name: "Share", Right: true}, {Name: ""}, {Name: "Files", Right: true}, {Name: "Path"}},
	}
	var rows func(n *scan.Node, indent int)
	rows = func(n *scan.Node, indent int) {
		for _, ch := range n.Children {
			name := ch.Name
			switch {
			case ch.Rest:
				name = "(other)"
			case ch.Dir:
				name += "/"
			}
			frac := 0.0
			if res.Root.Size > 0 {
				frac = float64(ch.Size) / float64(res.Root.Size)
			}
			g.Rows = append(g.Rows, []string{
				units.FormatSize(ch.Size), fmt.Sprintf("%.1f%%", frac*100), report.Bar(frac, 16),
				fmt.Sprint(ch.Files), strings.Repeat("  ", indent) + name,
			})
			rows(ch, indent+1)
		}
	}
	rows(tree, 0)
	var kinds []string
	for i, k := range sum.Kinds {
		if i == 4 {
			break
		}
		kinds = append(kinds, fmt.Sprintf("%s %s", k.Kind, units.FormatSize(k.Bytes)))
	}
	g.Notes = append(g.Notes, "Largest types: "+strings.Join(kinds, ", "))
	g.Notes = append(g.Notes, fmt.Sprintf("Scanned in %s with %d workers.", sum.Duration, res.Workers))
	if res.ErrorCount > 0 {
		g.Notes = append(g.Notes, fmt.Sprintf("%d entries could not be read; their sizes are missing.", res.ErrorCount))
	}
	return report.Write(stdout, f, g, sum)
}
