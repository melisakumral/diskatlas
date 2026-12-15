// Package scan walks a directory tree in parallel, read-only, and builds a
// size-annotated tree of its folders and files.
package scan

import (
	"path"
	"sort"
	"strings"
	"time"
)

// Node is a folder or file in the scanned tree. Sizes of folders include
// everything below them.
type Node struct {
	Name     string    `json:"name"`
	Path     string    `json:"path"` // slash-separated, relative to the root; "" for the root
	Dir      bool      `json:"dir"`
	Size     int64     `json:"size"`
	Files    int64     `json:"files"` // files at or below this node
	Dirs     int64     `json:"dirs"`  // folders below this node
	ModTime  time.Time `json:"modTime"`
	Children []*Node   `json:"children,omitempty"`
	// Rest marks a node that groups many small items of one folder.
	Rest bool `json:"rest,omitempty"`
	// Err is set when a folder could not be read; its size is then partial.
	Err string `json:"err,omitempty"`
}

// File is a regular file found by the scan.
type File struct {
	Path    string    `json:"path"` // slash-separated, relative to the root
	Abs     string    `json:"-"`    // absolute path on disk, used for hashing
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

// Ext returns the lower-case extension of the file without the dot, or ""
// when it has none. Dot files such as ".bashrc" have no extension.
func (f File) Ext() string { return Ext(f.Path) }

// Ext returns the lower-case extension of a slash path without the dot.
func Ext(p string) string {
	base := path.Base(p)
	i := strings.LastIndexByte(base, '.')
	if i <= 0 || i == len(base)-1 {
		return ""
	}
	return strings.ToLower(base[i+1:])
}

// aggregate fills folder sizes, counts and modification times bottom-up and
// sorts every folder's children largest first.
func aggregate(n *Node) {
	if !n.Dir {
		n.Files = 1
		return
	}
	var size, files, dirs int64
	newest := n.ModTime
	for _, c := range n.Children {
		aggregate(c)
		size += c.Size
		files += c.Files
		dirs += c.Dirs
		if c.Dir {
			dirs++
		}
		if c.ModTime.After(newest) {
			newest = c.ModTime
		}
	}
	n.Size, n.Files, n.Dirs, n.ModTime = size, files, dirs, newest
	SortChildren(n)
}

// SortChildren orders a folder's children by size, then name.
func SortChildren(n *Node) {
	sort.Slice(n.Children, func(i, j int) bool {
		a, b := n.Children[i], n.Children[j]
		if a.Size != b.Size {
			return a.Size > b.Size
		}
		return a.Name < b.Name
	})
}

// Walk calls fn for n and every node below it, parents before children.
// Returning false from fn skips the node's children.
func Walk(n *Node, fn func(*Node) bool) {
	if n == nil || !fn(n) {
		return
	}
	for _, c := range n.Children {
		Walk(c, fn)
	}
}

// Find returns the node at the slash path rel, or nil.
func Find(root *Node, rel string) *Node {
	rel = strings.Trim(rel, "/")
	if rel == "" {
		return root
	}
	n := root
	for _, part := range strings.Split(rel, "/") {
		var next *Node
		for _, c := range n.Children {
			if c.Name == part {
				next = c
				break
			}
		}
		if next == nil {
			return nil
		}
		n = next
	}
	return n
}

// Prune returns a copy of the tree limited to maxDepth levels below n.
// Within each folder, children smaller than minFrac of the whole tree, or
// beyond the first maxChildren, are folded into one "other" node so a chart
// stays readable. File nodes are kept only when showFiles is true.
func Prune(n *Node, maxDepth, maxChildren int, minFrac float64, showFiles bool) *Node {
	total := n.Size
	var rec func(src *Node, depth int) *Node
	rec = func(src *Node, depth int) *Node {
		out := *src
		out.Children = nil
		if !src.Dir || depth >= maxDepth {
			return &out
		}
		var rest Node
		for _, c := range src.Children {
			if !c.Dir && !showFiles {
				rest.add(c)
				continue
			}
			if len(out.Children) >= maxChildren || (total > 0 && float64(c.Size) < minFrac*float64(total)) {
				rest.add(c)
				continue
			}
			out.Children = append(out.Children, rec(c, depth+1))
		}
		if rest.Size > 0 {
			rest.Name = "other"
			if len(out.Children) == 0 && rest.Files > 0 {
				rest.Name = "files"
			}
			rest.Path, rest.Rest = src.Path, true
			out.Children = append(out.Children, &rest)
		}
		return &out
	}
	return rec(n, 0)
}

func (r *Node) add(c *Node) {
	r.Size += c.Size
	r.Files += c.Files
	if c.ModTime.After(r.ModTime) {
		r.ModTime = c.ModTime
	}
}

func joinRel(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}
