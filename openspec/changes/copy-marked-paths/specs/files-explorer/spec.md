# Spec Delta

## ADDED Requirements

### Requirement: Marking paths in a container's tree
On a container, `Space` SHALL toggle the highlighted path in or out of the mark set without
moving the cursor. The view SHALL draw a gutter mark and the number marked. Marking SHALL send
nothing, SHALL work in read-only mode, and on an image `Space` SHALL keep paging with no mark
set.

#### Scenario: Marking
- **WHEN** the operator presses `Space` on two paths of a container
- **THEN** both rows show a gutter mark and the view says two paths are marked

#### Scenario: Unmarking
- **WHEN** the operator presses `Space` on a marked row
- **THEN** the mark leaves that row and the count drops

#### Scenario: An image
- **WHEN** the view is on an image and the operator presses `Space`
- **THEN** the view pages down and no mark is set

#### Scenario: Read-only
- **WHEN** the desk is in read-only mode and the operator marks paths
- **THEN** the marks appear and no request is sent

### Requirement: A mark follows its path
A mark SHALL follow its path across filtering, ordering, expansion and a refresh, even when the
filter hides it, and SHALL be dropped when the path leaves the tree. Closing the view or moving
to another container SHALL clear the marks.

#### Scenario: Hidden by the filter
- **WHEN** a marked path no longer matches the filter
- **THEN** it stays marked and the count is unchanged

#### Scenario: Ordering and refresh
- **WHEN** the order changes or the change list is read again
- **THEN** the same paths remain marked

#### Scenario: A path that leaves the tree
- **WHEN** a refresh removes a marked path from the tree
- **THEN** its mark is dropped and the count drops

#### Scenario: Closing and another container
- **WHEN** the view closes, or opens on another container
- **THEN** no mark remains

## MODIFIED Requirements

### Requirement: The view offers a copy on a container
On a container the Files view SHALL offer copy out and copy in. `o` SHALL copy the marked set
when paths are marked and the highlighted path when none is, and `i` SHALL copy in to the
highlighted path. The footer and help SHALL list both and SHALL say what `o` will copy. On an
image the keys SHALL say copies are between a container and this machine. Opening a copy form
SHALL send nothing and SHALL leave the tree as it is.

#### Scenario: The keys are offered
- **WHEN** the Files view is on a container
- **THEN** the footer and the help list copy out and copy in for the highlighted path

#### Scenario: The marked set
- **WHEN** three paths are marked on a container and `o` is pressed
- **THEN** the footer says `o` copies three marked paths, and the set form opens with those three

#### Scenario: An image
- **WHEN** the view is on an image and one of the keys is pressed
- **THEN** the desk says copies are between a container and this machine, and no form opens

#### Scenario: Opening a form changes nothing
- **WHEN** a copy form is opened
- **THEN** no request has been sent, the tree is unchanged and no size appears for a path the view did not have one for
