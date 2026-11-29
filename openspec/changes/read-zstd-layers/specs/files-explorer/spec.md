# Spec Delta

## MODIFIED Requirements

### Requirement: The tree is the merged current filesystem
The tree SHALL be the merged result of the image's layers on the platform asked for: a path
written by several layers appears once with the last writer's size and mode, a path removed by
a whiteout is absent, and an opaque directory hides its lower layers' contents. A layer that
cannot be read SHALL make the tree incomplete: the view SHALL name the layers and SHALL NOT
claim any path is absent.

#### Scenario: Replaced by a later layer
- **WHEN** layer 5 writes `/usr/bin/app` over layer 3's copy
- **THEN** one row appears, with layer 5's size and mode, attributed to layer 5

#### Scenario: Removed by a whiteout
- **WHEN** a later layer removes `/tmp/seed`
- **THEN** no row for it is drawn, and the header reports the count of paths removed by later layers

#### Scenario: An opaque directory
- **WHEN** a layer marks `/var/cache` opaque
- **THEN** only the paths that layer and later layers put under it are shown

#### Scenario: A zstd layer
- **WHEN** a layer is zstd-compressed and its stream decodes
- **THEN** its entries are merged like any other layer's, and the header reports no layer unread

#### Scenario: A layer that cannot be read
- **WHEN** a layer's bytes do not decompress, or its tar stream is damaged
- **THEN** the header names the layers that were not read, and no row or absence is claimed on their account
