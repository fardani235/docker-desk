# Spec Delta

## MODIFIED Requirements

### Requirement: The final filesystem decides which copy counts
Which copy of a database counts SHALL be decided with the final-filesystem logic: whiteouts,
opaque directories, directories replaced by links, and later layers that cannot be read. A
database deleted in a later layer SHALL make the installed list unknown, not empty. A layer that
cannot be read SHALL make the installed list unknown unless a readable copy above it decides.

#### Scenario: A zstd image
- **WHEN** the image's layers are zstd-compressed
- **THEN** the databases inside them are read, the installed side is known, and the join runs as
  it does for a gzip image

#### Scenario: A damaged layer
- **WHEN** a layer's bytes do not decompress and no readable copy above it decides
- **THEN** the installed side is unknown with the reason, and the SBOM's packages are still
  listed, each as not checkable
