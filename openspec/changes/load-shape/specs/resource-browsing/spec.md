# Spec Delta

## ADDED Requirements

### Requirement: Container rows show the shape of CPU use

A running container's row SHALL show a shape of its recent CPU use beside the current
percentage, over the same axis as every other running row, and SHALL show no shape when the
container has no samples.

#### Scenario: Running container with samples

- **WHEN** a running container has statistics samples
- **THEN** its row shows a shape of its recent CPU use beside the current percentage, over the same axis as every other running row

#### Scenario: No samples yet

- **WHEN** a running container has no samples
- **THEN** its row shows no shape and keeps the text that says why the figures are missing
