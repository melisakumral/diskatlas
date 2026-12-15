package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/melisakumral/diskatlas/internal/report"
	"github.com/melisakumral/diskatlas/internal/scan"
)

// common holds the flags shared by the scanning commands.
type common struct {
	format  string
	workers int
	follow  bool
	exclude []string
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func (c *common) bind(fs *flag.FlagSet, withFormat bool) {
	fs.IntVar(&c.workers, "workers", 0, "folders read in parallel (default: from the CPU count)")
	fs.BoolVar(&c.follow, "follow", false, "follow symbolic links (each real folder is still visited once)")
	fs.Func("exclude", "skip entries whose name matches this glob; repeat or comma-separate (e.g. .git,node_modules)", func(v string) error {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				c.exclude = append(c.exclude, p)
			}
		}
		return nil
	})
	if withFormat {
		fs.StringVar(&c.format, "format", "table", "output format: table, json or markdown")
	}
}

func (c *common) scanOptions() scan.Options {
	return scan.Options{Workers: c.workers, FollowSymlinks: c.follow, Exclude: c.exclude}
}

func (c *common) outFormat() (report.Format, error) { return report.ParseFormat(c.format) }

// root returns the single folder argument, "." when none is given.
func root(pos []string) (string, error) {
	switch len(pos) {
	case 0:
		return ".", nil
	case 1:
		return pos[0], nil
	}
	return "", errors.New("give one folder to scan")
}

// interruptible returns a context cancelled on Ctrl-C.
func interruptible() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt)
}

// parseArgs parses flags that may appear before, between or after the
// positional arguments, which flag.Parse alone does not allow. A lone "--"
// ends flag parsing.
func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return pos, nil
		}
		if rest[0] == "--" {
			return append(pos, rest[1:]...), nil
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
}
