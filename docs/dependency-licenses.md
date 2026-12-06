# Dependency licences

Document Expiry Tracker is released under the [MIT licence](../LICENSE). This page records the licence review of its
dependencies for v0.1.0. `scripts/checklicenses` checks the licence of every module linked into the binary against
the allowed list in CI and verifies that [THIRD_PARTY_LICENSES.txt](../THIRD_PARTY_LICENSES.txt), which ships with
the binaries and in the Docker image (`/usr/share/doc/document-expiry-tracker/`), contains their licence texts.

## Allowed licences

MIT, Apache-2.0, BSD-2-Clause, BSD-3-Clause, ISC and 0BSD. All are permissive and compatible with distributing the
tracker under MIT.

## Linked into the binary

| Module | Version | Licence |
| --- | --- | --- |
| Go standard library | 1.27 | BSD-3-Clause |
| modernc.org/sqlite | v1.64.0 | BSD-3-Clause (includes SQLite, public domain, and sqlite-vec, MIT) |
| modernc.org/libc | v1.80.1 | BSD-3-Clause (includes parts of musl libc, MIT, and Go, BSD-3-Clause) |
| modernc.org/mathutil | v1.7.1 | BSD-3-Clause |
| modernc.org/memory | v1.12.1 | BSD-3-Clause |
| golang.org/x/crypto | v0.60.0 | BSD-3-Clause |
| golang.org/x/sys | v0.50.0 | BSD-3-Clause |
| codeberg.org/go-pdf/fpdf | v0.12.0 | MIT |
| github.com/dustin/go-humanize | v1.1.0 | MIT |
| github.com/google/uuid | v1.6.0 | BSD-3-Clause |
| github.com/remyoudompheng/bigfft | v0.0.0-20230129092748-24d4a6f8daec | BSD-3-Clause |

`go.mod` also lists `github.com/mattn/go-isatty` (MIT) and `github.com/ncruces/go-strftime` (MIT), which are not
linked into the tracker.

## Embedded web assets

| Asset | Version | Licence | Licence file |
| --- | --- | --- | --- |
| [htmx](https://htmx.org/) | 2.0.11 | 0BSD | `internal/web/static/vendor/htmx.LICENSE.txt` |
| [Pico CSS](https://picocss.com/) | 2.1.1 | MIT | `internal/web/static/vendor/pico.LICENSE.md` |

Both were taken from the npm registry and checked against the registry's SHA-512 integrity values. The PDF reports
use the standard Helvetica font built into PDF readers; no font files are included. The icon and styles are part
of this project.

## Build, test and CI tools (not distributed)

The Go toolchain (BSD-3-Clause), `golang.org/x/vuln` (govulncheck, BSD-3-Clause), GitHub Actions from the
`actions` organisation (MIT), and for screenshots only `playwright-core` (Apache-2.0).

## Docker image

The image is based on `gcr.io/distroless/static-debian13` (Debian packages such as `ca-certificates`, `tzdata` and
`base-files` under their own licences, as distributed by the distroless project) and contains only the tracker's
binary and the licence files.
