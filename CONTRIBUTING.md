# Contributing

Thanks for taking the time to improve diskatlas.

## Development

diskatlas uses only the Go standard library. You need Go 1.25 or newer and,
for linting, golangci-lint v2.

```sh
make fmt vet lint test   # or the individual go commands
make demo                # dashboard over a synthetic tree, token "demo"
```

The dashboard lives in `internal/server/ui` as plain HTML, CSS and
JavaScript. There is no build step: edit, rebuild the binary, reload.

## Guidelines

- diskatlas is read-only. Never add code that writes, renames or deletes
  files in a scanned tree. The only writer is `internal/demo`, which refuses
  any folder that is not new or empty.
- Keep commits small and focused; use Conventional Commit messages
  (`feat(scan): ...`, `fix(ui): ...`, `test(dupes): ...`).
- Add a test with every behaviour change. Tests build their own trees in
  `t.TempDir()`; never point them at real user folders.
- Screenshots in `docs/screenshots` show the synthetic demo tree only
  (`diskatlas serve -demo`).
- Do not add third-party dependencies.
