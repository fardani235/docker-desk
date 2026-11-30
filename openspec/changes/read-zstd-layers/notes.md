# Change notes

What the task list asks to be recorded while the change is applied. The reasoning behind each
decision is in `docs/DECISIONS.md`, round thirty-one (ZS1–ZS10); what was run is in
`docs/TESTING.md`, round thirty-one.

## Dependency (task 1.1)

- `github.com/klauspost/compress v1.20.5`, the latest release on the module proxy on
  2026-11-30. `go list -m github.com/klauspost/compress` prints that version; `go mod tidy`
  leaves it a direct requirement; `go mod verify` says `all modules verified`.
- Nothing else entered `go.mod`: the module has no dependency the desk did not already have.
- `govulncheck ./...` lists the same advisories before and after the change (all in the Go
  1.26.5 standard library and `go.opentelemetry.io/otel` v1.35.0, none against the decoder).

## Binary size (task 1.1)

`make build`, linux/amd64, Go 1.26.5, `-ldflags '-s -w'`:

| Binary | Before (`8c4bc59`) | After | Growth |
| --- | --- | --- | --- |
| `bin/docker-desk` | 13,897,993 bytes | 14,160,137 bytes | +262,144 bytes (+1.9%) |
| `bin/fake-dockerd` | 11,495,231 bytes | 11,923,933 bytes | +428,702 bytes (+3.7%) |

The fake daemon grows more because the fixture also links the encoder.

## Sandbox check (task 5.3)

`make sandbox` was driven in a pseudo-terminal by `e2e.TestZstdImageInTheSandbox`, which runs
the Makefile target itself (not a server started by the test) at 150×42.

Image checked: `acme/zstd-app:1` — the demo's package image with all four layers stored as
`application/vnd.oci.image.layer.v1.tar+zstd`.

| Screen | What it showed | Recorded as |
| --- | --- | --- |
| Images › Layers | 4 steps · 4 layers; step 1 "its files hold 16.2kB · the archive stores 1.4kB (zstd)", "wrote 2 files", "matches the config's diff_id" | `docs/screens/95-zstd-layers.txt` |
| Images › Findings | "4 findings · by layer · 4 layers", among them `supply.undeclared` on L4 from `/var/lib/dpkg/status` | `docs/screens/96-zstd-findings.txt` |
| Packages (`i`) | "SPDX-2.3 · 70 packages", "dpkg · /var/lib/dpkg/status (layer 4) · 66 packages", "62 both · 1 version differs · 1 declared only · 3 undeclared · 6 not checkable" | `docs/screens/97-zstd-packages.txt` |
| Files (`F`, Enter) | "4 layers", "7 entries indexed, every one the archive holds", the merged tree | `docs/screens/98-zstd-files.txt` |

None of the four screens holds "could not be read", "could not be walked", "was not read",
"does not decompress", "not known yet" or "may miss"; the test fails if one does.

The image beside it, `acme/damaged-app:1`, was opened in Files as the counter-case: "not read
layer 4: the layer is marked gzip but does not decompress; no path is shown, or said to be
absent, on its account" (`docs/screens/99-damaged-files.txt`).

## Decisions taken where the plan left room

Each is argued in `docs/DECISIONS.md`:

- The window sentence is also given for `zstd.ErrDecoderSizeExceeded`, not only
  `ErrWindowSizeExceeded` (ZS3): the single-stream decoder answers a one-segment frame above
  the bound with the former. And it is given only when the refused frame header really asks for
  more than the bound: the library returns the same error for a damaged block.
- One decoder for the whole archive, reset per layer, where the design says one per layer
  (ZS2): a decoder per blob allocated a window per blob.
- `Limits.ZstdWindow` of zero or less takes the default, and the value is kept inside the range
  the decoder accepts (ZS2).
- The decoded side checks the context itself, and a panic of the decoder's own costs one layer
  (ZS4).
- What a layer decompresses to is not bounded (ZS6): the design's choice, kept, with the cost
  stated — a small hostile layer can keep one core busy until the job is cancelled. An
  independent review rated this Medium; a bound would refuse honest layers of zeros. Left to
  the project's owner.
- An independent review was run before the tasks were closed (ZS9): no vulnerability, seven
  findings, five fixed, two left with reasons.
- The sandbox's zstd and damaged images come from a seeder of their own, `SeedCompressed`,
  which `fake-dockerd -layers` calls, rather than from `SeedLayers` (ZS8).
- Tests were run with `TMPDIR=/tmp` (ZS10): the session's own temporary directory is 108
  characters long, the limit of a unix socket path.
