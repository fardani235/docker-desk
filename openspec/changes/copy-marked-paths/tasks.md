# Tasks

## 1. Marks in the Files view

- [x] 1.1 Add an ordered mark set (toggle, has, list, drop, clear) in `internal/ui/files.go`, with unit tests covering mark order, toggling off, and clearing; `go test ./internal/ui/ -run Mark` passes.
- [x] 1.2 Bind `Space` on a container to toggle the highlighted path without moving, keep paging on an image, and draw the gutter mark and the count; verify with a marking test and an image paging test.
- [x] 1.3 Keep marks across filter, order and a change-list refresh, sweep a mark whose path left the index, and clear the set on close and on another container; verify with one test per case.
- [x] 1.4 Add `Space mark` and the marked count to the Files hints and help, and keep marking allowed in read-only mode; verify with the hints test and a read-only marking test.
- [x] 1.5 Update the Files keys in `README.md` and the in-app help to say `Space` marks and paging is on `PgUp`/`PgDn`/`Ctrl+F`/`Ctrl+B`; check the rendered help lists both.

## 2. The set form

- [x] 2.1 Extend `copyForm` with the ordered paths, the left-out paths and the folder mode; `o` with marks opens the set form from the mark set and `o` without marks opens today's form; verify with a new set-form test and the existing single-form test.
- [x] 2.2 Draw the set form: container, daemon, folder field, resolved absolute folder, the source-to-destination mapping, the count, and the symlink and live-directory notes; verify with screen tests at 100x30 and 80x24.
- [x] 2.3 Reuse `checkCopyOutDest` for the folder and add the conflict check (same base name, nesting, a non-absolute or root path) that refuses before any request; verify with table-driven conflict tests and an existing-folder test.
- [x] 2.4 Exclude a marked row that is deleted or beneath a deleted path, list it with the reason, and refuse when every mark is left out; verify with tests for one deleted mark and for all deleted.
- [x] 2.5 Window and scroll the mapping when it does not fit, keeping the folder field, the error and the hints visible; verify with a many-mark screen test at 80x24 and a `PgUp`/`PgDn` key test.
- [x] 2.6 Keep Enter as the only start and `Esc` as cancel, sending nothing on `Esc`; verify with a test that no job and no request exist after `Esc`.

## 3. The set copy job

- [x] 3.1 Split the copy-out job into the exact-path branch and the set branch: create the folder, walk the mark order, request each source, check the stat name, extract at `folder/base`, and keep running totals; verify with a fake-engine test that asserts one `GET` per path in order and the local tree.
- [x] 3.2 Report each source's result and the kept and failed counts in the output, and name the count in the title and target; verify with a job-output test and a no-contents assertion.
- [x] 3.3 On a failed source, keep the finished sources and remove only the failed source's tree; when none was kept, remove the folder and fail the job; verify with fake-engine tests for one failure and for all failures.
- [x] 3.4 On cancel, stop the source in flight, remove its tree, keep finished sources, and return the context error so the job is Cancelled; verify with a cancellation test that asserts what remains and the job state.
- [x] 3.5 Keep the single-path job's exact destination, fraction and all-or-nothing cancel unchanged; verify the existing copy-out tests pass with their assertions unchanged.
- [x] 3.6 Allow the set job in read-only mode, sending only archive `GET`s and saying nothing changed on the daemon; verify with a read-only fake-engine test and the read-method coverage test.

## 4. Integration, screens and documents

- [x] 4.1 Add an end-to-end session that marks three paths, copies them, and checks the local tree and the requests; a second session with one missing marked path asserts the others are kept; `make e2e` passes and writes the new screens.
- [x] 4.2 Add the set-form and set-job screens under `docs/screens/` (`100-copy-set-form.txt`, `101-copy-set-job.txt`) and reference them from the README copy section.
- [x] 4.3 Update the README copy section and the limits list, where "one path" becomes the marked set, and the ownership note; verify the documented keys and sentences match the screens.
- [x] 4.4 Add round thirty-two to `docs/DECISIONS.md` with the mark key, the folder rule, the one-request-per-source job, the per-source failure and the cancel exception, each with its alternative and cost.
- [x] 4.5 Run `go vet ./...`, `go test ./...` and `openspec validate copy-marked-paths --strict`; all pass, and the screen diff holds the two new files plus only the expected `Space mark` footer additions in the existing Files and copy-in screens.

## Workflow follow-up

- Archive the change after the project's review requirements are satisfied.
- Verify the archived spec has the new requirements and no placeholder text.
