// Package report renders command output as an aligned text table,
// Markdown or JSON.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// Format is an output format.
type Format string

// Supported formats.
const (
	Table    Format = "table"
	JSON     Format = "json"
	Markdown Format = "markdown"
)

// ParseFormat accepts table, json, markdown and the short forms md and txt.
func ParseFormat(s string) (Format, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "table", "txt", "text":
		return Table, nil
	case "json":
		return JSON, nil
	case "markdown", "md":
		return Markdown, nil
	}
	return "", fmt.Errorf("unknown format %q (want table, json or markdown)", s)
}

// Column describes one column of a Grid.
type Column struct {
	Name  string
	Right bool // right-align (numbers)
}

// Grid is a titled table of strings.
type Grid struct {
	Title   string
	Columns []Column
	Rows    [][]string
	Notes   []string // lines printed under the table
}

// Write renders g in format f. JSON output encodes v instead of the grid,
// so it keeps full numbers rather than the rounded strings of the table.
func Write(w io.Writer, f Format, g *Grid, v any) error {
	switch f {
	case JSON:
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	case Markdown:
		return g.markdown(w)
	}
	return g.text(w)
}

func width(s string) int { return utf8.RuneCountInString(s) }

func pad(s string, n int, right bool) string {
	gap := n - width(s)
	if gap <= 0 {
		return s
	}
	if right {
		return strings.Repeat(" ", gap) + s
	}
	return s + strings.Repeat(" ", gap)
}

func (g *Grid) widths() []int {
	ws := make([]int, len(g.Columns))
	for i, c := range g.Columns {
		ws[i] = width(c.Name)
	}
	for _, r := range g.Rows {
		for i := range ws {
			if i < len(r) && width(r[i]) > ws[i] {
				ws[i] = width(r[i])
			}
		}
	}
	return ws
}

func (g *Grid) text(w io.Writer) error {
	var b strings.Builder
	if g.Title != "" {
		b.WriteString(g.Title + "\n\n")
	}
	ws := g.widths()
	line := func(cells []string, upper bool) {
		parts := make([]string, len(ws))
		for i := range ws {
			cell := ""
			if i < len(cells) {
				cell = cells[i]
			}
			if upper {
				cell = strings.ToUpper(cell)
			}
			parts[i] = pad(cell, ws[i], g.Columns[i].Right)
		}
		b.WriteString(strings.TrimRight(strings.Join(parts, "  "), " ") + "\n")
	}
	names := make([]string, len(g.Columns))
	for i, c := range g.Columns {
		names[i] = c.Name
	}
	line(names, true)
	for _, r := range g.Rows {
		line(r, false)
	}
	if len(g.Rows) == 0 {
		b.WriteString("(nothing found)\n")
	}
	if len(g.Notes) > 0 {
		b.WriteString("\n")
		for _, n := range g.Notes {
			b.WriteString(n + "\n")
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func escapeMD(s string) string {
	return strings.NewReplacer("|", `\|`, "\n", " ").Replace(s)
}

func (g *Grid) markdown(w io.Writer) error {
	var b strings.Builder
	if g.Title != "" {
		b.WriteString("## " + g.Title + "\n\n")
	}
	b.WriteString("|")
	for _, c := range g.Columns {
		b.WriteString(" " + escapeMD(c.Name) + " |")
	}
	b.WriteString("\n|")
	for _, c := range g.Columns {
		if c.Right {
			b.WriteString(" ---: |")
		} else {
			b.WriteString(" --- |")
		}
	}
	b.WriteString("\n")
	for _, r := range g.Rows {
		b.WriteString("|")
		for i := range g.Columns {
			cell := ""
			if i < len(r) {
				cell = r[i]
			}
			b.WriteString(" " + escapeMD(cell) + " |")
		}
		b.WriteString("\n")
	}
	if len(g.Notes) > 0 {
		b.WriteString("\n")
		for _, n := range g.Notes {
			b.WriteString(n + "\n")
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// Bar draws frac (0..1) as a bar of n cells using eighth blocks.
func Bar(frac float64, n int) string {
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	eighths := int(frac*float64(n*8) + 0.5)
	full, part := eighths/8, eighths%8
	s := strings.Repeat("█", full)
	if part > 0 {
		s += string([]rune(" ▏▎▍▌▋▊▉")[part])
	}
	return s
}
