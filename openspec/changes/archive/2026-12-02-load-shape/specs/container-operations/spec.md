# Spec Delta

## MODIFIED Requirements

### Requirement: Live resource figures

For running containers the desk SHALL show CPU percentage, memory usage and limit, network
receive/transmit rate and block-I/O read/write rate, updated about once per second, and a short
history of each. CPU history SHALL use a fixed 0 to 100% axis (100% = one core) and memory
history 0 to 100% of the container's limit. Network and disk history SHALL be scaled to the
window and print its peak. A running container's list row SHALL show a shape of its recent CPU
use beside the percentage.

#### Scenario: Watching a container

- **WHEN** the stats view is shown for a running container
- **THEN** the figures change as the container's usage changes and a history graph advances about once per second

#### Scenario: Container not running

- **WHEN** the stats view is shown for a container that is not running
- **THEN** it says the container is not running instead of showing stale or zero figures

#### Scenario: Container stops while watched

- **WHEN** a watched container stops
- **THEN** its figures stop updating, the view says it is no longer running, and the desk shows no error

#### Scenario: Rows compare

- **WHEN** the list shows two running containers at different CPU levels
- **THEN** their shapes use the same 0 to 100% axis, so the busier row draws higher

#### Scenario: Above one core

- **WHEN** a container uses more than 100% of one core
- **THEN** its shape stays at full height and the percentage keeps the true value

#### Scenario: Memory against the limit

- **WHEN** the stats view shows a running container that has a memory limit
- **THEN** the memory shape uses 0 to 100% of that limit and the view prints the peak percentage

#### Scenario: Network and disk scale

- **WHEN** the stats view shows network and disk rates
- **THEN** each shape prints the peak rate of the window it covers

#### Scenario: No history yet

- **WHEN** a running container has no samples
- **THEN** its row shows no shape and keeps the text that says why the figures are missing
