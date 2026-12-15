package main

import (
	"fmt"
	"io"

	"github.com/melisakumral/diskatlas/internal/dupes"
	"github.com/melisakumral/diskatlas/internal/report"
	"github.com/melisakumral/diskatlas/internal/scan"
	"github.com/melisakumral/diskatlas/internal/units"
)

func init() {
	register(command{
		name:    "dupes",
		usage:   "dupes [flags] [folder]",
		summary: "files with identical content and the space they waste",
		run:     runDupes,
	})
}

func runDupes(args []string, stdout, stderr io.Writer) error {
	var c common
	fs := newFlagSet("dupes", stderr)
	c.bind(fs, true)
	minStr := fs.String("min", "1", "ignore files smaller than this, e.g. 1MB")
	n := fs.Int("n", 0, "show at most this many groups (0: all)")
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
	minSize, err := units.ParseSize(*minStr)
	if err != nil {
		return err
	}
	ctx, stop := interruptible()
	defer stop()
	res, err := scan.Scan(ctx, dir, c.scanOptions())
	if err != nil {
		return err
	}
	rep, err := dupes.Find(ctx, res.Files, dupes.Options{MinSize: minSize, Workers: c.workers})
	if err != nil {
		return err
	}
	groups := rep.Groups
	if *n > 0 && len(groups) > *n {
		groups = groups[:*n]
	}
	g := &report.Grid{
		Title:   fmt.Sprintf("Duplicate files in %s", res.RootPath),
		Columns: []report.Column{{Name: "Group", Right: true}, {Name: "Size", Right: true}, {Name: "Reclaim", Right: true}, {Name: "Path"}},
	}
	for i, grp := range groups {
		for j, p := range grp.Paths {
			if j == 0 {
				g.Rows = append(g.Rows, []string{fmt.Sprint(i + 1), units.FormatSize(grp.Size), units.FormatSize(grp.Reclaimable), p})
			} else {
				g.Rows = append(g.Rows, []string{"", "", "", p})
			}
		}
	}
	st := rep.Stats
	g.Notes = []string{
		fmt.Sprintf("%d groups, %d files; keeping one copy of each would free %s.", st.Groups, st.Confirmed, units.FormatSize(st.Reclaimable)),
		fmt.Sprintf("Passes: %d files -> %d share a size -> %d share a quick hash -> %d confirmed by SHA-256 (%s read).",
			st.Files, st.SizeMatched, st.PartialMatch, st.Confirmed, units.FormatSize(st.BytesRead)),
		"Nothing was deleted. Review each group before removing copies yourself.",
	}
	out := *rep
	out.Groups = groups
	if out.Groups == nil {
		out.Groups = []dupes.Group{}
	}
	return report.Write(stdout, f, g, out)
}
