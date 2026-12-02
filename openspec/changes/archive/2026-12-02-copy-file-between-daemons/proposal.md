# Proposal

## Why

Data that matters often lives on the wrong engine: an upload folder built on a laptop that has
to seed staging, a database dump on one host that has to reach another, a directory rescued from
a machine before it is retired. The desk can copy a path out to this machine and copy it in on
another daemon, but that is two jobs, two confirmations, and a full local copy the operator has
to place and then remove. The image copy already streams one object directly between two
connected daemons with no file on this machine. A container path cannot take that route. This
change gives it one.

## What Changes

- Add Files › `C` "copy to another daemon…", acting on the highlighted path of a container on
  the focused daemon. A marked set is refused: one path at a time.
- Ask for a destination daemon from the session's other connected members, then a container on
  that daemon, then the destination path, which starts as the source path.
- Stream one archive from the source container into the target container as one background job:
  `GET /containers/{id}/archive` on the source, a path rewriter in this desk's memory, `PUT
  /containers/{id}/archive` on the target. No file is written here, no registry is contacted,
  and no temporary container is created.
- Rebase the archive's top-level entry to the destination's base name, so the destination is the
  exact path named, as copy in already means. Same-named files there are replaced; other files
  are left alone; the parent directory must already exist.
- Refuse an entry that tries to escape: an absolute name, a `..` component, a NUL, or a name
  beneath a symlink the same archive wrote. Keep symlinks as links and never follow them. Drop
  a device, FIFO, or socket, and a hard link whose target is not inside the copied tree, and
  name each one in the job's output.
- Require a typed confirmation naming both daemons, both containers, both paths, the source's
  type and size, whether the destination already exists, and that the copy merges into it.
- Re-read the source's stat immediately before the stream and refuse if the path no longer
  matches what the confirmation showed. The source is only read.
- Pin both daemons for the duration of the job: neither may be removed from the session while
  the copy runs.
- After the upload, stat the destination and report what is there. A file's type and size are
  compared; a directory is reported by the entries and bytes sent, and is not claimed to be
  byte-equal.
- Refuse the action in read-only mode before the destination chooser, when there is no second
  connected daemon, and when the target path is not absolute or is the container root.
- Add `StatContainerPath` to the engine interface for the source check, the destination's
  parent, and the result. The fake daemon already answers `HEAD /containers/{id}/archive`.
- Update the README key table, the copy section, the "what it does not do" paragraph, the help
  screen, and `docs/DECISIONS.md`.

**Out of scope, recorded as the next changes.** Copying volumes, and copying between a container
path and a volume. A volume has no file API; this direction needs a container that mounts the
volume, and for an unused volume or a new target volume that means a temporary access container
on each side. That is a separate change with its own safety rules. This change creates no
container and moves no volume. Also left out: moving and deleting the source, marked sets,
resuming a broken stream, staging through a local file, host mountpoint access, and copying
between two containers on the same daemon.

## Capabilities

### New Capabilities

- `daemon-file-copy`: copying one path from a container on one daemon to a container on another
  connected daemon: the action, the destination choice, the typed confirmation, the streamed
  archive, the path rules, progress, cancellation, the result check, and the two-daemon safety
  rules.

### Modified Capabilities

- `files-explorer`: the view offers the cross-daemon copy on a container, with the key and help
  that say it acts on one highlighted path.
- `mutation-safety`: a cross-daemon file copy is a typed, two-ended action, refused in read-only
  mode before any request, whose confirmation names both daemons and both paths.
- `daemon-session`: the single exception to "one daemon is focused at a time" now covers a file
  copy as well as an image copy.
- `background-jobs`: a job that spans two daemons is no longer described as an image copy only.

## Impact

- `internal/engine`: new `StatContainerPath` read, implemented by `mobyEngine`, allowed by
  `readOnlyEngine`, and added to the shared test doubles.
- `internal/transfer`: a streaming archive rewriter with the same name and link rules as the
  local extractor, counting entries and bytes as they pass.
- `internal/plan`: a new copy-between step, its specification, its checks, and an executor that
  takes two engines (source read, target write), rechecks the source, streams, and stats the
  result.
- `internal/ui`: the Files action, the daemon and container choosers, the destination form, the
  typed confirmation, the job wiring, the footer and help, and the status and notice text.
- `internal/fakeengine`: seeded target containers and volumes for the two-daemon end-to-end
  test; its archive endpoints already cover the requests this change makes.
- Tests and documentation: unit tests for the rewriter, plan and action; an end-to-end test on
  two fake daemons; new captures under `docs/screens/`; README and `docs/DECISIONS.md`.
