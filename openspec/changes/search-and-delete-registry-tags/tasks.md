# Tasks

## 1. Registry wire

- [ ] 1.1 Give the registry request helper an explicit scope argument, with `repository:<path>:pull` passed for every existing read, and verify the existing registry tests still pass
- [ ] 1.2 Add `ListCatalog` (`GET /v2/_catalog?n=100`) that reads `repositories`, follows only a same-host `tags/list`-style `Link`, and verify a fake-registry unit test covers one page and a refused foreign link
- [ ] 1.3 Request the catalogue token with `registry:catalog:*` and map a 401 to "this registry does not allow listing its repositories", and verify the unit test asserts that sentence and never "none"
- [ ] 1.4 Add a manifest `HEAD` helper that returns `Docker-Content-Digest`, and verify a unit test covers a present digest and a 404
- [ ] 1.5 Add `DeleteManifest` (`DELETE /v2/<path>/manifests/<digest>`) with the `repository:<path>:pull,delete` scope, mapping 202, 401, 404 and 405 `UNSUPPORTED`, and verify a unit test covers each status
- [ ] 1.6 Correct the package comment that claims GET-only, and record the three scopes and the delete status mapping in `docs/DECISIONS.md`, verifying the round names all three scopes

## 2. Repository set and search job

- [ ] 2.1 Build the search set from the browsed repository, the repositories of local images and the operator's added names, deduplicated after `registry.ParseRepository`, and verify a unit test covers a duplicate and an invalid name
- [ ] 2.2 Add the search job with a 200-repository budget, a stop before the next request on cancellation, a quota stop that keeps results, and a progress callback, and verify unit tests cover the budget, quota and cancellation
- [ ] 2.3 Render each result as `repository:tag` and join it with local images through `repository.JoinLocal` for its own repository, and verify a test where `latest` exists in three repositories yields three rows and `here` appears only on the repository that records the digest
- [ ] 2.4 Refuse search under `--no-registry` and refuse a tag outside the tag grammar before any request, and verify the tests assert zero requests in both cases
- [ ] 2.5 Add the search rows to `docs/TESTING.md`, verifying each row names its test and asserts the same outcome

## 3. Sibling-tag check

- [ ] 3.1 Add the sibling lookup: one `tags/list?n=100` page, tags already described compared at no cost, then one manifest `HEAD` per remaining tag in text order up to 25 requests, and verify a unit test with a shared digest finds the sibling
- [ ] 3.2 Report names read and names not checked, and verify a test where the page is longer than the budget says others were not checked instead of none exist
- [ ] 3.3 Add the sibling rows to `docs/TESTING.md`, verifying the shared-digest and budget cases are both listed

## 4. Delete action

- [ ] 4.1 Add the remote delete action at `plan.TierTyped` with the word `repository:tag`, bound to the digest, and verify a plan unit test asserts the tier, the word and the exact `DELETE` path
- [ ] 4.2 Build the confirmation text: digest, sibling tags, tags not checked, credential source, registry host, the garbage-collection sentence, and that the desk cannot undo it, and verify a test asserts every element and the absence of any space-freed claim
- [ ] 4.3 Refuse `docker.io` and `ghcr.io` before sending, and map 405 and a 401 delete scope to their sentences, and verify tests assert zero requests for the two hosts and the correct sentence for each status
- [ ] 4.4 Refuse under `--read-only`, refuse a selection as one at a time, and refuse under `--no-registry`, and verify the tests assert nothing is sent in each case
- [ ] 4.5 Add the delete operation and its verb to the plan's operation table, and verify the plan test lists the new verb
- [ ] 4.6 Add the delete rows to `docs/TESTING.md` and the wording decisions to `docs/DECISIONS.md`, verifying each row names a test and each sentence has one home

## 5. User interface

- [ ] 5.1 Wire `L` to open search from any pane, verify a key test shows it is free and works read-only, and add it to the help dialog
- [ ] 5.2 Build the search view: results, `/` filter, typed lines that take every key, `Tab` for the next catalogue page, and the `Esc` order, and verify a UI test types a name containing action keys without triggering them
- [ ] 5.3 Wire `d` on a result through the typed confirmation and `invokeOn`, and verify a safety test asserts no single key sends a delete and the confirmation is `TierTyped`
- [ ] 5.4 Show the two host refusals in the view before the confirmation opens, and verify a UI test asserts no request and the vendor sentence for `ghcr.io`
- [ ] 5.5 Add the keys to the README key list and a screen capture to `docs/screens/`, verifying the drawn keys match the implemented ones

## 6. Fake registry and multi-repository fixtures

- [ ] 6.1 Add the `_catalog` route with `n`/`last` paging and `Link`, and verify a fake-registry test reads two pages and refuses a foreign link
- [ ] 6.2 Add `SetDeleteAllowed`: with it off `DELETE .../manifests/...` answers `405 UNSUPPORTED`, with it on the manifest and its tags are removed, and verify both cases in a fake-registry test
- [ ] 6.3 Add fixtures with `latest` in three repositories and two tags on one digest, and verify a test asserts the fixtures expose exactly those relationships
- [ ] 6.4 End-to-end: search finds `latest` in three repositories, delete of one reports its sibling and removes only that repository's digest, and a `ghcr.io` row refuses, verifying all three in `internal/e2e`

## 7. Integration verification

- [ ] 7.1 Run `go build ./...`, `go vet ./...` and `go test ./...`, and verify every package passes
- [ ] 7.2 Run `openspec validate search-and-delete-registry-tags --strict`, and verify it reports the change valid
- [ ] 7.3 Run the desk against a local `registry:2` with deletion enabled and two repositories, and verify in `docs/TESTING.md` that search found both, the delete named the sibling and the accepted-not-collected sentence, and the second repository was untouched

## Workflow follow-up

- Archive the change after the project's review requirements are satisfied.
- Verify the archived result with `openspec validate --all --strict`.
