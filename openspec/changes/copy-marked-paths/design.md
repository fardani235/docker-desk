# Design

## Context

The Files view (`internal/ui/files.go`) draws a derivation of `files.Index` and `files.View`.
The cursor is a path; there is no selection state, and `Space` is an alias for page down.
Copy out (`internal/ui/copy.go`) opens `formCopyOut` with one field, checks the destination with
`checkCopyOutDest`, then runs one job: `eng.CopyFromContainer` streams the archive and
`transfer.Extract` writes it at the exact destination. `Extract` accepts one top-level entry and
removes everything it created when it fails or its context ends; `transfer.Tree` counts entries,
files, directories, links, bytes, skipped entries and removed paths.

The Engine API takes one `path` per archive request. The v1.57 reference, the moby v29.8 router
and the client v0.6.2 all read a single value, and `docker cp` takes one source. Several paths
are therefore several requests.

`jobs` marks a job Cancelled when the operator requested the cancel and the job returns
`context.Canceled`; any other error is a failure. `copyBody` does not scroll today, while
`createBody` and the plan body already have a window.

## Goals / Non-Goals

**Goals:**

- Mark several paths in one container's tree and copy them in one job into one new folder.
- Keep the single-path copy, its form and its exact-destination rule unchanged.
- Make a large log directory practical: finished sources survive a failed source or a cancel,
  and the job says exactly what was kept and what was removed.
- Refuse ambiguity before any request, so the operator always knows where each path will land.

**Non-Goals:**

- Copy-in sets, a raw `.tar` save, globs, copying between containers or daemons.
- A local file browser; the local side stays a typed path with `~` expansion.
- Parallel archive requests, a known total for a directory, or a progress bar for a set.
- Select-all or a mark set that spans containers.

## Decisions

### D1. Marks live in the Files view as an ordered path set

The mark set is a small type in `files.go`: a slice in mark order plus a map for the membership
test. It is not part of `files.View`, which is a pure derivation of the index, filter and order.
The tree draws the gutter mark from the set, and the set survives a rebuild of the view.

A mark is removed when `Index.Lookup(path)` no longer finds it after a tree or change-list
rebuild. The sweep runs where the view is derived, costs one lookup per mark, and leaves marks
that the filter hides alone because the index still holds them. Closing the view and opening it
on another container clear the set.

*Alternative:* a `marked` field on `files.Row`. Rejected: the row is rebuilt on every filter,
order and refresh, so the mark would have to be copied into every derivation. A path set is
the stable identity, as the List pane's selection is.

### D2. `Space` marks on a container; paging keeps its other keys

`Space` toggles the highlighted path without moving the cursor, which matches the List pane.
Page down, page up and both half-page keys stay on `PgDn`, `PgUp`, `Ctrl+F` and `Ctrl+B`. On an
image `Space` keeps paging and sets no mark, because a mark exists only to be copied out and an
image cannot be copied from.

The footer says `Space mark` on a container and shows the count in `o copy 4 marked out`. The
help lists the key and the set copy. The README states that `Space` no longer pages in a
container's Files view.

*Alternative:* a new `m` key, leaving `Space` alone. Rejected: two selection conventions in one
desk, and `Space` is already the desk's select key. The cost is muscle memory for the old
paging alias, which the other keys cover.

### D3. Any mark selects folder mode; no mark keeps the exact path

`o` reads the mark set when the form opens. No marks means today's form and today's job, with
the exact-path rule. One or more marks means the set form: one folder field, and the destination
is the new folder, not a path the sources are nested in. A single mark still uses a folder, so
the rule does not change with the count.

*Alternative:* one mark copies to an exact path. Rejected: the same key would change its
destination rule by count, and the operator could not tell which rule the form will use without
understanding an edge case.

### D4. One new folder, entries named by base; collisions and nesting are refused

Each source lands at `folder/base(source)`. This is the name the daemon's archive already gives
its top-level entry, so the existing stat check and `Extract` need no renaming. The folder is
created by the job, and its parent must exist.

Two sources with the same base name, or one source inside another, are refused before any
request. The form names both paths. The same base would make one source silently overwrite the
other; nesting would copy the same files twice. Renaming a collision (for example with a
suffix) and nesting by full path (`folder/var/log/nginx`) were both rejected: the operator could
not predict the result, and a full-path layout collides with a source literally named `var`.

*Alternative:* allow an existing folder and merge into it. Rejected: the copy could not remove
the folder when nothing was kept, and it would replace files it did not create.

### D5. One archive `GET` per source, extracted by the existing `Extract`

The job walks the mark order. For each source it calls `eng.CopyFromContainer`, checks that the
answered stat name is the base it asked for, and calls `transfer.Extract` at
`folder/base`. The requests are sequential: the daemon and the local disk are the bottleneck,
and parallel streams would complicate the progress and the clean-up. The single-path job keeps
its own branch; the loop is only for the set.

*Alternative:* one daemon request with several paths, or a combined tar. Rejected: the daemon
takes one path per request, and `Extract` refuses a second top-level entry.

*Alternative:* a new multi-top-level extractor. Rejected: it would relax the tested one-entry
rule and would need cross-archive link tracking. One `Extract` per source reuses the proven
clean-up and the O_EXCL/Mkdir refusal.

### D6. A failed source removes only its own tree; the loop keeps going

`Extract` already removes everything it created when it fails. Because each source is a separate
call at a separate destination, that becomes per-source clean-up for free. The job catches the
error, logs `failed <source>: <reason>`, and continues with the next source unless the context
has ended. A stat-name mismatch and a daemon refusal are the same kind of failed source.

The job keeps a running total over the sources that succeeded. When at least one source was
kept, the job returns nil: a set with a failed source is a success with a failure in its output.
When none was kept, it removes the new folder (it should be empty) and returns the first error,
so the job is Failed.

*Alternative:* stop at the first failure. Rejected: for a log set, the sources already copied
are the point, and one rotated file should not discard them.

### D7. Cancel stops the source in flight and keeps the finished ones

The job's context ends. The in-flight `Extract` returns the context error and removes its tree;
the loop does not start another source. If a source finished, the folder and its trees stay, and
the job returns `context.Canceled`, which `jobs` shows as Cancelled. If none finished, the folder
is removed.

This is the one deliberate difference from the single-path rule, where a cancel leaves nothing.
The single-path job is unchanged and keeps that promise. The set form states the set rule, and
the job says what was kept.

*Alternative:* remove everything on cancel. Rejected for a set: a log directory can take a long
time, and discarding finished work makes the operator avoid the only stop control.

### D8. Deleted rows are excluded at form time; missing paths fail per source

At form open, each mark is checked against the view row. A row with `Gone` set, or whose node is
`files.Deleted`, is listed under "left out" with its reason and is not counted. If every mark is
left out, the form shows that and Enter does nothing.

A path can still vanish between the form and its request. The daemon answers 404, and that source
fails with the daemon's message while the rest continue (D6). The form does not re-read the
change list to close this gap; the per-source failure covers it.

### D9. The job names the count, each source and the total, and has no fraction for a set

The title is `copy out of 3 paths` and the target is `<container>: 3 paths`; the status on start
names the folder. Each source logs one line with its path, destination, entries and bytes, or its
failure. The end adds the kept and failed counts and the totals. No line contains a file's
contents.

There is no fraction for a set. A directory's stat has no tree total, and the job learns each
file source's size only when its own request starts. A bar over a partial total would be wrong.
The status shows the source index (`source 2 of 5`), the running bytes and entries, and the
failed count. The single-file copy keeps its fraction.

*Alternative:* one HEAD per source before the copy to learn the sizes. Rejected: it doubles the
requests for a cosmetic bar and still knows nothing for a directory.

### D10. The set form reuses `formCopyOut` and windows its mapping

`copyForm` gains the ordered paths, the left-out paths and a folder flag. The set form has the
same one field as today (the folder), plus a mapping from each source to `folder/base`. It keeps
the container and the daemon at the top and the error and hints at the bottom, and windows the
mapping and notes in between, with `PgUp`/`PgDn` when they do not fit. The single form and the
copy-in form are untouched.

The mapping also carries the two type notes: a symlink is copied as a link and its target is not
read; a directory is read from the container's current filesystem, so it may hold paths the tree
does not show. The notes are drawn beside the affected source, not as a general sentence, so
the log case is visible where it matters.

*Alternative:* a new `formCopySet` kind. Rejected: the dialog payload is the same and the
existing submit path already dispatches on the form; a second kind would duplicate the form
lifecycle for one field.

### D11. The folder is made 0755, and the job is the only creator

`checkCopyOutDest` resolves `~`, refuses an existing path of any type and a missing parent. The
job calls `os.Mkdir(folder, 0o755)`. A race that creates the folder between the check and the
job makes the job fail with the local error and nothing is written. The folder's own mode is not
a source's mode; it belongs to the copy, and `Extract` applies each source's mode to the entry
beneath it.

## Risks / Trade-offs

- **`Space` muscle memory** → the hints and help say `Space mark`, the README says paging is on
  the page keys, and the old alias is gone only in a container's Files view.
- **A long mark list** → the mapping windows and scrolls; the folder field, the error and the
  hints stay visible.
- **Common base-name collisions** (two `nginx` directories) → refused with both paths named; the
  operator unmarks one or copies it in a second pass.
- **Many requests** → sequential by design; the loop checks the context between sources, and the
  extractor's reader stops mid-file.
- **No fraction for a set** → the source index and running totals are shown; the operator sees
  progress without a misleading percentage.
- **A folder left with kept sources after a failure** → intended and stated in the job; the
  operator can copy the missing source into a second folder.
- **Cross-archive links** → each archive is extracted at its own base; a duplicate base is
  refused before any request, and `Extract`'s O_EXCL/Mkdir is the second gate.
- **A very large directory** → the copy is one stream and can be cancelled; a source that fails
  costs only that source.

## Migration Plan

None. The feature is additive. The single-path form, job and exact-destination rule are
unchanged. The only changed behavior is `Space` in a container's Files view; a release note and
the README say that paging is on `PgUp`/`PgDn`/`Ctrl+F`/`Ctrl+B`.

## Open Questions

None.
