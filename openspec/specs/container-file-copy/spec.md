# container-file-copy Specification

## Purpose

Defines copying a file or directory between this machine and a container from the Files view:
the two forms, the exact-name destination rule, recursive contents, modes and links, the
streamed archive in both directions, what is refused on this machine, what is skipped, what is
cleaned up, and how it behaves in read-only mode.

## Requirements

### Requirement: Copying starts from the Files view on a container
The Files view SHALL offer copy out (`o`) and copy in (`i`). With no marked paths `o` SHALL copy
the highlighted path, and with marked paths it SHALL copy the set. `i` SHALL copy in to the
highlighted path. Each form SHALL start with its paths filled in. On an image the keys SHALL say
copies are between a container and this machine. Opening a form SHALL send nothing.

#### Scenario: Copying a path out
- **WHEN** the cursor is on `/etc/nginx/nginx.conf` in a container's Files view and the operator presses `o`
- **THEN** the copy-out form opens with that container path filled in and no request has been sent

#### Scenario: Copying a marked set out
- **WHEN** three paths are marked in a container's Files view and the operator presses `o`
- **THEN** the set form opens with those three paths and their count, and no request has been sent

#### Scenario: Copying in to a path
- **WHEN** the operator presses `i` with the cursor on `/etc/nginx`
- **THEN** the copy-in form opens with that container path as the destination

#### Scenario: An image
- **WHEN** the Files view is on an image and the operator presses `i` or `o`
- **THEN** the status line says copies are between a container and this machine, and no form opens

### Requirement: The destination is the path named
Copying out one path, and copying in, SHALL each use the exact path the operator gives: the file
or directory is created there, or files with the same names there are replaced. The source SHALL
NOT be nested inside an existing destination directory. The destination's parent directory SHALL
already exist, and this rule SHALL be stated in both forms.

#### Scenario: A file to a file
- **WHEN** the operator copies a local `a.conf` to `/etc/app/a.conf`
- **THEN** the container has a file at `/etc/app/a.conf`, not `/etc/app/a.conf/a.conf`

#### Scenario: A directory into a directory
- **WHEN** the operator copies a local directory whose contents include `conf.d` to `/etc/app`
- **THEN** `/etc/app/conf.d` is created or replaced, and files at `/etc/app` that the source does not name are left alone

#### Scenario: A missing parent
- **WHEN** the destination's parent directory does not exist
- **THEN** nothing is copied, and the desk shows the daemon's refusal rather than creating it

### Requirement: Copying out reads the container's archive as one job
Copying out SHALL stream the daemon's archive for the highlighted path, or for each marked path,
as one cancellable job, and SHALL NOT change the daemon. With marks, one archive request SHALL
be sent per path, in mark order, and each path SHALL be written at its place in the new folder.
A directory SHALL be copied with everything under it. File modes SHALL be preserved, symlinks
SHALL be recreated and never followed, and the job SHALL report the entries and bytes it wrote
for the whole job.

#### Scenario: A file
- **WHEN** the operator copies `/var/lib/app/state.db` out to `/tmp/state.db`
- **THEN** a job streams the archive and writes `/tmp/state.db` with the container's mode

#### Scenario: A directory
- **WHEN** the operator copies `/etc/nginx` out to `/tmp/nginx-copy`
- **THEN** `/tmp/nginx-copy` is a new directory holding the same tree, and nothing outside it is written

#### Scenario: A symlink
- **WHEN** the highlighted path is a symlink
- **THEN** a symlink is created at the local destination, pointing where the container's pointed, and the target is not copied

#### Scenario: A marked set
- **WHEN** three paths are marked and copied into a new folder
- **THEN** three archive requests are sent in mark order, and the job reports the entries and bytes of all three

#### Scenario: Nothing is on this machine to overwrite
- **WHEN** the copy finishes
- **THEN** no path other than the one named, or the paths inside the new folder, has been created, changed or removed

### Requirement: Copying out refuses what exists
The copy-out form SHALL refuse a local destination that already exists, of any type, and SHALL
refuse a destination whose parent directory does not exist. With marked paths the destination is
the new folder, and the same rules apply to it. Nothing SHALL be read from the daemon when
either refusal applies.

#### Scenario: The destination exists
- **WHEN** the operator names `/tmp/nginx` and a file or directory is already there
- **THEN** nothing is read or written, and the form says the path already exists

#### Scenario: The folder exists
- **WHEN** the operator names `~/dump` for a marked set and a file or directory is already there
- **THEN** nothing is read or written, and the form says the folder already exists

#### Scenario: The parent is missing
- **WHEN** the operator names `/tmp/not-here/nginx` and `/tmp/not-here` does not exist
- **THEN** nothing is read or written, and the form says the parent must exist

#### Scenario: A relative path
- **WHEN** the operator enters `nginx.conf`
- **THEN** the form shows the absolute path it will write, and `~` is expanded

### Requirement: A failed or cancelled copy-out leaves nothing behind
When a copy-out of one path fails or is cancelled, every path it created SHALL be removed, and
the job SHALL say what was removed. A directory the copy created SHALL not remain.

#### Scenario: Cancelled while streaming
- **WHEN** the operator cancels a copy-out part-way through
- **THEN** the partial file or directory is removed, and the job is shown as cancelled

#### Scenario: The daemon refuses the path
- **WHEN** the path no longer exists in the container
- **THEN** nothing remains on this machine and the job fails with the daemon's message

#### Scenario: A local write fails
- **WHEN** the disk is full or a path cannot be written
- **THEN** what was written is removed, and the job reports the local error

### Requirement: Copying in streams a local path into the container
Copying in SHALL send a local file or directory to the destination as one job, with a directory
copied with everything under it. Modes SHALL be preserved, symlinks SHALL be recreated and never
followed, and the source SHALL be streamed rather than held whole in memory. The job SHALL report
the entries and bytes it sent.

#### Scenario: A file
- **WHEN** the operator copies `/etc/hosts` to `/tmp/hosts`
- **THEN** the container has a file at `/tmp/hosts` with the local mode

#### Scenario: A directory
- **WHEN** the operator copies a local `assets` directory to `/srv/assets`
- **THEN** every file and directory beneath it appears beneath `/srv/assets`

#### Scenario: A path that is already there
- **WHEN** the destination already holds files the source names
- **THEN** those files are replaced, and other files at the destination are left alone

#### Scenario: A source that does not exist
- **WHEN** the local path does not exist
- **THEN** no form confirmation is offered, and the form says the source does not exist

### Requirement: Copying in can replace files, so it is confirmed
The copy-in confirmation SHALL show the container and daemon, the absolute local source, its
entry count and total bytes, the container destination, and that files already at the
destination are replaced. The copy SHALL be completed only by `y` on that confirmation; `Enter`,
`n` or Escape SHALL send nothing. Read-only mode SHALL refuse the copy before a form opens.

#### Scenario: The confirmation
- **WHEN** the operator submits a copy-in form for a directory of 12 files and 4.2 MB
- **THEN** the confirmation names the container, the source, the destination, the 12 files and 4.2 MB, and that files there are replaced

#### Scenario: Enter is not consent
- **WHEN** the confirmation is shown and the operator presses Enter or `n`
- **THEN** nothing is sent and no job is recorded

#### Scenario: Read-only
- **WHEN** the desk is in read-only mode and the operator presses `i`
- **THEN** no form opens, nothing is sent, and the status line says read-only mode

### Requirement: Archive entries cannot escape
In both directions no entry SHALL be able to read or write outside the destination: an absolute
name, a `..` component or a symlink followed during extraction SHALL be refused. Symlinks SHALL
be created as links, never followed. An entry that is not a regular file, a directory or a
symlink SHALL be skipped and named in the job's output.

#### Scenario: A traversal-shaped name
- **WHEN** a container's archive holds an entry named `../../etc/passwd`
- **THEN** it is not written outside the destination, the copy fails or is refused, and nothing outside was touched

#### Scenario: An absolute name
- **WHEN** an entry is named `/etc/passwd`
- **THEN** it is treated according to the entry rules and never written at that absolute path

#### Scenario: A device or FIFO
- **WHEN** the source tree holds a character device or a FIFO
- **THEN** it is not opened or recreated, and the job lists it as skipped

#### Scenario: A symlink to a file outside the tree
- **WHEN** the source holds a symlink pointing at `/etc/passwd`
- **THEN** the link is copied as a link and its target's contents are not read

### Requirement: The view follows a copy-in
After a successful copy-in the desk SHALL read the container's change list again, so the copied
paths appear as added or changed. It SHALL NOT rebuild the image's tree.

#### Scenario: A new file appears
- **WHEN** a copy-in creates `/srv/assets/app.js` in a container whose image never had it
- **THEN** the row appears marked added after the copy, without another archive read

#### Scenario: A replaced file
- **WHEN** a copy-in replaces a file the image has
- **THEN** the row is marked changed and its size is still the image's

### Requirement: Copy jobs name what they did and never their contents
A copy job's title, target and output SHALL name the container, the source and the destination,
the entries and bytes handled, and the paths it skipped. For a marked set the title and target
SHALL name the count, and the output SHALL list each source with its result and a total. They
SHALL NOT contain any file's contents.

#### Scenario: Reading the job
- **WHEN** the operator opens a finished copy job
- **THEN** it lists the source, destination, what was written or skipped, and no file data

#### Scenario: A set job
- **WHEN** the operator opens a finished set job
- **THEN** it lists each source, its destination and its result, then the totals, and no file data

#### Scenario: Read-only copy out
- **WHEN** the desk is read-only and a copy-out runs
- **THEN** it works, sends only the archive `GET`, and its job says nothing was changed on the daemon

### Requirement: A marked set lands in one new folder
When paths are marked, the destination SHALL be one new folder that does not exist, and each
marked path SHALL be written at `folder/base(path)` as a file, directory or symlink of that
name. The copy SHALL create the folder, and the folder's parent SHALL already exist. The form
SHALL list every resulting path and SHALL name the container, the daemon and the count.

#### Scenario: Three sources into one folder
- **WHEN** the operator marks `/var/log/nginx`, `/var/log/app.log` and `/etc/nginx/nginx.conf` and names `~/dump`
- **THEN** the copy writes `~/dump/nginx/` with its tree, `~/dump/app.log` and `~/dump/nginx.conf`

#### Scenario: The mapping is shown first
- **WHEN** the set form opens
- **THEN** it lists each source beside the absolute path it will write, before Enter is pressed

#### Scenario: A directory keeps its tree
- **WHEN** a marked path is a directory and the copy finishes
- **THEN** everything beneath it is beneath `folder/base(path)`, and nothing outside the folder is written

### Requirement: A marked set's names must be unambiguous
Before sending anything, the set form SHALL refuse a set in which two marked paths have the same
base name, or in which one marked path is the same as or inside another marked path. It SHALL
name the two paths that conflict.

#### Scenario: The same base name
- **WHEN** `/etc/nginx` and `/var/log/nginx` are marked
- **THEN** nothing is sent, and the form names both paths as the conflict

#### Scenario: One path inside another
- **WHEN** `/var/log` and `/var/log/nginx` are marked
- **THEN** nothing is sent, and the form names both paths as the conflict

#### Scenario: Siblings are accepted
- **WHEN** `/var/log/nginx` and `/var/log/app` are marked
- **THEN** the form accepts the set

### Requirement: A failed or cancelled source is removed, and finished sources are kept
When a copy out reads a marked set, a source that fails or is cancelled SHALL have every path it
wrote removed, and the sources that finished SHALL be kept. The job SHALL say which sources were
kept and which were removed. Cancelling SHALL stop the request in flight and SHALL not start
another source. The new folder SHALL be removed only when no source was kept.

#### Scenario: One source fails
- **WHEN** the third of four sources fails and the first two finished
- **THEN** the third source's partial tree is removed, the first two remain, and the job lists all three results

#### Scenario: Every source fails
- **WHEN** no source finished
- **THEN** the new folder is removed and the job fails

#### Scenario: Cancelled after two sources
- **WHEN** the operator cancels while the third source is being read
- **THEN** the third source's partial tree is removed, the first two remain, and the job is cancelled with that said

#### Scenario: Cancelled during the first source
- **WHEN** the operator cancels while the first source is being read
- **THEN** its partial tree and the new folder are removed

### Requirement: A marked path that is deleted or missing does not stop the set
A marked path the view reports as deleted SHALL be left out of the set with that reason in the
form. A marked path the daemon refuses as missing when its turn comes SHALL be a failed source,
and the remaining sources SHALL still be copied.

#### Scenario: A deleted row
- **WHEN** one marked path is drawn as deleted by the container
- **THEN** the form lists it as left out with the reason, does not count it, and sends no request for it

#### Scenario: Missing at read time
- **WHEN** a marked path has gone by the time its archive is requested
- **THEN** that source fails with the daemon's message, and the other sources are still copied

### Requirement: The set form states what a link and a directory mean
The set form SHALL state that a marked symlink is copied as a link and its target is not read,
and that a marked directory is read from the container's current filesystem, so it may hold
paths the view does not show.

#### Scenario: A symlink
- **WHEN** a marked path is a symlink
- **THEN** the form says the link is copied and its target is not read

#### Scenario: A directory with paths the view does not show
- **WHEN** a marked directory holds files the container added since the image's tree was built
- **THEN** the form says the copy reads the container's current filesystem
