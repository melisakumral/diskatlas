package scan

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// maxErrors caps how many read errors a Result keeps verbatim.
const maxErrors = 100

// Options tune a scan.
type Options struct {
	// Workers bounds how many folders are read at the same time. Zero
	// picks a value from the CPU count.
	Workers int
	// FollowSymlinks descends into symbolic links. Every real folder is
	// still visited at most once, so link cycles cannot loop forever.
	FollowSymlinks bool
	// Exclude holds base-name glob patterns (".git", "*.tmp") to skip.
	Exclude []string
}

// Progress is a snapshot of a running scan.
type Progress struct {
	Files  int64 `json:"files"`
	Dirs   int64 `json:"dirs"`
	Bytes  int64 `json:"bytes"`
	Errors int64 `json:"errors"`
}

// Result is a finished scan.
type Result struct {
	Root     *Node         `json:"root"`
	RootPath string        `json:"rootPath"`
	Files    []File        `json:"-"`
	Errors   []string      `json:"errors,omitempty"` // the first read errors
	Started  time.Time     `json:"started"`
	Duration time.Duration `json:"duration"`
	Workers  int           `json:"workers"`
	// ErrorCount counts all unreadable entries, not only those kept in Errors.
	ErrorCount int64 `json:"errorCount"`
	// SymlinksSkipped counts links left alone because following is off.
	SymlinksSkipped int64 `json:"symlinksSkipped"`
	// LoopsAvoided counts folders reached a second time through a link.
	LoopsAvoided int64 `json:"loopsAvoided"`
	// Special counts entries that are neither files, folders nor links
	// (devices, sockets, pipes, Windows junctions).
	Special int64 `json:"special"`
}

// Scanner runs one scan at a time and reports its progress.
type Scanner struct {
	opts Options

	files, dirs, bytes, errs atomic.Int64
}

// New returns a Scanner with the given options.
func New(opts Options) *Scanner {
	if opts.Workers <= 0 {
		opts.Workers = DefaultWorkers()
	}
	return &Scanner{opts: opts}
}

// DefaultWorkers returns the worker count used when none is given: twice
// the CPU count, between 4 and 32. Folder reads mostly wait on the disk,
// so a few more workers than cores keeps it busy.
func DefaultWorkers() int {
	return min(max(2*runtime.NumCPU(), 4), 32)
}

// Scan walks root with the given options.
func Scan(ctx context.Context, root string, opts Options) (*Result, error) {
	return New(opts).Scan(ctx, root)
}

// Progress returns the counters of the running (or last) scan.
func (s *Scanner) Progress() Progress {
	return Progress{Files: s.files.Load(), Dirs: s.dirs.Load(), Bytes: s.bytes.Load(), Errors: s.errs.Load()}
}

// Scan walks root and returns the tree. It only reads: it never opens a
// file for writing, renames or deletes anything.
func (s *Scanner) Scan(ctx context.Context, root string) (*Result, error) {
	s.files.Store(0)
	s.dirs.Store(0)
	s.bytes.Store(0)
	s.errs.Store(0)
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", root)
	}
	for _, p := range s.opts.Exclude {
		if _, err := filepath.Match(p, "x"); err != nil {
			return nil, fmt.Errorf("exclude pattern %q: %w", p, err)
		}
	}
	w := &walker{s: s, ctx: ctx, sem: make(chan struct{}, s.opts.Workers)}
	res := &Result{RootPath: abs, Started: time.Now(), Workers: s.opts.Workers}
	w.res = res
	rootNode := &Node{Name: filepath.Base(abs), Dir: true, ModTime: fi.ModTime()}
	if s.opts.FollowSymlinks {
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			w.visit(real)
		}
	}
	w.dir(rootNode, abs)
	w.wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	aggregate(rootNode)
	res.Root = rootNode
	res.Files = w.files
	res.Duration = time.Since(res.Started)
	res.ErrorCount = s.errs.Load()
	res.SymlinksSkipped = w.symlinks.Load()
	res.LoopsAvoided = w.loops.Load()
	res.Special = w.special.Load()
	return res, nil
}

type walker struct {
	s   *Scanner
	ctx context.Context
	sem chan struct{}
	wg  sync.WaitGroup
	res *Result

	mu    sync.Mutex // guards files and res.Errors
	files []File

	seen                     sync.Map // real folder path -> struct{}
	symlinks, loops, special atomic.Int64
}

type pending struct {
	node *Node
	abs  string
}

// visit records a real folder path and reports whether it is new.
func (w *walker) visit(real string) bool {
	_, dup := w.seen.LoadOrStore(real, struct{}{})
	return !dup
}

func (w *walker) fail(p string, err error) {
	w.s.errs.Add(1)
	w.mu.Lock()
	if len(w.res.Errors) < maxErrors {
		msg := err.Error()
		var pe *fs.PathError
		if errors.As(err, &pe) {
			msg = pe.Op + " " + p + ": " + pe.Err.Error()
		}
		w.res.Errors = append(w.res.Errors, msg)
	}
	w.mu.Unlock()
}

func (w *walker) excluded(name string) bool {
	for _, p := range w.s.opts.Exclude {
		if ok, _ := filepath.Match(p, name); ok {
			return true
		}
	}
	return false
}

// dir reads one folder, records its files and hands its subfolders to the
// worker pool, or walks them inline when every worker is busy.
func (w *walker) dir(n *Node, abs string) {
	if w.ctx.Err() != nil {
		return
	}
	w.s.dirs.Add(1)
	entries, err := os.ReadDir(abs)
	if err != nil {
		n.Err = err.Error()
		w.fail(n.Path, err)
		if len(entries) == 0 {
			return
		}
	}
	var files []File
	var subs []pending
	for _, e := range entries {
		name := e.Name()
		if w.excluded(name) {
			continue
		}
		childAbs := filepath.Join(abs, name)
		rel := joinRel(n.Path, name)
		typ := e.Type()
		var info fs.FileInfo
		switch {
		case typ&fs.ModeSymlink != 0:
			if !w.s.opts.FollowSymlinks {
				w.symlinks.Add(1)
				continue
			}
			info, err = os.Stat(childAbs) // resolves the link
			if err != nil {
				w.fail(rel, err)
				continue
			}
		case typ.IsDir() || typ.IsRegular():
			info, err = e.Info()
			if err != nil {
				w.fail(rel, err)
				continue
			}
		default:
			w.special.Add(1)
			continue
		}
		switch {
		case info.IsDir():
			if w.s.opts.FollowSymlinks {
				real, err := filepath.EvalSymlinks(childAbs)
				if err != nil {
					w.fail(rel, err)
					continue
				}
				if !w.visit(real) {
					w.loops.Add(1)
					continue
				}
			}
			c := &Node{Name: name, Path: rel, Dir: true, ModTime: info.ModTime()}
			n.Children = append(n.Children, c)
			subs = append(subs, pending{c, childAbs})
		case info.Mode().IsRegular():
			size := info.Size()
			n.Children = append(n.Children, &Node{Name: name, Path: rel, Size: size, ModTime: info.ModTime()})
			files = append(files, File{Path: rel, Abs: childAbs, Size: size, ModTime: info.ModTime()})
			w.s.files.Add(1)
			w.s.bytes.Add(size)
		default:
			w.special.Add(1)
		}
	}
	if len(files) > 0 {
		w.mu.Lock()
		w.files = append(w.files, files...)
		w.mu.Unlock()
	}
	for _, p := range subs {
		w.spawn(p)
	}
}

func (w *walker) spawn(p pending) {
	select {
	case w.sem <- struct{}{}:
		w.wg.Add(1)
		go func() {
			defer w.wg.Done()
			defer func() { <-w.sem }()
			w.dir(p.node, p.abs)
		}()
	default:
		w.dir(p.node, p.abs)
	}
}
