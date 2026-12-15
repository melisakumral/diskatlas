package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/melisakumral/diskatlas/internal/demo"
	"github.com/melisakumral/diskatlas/internal/dupes"
	"github.com/melisakumral/diskatlas/internal/logging"
	"github.com/melisakumral/diskatlas/internal/server"
	"github.com/melisakumral/diskatlas/internal/units"
)

func init() {
	register(command{
		name:    "serve",
		usage:   "serve [flags] [folder | -demo]",
		summary: "open the dashboard on 127.0.0.1 with live scan progress",
		run:     runServe,
	})
}

// serveCtx lets tests stop the server; it is a signal context otherwise.
var serveCtx = func() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// serveListening is called with the listener address once serving starts.
var serveListening = func(string) {}

func runServe(args []string, stdout, stderr io.Writer) error {
	var c common
	fs := newFlagSet("serve", stderr)
	c.bind(fs, false)
	addr := fs.String("addr", "127.0.0.1:7979", "listen address")
	token := fs.String("token", os.Getenv("DISKATLAS_TOKEN"), "access token (default: $DISKATLAS_TOKEN, else random and printed at start)")
	allowRemote := fs.Bool("allow-remote", false, "allow listening on a non-loopback address")
	useDemo := fs.Bool("demo", false, "scan a synthetic tree written to a temporary folder instead of a real one")
	scale := fs.Float64("demo-scale", 1, "with -demo, multiply every demo file size")
	staleStr := fs.String("stale", "1y", "files not modified for this long count as stale")
	everyStr := fs.String("every", "0", "rescan this often, e.g. 30m (0: only on start and on request)")
	minStr := fs.String("dupes-min", "1", "ignore files smaller than this when looking for duplicates")
	level := fs.String("log-level", "info", "log level: debug, info, warn, error")
	asJSON := fs.Bool("log-json", false, "write logs as JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	log, err := logging.New(stderr, *level, *asJSON)
	if err != nil {
		return err
	}
	stale, err := units.ParseAge(*staleStr)
	if err != nil {
		return err
	}
	every, err := units.ParseAge(*everyStr)
	if err != nil {
		return err
	}
	minSize, err := units.ParseSize(*minStr)
	if err != nil {
		return err
	}
	dir, label := "", ""
	if *useDemo {
		if len(pos) > 0 {
			return errors.New("-demo scans its own synthetic tree; drop the folder argument")
		}
		tmp, err := os.MkdirTemp("", "diskatlas-demo-")
		if err != nil {
			return err
		}
		// Only the folder this command just created is removed on exit.
		defer func() { _ = os.RemoveAll(tmp) }()
		dir = filepath.Join(tmp, demo.Name)
		sum, err := demo.Generate(dir, demo.Options{Scale: *scale})
		if err != nil {
			return err
		}
		label = "~/" + demo.Name
		log.Info("demo tree written", "files", sum.Files, "bytes", sum.Bytes)
	} else {
		if dir, err = root(pos); err != nil {
			return err
		}
		if dir, err = filepath.Abs(dir); err != nil {
			return err
		}
		label = dir
	}
	srv, err := server.New(server.Config{
		Root:        dir,
		Label:       label,
		Demo:        *useDemo,
		Addr:        *addr,
		Token:       *token,
		AllowRemote: *allowRemote,
		Scan:        c.scanOptions(),
		Dupes:       dupes.Options{MinSize: minSize, Workers: c.workers},
		StaleAfter:  stale,
		Every:       every,
		Logger:      log,
	})
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	url := fmt.Sprintf("http://%s/?token=%s#/overview", ln.Addr(), srv.Token())
	_, _ = fmt.Fprintf(stdout, "diskatlas dashboard: %s\n", url)
	log.Info("serving", "addr", ln.Addr().String(), "root", label)
	serveListening(ln.Addr().String())
	ctx, stop := serveCtx()
	defer stop()
	return srv.Serve(ctx, ln)
}
