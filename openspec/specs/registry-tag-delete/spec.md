# registry-tag-delete Specification

## Purpose

Delete one tag from a registry that accepts manifest deletion, by the digest that tag names,
after naming the other tags that share it.

## Requirements

### Requirement: Delete acts on one named row and targets a digest
Delete SHALL act on one row that names a repository, a path and a tag, and SHALL delete by the
digest that tag names. A row with no kept description SHALL be resolved first, and no delete
SHALL be sent without a digest.

#### Scenario: A described row
- **WHEN** the row for `acme/api:3.28.3` has a kept description and the operator asks to delete it
- **THEN** the confirmation names `acme/api:3.28.3` and its digest, and no delete has been sent

#### Scenario: An undescribed row
- **WHEN** the row has no kept description
- **THEN** the desk resolves the tag once, and the confirmation uses that digest

#### Scenario: No digest
- **WHEN** the resolve fails
- **THEN** no confirmation opens and no delete is sent

### Requirement: The other tags on that digest are named first
Before the confirmation the desk SHALL name every other tag of the same repository that names
the same digest, within a bounded number of requests. When it could not check every tag it
SHALL say so. The confirmation SHALL NOT claim that only one tag is affected when others were
found.

#### Scenario: A shared digest
- **WHEN** `3.28.3` and `stable` both name `sha256:abc`
- **THEN** the confirmation says that deleting `3.28.3` also removes `stable` from the registry

#### Scenario: No sibling
- **WHEN** no other tag names the digest
- **THEN** the confirmation says the tag is the only one on that digest, within the tags it checked

#### Scenario: The check stops at its bound
- **WHEN** the repository has more tags than the check reads
- **THEN** the confirmation says other tags were not checked, instead of claiming there are none

### Requirement: The confirmation is typed with the full reference
The confirmation SHALL require the operator to type the full `repository:tag`, and SHALL name
the manifest that is removed, that every tag on that digest stops resolving, that layers remain
until the registry collects garbage, that the action cannot be undone from this desk, and the
credential's source. Every other input SHALL send nothing.

#### Scenario: The reference matches
- **WHEN** the operator types `acme/api:3.28.3` and presses Enter
- **THEN** exactly that digest of that repository is deleted

#### Scenario: The wrong word
- **WHEN** the operator types `3.28.3`, `api:3.28.3` or anything else
- **THEN** nothing is sent and the dialog says the text does not match the full reference

#### Scenario: `y` is not consent
- **WHEN** the operator presses `y` or Enter without typing the reference
- **THEN** nothing is sent and the dialog stays open

#### Scenario: Effect
- **WHEN** the confirmation is shown
- **THEN** it says that other tags on the digest go too, that layers remain until the registry collects garbage, and that the desk cannot undo it

### Requirement: The confirmation is bound to the digest it showed
Immediately before sending, the desk SHALL resolve the tag again and SHALL send nothing when
the tag now names another digest. On `202 Accepted` it SHALL say the registry accepted the
removal, SHALL NOT claim that space was freed, and SHALL drop its kept description of the tag.

#### Scenario: The tag moved
- **WHEN** the tag now names another digest than the one confirmed
- **THEN** nothing is sent and the job says the tag moved

#### Scenario: Accepted
- **WHEN** the registry answers `202 Accepted`
- **THEN** the desk says the manifest was accepted for removal and that layers remain

#### Scenario: No claim of space
- **WHEN** the delete is reported
- **THEN** nothing says an amount of disk space was freed

### Requirement: The request uses the registry protocol and a delete scope
The request SHALL be `DELETE /v2/<path>/manifests/<digest>` with a
`repository:<path>:pull,delete` scope. The credential SHALL be resolved afresh, sent only to the
registry's host, and never to a vendor host.

#### Scenario: Scope
- **WHEN** the registry challenges the delete
- **THEN** the token is requested with `pull,delete`, not `pull` alone

#### Scenario: Another host
- **WHEN** a registry or token service names a host other than the registry's own
- **THEN** the credential is not sent there and the delete fails with a reason

### Requirement: The desk refuses where the protocol cannot delete
The desk SHALL refuse deletion on `docker.io` and `ghcr.io` before sending, with a sentence
that names the vendor path it does not call. For any other registry that answers `405
UNSUPPORTED` it SHALL say the registry does not allow manifest deletion. A `401` that requests a
delete scope the credential cannot obtain SHALL be said as a credential limit.

#### Scenario: Docker Hub
- **WHEN** the row names `docker.io`
- **THEN** no delete request is sent, and the view says Docker Hub accepts deletion only through its web API, which the desk does not call

#### Scenario: GHCR
- **WHEN** the row names `ghcr.io`
- **THEN** no delete request is sent, and the view says GHCR accepts deletion only through GitHub's package API, which the desk does not call

#### Scenario: Unsupported
- **WHEN** another registry answers `405 UNSUPPORTED`
- **THEN** the desk says the registry does not allow manifest deletion, and does not describe the tag as absent

#### Scenario: Credential limit
- **WHEN** the registry answers 401 for a delete scope the credential cannot obtain
- **THEN** the desk says the credential cannot delete from this repository

### Requirement: Delete follows the desk's mutation rules
No single key press SHALL send a delete. Read-only mode SHALL refuse it. `--no-registry` SHALL
refuse it. One confirmation SHALL delete one tag, and a selection SHALL be refused as one at a
time.

#### Scenario: The action key alone
- **WHEN** the operator presses the delete key on a result
- **THEN** a confirmation opens and no delete request has been sent

#### Scenario: Read-only
- **WHEN** the desk runs with `--read-only`
- **THEN** the delete is refused and nothing is sent to the registry

#### Scenario: A selection
- **WHEN** several rows are selected and the operator presses the delete key
- **THEN** the desk refuses it as one tag at a time and sends nothing

#### Scenario: --no-registry
- **WHEN** the desk runs with `--no-registry`
- **THEN** the search and its delete are not reachable, and no registry request is sent
