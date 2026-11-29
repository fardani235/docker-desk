# Spec Delta

## MODIFIED Requirements

### Requirement: The highlighted step's contents
For a step that made a layer the tab SHALL show the bytes its files hold, the bytes the archive
stores for it, the files and directories it wrote, the paths it deleted and the opaque
directories it set, and the findings about that layer. Where the archive has not been read, it
SHALL show what the daemon's history gives and say the rest is not known yet.

#### Scenario: Before the archive is read
- **WHEN** the tab is drawn while the analysis is still running
- **THEN** the block shows the daemon's size for the step and says the contents are not known yet

#### Scenario: After the archive is read
- **WHEN** the analysis has finished on a layer that added 1,204 files and deleted 3 paths
- **THEN** the block states both counts, the two byte figures and the findings on that layer

#### Scenario: A zstd layer
- **WHEN** the analysis has finished on a layer stored zstd-compressed
- **THEN** the block states the files and directories it wrote, both byte figures, and that the archive stores it as zstd

#### Scenario: A layer the archive could not read
- **WHEN** the layer's contents could not be walked
- **THEN** the block says so with the reason and claims no file count or byte figure for it
