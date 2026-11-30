# Proposal

## Why

Copy out handles one path per job. An operator who needs a log directory together with its
sibling logs and the configuration that writes them must open the form once per path. Every
pass also refuses an existing local destination, so the operator names a different path each
time or merges the results by hand. The whole log directory is the common case: the directory
is one path, but the useful set is usually two or three.

## What Changes

- The Files view gains marks. `Space` toggles the highlighted path in or out of the set without
  moving the cursor, and the marks are kept by path across filter, order and refresh. They are
  cleared when the view closes or moves to another container.
- `o` with no marks keeps today's behavior: one path, the exact local destination, unchanged.
- `o` with marks opens a set form for one new local folder. Each marked source lands at
  `folder/base(source)`, and the form names the container, the daemon, every mapping and every
  refusal before anything is sent.
- The form refuses a set with two sources of the same base name, a source inside another marked
  source, a destination that already exists, or a parent that does not exist.
- A marked path the container deleted is left out with a reason in the form and in the job; the
  rest of the set still copies.
- The copy is one job: one archive `GET` per marked path, in mark order, each extracted under its
  base name. The job reports one line per source and a total, never a file's contents.
- A source that fails removes only its own partial tree. Sources that finished are kept. The job
  succeeds when at least one source was copied and fails when none was.
- Cancelling a set stops the request in flight, removes that source, and keeps the sources
  already copied. The single-path copy keeps the current rule that a cancel leaves nothing.
- The form warns when a marked path is a symlink (the link is copied, not its target) and when it
  is a directory the container added (its contents are listed only by the copy that reads them).
- Not included: copy-in sets, globs, a raw `.tar` save, and copying between containers or
  daemons.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `container-file-copy`: copy out of several marked paths into one new folder, per-source failure
  and cancel, and the refusals that keep the destination unambiguous.
- `files-explorer`: marking paths in the tree and offering a copy of the marked set.
- `mutation-safety`: copy out writes only the named path or the new named folder, never replaces
  anything, and keeps the sources of a set that finished when a cancel stops the one in flight.

## Impact

- `internal/ui/files.go`: the mark state, `Space`, hints, the mark column, and clearing on close
  and on a container change.
- `internal/ui/copy.go`: the set form and the copy-out job that loops over the marked paths.
- `internal/transfer`: unchanged. `Extract` is called once per source.
- `internal/files`: at most one helper for a path's base name and the inside test.
- Tests: `internal/ui/files_test.go`, `internal/ui/copy_test.go`, `internal/ui/e2e/copy_test.go`.
  The fake engine's archive route already answers one path per request.
- Docs: a new round in `docs/DECISIONS.md`, the copy section in `README.md`, and new screens
  under `docs/screens/`.
- No engine method changes. Nothing is sent that changes the daemon. Read-only mode still allows
  the whole feature.
