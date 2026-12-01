# Design

## Context

See `proposal.md` for the problem. The facts that shape the approach:

- The daemon updates a container in place through `POST /containers/{id}/update`. Its merge
  lives in `container.UpdateContainer` (moby, `container/container_unix.go`) and is the source
  of every rule below: a zero or empty field means "leave the current value"; `PidsLimit` is a
  pointer, so a non-nil value is applied and `0` or `-1` removes the limit; a memory value above
  the current swap is refused unless swap is sent in the same request; `NanoCPUs` and
  `CPUQuota`/`CPUPeriod` refuse each other in both directions; a restart policy is applied only
  when its name is not empty, and is refused on an auto-remove container.
- `engine.ResourceLimits` (`internal/engine/types.go:662`) already names every updatable limit,
  and `ContainerDetail` carries `HostConfig` as the daemon reported it.
- `Clone` (`internal/plan/recreate.go:484`) refuses a privileged container, a custom runtime, a
  fixed address and other settings, because a *re-create* cannot reproduce them.
- The form machinery (`internal/ui/form.go`) already has text, list and choice fields, per-field
  errors (`plan.FieldError`), a summary under the fields, and an arming delay before Enter
  counts.
- `humanBytes` (`internal/ui/format.go`) prints a byte count as `512 MiB`; there is no parser in
  the other direction yet. `ParsePort`, `ParseEnv`, `ParseMount` and `ParseRestart`
  (`internal/plan/create.go`) are the shape a new parser follows.
- The plan/job separation is absolute: the plan is built from a snapshot, the dialog renders the
  plan, and the job executes the same plan. A guard that refuses may read the daemon again
  (`ContainerRecreate` re-checks its tag this way); a guard that changes the plan may not.

## Goals / Non-Goals

**Goals:**

- One new key, one form, one plan, one request.
- The form never offers a value the daemon would refuse, and the dialog never claims more than
  the daemon did.
- Every limitation named in the form or the dialog, not discovered in a daemon error.

**Non-Goals:**

- Environment, command, entrypoint, ports, mounts, networks: not updatable in place.
- Clearing a limit the daemon cannot clear, and editing quota on a container whose CPU is set by
  a count.
- Block-I/O weight, real-time CPU limits, `cpuset-mems`, and the Windows-only resources: outside
  the model, so not offered.
- Updating several containers at once.
- An entry point on the Changes tab or the action menu in this change.

## Decisions

### D1: The edit reads `HostConfig`, not the re-create model

A re-create has to reproduce a container, so `Clone` refuses everything it cannot reproduce. An
update reproduces nothing; it changes a number the daemon already holds. A privileged container
with a fixed address is therefore perfectly editable, and refusing it would be a false
limitation. The edit path gets its own small reader from `ContainerDetail.HostConfig` and
`ContainerDetail.AutoRemove`, and its own specification type.

*Alternative:* reuse `Clone` and its refusal list. Rejected: it refuses containers the daemon
updates without complaint, and it reads the image's inspect, which an update does not need.

### D2: One step, absolute values, one request

`plan.UpdateContainer` produces a plan with exactly one `OpUpdateContainer` step whose payload is
the full set of values the request carries. The dialog shows before and after; the job sends the
same values. The daemon applies them atomically: on a cgroup error it restores the stored config
(`daemon.update` keeps a backup), so a refused update leaves every value as it was.

Absolute values, not deltas, because the daemon's update takes absolute values and a delta would
need a read at execution time to compute.

### D3: Empty means "leave", and the process limit is the exception

The form maps an empty field to "not in the request", which is the daemon's own "leave". It
does not offer a clear action for memory, swap, reservation, shares, cpuset, quota or the CPU
count, because the daemon cannot clear those through an update: zero already means "leave".
The process limit is sent as a pointer, so `0` and `-1` are offered and mean "remove the limit".

This is stated in the form's hint line, so an operator who clears a field to remove a limit is
told that it leaves the value alone rather than silently getting nothing.

### D4: Memory and swap are edited as a pair

Docker refuses a memory value above the current swap unless swap is in the same request, and a
container with no limit reports both as zero, so "memory 1g" alone would fail. The form keeps
both fields visible, pre-filled, and checks the pair: swap empty means leave, `-1` means
unlimited, otherwise swap must be at least memory. A pair the daemon would refuse is refused in
the form, before anything is read or sent.

*Alternative:* derive swap as twice the memory when it was unset. Rejected: it writes a value
the operator did not type, and it changes the swap policy silently. This desk names its
effects.

### D5: The CPU mode is the container's, not a choice

When the container reports a quota or period, the CPU count field is not editable and the form
says the CPU is set by the quota. When it reports a count, no quota or period is sent. The
daemon refuses both mixtures and a quota cannot be cleared through an update, so offering the
other mode would produce a guaranteed failure.

*Consequence:* a quota container's CPU cannot be changed in this cut. The form says so, and the
README lists it. A later change can add quota and period as fields of their own.

### D6: Units are the daemon's, and the form parses them

Memory and swap accept a byte count with an optional `b`, `k`, `m` or `g` suffix, fractional
(`1.5g`), as `docker run --memory` does. The CPU count accepts a decimal with up to three
decimals, converted to `NanoCPUs`. Shares, quota and period are integers; the process limit is
an integer with `-1` allowed. Values are printed with `humanBytes` and the CPU count with its
decimal, so a round trip shows the same text.

A parse error is the existing per-field error, with focus on the field, as the create form does.

### D7: The plan re-reads the container and refuses a changed value

Because values are absolute, an edit built from stale values would overwrite another person's
change. Before the step, the plan compares every value the form displayed with the daemon's
current value and refuses when any differs, naming the value. This mirrors the re-create's tag
re-check: a guard may read; it may not rewrite the plan. The operator reopens the form and sees
the new values.

The comparison covers only the values the form showed, so a change to a setting the form does
not offer (a label, a port) does not block the edit.

### D8: `y`, with old and new, and when it applies

The confirmation is `TierConfirm`. It names the daemon, the container and its short ID, each
changed value as `old -> new`, and the effect in time: applied now for a running or paused
container, stored for the next start for a stopped one. It warns when memory is lowered (a
limit below current use can kill the container) and when the container carries a compose project
label (compose may reset the values when it re-creates the container).

The job's output repeats the changed values and the success note says when they apply. Limits
are not secrets, so nothing is hidden here.

### D9: The engine method and the fake carry the daemon's rules

`Engine` gains `UpdateContainer(ctx, id, UpdateSpec) error`. The moby implementation sends one
`ContainerUpdate` with only the fields the spec names, and passes the daemon's message through
unchanged. The fake gains `POST /containers/{id}/update` with the same merge rules, including
the memory/swap refusal, the CPU mode conflict and the auto-remove refusal, records the values,
and emits the update event. The plan tests then prove the desk's rules against a daemon that
behaves like the real one, and `scripts/cli-crosscheck.sh` gains a section that compares the
desk's request with `docker update` on a scratch container, as the re-create round did.

### D10: `E` on Containers only

The key is handled by the list and Details key paths like `n` and `e`, refuses in read-only mode
before any request, and refuses while the kind has a selection. It is not added to the action
menu in this change: the menu is per kind and the edit needs one highlighted container, as
`A` does on Changes. The help, the key table and the footer gain it.

## Risks / Trade-offs

- **A daemon revision may merge fields differently from the source read here.** → The fake
  encodes exactly the rules above, the cross-check compares with the installed CLI, and a
  difference found there is a decision entry, as G27 was in the re-create round.
- **What inspect reports for swap on a container with a memory limit and no explicit swap is
  unverified on this machine** (every container here has both unset). → Verify on a scratch
  container while implementing. The answer only affects the pre-filled text: if the daemon
  reports zero, the swap field is empty and the pair rule already asks for a value when memory is
  raised.
  **Verified (Docker 29.10.0, a scratch container created with `--memory 64m`, never started,
  removed):** inspect reports `MemorySwap` 134217728 — twice the memory — not zero. The form
  pre-fills swap with that value (`128m`), the fake stores the same default at create, and
  `TestSwapPrefillForMemoryAlone` pins it. The same check found that the daemon refuses memory
  above a stored swap of `-1` unless swap is in the request (it compares the numbers), so the
  plan sends the `-1` with the memory; see docs/DECISIONS.md, round thirty-four.
- **Lowering memory can kill the container.** → A warning, not a refusal: the operator asked for
  it, the daemon's check cannot know current use, and the desk does not invent a limit.
- **Compose will reset the values on its next re-create.** → A warning when compose labels are
  present; the desk does not read the compose file.
- **An update to a paused container** relies on the daemon applying resources to a paused task.
  → The moby implementation calls the task's `UpdateResources` for a paused container; the fake
  and the cross-check cover the running and stopped cases, and the README says what the source
  does.

## Migration Plan

No stored data, no configuration and no request shape changes. The new key and endpoint are
additive; removing them restores the previous behaviour with no cleanup.

## Open Questions

None that change the spec, the approach or the tasks. The swap pre-fill check is a task with a
known fallback.
