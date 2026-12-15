# testdata

`sample/` is a tiny hand-made tree used by the command tests: a photo that
also sits in a backup folder (one duplicate group), a few documents and a
music file. Every file is plain text standing in for the real format.

For a larger, realistic tree run the demo generator, which writes about
140 MB of synthetic files (videos, photo years, downloads with copies, a
project with node_modules, an old backup):

```sh
diskatlas demo testdata/demo-home     # git-ignored
diskatlas serve testdata/demo-home
# or let serve make a throwaway copy:
diskatlas serve -demo
```
