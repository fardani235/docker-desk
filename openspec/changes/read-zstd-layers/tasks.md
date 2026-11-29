# Tasks

## 1. Dependency and limits

- [ ] 1.1 Add `github.com/klauspost/compress` at its latest release, run `go mod tidy`, and confirm with `go list -m github.com/klauspost/compress`; record the `make build` binary size before and after in the change notes.
- [ ] 1.2 Add `Limits.ZstdWindow` (default 64 MiB) beside the other bounds in `internal/forensics/archive.go`, and confirm `go test ./internal/forensics -run Limits` still passes and no caller that builds its own `Limits` changes behavior.

## 2. Archive decode

- [ ] 2.1 Read a zstd layer with one low-memory decoder, wired into the existing tee so the diff ID covers the decompressed tar; verify a new `TestZstdLayerIsWalkedAndVerified` asserts compression, stored and content sizes, file count, `Verified` and an empty `Unread`.
- [ ] 2.2 Detect the zstd skippable-frame magic in the blob sniff; verify `TestZstdSkippableFrameIsRecognised` reads a blob whose first frame is skippable.
- [ ] 2.3 Translate decoder failures into the desk's own words, using `errors.Is` for `ErrWindowSizeExceeded` and a does-not-decompress sentence otherwise; verify `TestZstdWindowBoundIsSaid` (a frame above the bound) and `TestZstdStreamThatDoesNotDecodeIsUnread`.
- [ ] 2.4 Revise `docs/DECISIONS.md` F13 and V6 and add the decision for the decoder and the window bound; verify `grep -n zstd docs/DECISIONS.md` no longer says zstd layers cannot be walked, and the new entry names the dependency and its bound.

## 3. Fixture and forensics tests

- [ ] 3.1 Make `fixture.Layer.Zstd` write a real zstd stream and add `fixture.Layer.Damaged` (gzip media type, bytes that are not gzip); verify `TestZstdFixtureVerifies` and `TestDamagedFixtureIsUnread` in `internal/forensics`.
- [ ] 3.2 Rewrite the forensics tests that used zstd as the only unreadable case: `TestListingNamesAZstdLayer` becomes a listing test with entries, and `TestZstdImage` becomes a database test that reads dpkg from zstd; add the damaged-layer counterparts; verify `go test ./internal/forensics`.
- [ ] 3.3 Update the `docs/TESTING.md` rows for the analysis, listing, packages and fixture tests; verify every test name written there exists in the source with `go test ./internal/forensics -list 'Zstd|Damaged|Listing'`.
- [ ] 3.4 Update the `README.md` passages about reading and findings limits (around the archive and Findings sections) so they say gzip and zstd are both read; verify `grep -n zstd README.md` shows no claim that the desk carries no decoder.

## 4. Files, Packages, Layers and Changes

- [ ] 4.1 Files view: add a test that a zstd layer's paths are shown with no layer reported unread, and move `TestFilesFilterSaysItMayMiss` to the damaged fixture; verify `go test ./internal/ui -run 'Files'`.
- [ ] 4.2 Packages view: a zstd image reaches the installed side and the join, while the damaged image stays unknown; verify `go test ./internal/ui -run 'Packages'` and `go test ./internal/changes`.
- [ ] 4.3 Layers and Changes: seed one readable zstd container and one damaged container; assert the Layers block shows counts and the zstd stored figure, and Changes compares the zstd image while refusing the damaged one; verify `go test ./internal/ui -run 'Layers|Changes'`.
- [ ] 4.4 Update the `docs/TESTING.md` rows and the `README.md` Files, Packages and Layers limitation passages for the new behavior; verify the named tests exist and `grep -n zstd README.md docs/TESTING.md` contains no "not walked" or "named as unread" claim.

## 5. Integration

- [ ] 5.1 Run `go test ./...` and `go vet ./...`, and confirm every package passes with no skipped zstd test.
- [ ] 5.2 Run `make build` and `openspec validate read-zstd-layers --strict`; confirm the binary builds and the change validates.
- [ ] 5.3 Start `make sandbox` and open Files, Packages and Findings on a zstd image; confirm each shows read content and no unread-layer sentence. Record the checked image and screen names in the change notes.

## Workflow follow-up

- Archive the change after the project's review requirements are satisfied.
- Verify the archived specs and the final `openspec validate --all --strict` result.
