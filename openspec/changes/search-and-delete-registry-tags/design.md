# Design

## Context

The registry client sends `GET` requests only, and its token is always requested with
`repository:<path>:pull` (`internal/registry/client.go`). The browser holds one repository's
tags; the fake registry rejects anything but `GET` and `HEAD` with `405 "read-only fake"` and
has no catalogue route. See `proposal.md` for why this changes, and the two spec deltas for the
required behavior.

## Goals / Non-Goals

**Goals:**

- One search path that behaves the same on a self-hosted registry, Docker Hub and GHCR.
- One deletion path on the registry protocol, correct for a registry that holds several
  repositories and several tags on one digest.
- No new credential destination: the registry host only.

**Non-Goals:**

- Vendor APIs (`hub.docker.com`, `api.github.com`), vendor tokens, and vendor error wording.
- Repository discovery as a general catalogue browser; `_catalog` is a bounded aid only.
- Batch delete, delete every tag, remote prune, or registry garbage collection.
- A new configuration file; the operator's repository list lives for the session.

## Decisions

### D1 — Two capabilities, and the browser keeps its behavior

`registry-tag-search` and `registry-tag-delete` own the new behavior. The browser gains one
scoped sentence and no new request. Alternative: widen `repository-browser` into a multi-mode
view — rejected, because its one-repository premise is what makes its join and cache simple.

### D2 — Search over a repository set, never over a catalogue first

The set is: the repository being browsed, the repositories of local images, and a list the
operator adds to in the search view (session only). Each name is normalised through
`registry.ParseRepository`, deduplicated, and searched with one `tags/list?n=100` request.

Alternative: iterate `_catalog` always — rejected; Docker Hub does not serve it and GHCR
answers with all of GHCR, so it would fail on the two hosts the change must support.

### D3 — `_catalog` is an explicit, bounded discovery step

A separate "discover" input reads `GET /v2/_catalog?n=100` with scope `registry:catalog:*`,
follows only a `Link` on the same host and path, and holds at most three pages. It is refused
by name for `docker.io` (checked on `Ref.Domain` and on `Key == DockerHubKey`, because requests
go to `registry-1.docker.io`) and for `ghcr.io`. A 401 says listing is not allowed, never that
the registry is empty.

### D4 — Search is one job shaped like the build-time batch

It reuses the shape of `repository.BuildTimes`: one credential resolution per repository, a
progress callback, a stop before the next request on cancellation, and a stop on
`registry.KindQuota`. The repository budget is 200; when the set is larger the job says how
many were not asked. Alternative: one request per key press — rejected, because the operator
cannot see progress or stop a long run.

### D5 — A result is `repository:tag`

Rows are keyed by `repository.Key(repo, tag)`, so the same tag in two repositories is two rows.
The join reuses `repository.JoinLocal` for each row's own repository. Search results and the
browser's rows share the row renderer but not the cache.

### D6 — Delete targets the digest, and the sibling check is bounded

The tag's manifest digest comes from the kept description or one fresh `Describe`. The sibling
check reads one `tags/list?n=100` page, compares tags whose description is already kept at no
cost, and sends one `HEAD .../manifests/<tag>` for the rest in text order until 25 requests
are spent. If names remain unread, the confirmation says so.

Alternative: claim nothing and only warn that other tags may share the digest — rejected by the
spec, and it leaves the operator guessing on the common `stable` + version case. Alternative:
describe every tag — rejected: up to 1000 manifest requests before a dialog.

### D7 — The delete is one request with an explicit scope

`Client` gains a manifest `DELETE` built from the same challenge and token machinery as `get`.
The request helper takes the scope as an argument (`repository:<path>:pull` for reads,
`repository:<path>:pull,delete` for the delete, `registry:catalog:*` for the catalogue). The
token cache key already includes the scope, so the three do not collide. The package comment
that says "sends GET requests only" is corrected.

### D8 — Host refusal happens before sending

For `docker.io` and `ghcr.io` the desk refuses at the confirmation, with the vendor sentence,
and sends nothing. This is deterministic. Attempting the request first would let Docker Hub's
answer (which may be 401, not 405) read as a credential problem.

### D9 — `202 Accepted` is reported as acceptance

The desk says the registry accepted the manifest's removal, that every tag on that digest stops
resolving, and that layers remain until the registry collects garbage. It never says space was
freed. It drops the kept description and removes the row from the results; it does not re-list
the repository automatically, so the browser's `r` remains the one explicit refresh.

### D10 — The confirmation is a typed tier, worded with the full reference

The word is `repository:tag` in the form the row shows, so `latest` from three repositories
cannot be confirmed by accident. The dialog names the digest, the sibling tags found, the tags
not checked, the credential source, and the registry host. It reuses the existing typed
confirmation component and the row-bound target rules from `mutation-safety`.

### D11 — The fake registry grows a catalogue and an optional delete

`internal/fakeregistry` gains `_catalog` with `n`/`last` paging and `Link`, and a
`SetDeleteAllowed(bool)` switch. With the switch off, `DELETE .../manifests/...` answers
`405 {"errors":[{"code":"UNSUPPORTED"}]}` like Distribution's default. Fixtures gain several
repositories that share tag names (`latest` in three) and one repository with two tags on one
digest, so the multi-repository mistakes are testable.

### D12 — Keys

`L` opens search from any pane (free; `B`, `F`, `S`, `U`, `T`, `H`, `M` are taken). In the
search view: `/` filters results, `d` deletes the highlighted row through its confirmation,
`Tab` reads the next `_catalog` page when discovery is active, `Esc` steps out and closes.
While a line is typed, every key is text, as in the browser.

## Risks / Trade-offs

- [The sibling check is partial by design] → The confirmation says what it did not read; the
  typed word and the named digest keep the action bound to the row that was checked.
- [A large repository set makes search slow] → The 200-repository budget, the job's progress,
  and the quota stop bound it; the view says what was not asked.
- [GHCR's and Docker Hub's behavior changes over time] → The refusal is by host, not by probing,
  so a vendor that starts accepting protocol deletion is still refused until the desk is
  updated. This is a deliberate trade: a wrong deletion is worse than a missed one.
- [Deleting a tag on a self-hosted registry can remove more than the row named] → The sibling
  list and the confirmation sentence state it; the digest is shown.
- [`_catalog` can be expensive or private] → Three pages, same-host `Link` only, explicit
  operator request, and no use on the two vendor hosts.

## Migration Plan

No stored data changes. The new keys and views appear in the help and the README. Rollback is a
revert of the change: the desk has no persisted state from it, and the registry side is not
reversible by the desk, which the confirmation says.

## Open Questions

- Docker Hub's exact answer to a protocol `DELETE` is unverified here. It affects the refusal
  sentence only, not the approach, because Docker Hub is refused before sending either way.
