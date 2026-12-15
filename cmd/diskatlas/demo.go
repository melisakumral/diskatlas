package main

import (
	"errors"
	"fmt"
	"io"

	"github.com/melisakumral/diskatlas/internal/demo"
	"github.com/melisakumral/diskatlas/internal/units"
)

func init() {
	register(command{
		name:    "demo",
		usage:   "demo [-scale f] <new folder>",
		summary: "write a synthetic home folder to try the other commands on",
		run:     runDemo,
	})
}

func runDemo(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("demo", stderr)
	scale := fs.Float64("scale", 1, "multiply every file size (1 is about 140 MB)")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("give the folder to create, e.g. diskatlas demo testdata/demo-home")
	}
	if *scale <= 0 || *scale > 20 {
		return errors.New("-scale must be above 0 and at most 20")
	}
	sum, err := demo.Generate(pos[0], demo.Options{Scale: *scale})
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "wrote %d files, %s, to %s\n", sum.Files, units.FormatSize(sum.Bytes), pos[0])
	return nil
}
