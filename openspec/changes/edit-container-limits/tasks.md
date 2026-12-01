# Tasks

## 1. The engine's update request

- [ ] 1.1 Add `UpdateSpec` to `internal/engine` and `UpdateContainer(ctx, id, spec)` to the `Engine` interface, with every field meaning "leave the current value" when unset and the process limit as a pointer; verify `go build ./...` and that the fake and moby implementations compile
- [ ] 1.2 Implement the moby request: one `ContainerUpdate` carrying only the named fields, the daemon's message passed through, and `KindNotFound` for a container that is gone; verify with the engine package's test server that the request body omits every unset field and that a refusal returns the daemon's text
- [ ] 1.3 Add `POST /containers/{id}/update` to the fake with the daemon's merge rules: zero means leave, a memory value above swap refused unless swap is sent, `NanoCPUs` against quota/period refused both ways, a restart policy refused on an auto-remove container, and the update event emitted; verify a table test for each rule and that a refused update leaves the fake's stored values unchanged

## 2. The plan and its parsing

- [ ] 2.1 Add the form-value parsers: memory and swap with `b`/`k`/`m`/`g` and fractions to bytes, the CPU count to `NanoCPUs` with at most three decimals, integer shares, quota, period and process limit, and an empty value to "leave"; verify unit tests for accepted and refused values, each refusal a `plan.FieldError` on the right field and entry
- [ ] 2.2 Add `plan.UpdateContainer(snap, detail, spec)`: one `OpUpdateContainer` step, `TierConfirm`, effects naming every changed value as old and new with the timing (now for running or paused, next start for stopped), the lowered-memory warning and the compose warning, and nothing sent at build time; verify plan tests for a running, a stopped and a paused container, a lowered memory limit and a compose label
- [ ] 2.3 Add the re-read guard: before the step, read the container again and refuse when any value the form showed differs, naming the value, and ignore changes to settings the form does not offer; verify plan tests for a changed memory value (refused, no step sent) and a changed label (accepted)
- [ ] 2.4 Execute `OpUpdateContainer`: one request, the job output repeating each changed value, and the success note naming when the values apply; verify the execute test with the fake, including a daemon refusal and a removed container

## 3. The form, the key and the dialog

- [ ] 3.1 Build the edit form from `ContainerDetail`: every field pre-filled with the daemon's value, memory in human units, the CPU count only when the container is not in quota mode, the process limit accepting `0` and `-1`, and the hint line stating that an empty field leaves the value alone; verify a UI test for the pre-filled values of a limited, an unlimited and a quota container
- [ ] 3.2 Check the pair rules in the form before anything is sent: memory against swap, the CPU mode, and a restart policy on an auto-remove container; verify UI tests for each refusal placing focus on the field at fault
- [ ] 3.3 Add `E` on Containers and its Details pane: refuse in read-only mode before any request, refuse while a selection is marked, and act on the container highlighted when the key was pressed; verify key tests for each branch and that nothing is requested in the refused ones
- [ ] 3.4 Render the confirmation: old and new values, the timing sentence, the warnings, `y` to confirm and the arming delay; verify the dialog test at 100 and 80 columns and capture the two screens under `docs/screens/`
- [ ] 3.5 Add `E` to the footer, the help and the key table in `README.md`, with a section that names every limitation: no limit can be removed except the process limit, quota containers have no CPU field, environment and ports need a re-create, and compose may reset the values; verify the documentation test and that the key table lists `E`

## 4. Cross-check and integration

- [ ] 4.1 Add an update section to `scripts/cli-crosscheck.sh`: on a scratch container, compare the desk's request with `docker update` field by field for memory, swap, CPU shares, cpuset, the process limit and the restart policy; verify the script reports no difference
- [ ] 4.2 Verify on a scratch container what inspect reports for swap when a memory limit is set and no swap was given, and record the answer in the design's risk entry and in the form's pre-fill; verify the recorded value matches the daemon's answer
- [ ] 4.3 Walk the whole path in the end-to-end test: open the form, change a limit, confirm, and see the same container with the new value and its log intact; verify `go test ./internal/e2e -run TestEditContainerLimits` and the screen walk
- [ ] 4.4 Write the round in `docs/DECISIONS.md`: the choices from design.md, anything the code or a real daemon contradicted, and the limitations; verify every decision in the design has an entry or a stated reason for none

## Workflow follow-up

- Run the full suite and the real-daemon read-only tests before review.
- Archive the change after the project's review requirements are satisfied.
