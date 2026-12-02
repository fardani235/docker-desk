# mutation-safety Specification

## Purpose
Defines the rules that make the desk trustworthy as a control plane: nothing is changed or
deleted without a deliberate confirmation of the exact object and effect, nothing in use is
forced, and a prune of images, volumes or networks destroys exactly what it showed. The build
cache, which Docker can only prune as a set it chooses, is pruned under its own rule: its
candidates are shown, the daemon's discretion is stated, and only the daemon's report is
claimed.

## Requirements

### Requirement: No single keystroke mutates
No single key press SHALL cause any request that changes or deletes anything on the daemon.
Every mutating action SHALL first open a confirmation that is completed by a separate,
deliberate input.

#### Scenario: Action key alone
- **WHEN** the operator presses the key for any mutating action
- **THEN** a confirmation is shown and no mutating request has been sent

#### Scenario: Declining
- **WHEN** the operator presses Escape or `n` in a confirmation
- **THEN** the confirmation closes, nothing is sent to the daemon and nothing is recorded as a job

#### Scenario: Enter is not consent
- **WHEN** a confirmation for a state change is shown and the operator presses Enter or any key other than `y`
- **THEN** nothing is sent to the daemon

### Requirement: Only input given to a visible, settled confirmation counts
Input that proceeds with a mutation SHALL be accepted only by a confirmation that is on screen
and has been on screen long enough to be read. Keys typed before a confirmation appeared, or
while it is not drawn, SHALL NOT consent to it.

#### Scenario: Type-ahead
- **WHEN** the operator presses an action key and its confirming key in quick succession, before the confirmation is displayed
- **THEN** nothing is sent to the daemon

#### Scenario: Keys meant for something else
- **WHEN** the operator presses an action key and, before its confirmation appears, starts doing something else (typing a filter, opening another overlay, moving the highlight)
- **THEN** the pending action is dropped, no confirmation appears under those keys, and nothing is sent to the daemon

#### Scenario: Confirmation only just displayed
- **WHEN** a confirming key arrives within the first quarter of a second after the confirmation was displayed
- **THEN** it is ignored, the confirmation stays open, and a later confirming key is accepted

#### Scenario: Confirmation not drawn
- **WHEN** a confirmation is open but the terminal is too small for the desk to be drawn
- **THEN** no key confirms it, and it is shown again, still unconfirmed, when the terminal is large enough

#### Scenario: Preview being recomputed
- **WHEN** the operator switches the scope of a prune preview and types the confirmation before the new list is displayed
- **THEN** nothing is sent, and the new preview is displayed with an empty confirmation input

#### Scenario: Cancelled form
- **WHEN** the operator cancels a form while its validation is still in progress
- **THEN** the form is not submitted when the validation completes

### Requirement: Confirmations name the exact object, effect and daemon
A confirmation SHALL state the action, the kind of object, the object's name and short ID, what
the effect will be in plain words, and the daemon endpoint it will be sent to.

#### Scenario: Stopping a container
- **WHEN** the operator asks to stop container `web`
- **THEN** the confirmation names `web`, its short ID, says the container will be stopped (signalled, then killed after the grace period), and shows the daemon endpoint

#### Scenario: Removing an image tag that is not the last
- **WHEN** the operator asks to remove an image reference and the image has other tags
- **THEN** the confirmation says only the reference will be untagged and the image data will remain

### Requirement: Confirmations are bound to the object they showed
A confirmation SHALL act on the object that was highlighted when it was opened, identified by
its daemon identifier, regardless of any change to the list or highlight while it is open.

#### Scenario: List reorders under an open confirmation
- **WHEN** a confirmation for container A is open and a refresh moves another container B under the highlight
- **THEN** confirming acts on container A

#### Scenario: Action chosen from the action menu
- **WHEN** the action menu was opened for object A and the highlight has moved to object B before an action is chosen
- **THEN** the action applies to object A, or reports that A no longer exists; it never applies to B

#### Scenario: A name now means a different object
- **WHEN** an image reference or volume name that was confirmed for removal has, by the time the request is about to be sent, been moved to a different image or reused by a different volume
- **THEN** nothing is removed and the job reports that the name now refers to something else

#### Scenario: An untag that would now delete
- **WHEN** removing a reference was confirmed as an untag that leaves the image in place, and that reference has since become the image's last one
- **THEN** nothing is removed and the job says why

### Requirement: Deletions require a typed confirmation
Actions that delete — removing a container, image, volume or network, removing a compose
project's containers, and any prune — SHALL require the operator to type a confirmation word
shown in the dialog and press Enter. State changes that can be reversed — start, stop, restart,
pause, unpause, kill, network connect and disconnect, stopping a compose project — SHALL
require pressing `y`.

#### Scenario: Typed word matches
- **WHEN** the operator types the shown word exactly and presses Enter
- **THEN** the deletion is started as a job

#### Scenario: Typed word does not match
- **WHEN** the operator presses Enter with anything else typed
- **THEN** nothing is sent, the confirmation stays open and says the text does not match

### Requirement: In-use objects are refused, never forced
The program SHALL NOT send a forced removal. When the object to delete is in use, the
confirmation SHALL say what uses it and SHALL offer no way to proceed. If the daemon itself
reports that an object is in use, that message SHALL be shown.

#### Scenario: Removing a running container
- **WHEN** the operator asks to remove a container that is running, paused or restarting
- **THEN** the dialog states that the container is running and must be stopped first, and no removal can be confirmed

#### Scenario: Removing an image used by a container
- **WHEN** the operator asks to remove an image that any container, running or stopped, was created from
- **THEN** the dialog lists those containers and no removal can be confirmed

#### Scenario: Removing a volume used by a container
- **WHEN** the operator asks to remove a volume referenced by any container
- **THEN** the dialog lists those containers and no removal can be confirmed

#### Scenario: Removing a network with attached containers
- **WHEN** the operator asks to remove a network that containers are attached to or configured to use
- **THEN** the dialog lists those containers and no removal can be confirmed

#### Scenario: Removing a predefined network
- **WHEN** the operator asks to remove the `bridge`, `host` or `none` network
- **THEN** the dialog states that predefined networks cannot be removed

#### Scenario: Object becomes in use after confirmation
- **WHEN** a deletion was confirmed and the daemon answers that the object is in use
- **THEN** the object is left alone and the daemon's message is shown as the job's error

### Requirement: A prune shows exactly what it will destroy and destroys only that
For images, volumes and networks, before a prune is confirmed the dialog SHALL list every
individual object it will delete, by name and short ID, with the total count (and total size
for images). After confirmation the program SHALL delete exactly the listed objects — each
one individually, without force — and nothing that was not listed, even if more objects
became eligible in the meantime. The build cache is pruned under its own rule below.

#### Scenario: Preview
- **WHEN** the operator asks to prune images
- **THEN** the dialog lists each image that would be removed and the total size, and the list can be scrolled if it does not fit

#### Scenario: Nothing to prune
- **WHEN** nothing is eligible
- **THEN** the dialog says there is nothing to prune and offers nothing to confirm

#### Scenario: New eligible object appears after the preview
- **WHEN** another unused volume is created after the preview was shown and the operator then confirms
- **THEN** only the volumes that were listed are deleted and the new one is left alone

#### Scenario: Listed object became in use
- **WHEN** a listed object is in use by the time its deletion is attempted
- **THEN** it is not deleted, the daemon's refusal is recorded for it, and the remaining listed objects are still processed

#### Scenario: Listed tagged image became in use
- **WHEN** a tagged image listed by an "all unused" prune is used by a container by the time its references are about to be removed
- **THEN** none of its references is removed, although the daemon itself would allow an untag

#### Scenario: Prune eligibility is conservative
- **WHEN** a network or volume is referenced only by stopped containers
- **THEN** it is treated as in use and is not offered for pruning

### Requirement: Creating something is confirmed by its form
A creation entered field by field SHALL NOT be sent by any single key press. The form
describing the new object SHALL be its confirmation: it SHALL name the daemon, restate the
complete configuration, state any download it will perform first, and state what will be
created or started. Nothing SHALL be sent until `Enter` on a form that has been on screen long
enough to read; every other key SHALL send nothing. A re-creation of an existing container is
confirmed by its plan's typed dialog instead.

#### Scenario: The key that opens the form
- **WHEN** the operator presses the key that opens a create form
- **THEN** the form is shown and no request that changes the daemon has been sent

#### Scenario: Enter typed ahead
- **WHEN** the create key and `Enter` arrive in quick succession, before the form is displayed
- **THEN** nothing is sent and the form stays open

#### Scenario: Form not drawn
- **WHEN** a create form is open but the terminal is too small for the desk to be drawn
- **THEN** no key submits it, and it is shown again, still unsubmitted, when the terminal is
  large enough

#### Scenario: Declining
- **WHEN** the operator presses Escape in the create form
- **THEN** the form closes, nothing is sent to the daemon and nothing is recorded as a job

### Requirement: Copying into a container is a mutation
Copying into a container SHALL count as changing it. It SHALL be refused in read-only mode
before any request is sent, and SHALL proceed only from a confirmation that names the daemon,
the container, the absolute local source, the destination path and that files already there are
replaced.

#### Scenario: Confirming
- **WHEN** the operator completes a copy-in form and presses `y` on its confirmation
- **THEN** the copy starts as a job for that container and destination

#### Scenario: Enter is not consent
- **WHEN** the confirmation for a copy-in is shown and the operator presses Enter, `n` or Escape
- **THEN** nothing is sent and no job is recorded

#### Scenario: Read-only
- **WHEN** the desk is in read-only mode
- **THEN** no copy-in form opens, nothing is sent, and the status line says read-only mode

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

### Requirement: Re-creating a container is confirmed by typing its word
A plan that stops a running container, renames it and creates another in its place SHALL
require the operator to type `recreate` and press Enter. It SHALL be armed as every other
confirmation is: a key arriving before it has been on screen long enough is ignored. `y`,
Enter without the word, and every other key SHALL send nothing; Escape SHALL close it.

#### Scenario: The word matches
- **WHEN** the confirmation is armed and the operator types `recreate` and presses Enter
- **THEN** the plan starts

#### Scenario: The word does not match
- **WHEN** the operator types anything else and presses Enter
- **THEN** nothing is sent and the dialog says the text does not match

#### Scenario: `y` is not consent
- **WHEN** the confirmation is shown and the operator presses `y` or Enter without typing the word
- **THEN** nothing is sent and the dialog stays open

#### Scenario: Typed ahead
- **WHEN** the action key and `recreate` arrive before the confirmation is displayed
- **THEN** nothing is sent and the confirmation stays open

#### Scenario: Declining
- **WHEN** the operator presses Escape
- **THEN** the confirmation closes, nothing is sent and nothing is recorded as a job

### Requirement: No pointer action mutates
No pointer press or wheel notch SHALL cause a request that changes or deletes anything on the daemon, and none SHALL supply the consent a confirmation waits for. Clicking a menu entry, picker row or dialog row MAY open the same confirmation or form its key opens; the request SHALL still wait for the keyboard.

#### Scenario: Every cell of a confirmation
- **WHEN** a destructive confirmation is open and the operator clicks every cell of the dialog, including its prompt and proceed hint
- **THEN** no request is sent, no job starts, and the dialog stays open

#### Scenario: Menu entry
- **WHEN** the operator clicks `Remove` in an action menu
- **THEN** the same confirmation opens that pressing its key opens, and nothing has yet been sent

#### Scenario: Typed word
- **WHEN** a confirmation requires a typed word and the operator clicks its input or the word itself
- **THEN** the word is not submitted and the plan does not proceed

#### Scenario: Read-only desk
- **WHEN** the desk is read-only and the operator clicks a mutating menu entry
- **THEN** nothing is sent and the status line refuses it exactly as the keyboard would

### Requirement: Build-cache pruning names its candidates, not an exact set
Build-cache reclaim SHALL require typing `prune`, list the candidate records from a fresh
account, never offer an in-use record, and state that the daemon re-evaluates eligibility: it
may remove records created or released after the account and may keep one now in use. The job
SHALL claim only the daemon's report and name any deletion that was not a candidate, and no
force SHALL be sent.

#### Scenario: Preview
- **WHEN** the operator opens the build-cache confirmation
- **THEN** the dialog lists each candidate record with its type, description and size, says the daemon decides the final set, and no request that changes the daemon has been sent

#### Scenario: New record appears after the preview
- **WHEN** a cache record becomes unused after the account was taken and the operator then confirms
- **THEN** the daemon may remove it as well, and the job names it as one that was not in the preview

#### Scenario: A candidate became in use
- **WHEN** a listed candidate is in use by the time the prune is sent
- **THEN** the daemon may keep it, and the job reports fewer records than the preview listed

#### Scenario: The claim is the daemon's
- **WHEN** the prune finishes
- **THEN** the deleted records and reclaimed bytes reported are the daemon's, never a sum computed by the desk

#### Scenario: Read-only
- **WHEN** the desk is read-only
- **THEN** the build-cache action is not offered and nothing is sent

### Requirement: Saving an image archive writes one named local path
Saving an image archive SHALL write exactly the one local path named in its form, SHALL never
replace a path that already exists, and SHALL never create a folder. It SHALL send only the
archive `GET`, change nothing on the daemon, and be allowed in read-only mode. What it wrote
SHALL be removed if the save is cancelled or fails.

#### Scenario: The path exists
- **WHEN** the named path is already taken
- **THEN** nothing is read or written, and the form says the desk never replaces a file

#### Scenario: Cancelled
- **WHEN** the save is cancelled after it has written part of the archive
- **THEN** the partial file is removed and the job says nothing remains

#### Scenario: Read-only
- **WHEN** the desk is in read-only mode
- **THEN** the save runs, sends only the archive `GET`, and nothing on the daemon changes

#### Scenario: No other request
- **WHEN** the archive is saved
- **THEN** the only request sent for it is the image archive read; no mutation and no other endpoint is called

### Requirement: Publishing to a registry is a typed, deliberate action
A push SHALL require the operator to type the tag being published and press Enter, after a
confirmation naming the full reference, the registry, the credential source and the remote
effect. No other input SHALL send anything. A push SHALL NOT change any local image or tag, and
read-only mode and `--no-registry` SHALL refuse it before any request is sent.

#### Scenario: Typed confirmation
- **WHEN** the push confirmation is shown
- **THEN** only the exact tag followed by Enter sends the push

#### Scenario: Read-only
- **WHEN** the desk is read-only
- **THEN** the push action is refused and no request is sent

#### Scenario: No registry
- **WHEN** the desk runs with `--no-registry`
- **THEN** the push is refused and no registry request is made

#### Scenario: Local state
- **WHEN** a push succeeds, fails or is cancelled
- **THEN** no local image or tag has been created, moved or removed

#### Scenario: Cancelled
- **WHEN** a push is cancelled
- **THEN** the desk does not claim the remote tag moved, and says uploaded layers may remain

### Requirement: Copying an image to another daemon is a typed, two-ended action
An image copy SHALL require the operator to type the source tag, or the short image ID for an
untagged row, and press Enter, after a confirmation naming both daemons, the exact object, the
target effect and whether a target tag will be created or moved. No other input SHALL send
anything. Read-only mode SHALL refuse it before any request is sent to either daemon.

#### Scenario: Typed confirmation
- **WHEN** the copy confirmation is armed and the operator types the tag and presses Enter
- **THEN** the copy starts, and nothing else until then sent an image request

#### Scenario: `y` is not consent
- **WHEN** the operator presses `y` or Enter without the word
- **THEN** nothing is sent and the dialog stays open

#### Scenario: Read-only
- **WHEN** the desk is in read-only mode
- **THEN** no destination chooser opens, nothing is sent to either daemon, and the status line says read-only mode

#### Scenario: An existing target tag moves
- **WHEN** the load moves a target tag that named another image
- **THEN** the confirmation named that image's short ID first, and the job reports the moved tag as the daemon did

#### Scenario: The source is not a target
- **WHEN** a copy is confirmed
- **THEN** the only write is the image load on the chosen target; the source is only read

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
