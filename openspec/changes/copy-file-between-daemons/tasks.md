# Tasks

## 1. Engine: stat one path in a container

- [ ] 1.1 Add `StatContainerPath(ctx, id, path) (PathStat, error)` to `internal/engine/engine.go`, implement it in `internal/engine/moby.go` with the client's `ContainerStatPath` (`HEAD /containers/{id}/archive`), document it as a read, and add it to `readMethods` in `internal/engine/readonly_test.go`; verify with `go test ./internal/engine/ -run 'Stat|ReadOnlyCoversEveryMutation'`.
- [ ] 1.2 Add an engine test that stats a file, a directory and a missing path against the fake daemon, asserts the name, mode, size and link target, and asserts the read-only wrapper allows it; verify with `go test ./internal/engine/ -run Stat`.

## 2. Transfer: the streaming archive rewriter

- [ ] 2.1 Implement `transfer.Rebase(ctx, w, r, oldRoot, newRoot, progress) (Tree, error)` in a new `internal/transfer/rebase.go`, with the name, link, special-file and counting rules in design D4; verify with table tests for a renamed top entry, a directory tree, an absolute name, `..`, a NUL, an entry beneath a written symlink, a device and a FIFO dropped, and a hard link inside and outside the tree.
- [ ] 2.2 Test that it streams: feed a pipe that blocks after the first header and assert the first entry is written to the writer before the input ends; verify with `go test ./internal/transfer/ -run Rebase`.
- [ ] 2.3 Test cancellation and an error mid-stream: the copy stops, the returned `Tree` counts what passed, and what it dropped is named; verify with the same test file.
- [ ] 2.4 Update the `transfer` package comment to name the new stream-to-stream path beside `Tar` and `Extract`, and confirm `go vet ./internal/transfer/` passes.

## 3. Plan: the two-daemon file copy and its executor

- [ ] 3.1 Add `FileCopySpec`, `Plan.FileCopy`, `OpCopyFile` and `plan.CopyFileBetween(source, destination)` in `internal/plan/filecopy.go`, with the typed word (destination base name), the effects (direct stream, exact path, merge, modes, links, source read again) and warnings (insecure links); verify with unit tests for a file, a directory, a symlink, an insecure target and a source path that is the container root.
- [ ] 3.2 Add the blockers: the same daemon, an unreadable target container, a missing or non-directory parent, a destination type that cannot receive the source type, and an unprintable destination base name; verify with one test per blocker and with the plan's `Runnable`.
- [ ] 3.3 Implement `checkFileCopyPlan` and make `plan.Execute` and `hasCopyStep` treat a file copy as the two-daemon path they must refuse; verify with a test that `Execute` names the two-daemon path and sends nothing.
- [ ] 3.4 Implement `plan.ExecuteFileCopy(ctx, src, dst, p, run)` in `internal/plan/filecopy_exec.go`: re-stat the source and refuse a changed type or file size, open the archive GET, run `transfer.Rebase` into a pipe feeding the target's `CopyToContainer`, close both sides on cancel, log the source/destination, entries, bytes, drops and errors, and stat the destination after the PUT; verify with tests over two fake engines for a file, a directory merge, a changed source, a gone source, a target refusal, a cancel, and a destination that is missing or of another type.
- [ ] 3.5 Add a request-set test: one archive GET on the source, one archive PUT on the target, the source and destination HEADs, no other mutation on either daemon, and no file created under the test's home or temporary directory; verify with the fake engines' recorded requests.

## 4. UI: the key, the three answers, the confirmation and the job

- [ ] 4.1 Add `C` to the Files view's key switch and to `onFilesCopyKey`, refusing read-only, an image, a marked set, a deleted row and the root path with their own status lines, and opening the daemon picker with the captured path; verify with UI tests for each refusal and for the chooser opening with no request.
- [ ] 4.2 Add `formCopyRemote` and the target path form: fill it with the source path, refuse a relative path, the root, a missing or non-directory parent, and an unprintable base name, then run the four-read batch (source stat, target container inspect, destination stat, parent stat) and open the confirmation; verify with tests for each refusal and for the target container being gone.
- [ ] 4.3 Render the confirmation: both daemons through the existing identity lines, then both containers, both paths, the source's type and size (a symlink's target too), the destination's state and the merge rule; use `TierTyped` with the destination base name and verify the wrong word, `y`, and Enter without the word send nothing.
- [ ] 4.4 Wire the job: `runCopyFile` looks up both members by key, starts `jobs.StartOnPair(target, source, …)`, runs `plan.ExecuteFileCopy`, and announces both daemons; verify with a two-fake-daemon UI test that the file appears on the target, the source is unchanged, the job names both daemons and the bytes, a cancel closes both streams, and a target removed mid-run is refused.
- [ ] 4.5 Add `C copy to daemon` to the Files footer (hidden in read-only) and the help rows and wording, and add the documentation test that the README Files row and the help both name `C`; verify with `go test ./internal/ui/ -run 'CopyFile|Documented'`.

## 5. End to end: the real binary on two daemons

- [ ] 5.1 Extend the two-daemon end-to-end helper (or add one) with a seeded source container and a target container seeded through `SeedFiles`; drive `C`, the daemon chooser, the container picker, the path form and the typed confirmation, and assert one archive GET on the source, one archive PUT on the target, the target's `ContainerFiles` holding the copied tree, no source mutation, and an empty `HOME`/`TMPDIR`; verify with `go test ./internal/e2e/ -run CopyFile`.
- [ ] 5.2 Add the refusal and cancel captures at 80x24 and the destination-exists echo, using `ArchiveChunkDelay` for the cancel; verify with the end-to-end test and new files under `docs/screens/`.
- [ ] 5.3 Confirm the fake needs no new endpoint: `HEAD`, `GET`, `PUT`, `SeedFiles`, `ContainerFiles` and `Uploads` cover the change. If a helper is missing, add it with its own fake-engine test; verify with `go test ./internal/fakeengine/`.

## 6. Documentation

- [ ] 6.1 Update README: the Files key row and the copy section (the one-step cross-daemon copy, no file, the merge rule, the source is read again, cancel leaves the target's accepted entries), "Several daemons in one session" (a file copy now joins an image copy), and "What it does not do" (file copy leaves the limitation; volumes and containers between daemons stay); verify every command and key in the new text against the built binary and the documentation test.
- [ ] 6.2 Record the round in `docs/DECISIONS.md` (D1–D15 and the implementation discoveries) and `docs/TESTING.md` (commands run, results, and the absence of a real-daemon mutating test with the reason); verify the entries are present and the commands they list were run.

## 7. Integration verification

- [ ] 7.1 Run `make test` and `go vet ./...` and confirm both pass with no new failures; record any pre-existing failure by name rather than treating it as this change's.
- [ ] 7.2 Walk the `daemon-file-copy` spec scenarios against the tests and report any scenario with no covering test; add the missing test or record why it cannot be automated.

## Workflow follow-up

- Archive the change after review and after every task above is checked.
- Validate the archived specs with `openspec validate --all --strict` and fill any archived `Purpose` placeholder.
