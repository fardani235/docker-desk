# registry-tag-search Specification

## Purpose

Find one tag across several repositories of a registry, with the repository named on every
result and the work bounded as one cancellable job.

## Requirements

### Requirement: Search asks one tag across a repository set
Search SHALL ask one tag across a set of repositories: the repository being browsed, the
repositories of local images, and a list the operator supplies. It SHALL match the tag exactly
and SHALL send one `tags/list` request per repository, reading no manifest until a row is
highlighted.

#### Scenario: The set from local images
- **WHEN** local images carry `acme/api` and `acme/web` and the operator searches `latest`
- **THEN** one `tags/list` request is sent for each repository, and both are searched

#### Scenario: An operator-supplied repository
- **WHEN** the operator adds `acme/base` to the list and repeats `acme/api`
- **THEN** `acme/base` is searched and `acme/api` is asked once

#### Scenario: No manifest before a highlight
- **WHEN** the search has answered and no result row is highlighted
- **THEN** no manifest request has been sent

### Requirement: Search is one job with a repository budget
Search SHALL run as one cancellable job with a repository budget. At the budget it SHALL stop,
say how many repositories were not asked, and keep what it found. A quota refusal SHALL stop
the job and keep what was read. Cancellation SHALL stop it before the next request.

#### Scenario: The budget
- **WHEN** the set holds more repositories than the budget allows
- **THEN** only the budgeted repositories are asked, and the job says how many were not asked

#### Scenario: A quota refusal
- **WHEN** the registry answers 429 on the fourth repository
- **THEN** the job stops, keeps the first three answers, and says when the quota resets if the registry said

#### Scenario: Cancelled
- **WHEN** the operator cancels the search
- **THEN** no request is sent after the one in flight, and the results read so far are kept

### Requirement: Every result names its repository
Every result SHALL be shown as `repository:tag`, so one tag name in several repositories is
several rows. The desk SHALL join each result with local images by digest, as the browser does,
and SHALL NOT merge rows that share a tag name.

#### Scenario: One tag, three repositories
- **WHEN** `latest` exists in `acme/api`, `acme/web` and `acme/base`
- **THEN** three rows are shown, each naming its repository

#### Scenario: A local image
- **WHEN** a local image of `acme/api` records the digest of `acme/api:latest`
- **THEN** that row says `here`, and the other rows are judged on their own repository

### Requirement: A catalogue is read only where it is bounded
The desk SHALL read `_catalog` only as discovery, and only when the operator asks it to find
repositories. It SHALL follow only the page the registry's `Link` names on the same host and
path, and SHALL hold at most one bounded page. It SHALL NOT read `_catalog` on `docker.io`,
which does not serve it, or on `ghcr.io`, which answers with all of GHCR.

#### Scenario: GHCR
- **WHEN** the operator asks for discovery on `ghcr.io`
- **THEN** no `_catalog` request is sent, and the view says the catalogue is not a list of the operator's repositories

#### Scenario: Docker Hub
- **WHEN** the operator asks for discovery on `docker.io`
- **THEN** no `_catalog` request is sent, and the view says this registry does not list its repositories

#### Scenario: A small self-hosted catalogue
- **WHEN** a self-hosted registry answers a catalogue page with a `Link` to the next page
- **THEN** the next page is read only after the operator asks, and only on the same host and path

### Requirement: A 401 is not absence
A 401 SHALL be that repository's answer and SHALL NOT be described as absence. A 401 on one
repository SHALL NOT stop the search of the others. A 401 on `_catalog` SHALL say the registry
does not allow listing its repositories, and SHALL NOT say there are none.

#### Scenario: One private repository
- **WHEN** `acme/api` answers 401 and `acme/web` answers normally
- **THEN** `acme/api` carries the 401 sentence and the other repository is still searched

#### Scenario: Catalogue refused
- **WHEN** `_catalog` answers 401
- **THEN** the view says the registry does not allow listing its repositories, and does not say it holds none

### Requirement: Search sends reads only and follows the refusals
Under `--no-registry` search SHALL refuse and send nothing. Read-only mode SHALL allow search,
because search sends reads only. Search SHALL never send a request that changes a registry, and
SHALL refuse a tag that is not in the tag grammar.

#### Scenario: --no-registry
- **WHEN** the desk runs with `--no-registry` and the operator asks to search
- **THEN** the search does not open and no registry request is sent

#### Scenario: Read-only
- **WHEN** the desk runs with `--read-only` and the operator searches
- **THEN** the search runs, and only the delete action is refused

#### Scenario: An invalid tag
- **WHEN** the operator enters a tag outside the tag grammar
- **THEN** the search is refused before any request
