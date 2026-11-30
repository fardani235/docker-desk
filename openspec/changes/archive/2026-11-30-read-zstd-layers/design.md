# Design

## Context

See `proposal.md` for the motivation and the delta specs for the required behavior.

The archive analysis is one streaming pass in `internal/forensics`. Every blob is classified by
its first bytes before `manifest.json` is necessarily read, because the manifest may come last.
Layer blobs are teed into a digest (the stored digest), decompressed, and teed again into a
diff digest (the tar). `layerScan.unreadable` is the single reason string every consumer reads:
`LayerFiles.Unread`, `InstalledDB.Unknown`, `Layer.Unreadable`, the Layers block and the Changes
refusal. Today `layer.go` sets that string for zstd without decoding anything.

Constraints that shape the approach:

- No temporary files: the archive is read from the network and dropped as it passes.
- Every buffer is bounded and every bound is named in `Limits`.
- Error text must be the desk's own words. Daemon text and archive bytes must not reach a
  report or a job record.
- The original no-dependency rule for zstd was recorded in `docs/DECISIONS.md` (F13, V6). The
  project has since accepted dependencies where the standard library cannot do the job
  (`go.yaml.in/yaml/v3`, Y2), so a decoder is a decision to record, not a reversal of principle.

## Goals / Non-Goals

**Goals:**

- Read a zstd layer in the same streaming pass, with the same limits and the same diff ID
  check as a gzip layer.
- Keep an honest reason for a zstd layer that really cannot be read.
- Make the test fixture produce real zstd, so the tests prove the decoder works.
- Keep every existing unread-layer path covered by a test with a layer that is genuinely
  unreadable.

**Non-Goals:**

- No zstd compression: the desk does not build, save or push layers.
- No second decoder for any other format, and no change to archive layout, platform choice or
  layer ordering.
- No change to the Files, Packages, Findings, Layers or Changes layout.
- No dependency on an external `zstd` binary or on the daemon to decompress.

## Decisions

### D1 — `github.com/klauspost/compress/zstd` as the decoder

Pure Go, no cgo, streaming, and the decoder containerd and Docker use for the same media type.
It is already present in the local module cache and on the module proxy.

Alternatives:

| Option | Why not |
| --- | --- |
| Shell out to `zstd` | Adds a runtime dependency on a binary the desk does not control, and needs a temporary stream or file |
| Hand-written decoder | Large, security-critical, and not a reasonable fit for untrusted layers |
| Keep refusing zstd | The request asks for the opposite, and zstd images are now common |

Cost: one module in `go.mod` and `go.sum`, and some binary growth. The task list measures the
growth and records it.

### D2 — Bounded, single-stream decoding

One decoder per layer, `WithDecoderConcurrency(1)` and `WithDecoderLowmem(true)`. The window is
bounded by a new `Limits.ZstdWindow`, default 64 MiB, through `WithDecoderMaxWindow`. Peak
decoder memory is therefore about one window plus small buffers, not a share per CPU.

`WithDecoderMaxMemory` is not used for this: it bounds the total decompressed size, not the
window, and the decompressed layer is legitimately large.

The library default window cap is 512 MiB. That is much larger than a layer needs and larger
than the desk's other buffers, so the desk sets its own.

### D3 — The reason comes from the desk, not the library

`zstd.NewReader` validates only its options, so a damaged stream fails during `Read`, inside
the tar walk. Wrapping the decoder in a reader that records the first non-EOF error lets the
layer report:

- a window above the bound: a sentence that names the bound;
- any other decode failure: "the layer is marked zstd but does not decompress";
- a valid zstd stream whose tar is damaged: the existing tar-damaged sentence, because the
  decoder recorded no error.

The recorded error is matched with `errors.Is` against `zstd.ErrWindowSizeExceeded`; no error
text from the library is copied anywhere.

### D4 — The diff ID covers the decompressed tar

The decoded reader is teed into the existing diff hash, exactly as the gzip path is. A zstd
layer therefore verifies against `rootfs.diff_ids` and its content size is the tar's, not the
blob's. `Compression` remains `"zstd"`, so Layers can label the stored bytes correctly.

### D5 — Blob sniffing includes skippable frames

The media type is not available when a blob streams past, so the first bytes decide. The magic
test gains the zstd skippable-frame range (`0x184D2A50` to `0x184D2A5F`, little endian) beside
the existing zstd magic. The decoder already skips such frames.

### D6 — The fixture writes real zstd, and gains a damaged option

`fixture.Layer.Zstd` writes a real frame with the same library. A zstd fixture whose diff ID is
computed from the tar now proves decode and verification together.

The tests that used a fake zstd blob only to obtain an unreadable layer move to a new
`fixture.Layer.Damaged` option: a gzip media type whose bytes are not a gzip stream, so the
existing "marked gzip but does not decompress" path is exercised. A damaged zstd stream is not
used because its failure point is less predictable; the unread test should test the unread
path, not the decoder's error taxonomy.

### D7 — Test migration is part of the change

Every `.Zstd` use that means "this layer cannot be read" becomes `Damaged`. New tests cover:

- forensics: a zstd image's layers are verified, sized and counted, and `Unread` is empty;
- packages: a zstd image's dpkg database is read and joined;
- findings: rules and the secret scan run on a zstd layer;
- Files view: a zstd layer's paths appear and no layer is called unread;
- Layers: a zstd step shows its file counts and the zstd stored figure;
- Changes: a zstd image is compared; the refusal case uses the damaged layer.

The Changes and Layers seeders gain a readable zstd container and keep a damaged one, so both
outcomes stay visible in the sandbox.

## Risks / Trade-offs

- **A hostile frame tries to reserve a large window** → the window bound refuses it, the layer
  is unread, and the reason names the bound. The decoder itself is memory-safe Go and fuzzed
  upstream.
- **A legitimate image uses a window above 64 MiB** → it is refused with a clear reason, not
  read incorrectly. The bound is one constant and can be raised if a real image needs it.
- **The decoder is another dependency in the trust path** → it is pure Go, pinned, and used
  only on already-untrusted bytes under the existing limits; the dependency is recorded.
- **Binary growth** → measured and recorded in the task list; no runtime resource is added.
- **Existing tests that assert the old behavior will fail** → they are updated deliberately,
  and the unread behavior keeps its own test through the damaged fixture.
- **The fixture's compressed bytes differ between library versions** → no test depends on the
  compressed bytes; the diff ID is computed from the tar.

## Migration Plan

1. Add the module and update `go.mod` and `go.sum`.
2. Change the decode path, the sniff and the limits.
3. Update the fixture, then the tests that depend on it.
4. Update `README.md`, `docs/DECISIONS.md` and `docs/TESTING.md`.
5. Run `go test ./...` and `go vet ./...`.

Rollback is a revert of the change: no stored state changes, and reports live only in a
session.

## Open Questions

None that would change the specs, the approach or the task breakdown. The exact binary growth
is measured during the change and written down.
