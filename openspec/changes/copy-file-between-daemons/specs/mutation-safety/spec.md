# Spec Delta

## ADDED Requirements

### Requirement: Copying a file to another daemon is a typed, two-ended action

A cross-daemon file copy SHALL require the operator to type the destination's base name and
press Enter, after a confirmation naming both daemons, both containers, both paths and that
same-named files at the destination are replaced. No other input SHALL send anything. Read-only
mode SHALL refuse it before any request to either daemon, and the only write SHALL be the
archive PUT on the target.

#### Scenario: Typed confirmation
- **WHEN** the confirmation is armed and the operator types the destination's base name and presses Enter
- **THEN** the copy starts, and nothing until then sent an archive request

#### Scenario: `y` is not consent
- **WHEN** the operator presses `y` or Enter without the word
- **THEN** nothing is sent and the dialog stays open

#### Scenario: Read-only
- **WHEN** the desk is in read-only mode
- **THEN** no destination chooser opens, nothing is sent to either daemon, and the status line says read-only mode

#### Scenario: The destination exists
- **WHEN** the destination path already holds files
- **THEN** the confirmation said those with the same names are replaced and the others are left alone

#### Scenario: The source is not a target
- **WHEN** a copy is confirmed
- **THEN** the only write is the archive PUT on the chosen target, and the source sends only the archive GET and a stat
