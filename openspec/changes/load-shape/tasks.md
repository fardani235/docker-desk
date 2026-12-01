# Tasks

## 1. Drawing primitives

- [x] 1.1 Add a helper that reduces a series to at most N cells by taking the maximum of each bucket, and verify with table tests in `internal/ui/format_test.go` covering fewer samples than cells, more samples than cells, a burst in one bucket, and an empty series (`go test ./internal/ui -run TestBuckets`)
- [x] 1.2 Add a fixed-axis drawing path beside the existing auto-scaled sparkline: values map against a given ceiling, above the ceiling draws a full block, and exactly zero draws a space; verify with table tests for zero, half the axis, the axis itself, twice the axis, and an empty series (`go test ./internal/ui -run TestSparkline`)

## 2. Container list

- [x] 2.1 Raise the Containers CPU column minimum from 6 to 12 (`internal/ui/list.go:52`) and verify `TestFrameGeometryAtEverySize` and the layout tests still pass at 80, 120 and 150 columns, with PORTS the only column lost at 150 and NAME and IMAGE keeping 12 and 10 cells at 80 and 120 (`go test ./internal/ui -run 'TestFrameGeometryAtEverySize|TestLayout'`)
- [x] 2.2 Compose the CPU cell in `liveCells` (`internal/ui/list.go:746`) as the percentage plus the bucketed shape over the same 0 to 100% axis, drawing no shape when fewer than 3 cells remain, and verify `TestStatsView` and `TestStatsStreamCapIsVisible` are updated and pass, including the `n/c` row that has no samples (`go test ./internal/ui -run 'TestStatsView|TestStatsStreamCapIsVisible'`)
- [x] 2.3 Update the README's List row in the pane table and its Containers example to say the row carries the recent CPU shape, and verify the prose matches the rendered capture at 150 columns (`grep -n "recent CPU shape" README.md`)

## 3. Stats view

- [x] 3.1 Draw CPU against the fixed 0 to 100% axis in `renderStats` (`internal/ui/details.go:811`) and print the unit on the CPU line; verify `TestStatsView` sees the label and that two samples at 25% and 50% draw different heights (`go test ./internal/ui -run TestStatsView`)
- [x] 3.2 Draw memory as 0 to 100% of the limit from `Sample.MemPercent`, print the peak percentage, and fall back to the window maximum with a "no limit" note when `MemLimit` is zero; verify with a fake-container test that sets a limit and one that does not (`go test ./internal/ui -run TestStatsMemoryAxis`)
- [x] 3.3 Keep network and disk on their own scale but print the peak of the window for each of the four series; verify `TestStatsView` sees the peak labels and the existing labels are unchanged (`go test ./internal/ui -run TestStatsView`)
- [x] 3.4 Update the README's Stats sentence to describe the fixed CPU and memory axes and the printed peaks, and verify the prose matches the new screen (`grep -n "100% = one core" README.md`)

## 4. Captures and integration

- [x] 4.1 Regenerate the screens with `make e2e` and verify `07-stats.txt` shows the fixed-axis shapes with peaks and the desk captures show the row shape (`git diff --stat docs/screens`)
- [x] 4.2 Run `make vet test race` and verify every package passes, including the flood test that bounds frame time and the 120-sample history (`make vet test race`)
- [x] 4.3 Check the change against the two delta specs, scenario by scenario, and verify each one has a test or a capture that shows it (`openspec validate load-shape --strict`)

## Workflow follow-up

- Archive the change after review.
- Verify the archived result with `openspec validate --all --strict`.
