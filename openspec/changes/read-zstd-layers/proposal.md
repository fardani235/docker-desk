# Proposal

## Why

Images built by modern tooling often store their layers zstd-compressed. The desk treats every
such layer as unreadable, so a zstd image yields no file tree, no installed packages and no
content findings. The recorded reason was that the standard library has no zstd decoder and the
original request ruled out a new dependency. That request no longer applies: zstd layers should
be read like gzip layers, and the three views should stop calling them unread.

## What Changes

- The archive walk decompresses a zstd layer as it streams, using one dependency,
  `github.com/klauspost/compress/zstd`, with one decoder, low-memory mode and a bounded window.
- The diff ID of a zstd layer is computed over the decompressed tar, exactly as for gzip, so
  the layer is checked against the config's `diff_id` like every other layer.
- A zstd stream that does not decode, or whose window is above the bound, stays unread with a
  reason in the desk's own words. No library error text reaches a screen or a job record.
- A blob that starts with a zstd skippable frame is still recognised as zstd.
- The test fixture writes real zstd streams. A separate fixture option produces a layer that no
  decoder accepts, so the unread-layer tests keep covering the paths they covered before.
- Files, Packages, Findings, Layers and Changes gain tests for a readable zstd image. Their
  existing unread-layer tests move to the damaged fixture.
- The documentation and the recorded decision change: `README.md`, `docs/DECISIONS.md` (F13, V6,
  and a new decision) and `docs/TESTING.md`.
- No protocol, command, key or file-format change. The only new dependency is the decoder.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `files-explorer`: a zstd layer is read and merged like a gzip layer, so its paths appear; only
  a layer that cannot be decoded makes the tree incomplete.
- `image-findings`: the archive read decompresses both gzip and zstd layers and checks each
  against its diff ID; a zstd stream that does not decode is unread.
- `image-packages`: a zstd image yields its installed packages from dpkg, apk or rpm instead of
  an unknown installed side.
- `image-layers`: a zstd layer's step shows the files it wrote and the bytes the archive stores,
  labelled zstd, instead of "could not be walked".
- `image-changes`: a zstd image is compared like any other readable image; only a layer that
  cannot be decoded refuses the comparison.

## Impact

- `internal/forensics`: `layer.go` (decode and reason), `archive.go` (blob sniff),
  `fixture/fixture.go` (real zstd, damaged layer), and their tests.
- `internal/files`, `internal/changes`, `internal/ui`, `internal/fakeengine`: tests and seeded
  images that used zstd as the only unreadable case.
- `go.mod`, `go.sum`: one new module, `github.com/klauspost/compress`.
- `README.md`, `docs/DECISIONS.md`, `docs/TESTING.md`: text that states zstd layers are not read.
