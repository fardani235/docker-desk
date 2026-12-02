# Design

## Context

See `proposal.md` for the motivation; `specs/daemon-file-copy/spec.md` for the behavior
contract.

- `internal/engine.Engine` is one daemon's whole API. It has `CopyFromContainer` (a GET that
  streams a tar plus the daemon's stat) and `CopyToContainer` (a PUT that extracts a tar at
  `parent(dest)`, with the archive's entries rooted at `base(dest)`). It has no stat method;
  the moby client already offers `ContainerStatPath` (`HEAD /containers/{id}/archive`), and the
  fake daemon already answers that request.
- `internal/plan` is pure data rendered by the confirmation and executed against engines. It
  takes one engine, except the image copy: `Plan.ImageCopy`, `OpCopyImage`,
  `plan.ExecuteCopy(ctx, src, dst, p, run)` and a `jobs.StartOnPair` job. That is the precedent
  this change follows, including its checks and its point about never storing engines in a plan.
- `internal/transfer` owns the host-side rules for names, links, special files and counting.
  Its `Tar` and `Extract` are host-bound. There is no stream-to-stream transform.
- `internal/ui` already has: the Files view with `o` and `i` and its mark set, a daemon picker
  over session members (`openCopyImage`), a container picker (`preparePick` for networks), a
  text form (`dlgForm`) and the typed plan dialog (`TierTyped`).
- `internal/fakeengine` serves `HEAD`, `GET` and `PUT` on `/containers/{id}/archive`, and a
  container's filesystem is an in-memory tree. Its PUT buffers the whole body, validates it, and
  only then applies it; that is not Docker's streaming extractor, but it is enough to test the
  request pair and the result.
- Docker's archive from a container path is an uncompressed tar. For a directory it starts at
  `base(path)/`; for a file, a symlink or a device it is one entry. The daemon's stat is in
  `X-Docker-Container-Path-Stat`.

## Goals / Non-Goals

**Goals**

- One deliberate action moves one path from a container on the focused daemon to a container on
  another connected daemon, in one job, with no file on this machine and no helper container.
- The archive is transformed as it streams: names rebased, escapes refused, links kept, special
  entries dropped and named, bytes and entries counted.
- The confirmation states both ends, both paths, the source's type and size, the destination's
  state and the merge rule before anything is sent.
- The source is only read; the only write is one archive PUT on the target; both daemons stay
  protected from removal while the job runs.
- The result is checked with a stat, and the job says exactly what that check can and cannot
  prove.

**Non-Goals**

- Volumes, or any action that needs a container created to reach data. That is the next change.
- Moving or deleting the source, marked sets, multiple paths, resuming a stream, staging a file,
  host mountpoint access, or a copy between two containers on the same daemon.
- A target file browser or a tree of the target container. The path is typed, as the copy-in
  source is typed today.
- Content verification by re-reading the archive. See D8.

## Decisions

### D1 — The action is Files › `C`, on one highlighted path

`C` joins `o` and `i` in the Files view on a container. It captures the highlighted path, the
container's ID and name, and the source daemon; it opens the daemon chooser and sends nothing.
A marked set, a deleted row, the root row and an image are refused with their own status line.
Read-only refuses it in the key handler before the chooser, and the footer hides the key, as it
already hides `i`.

*Why:* the path is already chosen in the one place that explains it; `C` is the key Images uses
for the same kind of action, and the container row already has the identity the plan needs.

*Alternatives rejected:* a Containers-kind action (it would need a path form before the
destination, and the container's tree is not on screen); copying the marked set (the destination
mapping and partial-failure rules multiply; the existing set copy is a separate, tested flow).

### D2 — The destination is three answers: daemon, container, path

The flow is: daemon picker (every session member except the source, connected ones choosable,
the rest dimmed with the reason) → one `Containers` read on that daemon → container picker →
path form with the source path filled in. Submitting the path starts one read batch under a
10 s budget: stat the source path, inspect the target container, stat the destination, stat the
destination's parent. Those four reads build the plan and the confirmation. Nothing mutates.

*Why:* a daemon is not enough to name a path; the container is the access point, and the
operator must see which one. A picker is safer than parsing `container:path` and reuses the
existing dialog. The inspect is what tells "the container was removed" apart from "the path does
not exist", which the daemon's two 404 answers would otherwise blur.

*Alternatives rejected:* a single text field `container:/path` (parsing, quoting and a new
validation surface); asking for the path before the container (the parent check needs the
container); using the Files view on the target (it would switch focus and lose the operator's
place).

### D3 — One direct stream; no file, no helper

The job opens `CopyFromContainer` on the source and feeds its reader through the rewriter into
`CopyToContainer` on the target, over a pipe on the rewriter's own goroutine, as copy-in already
does. Memory is one fixed buffer. Nothing is written here and no container is created.

*Why:* it is the image copy's promise applied to a path: the feature exists so the operator does
not stage a copy on this machine. A helper container would make the source a writer and needs
an image on each side; this change does not need one.

*Alternatives rejected:* a temporary local file (a full copy, a cleanup problem, and a
sensitive at-rest copy); a temporary container on each side (only volumes need that; see the
follow-on section); buffering the archive (unbounded).

### D4 — The rewriter is a new `transfer` primitive

```go
// Rebase streams a tar from r to w, renaming its single top-level entry to
// root, applying the copy rules, and reporting what passed.
func Rebase(ctx context.Context, w io.Writer, r io.Reader, oldRoot, newRoot string,
    progress Progress) (Tree, error)

// RebaseTop is Rebase with the first entry held to what was confirmed.
func RebaseTop(ctx context.Context, w io.Writer, r io.Reader, oldRoot, newRoot string,
    top Top, progress Progress) (Tree, error)
```

`oldRoot` is the source stat's `Name`; the first entry must equal it or start `oldRoot+"/"`, or
the stream is refused as a shape the desk did not ask for. For every entry:

- strip `oldRoot`, clean the relative name, and refuse an absolute remainder, a `..`
  component, a NUL, or an empty name that is not the top entry;
- prefix `newRoot`; keep the directory's trailing slash;
- refuse a name whose ancestor is a symlink this stream already wrote;
- refuse an entry whose parent this stream has not written as a directory, and a name this
  stream has already written: a stream cannot be reordered, so these are refused when they
  arrive rather than repaired;
- keep regular files, directories and symlinks; drop devices, FIFOs and sockets, and count them
  in `Tree.Skipped` with the reason copy-out uses;
- for a hard link, rewrite `Linkname` only when it names a regular file this stream has already
  written; otherwise drop it and name it (the data is at the target entry, not in the link);
- copy a file's bytes with a bounded buffer, checking cancellation between chunks and entries;
- keep the header's mode and modification time; ownership is the target's default because
  `CopyToContainer` sends `CopyUIDGID: false`;
- write each header only after it passes, so nothing invalid reaches the target. An invalid
  entry after valid ones stops the copy, and the target keeps what the daemon already extracted.

`RebaseTop` pins the first entry besides: a file of exactly the confirmed size, a directory, or
a symlink to the confirmed target. An archive that starts with anything else writes no entry to
the target, so a hostile source cannot replace the destination with what the confirmation did
not show.

A sparse entry is refused (its size on the target is not the bytes in the stream), and a name or
link target over 4096 bytes is refused. `Tree.Dropped` counts every dropped entry; `Tree.Skipped`
names at most `maxNamedDrops` of them and never stands in for the total.

*Why:* the local `Tar` and `Extract` cannot run without a host path, and the daemon's archive is
untrusted input from another daemon. One tested transform is cheaper and safer than two ad-hoc
loops in the plan executor.

*Alternatives rejected:* renaming at the target by a second archive request (a full second
transfer); trusting the daemon's extractor alone (it still would not rename the top level, and
the desk's rules for special files and links would not hold); validating into a temporary tar
(needs the file this change forbids).

### D5 — Rebase and merge; the PUT shape does not change

The destination is the exact path named. `CopyToContainer(id, dest, content)` already sends
`path=parent(dest)` and expects entries at `base(dest)`, which is exactly what the rewriter
produces. So a file `assets/app.js` to `/srv/app.js` replaces that file, and a directory
`assets` to `/srv/assets` merges into the existing directory: same names replaced, other names
left. A file is never placed inside a directory of the same name, and a directory is never
replaced by a file.

*Why:* it is the rule copy in already states, and it needs no new engine method. The top-level
rename is the only thing the archive needs.

*Alternatives rejected:* nesting the source under the destination (`/srv/assets/assets`), which
is the surprise the copy-in rule exists to avoid; adding a second `CopyToContainerRoot` method
for a tar without a top-level entry (a new API for one case, and a tar with `.` entries is
harder to validate).

### D6 — The typed word is the destination's base name

The confirmation is `TierTyped`; its word is `path.Base(dest)` after cleaning, and it is shown
through the desk's name escaping and compared as shown, like every typed word. The path form
refuses a base name with a control or invisible character, because the confirmation cannot ask
the operator to type one. If the destination exists, the confirmation names its type; if it does
not, it says the path is created.

*Why:* the image copy types the tag because that is the object whose name may move; here the
destination path is the thing created or replaced. The base name is short enough to type and
specific to the object; a long path would be a typing test.

*Alternatives rejected:* the whole destination path (long and error-prone); the target
container name (it does not identify what is replaced); a plain Enter (a write that can replace
files deserves the same weight as copy in's `y`, and more, because it is remote).

### D7 — Pin the source and check both ends before the stream

The stat read for the confirmation is carried in the plan. Immediately before the GET, the
executor stats the source again and refuses when it is gone, its type differs, or, for a regular
file, its size differs. It also stats the destination and its parent again, and refuses when the
destination appeared, disappeared or changed type, or the parent is gone or is no longer a
directory. For a directory only the type can be checked; the job reports the entries and bytes
actually sent, and the confirmation never claimed a count.

*Why:* the image copy re-inspects its tag for the same reason: the dialog must not be a guess
about a different object by the time the stream starts. A destination that appeared after the
confirmation is a path the operator did not see, and the upload would write into it unseen; the
parent is rechecked because a parent that became a symlink would take the upload elsewhere. A
directory's stat cannot summarise its contents, so claiming more would be false.

*Alternatives rejected:* trusting the confirmation (the source may have changed); re-reading the
archive to compare (double the transfer); refusing a directory whose mtime changed (a write
does not always change it, and a read-only touch would refuse a valid copy); checking only the
destination's presence (a type change would make the PUT do something the dialog did not say).

### D8 — The result check is a stat, and it says what it proves

After the PUT returns, the executor stats the destination. A regular file must be a regular file
of the bytes sent; a directory must be a directory; a symlink must be a symlink. A file's size
is compared, a directory's is not (the stat reports 4096 on Linux). The job reports the entries
and bytes sent and the destination's type, and never claims a byte-by-byte match for a
directory.

*Why:* Docker gives no per-entry digest and no manifest for a copied tree. Re-reading the
destination to compare would double the transfer and still need a full comparison. A stat is
cheap, catches the common failures (the upload did not produce the path, or produced the wrong
type) and is honest about the rest.

*Alternatives rejected:* a second archive GET of the destination and a full tar diff (expensive
and still no canonical ordering); checksumming every file during the stream into a manifest
and re-reading the target (a large new feature); claiming success on the PUT alone (it can
return before the path is visible on some storage drivers).

### D9 — No rollback; cancellation and failure leave what the target accepted

The daemon extracts as it reads. A cancel or a failure stops both streams and leaves the target
with the entries already applied. The job says that, in the same words the image copy uses about
layers. A retry is a new action.

*Why:* Docker has no transactional extract. Pretending otherwise would be a false promise. The
destinations are usually a data directory a retry can overwrite, and the confirmation already
says same-named files are replaced.

*Alternatives rejected:* upload to a temporary name and rename (a rename over a directory does
not merge, and the final rename is not atomic across a tree); a second container or volume as a
staging area (a helper by another name).

### D10 — A copy plan is marked and has its own executor

`Plan.FileCopy *FileCopySpec` marks the plan; its one step is `OpCopyFile`. `plan.Execute`
refuses it; `plan.ExecuteFileCopy(ctx, src, dst engine.Engine, p, run)` executes it. The UI
dispatches on `p.FileCopy != nil` and starts the job with both engines looked up from the
session at that moment. The plan's `checkFileCopyPlan` revalidates every identifier, both
daemon keys, both container IDs, both paths, the source stat's type and the typed word.

*Why:* it follows `ExecuteCopy` exactly, and it keeps engines out of the plan, which is rendered
data and goes stale after a reconnection. One executor per two-daemon flow is the established
pattern.

*Alternatives rejected:* widening `Execute` for every plan; a UI-only job that skips the plan
(the confirmation and its checks are the plan's job); storing session members in the plan.

### D11 — Safety follows the existing gates

The action is refused in read-only mode before the daemon chooser. It is refused when the
session holds no other connected daemon, when the chosen target becomes disconnected, when the
target daemon is the source, and for a marked set. The engines used by the job are the session's
own, so a read-only session cannot write even through a UI bug. An insecure link adds a warning
that the path's contents cross it in the clear, naming the end: source or target.

*Why:* no new permission flag is needed; the existing `mutating` gate and the plan's blockers
cover the cases. The source read is a GET, but the target write is a PUT, so read-only has
nothing to allow.

*Alternatives rejected:* allowing the action in read-only because the source is only read
(the write would still happen); a per-direction flag (one action, one decision).

### D12 — The job is recorded under the target, with the source in `From`

`jobs.StartOnPair(target, source, ...)` is used unchanged. The Jobs pane shows `on <target>
from <source>`; removal of either daemon is refused while it runs; moving focus does not
interrupt it. The job's title is `copy file between daemons`, its target is
`<dest> on <target container>`, and its log names the source container, daemon and path, the
bytes and entries, the dropped entries up to a bound with their true total, and the result stat.

*Why:* one job is the honest record of a two-ended stream, and the existing manager already
implements the hold and the pane text.

*Alternatives rejected:* two jobs (double reporting and no single cancel); recording under the
source (the target could be removed mid-stream).

### D13 — Progress uses a fraction only when a size is known

If the source stat is a regular file, the job's fraction is bytes sent over its size, capped
below 1 until the PUT returns. For a directory there is no total; the status line shows bytes
and entries. The confirmation shows the source's type, its size for a file, and for a directory
its type alone.

*Why:* counting a remote directory would mean reading the archive twice. The copy-in fraction
works because the local source is scanned first; there is no equivalent here.

*Alternatives rejected:* a pre-scan of the source archive (double the read); an invented total
from the stat's 4096 (a lie).

### D14 — The fake and the end-to-end test

The fake needs no new endpoint: `HEAD`, `GET` and `PUT` on the archive already exist, and the
container list is already served per daemon. The test seeds the second fake with a container
whose image fixture has a writable directory, and asserts: the source receives one archive GET
and no mutation, the target receives one archive PUT, the target's tree holds the file, this
machine's `HOME` and `TMPDIR` stay empty, and the job log names both daemons. A cancel test sets
`ArchiveChunkDelay` and cancels the job.

The fake's PUT reads the whole body before applying it, so the end-to-end test cannot prove
incremental writing on the target. A `transfer` unit test proves the rewriter writes the first
entry before the input ends, using a pipe that blocks; the real daemon's streaming is Docker's
own behavior.

*Why:* the two-daemon harness already exists from the image copy; the new test is the same
shape with file requests. The cancel test is the part the fake can still exercise: the source
stream is closed.

*Alternatives rejected:* a new fake endpoint or a "partial upload" mode (it would test a fake
behavior Docker does not have); a real-daemon mutating test (the project's test guard forbids it).

### D15 — UI wiring: reuse the pickers, add one form and one identity block

- `copyFileAction` is a Files-view key, not a generic `action` row: the view has its own key
  switch and its own footer/help assembly.
- The daemon picker reuses `openCopyImage`'s item construction (`pickItem` with name, endpoint,
  context, link, engine and version, disabled with a reason). The chosen item carries the
  daemon key; the member is looked up again when the job starts.
- The container picker is a `dlgPicker` built from the target's `Containers` list, with the
  name, image and state.
- A new `formCopyRemote` holds one field, the target path, prefilled with the source path. Its
  submit resolves the four reads and opens the plan dialog.
- A `fileCopyIdent` block draws the two daemons like `copyIdent`, then the two containers and
  paths, the source's type and size, and the destination's state. It replaces the single
  "daemon" line.
- The footer gains `C copy to daemon` on a container (hidden in read-only); the `?` help adds a
  row and the wording that the copy is between two containers on two daemons.
- The job is started by `runCopyFile`, a copy of `runCopyImage` with `ExecuteFileCopy`, and the
  status line names both daemons. No target list is refreshed; the target is not focused.

*Why:* the pickers, the plan dialog and the two-daemon job wiring already exist and are tested.
One new form and one new identity block keep the change small.

*Alternatives rejected:* a single combined form (worse validation and no place to show the
target's container facts); a new action framework for the Files view (it has none and does not
need one).

## Risks / Trade-offs

- **A target keeps partial data after a failure or cancel.** Docker cannot roll back an extract.
  Mitigation: the confirmation and the job say so, and the job names how far it got. The
  operator can retry the copy over the same destination.
- **The source is not a snapshot.** A process writing inside the source directory during the
  read can produce a mixed archive. Mitigation: the job reports the entries and bytes it
  actually sent, and the confirmation never claims a count. The desk cannot freeze a live
  filesystem.
- **A running target container may see partial files.** Mitigation: the confirmation names the
  target container, and the operator chose it; the desk does not restart or pause it.
- **An invalid entry late in the stream leaves earlier entries applied.** Mitigation: the
  rewriter validates before writing each entry, the job names the entry that stopped the copy,
  and D9 states the consequence.
- **The destination path can resolve through an existing symlink in the target container.** The
  daemon resolves the path, as it does for copy in today; the desk validates the archive's
  names, not the target's pre-existing links. Mitigation: the confirmation names the exact path
  and the target container, and the stat checks what is there afterwards.
- **The typed word is limited to printable base names.** A path whose base has a control
  character is refused in the form. Mitigation: the form says why; such a path can still be
  copied by `o` and `i` if the operator needs it, since the local flow has no typed word.
- **The destination stat is weaker than the image copy's inspect.** Mitigation: D8 states what
  is compared, and the job does not claim a directory is byte-equal.
- **A large directory has no progress fraction.** Mitigation: bytes and entries are still
  reported, and the job is cancellable. No timeout is invented.
- **The fake's PUT is not streaming.** Mitigation: D14's rewriter test proves the desk's side;
  the fake is not asked to prove Docker's.
- **The target's archive extractor may differ across Docker versions.** The rewriter emits
  ordinary PAX/GNU tar headers that `CopyToContainer` already accepts for copy in; an older
  daemon's refusal is shown as its own message.

## Migration Plan

No stored state, configuration, flag or schema changes. The action appears only when the Files
view is on a container and the session has a second connected daemon. Rollback is reverting the
code; nothing on either daemon is left behind by the feature beyond the files the operator
asked to copy.

Documentation to update with the implementation: README's Files key row and copy section, the
"Several daemons in one session" section, the "What it does not do" paragraph (a file copy now
joins the image copy; volumes stay), the help screen, captured screens under `docs/screens/`,
and `docs/DECISIONS.md` for this round's decisions.

## Open Questions

None for this change. The one unknown that matters to the follow-on work is whether Docker
serves the archive endpoints for a container that was created and never started; that is the
volume change's spike, and it does not affect this design.

## Follow-on changes

Recorded so the decision is not lost. This change deliberately stops at container paths.

1. **Volume to volume.** A volume has no file API, so each side needs a container that mounts
   it. The only route that serves an unused source volume and a new target volume is a temporary
   access container per side: created, never started, `NetworkMode: none`, no restart policy,
   the source mount read-only, the target mount read-write, an image already present (never
   pulled), a fixed name prefix and a `com.docker-desk.copy` label, removal on success, failure
   and cancel, and a failed removal reported rather than swallowed. Both helpers and the image
   are named in the typed confirmation. This weakens "the source is only read" for that action;
   the read-only source mount keeps the promise about the data.
2. **Container path to volume, and volume to container path.** The same access-point model, one
   side being a helper or an existing container that mounts the volume. Only worth building
   after the volume-to-volume case works.

The variant rejected for the follow-on: using only containers that already mount the volume. It
adds no capability over container-path copy, and it cannot write a new target volume, which is
the migration case people want.

Before that change: verify on a real daemon that `GET` and `PUT /containers/{id}/archive` work
against a created, never-started container that mounts a volume. If they do not, the helper must
be started with an inert command, and its image and command become part of the confirmation.
