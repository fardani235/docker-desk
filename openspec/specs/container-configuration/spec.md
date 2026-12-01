# container-configuration Specification

## Purpose

Lets an operator change a container's resource limits and restart policy on the daemon in
place, so a limit can be raised or lowered without restarting the container, giving it a new
identity or emptying its logs.

## Requirements

### Requirement: An edit acts on one container from the Containers list
The desk SHALL offer the edit on the Containers list and its Details pane, acting on the
highlighted container only and bound to its daemon identifier. Read-only mode SHALL refuse it at
the key, before any request. A marked selection SHALL be refused with a sentence that an edit
acts on one container.

#### Scenario: The key on a highlighted container
- **WHEN** the operator presses the edit key with a container highlighted
- **THEN** the form opens for that container and nothing is sent to the daemon

#### Scenario: Read-only
- **WHEN** the desk runs with `--read-only` and the operator presses the edit key
- **THEN** no form opens, no request is sent, and the status line says read-only mode

#### Scenario: A selection is marked
- **WHEN** one or more containers are marked and the operator presses the edit key
- **THEN** no form opens and the status line says an edit acts on one container

### Requirement: The form shows the daemon's own values
Every field SHALL be pre-filled with the value the daemon reports for the container, and an unset
value SHALL be shown as an empty field rather than as zero. Memory values SHALL be shown in
human units and parsed back to bytes.

#### Scenario: A container with limits
- **WHEN** the form opens for a container with a memory limit of 512 MiB and 1.5 CPUs
- **THEN** the memory field shows `512m` and the CPU field shows `1.5`

#### Scenario: A container without a limit
- **WHEN** the container has no memory limit
- **THEN** the memory field is empty and the form does not say the limit is zero bytes

#### Scenario: Human units are accepted
- **WHEN** the operator types `1g` in the memory field
- **THEN** the form accepts it as the daemon's own unit for one gibibyte

### Requirement: The form offers only the settings the daemon updates in place
The form SHALL edit memory, memory plus swap, the memory reservation, the CPU count or the CPU
quota and period, CPU shares, the cpuset, the process limit and the restart policy with its retry
limit. A setting the form does not offer SHALL NOT be sent, and the container's other settings
SHALL be unchanged.

#### Scenario: Every offered setting
- **WHEN** the operator edits the memory, CPU shares and restart policy and confirms
- **THEN** exactly those values are sent and every other setting of the container stays as it was

#### Scenario: Settings outside the form
- **WHEN** the container publishes ports and mounts a volume
- **THEN** the form offers neither and the edit sends no change to them

### Requirement: An empty field leaves a value unchanged
An empty field SHALL mean that the setting is not changed, and the desk SHALL NOT offer a way to
remove a limit the daemon cannot clear. The process limit SHALL be the exception: the operator
SHALL be able to remove it with `0` or `-1`.

#### Scenario: A cleared memory field
- **WHEN** the operator clears the memory field and changes another field
- **THEN** the memory limit is left as it was and the other change is sent

#### Scenario: Removing the process limit
- **WHEN** the operator sets the process limit to `-1`
- **THEN** the update removes the container's process limit

### Requirement: The memory and swap pair follows the daemon's rule
The form SHALL refuse a memory value larger than the swap value unless the swap value is sent in
the same edit, or the swap is unlimited. The refusal SHALL name the rule and no request SHALL be
sent.

#### Scenario: Memory raised above swap
- **WHEN** the container has a 1 GiB swap total and the operator raises memory to 2 GiB without changing swap
- **THEN** the form refuses, says swap must be at least memory or unlimited, and sends nothing

#### Scenario: Both values raised
- **WHEN** the operator raises memory to 2 GiB and swap to 4 GiB
- **THEN** the edit is accepted and both values are sent

#### Scenario: Unlimited swap
- **WHEN** the swap field holds `-1` and the operator raises memory to 8 GiB
- **THEN** the edit is accepted

### Requirement: The CPU count and the CPU quota do not mix
When the container has a CPU quota or period set, the form SHALL NOT offer a CPU count and
SHALL say the container's CPU is set by its quota. A container with a CPU count SHALL NOT
receive a quota or period in the same form.

#### Scenario: A quota container
- **WHEN** the form opens for a container with a CPU quota and period
- **THEN** the CPU count is not editable and the form says why

#### Scenario: A count container
- **WHEN** the container has a CPU count and the operator changes it
- **THEN** the request carries only the new count and no quota or period

### Requirement: The confirmation names the change and when it applies
The confirmation SHALL name the daemon, the container and its short ID, every changed value as
its old and new value, and whether the change applies now or at the container's next start. It
SHALL be completed with `y`, and it SHALL warn that a lower memory limit can kill a container
using more than the new limit.

#### Scenario: A running container
- **WHEN** the operator confirms a memory change for a running container
- **THEN** the dialog says the new limit applies now, and the job sends one update request

#### Scenario: A stopped container
- **WHEN** the operator confirms a change for a stopped container
- **THEN** the dialog says the value is stored and applies at the next start

#### Scenario: A lowered limit
- **WHEN** the operator lowers a memory limit
- **THEN** the confirmation warns that the container may be killed if it uses more than the new limit

#### Scenario: A compose container
- **WHEN** the container carries a compose project label
- **THEN** the confirmation warns that the compose tools may reset the values the next time they re-create the container

#### Scenario: Enter is not consent
- **WHEN** the confirmation is shown and the operator presses any key other than `y`
- **THEN** nothing is sent

### Requirement: A value changed since the form opened refuses the edit
Before sending, the plan SHALL read the container again and compare every value the form showed
with the daemon's current value. When any differs, no request SHALL be sent and the job SHALL say
which value changed.

#### Scenario: Another edit won
- **WHEN** the container's memory limit was changed elsewhere after the form opened
- **THEN** the plan refuses, nothing is updated, and the job names the memory value that changed

#### Scenario: The container is gone
- **WHEN** the container was removed while the form was open
- **THEN** nothing is sent and the form is not submitted

### Requirement: The update changes nothing else about the container
One update request SHALL be sent, as one job. The container SHALL keep its identifier, its
name, its state and its logs. A running container SHALL stay running and SHALL receive the new
values immediately; a paused container SHALL stay paused; a stopped container SHALL stay stopped.

#### Scenario: A running container
- **WHEN** a confirmed update succeeds for a running container
- **THEN** the same container, with the same ID, runs with the new values and its log is unchanged

#### Scenario: A stopped container
- **WHEN** a confirmed update succeeds for a stopped container
- **THEN** the container stays stopped and the stored values are applied when it is started

### Requirement: A refused update leaves every value as it was
When the daemon refuses the update, the job SHALL show the daemon's own message and the
container's values SHALL be unchanged.

#### Scenario: The daemon refuses
- **WHEN** the daemon answers that the update cannot be applied
- **THEN** the job records the daemon's message and the container's limits stay as they were

#### Scenario: The container was removed before the request
- **WHEN** the update is sent for a container that no longer exists
- **THEN** the job says the container is gone and nothing else is attempted

### Requirement: The restart policy is refused where the daemon would refuse it
When the container is set to be removed automatically when it exits, the form SHALL refuse a
restart policy change, name the reason, and send nothing.

#### Scenario: An auto-remove container
- **WHEN** the container is set to auto-remove and the operator changes the restart policy
- **THEN** the form refuses and says the daemon does not allow a restart policy with auto-remove
