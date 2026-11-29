# Spec Delta

## ADDED Requirements

### Requirement: Compressed layers are decompressed as they stream
A layer stored with gzip or zstd SHALL be decompressed while the archive streams, and its
uncompressed bytes SHALL be hashed as the layer's diff ID. A layer whose stream does not
decompress, or whose zstd window is above the desk's bound, SHALL be reported unread with a
reason in the desk's own words, and no library message SHALL reach a report or a job record.

#### Scenario: A zstd layer is read
- **WHEN** the archive stores a layer as `application/vnd.oci.image.layer.v1.tar+zstd`
- **THEN** the layer's files are walked, its diff ID matches the config, and the report names its compression as zstd

#### Scenario: A damaged stream
- **WHEN** a layer's compressed bytes do not decompress
- **THEN** that layer is unread with the reason, and every other layer is complete

#### Scenario: A window above the bound
- **WHEN** a zstd frame declares a window larger than the desk's bound
- **THEN** the layer is unread, and the reason names the window bound rather than a library message

#### Scenario: A skippable frame
- **WHEN** a zstd blob begins with a skippable frame before its data frame
- **THEN** the layer is recognised as zstd and read
