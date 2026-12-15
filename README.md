<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/wordmark-dark.svg">
    <img src="docs/assets/wordmark-light.svg" alt="diskatlas" width="300">
  </picture>
</p>

<p align="center">Find out why your disk is full: the biggest folders, the copies, and the files nobody has opened in years, on one zoomable map.</p>

<p align="center">
  <a href="https://github.com/melisakumral/diskatlas/actions/workflows/ci.yml"><img src="https://github.com/melisakumral/diskatlas/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/melisakumral/diskatlas/actions/workflows/codeql.yml"><img src="https://github.com/melisakumral/diskatlas/actions/workflows/codeql.yml/badge.svg" alt="CodeQL"></a>
  <img src="https://img.shields.io/badge/go-1.25-00ADD8" alt="Go 1.25">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="MIT license"></a>
</p>

## What it does

A disk rarely fills up because of one thing. It is a video export from two
years ago, an installer downloaded twice, a backup that repeats the photo
library, a `node_modules` folder per project. diskatlas walks a folder,
adds everything up and shows where the space went.

- **Scans in parallel.** Folders are read by a bounded pool of workers, so a
  large tree is mapped in seconds without starting thousands of goroutines.
- **Ranks the largest files and folders**, with their share of the total.
- **Finds duplicate files** and the space you would free by keeping one copy.
  Candidates are narrowed by size, then by a hash of their first and last
  16 KB, and only the survivors are hashed in full with SHA-256. Most files
  are never read at all, and no false positive survives the last pass.
- **Lists files untouched for a long time** (one year by default) and splits
  space by file type, by age and by size band.
- **Serves a local dashboard** whose centrepiece is a sunburst: every ring is
  one folder level, and clicking a folder eases the view until that folder
  fills the circle.

diskatlas is **read-only**. It never opens a file for writing, never renames,
moves or deletes anything, and the dashboard has no button that could.
Duplicate groups and stale files are suggestions for you to review.

## Architecture

```mermaid
flowchart LR
    A[folder] --> B[scan<br/>bounded worker pool]
    B --> C[tree + file list]
    C --> D[insight<br/>top, stale, types, ages]
    C --> E[dupes<br/>size, quick hash, SHA-256]
    D --> F[report<br/>table, json, markdown]
    E --> F
    D --> G[server snapshot]
    E --> G
    G --> H[JSON API + SSE] --> I[dashboard]
```

Symbolic links are skipped by default. With `-follow` they are resolved and
every real folder is visited once, so a link that points back up the tree
cannot loop. Details are in [docs/architecture.md](docs/architecture.md).

## Screenshots

All screenshots show the synthetic demo tree from `diskatlas serve -demo`,
not real files.

**Overview**: total size, top-level split, reclaimable and stale space.

![Overview](docs/screenshots/overview.png)

**Sunburst**: the whole tree, and zoomed into one folder.

![Sunburst](docs/screenshots/sunburst.png)

![Sunburst zoomed into Photos](docs/screenshots/sunburst-zoom.png)

**Largest** and **Duplicates**

![Largest files](docs/screenshots/largest.png)

![Duplicates](docs/screenshots/duplicates.png)

**Types** and **About**

![File types](docs/screenshots/types.png)

![About](docs/screenshots/about.png)

The dashboard also has a light theme:

![Overview, light theme](docs/screenshots/overview-light.png)

## Install

```sh
go install github.com/melisakumral/diskatlas/cmd/diskatlas@latest
```

or download a binary for Linux, macOS or Windows (amd64 and arm64) from the
[releases page](https://github.com/melisakumral/diskatlas/releases).

## Usage

```
diskatlas scan  [flags] [folder]     size of every folder, as a tree with share bars
diskatlas top   [flags] [folder]     largest files or folders, optionally only old ones
diskatlas dupes [flags] [folder]     files with identical content and the space they waste
diskatlas serve [flags] [folder]     dashboard on 127.0.0.1 with live scan progress
diskatlas demo  [-scale f] <folder>  write a synthetic home folder to try things on
```

The folder defaults to the current one. `scan`, `top` and `dupes` take
`-format table|json|markdown`; every scanning command takes `-workers`,
`-follow` and `-exclude` (glob on entry names, repeatable or comma-separated).

### Try it on synthetic data

```sh
diskatlas demo /tmp/demo-home          # ~140 MB of generated files
diskatlas serve -demo                  # or let serve generate a throwaway copy
```

### scan

```
$ diskatlas scan -depth 1 ~/demo-home
/home/user/demo-home  41.8 MB in 323 files, 75 folders

   SIZE  SHARE        FILES  PATH
9.25 MB  22.1%  ███▌      8  Videos/
7.66 MB  18.3%  ██▉      12  Downloads/
7.24 MB  17.3%  ██▊      76  Photos/
6.86 MB  16.4%  ██▋      14  Music/
6.11 MB  14.6%  ██▍     124  Projects/
3.13 MB   7.5%  █▎       22  Backups/
1.44 MB   3.4%  ▌         7  Documents/
 150 KB   0.3%           60  .cache/

Largest types: video 9.25 MB, image 9.01 MB, disk image 7.23 MB, audio 6.86 MB
Scanned in 3ms with 32 workers.
```

### top

```
$ diskatlas top -n 3 -older 2y ~/demo-home
Largest files in /home/user/demo-home untouched for 2 years

   SIZE     MODIFIED  KIND        PATH
2.01 MB  6 years ago  video       Videos/wedding-2019/ceremony.mkv
1.50 MB  4 years ago  disk image  Backups/old-laptop-2021/system-image.img
 901 KB  3 years ago  audio       Music/Night Drive/04 - track.flac

17.8 MB in files untouched for 2 years or more.
```

`-dirs` ranks folders instead (`-depth` limits how deep), `-min 100MB`
hides small files.

### dupes

```
$ diskatlas dupes -n 2 ~/demo-home
Duplicate files in /home/user/demo-home

GROUP     SIZE  RECLAIM  PATH
    1  1.35 MB  1.35 MB  Downloads/design-tool-installer (1).dmg
                         Downloads/design-tool-installer.dmg
    2   982 KB   982 KB  Projects/ml-notebook/models/model-final.onnx
                         Projects/ml-notebook/models/model-v1.onnx

25 groups, 50 files; keeping one copy of each would free 5.25 MB.
Passes: 323 files -> 53 share a size -> 51 share a quick hash -> 50 confirmed by SHA-256 (12.6 MB read).
Nothing was deleted. Review each group before removing copies yourself.
```

### serve

```sh
diskatlas serve ~                      # prints http://127.0.0.1:7979/?token=...
diskatlas serve -every 30m -stale 2y ~/data
```

The dashboard has six pages: Overview, Sunburst, Largest (files, folders,
untouched), Duplicates, Types and About. Scan progress streams live over
server-sent events; **Rescan** (or the `R` key) runs a new scan. Keys `1` to
`6` switch pages, `T` toggles the theme, `Esc` steps out of a sunburst folder.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:7979` | listen address |
| `-token` | `$DISKATLAS_TOKEN` or random | access token for the API |
| `-allow-remote` | off | permit a non-loopback listen address |
| `-demo` | off | scan a synthetic tree in a temporary folder |
| `-stale` | `1y` | age after which a file counts as untouched |
| `-every` | `0` | rescan interval (0: on start and on request) |
| `-dupes-min` | `1` | ignore smaller files when looking for copies |

### Container

```sh
DISKATLAS_TOKEN=change-me SCAN_DIR=$HOME docker compose -f deploy/docker-compose.yml up --build
```

The folder is mounted read-only and the port is published on the host
loopback only.

## Security note

The dashboard shows file names and folder structure. It binds to 127.0.0.1
and refuses other addresses unless `-allow-remote` is passed; every API call
needs the token, compared in constant time. See [SECURITY.md](SECURITY.md).

## License

MIT, Copyright (c) 2026 Melisa. See [LICENSE](LICENSE).
