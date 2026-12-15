# Architecture

diskatlas is one binary with no dependencies outside the Go standard
library. Every command runs the same pipeline; `serve` keeps the result in
memory and pushes updates to the browser.

```mermaid
flowchart LR
    A[folder] --> B[scan<br/>bounded worker pool]
    B --> C[tree of folders<br/>+ flat file list]
    C --> D[insight<br/>top, stale, types, ages]
    C --> E[dupes<br/>size -> quick hash -> SHA-256]
    D --> F[report<br/>table / json / markdown]
    E --> F
    D --> G[server snapshot]
    E --> G
    G --> H[JSON API + SSE]
    H --> I[dashboard<br/>sunburst, lists, types]
```

## Packages

| Package | Role |
| --- | --- |
| `internal/scan` | Parallel, read-only walk. A semaphore bounds concurrent folder reads; when every worker is busy the caller walks the folder itself, so the pool never deadlocks. Each goroutine writes only to the node it owns, and sizes are summed bottom-up after the walk. Symbolic links are skipped unless following is on; then real paths are recorded so each folder is visited once. |
| `internal/dupes` | Three passes. Files are grouped by size (free), then by SHA-256 of their first and last 16 KB, then by a full SHA-256. Files small enough to be read whole in the quick pass are not read twice. Hard links to one file are dropped from groups. |
| `internal/insight` | Rankings and breakdowns: largest files and folders, files not modified for a given age, space by category and extension, by age and by size band. |
| `internal/report` | Aligned text tables, Markdown tables and JSON. |
| `internal/demo` | Deterministic synthetic home folder (videos, photo years, downloads with copies, node_modules, an old backup). Writes only into a new or empty folder, with `O_EXCL`. |
| `internal/server` | Embedded UI, `/api/state`, `/api/events` (SSE progress and state), `POST /api/rescan`, token guard, loopback-only bind. |
| `cmd/diskatlas` | `scan`, `top`, `dupes`, `serve`, `demo`. |

## Scan pipeline

```
 root ──► dir(root) ──┬── files: stat, append to node, add to flat list
                      └── subfolders ──► spawn: worker free? ── yes ──► goroutine
                                                        └── no ───► walk inline
 wait for all ──► aggregate sizes bottom-up ──► sort children by size
```

## Dashboard

The server builds one `Snapshot` per scan (pruned tree for the sunburst,
ranked lists, duplicate groups, type and age breakdowns) and encodes it
once. The browser fetches it on every `state` event and shows live counters
from `progress` events while a scan runs. The sunburst is plain SVG: every
node gets an angular span from a partition of the tree, and zooming eases the
visible span and ring offset so the chosen folder fills the circle.
