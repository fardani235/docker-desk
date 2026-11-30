# Proposal

## Why

The desk browses one repository's tags and sends no request that changes a registry. Removing an old tag therefore means leaving the desk for the registry's own interface, and a tag name such as `latest` exists in many repositories at once. A find-and-delete action that forgets the repository would act on the wrong object.

## What Changes

- Add a search action that looks for one tag across a set of repositories: the repository being browsed, the repositories of local images, and a list the operator supplies. Search runs as one cancellable job with a request budget and a quota stop.
- Read `_catalog` only as bounded discovery, and only where it lists a small private set. GHCR answers with all of GHCR, and Docker Hub does not answer at all, so neither is used for discovery.
- Show every result as `repository:tag`, joined with local images by digest through the existing join.
- Add a delete action for a result or a browsed row. It resolves the tag to a digest, names every tag of that repository on the same digest, asks for the full `repository:tag` to be typed, then sends `DELETE /v2/<path>/manifests/<digest>` with a `pull,delete` scope. It reports the registry's `202 Accepted` and says that layers remain until the registry collects garbage.
- Refuse deletion before sending on `docker.io` and `ghcr.io`, with the sentence that names the vendor path the desk does not call. Report `405 UNSUPPORTED` honestly for any other registry that does not allow manifest deletion.
- Do not call `hub.docker.com` or GitHub's package API, and never send a registry credential to a second host.
- Scope the `repository-browser` rule that forbids search and `_catalog` to the browser view itself, so a separate search capability may read a bounded `_catalog`.

## Capabilities

### New Capabilities

- `registry-tag-search`: search for one tag across a repository set, as a budgeted job, with `repository:tag` result identity, bounded `_catalog` use, and the no-registry and read-only refusals.
- `registry-tag-delete`: delete one tag through the registry protocol only — digest target, sibling-tag disclosure, typed confirmation, delete scope, the accepted-versus-collected report, and the per-host refusal.

### Modified Capabilities

- `repository-browser`: the requirement that forbids search and `_catalog` is scoped to the browser view, because a separate search capability now reads a bounded catalogue.

## Impact

- `internal/registry`: a catalogue request that follows `Link` under the existing same-host rule, a manifest `DELETE` request, and a requested token scope instead of the fixed `pull`.
- `internal/repository`: the repository set, the search job with its budget and quota stop, and the sibling-tag lookup by digest.
- `internal/plan`: a new delete action and its typed confirmation tier.
- `internal/ui`: the search action, the results view, and the delete confirmation.
- `internal/fakeregistry`: a catalogue route, a `DELETE` handler behind an explicit capability switch, and fixtures with several repositories that reuse tag names and digests.
- `docs/DECISIONS.md`, `docs/TESTING.md`, `README.md`: the new round, its tests, and the key list.

This is the first registry mutation in the desk. Nothing local changes, and no existing key changes meaning.
