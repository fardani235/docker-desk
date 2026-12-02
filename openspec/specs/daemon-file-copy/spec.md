# daemon-file-copy Specification

## Purpose

Defines copying one path from a container on one daemon to a container on another connected
daemon of the same session: the action, the destination choice, the typed confirmation, the
streamed archive, the path and link rules, progress, cancellation, the result check, and the
two-daemon safety rules, with no file on this machine.

## Requirements

### Requirement: The action is on the highlighted path

The Files view on a container SHALL offer `C` (copy to another daemon…) for the highlighted
path, in the footer and the help. It SHALL act on one path only: with paths marked it SHALL
refuse and say the set is not copied. It SHALL send nothing until the typed confirmation is
completed. Read-only mode SHALL refuse it before any request.

#### Scenario: The key
- **WHEN** the cursor is on `/var/lib/app/state.db` in a container's Files view and the operator presses `C`
- **THEN** the destination daemon chooser opens and no request has been sent

#### Scenario: Paths are marked
- **WHEN** three paths are marked and the operator presses `C`
- **THEN** the desk says a cross-daemon copy takes one path at a time and no form opens

#### Scenario: An image
- **WHEN** the Files view is on an image and the operator presses `C`
- **THEN** the desk says the copy is between containers on two daemons and no form opens

#### Scenario: A deleted path
- **WHEN** the highlighted path is shown as deleted by the container
- **THEN** the desk says there is nothing to copy and no form opens

#### Scenario: Read-only
- **WHEN** the desk is in read-only mode and the operator presses `C`
- **THEN** no chooser opens, nothing is sent to either daemon, and the status line says read-only mode

### Requirement: The destination is one connected daemon and one of its containers

The action SHALL list every member of the session except the focused source, with its name,
endpoint and Docker version; the highlighted member SHALL also show its engine name and API
version. A disconnected member SHALL be listed as unusable with the reason and SHALL NOT be
chosen. After a daemon is chosen the action SHALL list that daemon's containers and the operator
SHALL choose one. With no other connected daemon the action SHALL refuse and name the picker key
that adds one.

#### Scenario: One daemon only
- **WHEN** the session holds only the focused daemon and the operator presses `C`
- **THEN** the desk says a copy needs a second connected daemon, names the picker key, and nothing is sent

#### Scenario: A disconnected destination
- **WHEN** another member is listed but disconnected
- **THEN** it is shown as unusable with the reason and cannot be chosen

#### Scenario: Choosing the destination
- **WHEN** the operator chooses a connected daemon and a container on it
- **THEN** the destination path form opens with that container named and no archive request has been sent

#### Scenario: The daemon is removed before confirming
- **WHEN** the chosen daemon is removed from the session while the confirmation is open
- **THEN** the confirmation says the daemon is gone and offers no way to proceed

#### Scenario: The container is removed before confirming
- **WHEN** the chosen target container no longer exists when the confirmation is built
- **THEN** the dialog says the container is gone and offers no way to proceed

### Requirement: The destination path is absolute and its parent exists

The destination form SHALL start with the source path and SHALL accept only an absolute path in
the target container. It SHALL refuse the container root, a path whose parent directory does not
exist, a parent that is not a directory, and a base name containing a control or invisible
character. Opening the form SHALL send no request; submitting it SHALL send no mutation and may
read the source's stat, the target container, the destination and its parent.

#### Scenario: Filled in from the source
- **WHEN** the source path is `/var/lib/app/state.db`
- **THEN** the destination form opens with `/var/lib/app/state.db` in its field

#### Scenario: A relative path
- **WHEN** the operator enters `state.db`
- **THEN** the form says the path must be absolute and no request is sent

#### Scenario: The container root
- **WHEN** the operator enters `/`
- **THEN** the form says the root cannot be replaced and no request is sent

#### Scenario: A missing parent
- **WHEN** the destination is `/srv/data/state.db` and `/srv/data` does not exist in the target container
- **THEN** the form shows the daemon's refusal and no copy starts

#### Scenario: A parent that is a file
- **WHEN** the destination's parent exists but is a regular file
- **THEN** the form says so and no copy starts

#### Scenario: A control character in the name
- **WHEN** the destination's base name contains a control character
- **THEN** the form refuses the path and says the confirmation cannot ask for that name

### Requirement: The confirmation names both ends and the exact effect

The typed confirmation SHALL name the source and target daemons as the operator named them, the
source and target containers, the source and destination paths, the source's type and size (a
regular file's size; for a directory its type alone), whether the destination already exists,
and that files with the same names there are replaced while other files are left alone. Its word
SHALL be the destination's base name, as the desk shows it. No other input SHALL send anything.

#### Scenario: A file
- **WHEN** the confirmation opens for `state.db`, 4.1 MB, to a path that does not exist
- **THEN** it names both daemons, both containers, both paths and the size, and says the file is created there

#### Scenario: A directory
- **WHEN** the source is a directory
- **THEN** the confirmation names it as a directory and does not claim an entry count or a total size

#### Scenario: The destination exists
- **WHEN** the destination path already exists as a directory
- **THEN** the confirmation says so, and that same-named files are replaced and others are left alone

#### Scenario: The wrong word
- **WHEN** the operator types anything other than the destination's base name and presses Enter
- **THEN** nothing is sent and the dialog says the text does not match

#### Scenario: `y` is not consent
- **WHEN** the operator presses `y` or Enter without the word
- **THEN** nothing is sent and the dialog stays open

### Requirement: An unsecured connection is named before the copy

When either connection is unsecured, the confirmation SHALL warn that the path's contents cross
it where others on that network can read or alter them, and SHALL say which end.

#### Scenario: An unsecured source
- **WHEN** the source daemon is reached over an unsecured TCP connection
- **THEN** the confirmation warns that the source's contents cross it in the clear

#### Scenario: An unsecured target
- **WHEN** the target daemon is reached over an unsecured TCP connection
- **THEN** the confirmation warns that the contents written to it cross it in the clear

#### Scenario: Both secured
- **WHEN** both connections are local sockets or encrypted
- **THEN** the confirmation has no such warning

### Requirement: The copy streams the archive directly between the daemons

The job SHALL read one archive from the source container and write it to the target container as
one PUT request, through this desk's memory only. It SHALL NOT write a file on this machine, ask
a registry, create a container, or send any other mutation. The source SHALL only be read.

#### Scenario: One request on each side
- **WHEN** a copy runs
- **THEN** the source receives one archive GET, the target receives one archive PUT, and neither daemon receives another mutation

#### Scenario: No file here
- **WHEN** the copy succeeds, fails or is cancelled
- **THEN** no file has been created or changed on this machine

#### Scenario: The source is unchanged
- **WHEN** a copy succeeds, fails or is cancelled
- **THEN** no path in the source container has been created, changed or removed

### Requirement: The destination is the exact path named, and the copy merges

The archive's top-level entry SHALL be rebased to the destination's base name, so the file or
directory is created at the destination itself and never inside it. A directory SHALL be copied
with everything under it; files with the same names at the destination SHALL be replaced;
other files there SHALL be left alone. A directory SHALL not be replaced by a file, nor a file
by a directory.

#### Scenario: A file to a file
- **WHEN** the copy runs to `/srv/data/state.db`
- **THEN** the target container has a file at that path, not a directory holding it

#### Scenario: A directory into a directory
- **WHEN** the source is `assets` and the destination is `/srv/assets`, which exists
- **THEN** `/srv/assets/app.js` is created or replaced and `/srv/assets/keep.txt` is left alone

#### Scenario: A renamed top-level entry
- **WHEN** the source is `/data` and the destination is `/srv`
- **THEN** the archive's `data/` entry and everything under it arrive as `srv/`, with no nested `data/` directory

#### Scenario: A type that cannot replace
- **WHEN** the source is a file and the destination is an existing directory of that name
- **THEN** the daemon's refusal is reported, the job fails, and the copy does not force it

### Requirement: Archive entries cannot escape the destination

Every entry SHALL be checked as it streams. An absolute name, a `..` component, a NUL, and a
name beneath a symlink the same archive wrote SHALL stop the copy. A symlink SHALL be kept as a
link and never followed. A hard link SHALL be kept only when it names a regular file this stream
has already written; any other entry that is not a regular file, a directory or a symlink SHALL
be dropped and named.

#### Scenario: A traversal-shaped name
- **WHEN** an entry is named `../../etc/passwd`
- **THEN** the copy stops, the target keeps only what it already accepted, and the job names the entry

#### Scenario: An absolute name
- **WHEN** an entry is named `/etc/passwd` after the top-level entry is stripped
- **THEN** the copy stops and nothing is written at that absolute path

#### Scenario: A name beneath a link
- **WHEN** the archive writes a symlink `bin` and then an entry `bin/sh`
- **THEN** the copy stops and no entry is written through the link

#### Scenario: A device or FIFO
- **WHEN** the source tree holds a character device or a FIFO
- **THEN** it is not recreated, and the job lists it as dropped

#### Scenario: A hard link not to a file already written
- **WHEN** a hard link names a path that is not a regular file this stream already wrote
- **THEN** the link is dropped, the job names it, and the target entry that holds the data remains

#### Scenario: A link to a file outside the tree
- **WHEN** the source holds a symlink pointing at `/etc/passwd`
- **THEN** the link arrives as a link, and its target's contents are not read

### Requirement: The archive's shape is checked before an entry is written

The desk SHALL refuse an entry whose parent directory this stream has not written as a directory,
a name this stream has already written, a sparse entry, and a name or link target longer than a
path. It SHALL write nothing of the offending entry and SHALL stop the copy.

#### Scenario: A child before its directory
- **WHEN** an entry `css/site.css` arrives before the archive has written `css` as a directory
- **THEN** the copy stops and nothing is written beneath the missing directory

#### Scenario: A name written twice
- **WHEN** the archive names `a.css` a second time
- **THEN** the copy stops and the second entry is not written

#### Scenario: A sparse entry
- **WHEN** an entry declares a terabyte of sparse content in a few kilobytes
- **THEN** the copy stops before its header is written and nothing of it reaches the target

#### Scenario: A name longer than a path
- **WHEN** an entry's name or link target is longer than 4096 bytes
- **THEN** the copy stops and the job quotes a bounded part of the name

### Requirement: The archive must carry what was confirmed

Before writing the first entry, the desk SHALL check that it is the source path that was
confirmed: a regular file of the confirmed size, a directory, or a symlink to the confirmed
target. An archive that starts with anything else SHALL write no entry to the target and SHALL
stop the copy. A second top-level entry SHALL stop the copy.

#### Scenario: A symlink for a file
- **WHEN** a regular file was confirmed and the archive starts with a symlink
- **THEN** nothing is written to the target and the job names the entry

#### Scenario: A larger file
- **WHEN** a file of 4100 bytes was confirmed and the archive starts with a 9000-byte file
- **THEN** nothing is written to the target and the job names the size

#### Scenario: A directory for a file
- **WHEN** a file was confirmed and the archive starts with a directory
- **THEN** nothing is written to the target and the job names the type

#### Scenario: Another link target
- **WHEN** a symlink to `a.conf` was confirmed and the archive starts with a link to `/etc/passwd`
- **THEN** nothing is written to the target and the job names both targets

#### Scenario: A second top-level entry
- **WHEN** the confirmed file's entry is followed by another entry at the top level
- **THEN** the copy stops and the job names the second entry

### Requirement: A source that changed is refused before the stream

Immediately before reading, the desk SHALL stat the source path again and SHALL send nothing if
it is gone or its type differs from what the confirmation showed, or, for a regular file, its
size differs. For a directory only the type can be rechecked, and the job SHALL report what was
actually streamed rather than what the confirmation showed.

#### Scenario: The file changed size
- **WHEN** a 4.1 MB file became 9 MB after the confirmation
- **THEN** nothing is streamed and the job says the source changed

#### Scenario: The file is gone
- **WHEN** the source path no longer exists
- **THEN** nothing is streamed and the job says the source is gone

#### Scenario: The type changed
- **WHEN** a directory became a file, or a file became a directory
- **THEN** nothing is streamed and the job names both types

#### Scenario: A directory's contents changed
- **WHEN** a file was added inside the source directory after the confirmation
- **THEN** the copy proceeds, and the job reports the entries and bytes it actually sent

### Requirement: The destination is checked again before the stream

Immediately before the stream the desk SHALL stat the destination and its parent again. If the
destination appeared, disappeared, or changed type since the confirmation, or the parent is gone
or is no longer a directory, nothing SHALL be sent.

#### Scenario: A path appeared
- **WHEN** the destination did not exist at the confirmation and a file is there before the stream
- **THEN** nothing is streamed and the job says the target changed

#### Scenario: A path disappeared
- **WHEN** the destination existed at the confirmation and is gone before the stream
- **THEN** nothing is streamed and the job says the target changed

#### Scenario: A type changed
- **WHEN** the destination was a file at the confirmation and is a directory before the stream
- **THEN** nothing is streamed and the job names both types

#### Scenario: The parent disappeared
- **WHEN** the destination's parent no longer exists before the stream
- **THEN** nothing is streamed and the job says the target changed

#### Scenario: The parent became a link
- **WHEN** the destination's parent was a directory at the confirmation and is a symlink before the stream
- **THEN** nothing is streamed, nothing is written through the link, and the job says the target changed

### Requirement: The job reports progress, cancellation and failure honestly

The job SHALL report bytes and entries as they pass, with no fraction for a directory. It SHALL
be cancellable; cancelling SHALL close both streams and SHALL say that the target keeps what it
already accepted. A failure SHALL name the side that failed, and SHALL NOT claim the copy
finished unless the PUT returned successfully.

#### Scenario: Success
- **WHEN** the PUT returns successfully and the result check passes
- **THEN** the job reports the bytes and entries sent, both containers and both paths

#### Scenario: Cancelled
- **WHEN** the operator cancels during the stream
- **THEN** both streams are closed and the job says the target keeps what it already accepted

#### Scenario: The source fails
- **WHEN** the source archive ends with an error
- **THEN** the job fails naming the source, and the target request is closed

#### Scenario: The target refuses
- **WHEN** the target daemon refuses the PUT
- **THEN** the job fails with the daemon's message, names the target, and says how far the stream had got

#### Scenario: The target disconnects
- **WHEN** the target daemon becomes unreachable during the copy
- **THEN** the job fails naming the target and saying what may have been written

### Requirement: Dropped entries are counted and named

The job SHALL name each dropped entry up to a fixed number and SHALL report how many were
dropped in total, including those it did not name. It SHALL NOT report the number named as the
total.

#### Scenario: A few drops
- **WHEN** the archive holds two FIFOs and a hard link outside the tree
- **THEN** the job names all three and reports three dropped

#### Scenario: More than the bound
- **WHEN** the archive holds 600 devices or FIFOs
- **THEN** the job names a bounded number of them and still reports 600 dropped, with the count of those not named

#### Scenario: No drops
- **WHEN** every entry is a regular file, a directory, a symlink or a kept hard link
- **THEN** the job says nothing was dropped

### Requirement: The result is stat-ed on the target

After the PUT returns, the job SHALL stat the destination. For a regular file it SHALL compare
the type and the size with what was sent. For a directory it SHALL confirm the type and report
the entries and bytes sent without claiming byte equality. A destination that is missing or of
another type SHALL fail the job.

#### Scenario: A file
- **WHEN** the copy sent a 4.1 MB regular file
- **THEN** the destination is a regular file of 4.1 MB, and the job says so

#### Scenario: A directory
- **WHEN** the copy sent a directory of 812 entries
- **THEN** the destination is a directory, and the job reports the 812 entries and the bytes without claiming a byte-by-byte match

#### Scenario: Nothing there
- **WHEN** the PUT returned but the destination cannot be stat-ed
- **THEN** the job fails and says the destination is not there

#### Scenario: Another type
- **WHEN** the destination is a symlink or a device instead of the type copied
- **THEN** the job fails and names the type it found

### Requirement: Both daemons are held for the job

While the copy runs neither the source nor the target SHALL be removed from the session. A
removal attempt SHALL be refused and SHALL name the copy job. Moving focus SHALL NOT interrupt
the copy, and the Jobs pane SHALL name both daemons.

#### Scenario: Removing the source
- **WHEN** the operator tries to remove the source daemon while the copy runs
- **THEN** the removal is refused and the job is named

#### Scenario: Removing the target
- **WHEN** the operator tries to remove the target daemon while the copy runs
- **THEN** the removal is refused and the job is named

#### Scenario: Focus moves
- **WHEN** the operator focuses a third daemon while the copy runs
- **THEN** the copy continues and the Jobs pane still shows it with both daemon names

### Requirement: The job names paths, never contents

A copy job's title, target and output SHALL name both daemons, both containers, both paths, the
entries and bytes handled, and each entry it dropped. They SHALL NOT contain any file's
contents.

#### Scenario: Reading the job
- **WHEN** the operator opens a finished copy job
- **THEN** it lists both daemons, both containers, both paths, the entries and bytes, and no file data

#### Scenario: Dropped entries
- **WHEN** the archive held a FIFO and a hard link outside the tree
- **THEN** the job lists both by name as dropped

#### Scenario: A cancelled job
- **WHEN** the operator opens a cancelled copy job
- **THEN** it says how much was sent and that the target keeps what it accepted
