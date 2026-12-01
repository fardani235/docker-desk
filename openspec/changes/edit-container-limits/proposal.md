# Proposal

## Why

The desk can start, stop and re-create a container, but it cannot change a resource limit. An
operator who needs more memory for a container has two choices: leave the desk and run
`docker update`, or re-create the container on the build its tag names, which stops it, gives it
a new ID and an empty log. Docker can change memory, swap, CPU shares, quota, cpuset, the process
limit and the restart policy in place, on a running container, with no restart. The desk does not
offer that, so the safest change is the one an operator makes outside the desk.

## What Changes

- `E` on Containers opens an edit form for the highlighted container, pre-filled with the values
  the daemon reports.
- The form edits memory, memory plus swap, the memory reservation, the CPU count, CPU shares,
  CPU quota and period (shown in whichever mode the container uses), the cpuset, the process
  limit and the restart policy, and nothing else.
- Enter builds one plan and one job: a single `update` request. The container keeps its ID, its
  logs and its state. A running or paused container gets the new limits immediately; a stopped
  one gets them at its next start.
- The confirmation names every changed value as before and after, and is completed with `y`.
- The plan re-reads the container and refuses when a value the form showed has changed since.
- Values that the daemon cannot clear are not offered as clearable: an empty field means "leave
  this as it is", except the process limit, where `0` or `-1` removes the limit.
- The memory and swap pair, and the CPU count against quota and period, are checked in the form
  with the daemon's own rules, so a request the daemon would refuse is refused before it is sent.
- Read-only mode refuses `E` before any request, and a marked selection refuses it because an
  edit acts on one container.
- Environment variables, the command, ports and mounts are not edited here. They cannot be
  changed in place; changing them stays the re-create path, which this change does not touch.

## Capabilities

### New Capabilities

- `container-configuration`: editing a container's resource limits and restart policy in place,
  including what the form offers, what the daemon's merge rules allow, what the dialog states,
  and what the confirmation and the job name.

### Modified Capabilities

None. `container-operations` lists lifecycle actions and does not gain one; `mutation-safety`
already covers a reversible state change confirmed with `y`, a confirmation bound to the object
it showed, and read-only refusal.

## Impact

`internal/plan` (a new plan builder and the update specification), `internal/engine` (an
`UpdateContainer` method, its moby implementation and the fake's endpoint with the daemon's merge
rules), `internal/ui` (the form, the key, the confirmation, the help and the key table), the
engine and plan tests, `internal/e2e` screen walks, `scripts/cli-crosscheck.sh`, `README.md` and
the captures under `docs/screens/`.

No change to the recreate plan, the create form or the daemon session.
