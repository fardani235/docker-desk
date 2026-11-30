# Spec Delta

## MODIFIED Requirements

### Requirement: Copying out writes one named local path
Copying out of a container SHALL NOT change the daemon, SHALL never replace a path that already
exists, and SHALL be allowed in read-only mode. A copy of one path SHALL write only the path
named in its form; a copy of a marked set SHALL write only inside the new folder named in its
form. What the copy in flight wrote SHALL be removed if it is cancelled or fails, and the
sources of a set that finished SHALL be kept.

#### Scenario: Read-only copy out
- **WHEN** the desk is in read-only mode and the operator copies a path out
- **THEN** the copy runs, sends only the archive `GET`, and nothing on the daemon changes

#### Scenario: The path exists
- **WHEN** the named local path already exists
- **THEN** nothing is read or written, and the form says the path exists

#### Scenario: Cancelled
- **WHEN** a copy-out of one path is cancelled after it has written part of its destination
- **THEN** those paths are removed and the job says so

#### Scenario: A cancelled set
- **WHEN** a set copy is cancelled while a source is in flight
- **THEN** that source's paths are removed, the finished sources remain, and the job says which
