# Security policy

## Supported versions

Only the latest release receives fixes.

## Reporting a vulnerability

Please open a private security advisory on GitHub
(Security tab, "Report a vulnerability") instead of a public issue. Include
the version, the steps to reproduce and the impact you observed. You will get
a reply within a week.

## Design notes

- diskatlas is read-only. Scanning lists folders and stats entries;
  duplicate detection opens files for reading only. Nothing is renamed,
  moved or deleted, and the dashboard exposes no such action.
- Symbolic links are not followed by default. With `-follow`, every real
  folder is visited at most once, so link cycles cannot cause endless walks.
- `diskatlas serve` listens on 127.0.0.1 by default and refuses any other
  address unless `-allow-remote` is given. The dashboard reveals file names
  and folder structure, so expose it with care.
- Every API request needs the access token (header `X-Diskatlas-Token`,
  `Authorization: Bearer`, or the `token` query parameter used by the event
  stream). Tokens are compared in constant time. A random 128-bit token is
  created when none is given.
- Responses carry `Cache-Control: no-cache`, a restrictive
  Content-Security-Policy and `X-Frame-Options: DENY`.
- `serve -demo` writes its synthetic tree to a new temporary folder and
  removes only that folder on exit.
