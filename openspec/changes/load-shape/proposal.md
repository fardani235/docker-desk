# Proposal

## Why

A container row shows CPU and memory at this instant. The Stats tab draws the shape of the
last two minutes, but each sparkline is scaled to its own peak, so a row at 0.2% and a row at
90% can draw the same picture. The desk answers "what is the load now" but not "which container
is climbing" or "how close is it to the limit".

## What Changes

- Every running container row draws a five-cell CPU shape beside the current percentage,
  bucketed from the same 120 samples the Stats tab already keeps.
- The container CPU cell grows from 6 to 12 cells. At 150 columns PORTS gives way; at 80 and
  120 the image name loses the 3 cells it borrows today. The number keeps its width, the shape
  takes the remainder, and no shape is drawn when the remainder is too small.
- Sparklines get a fixed axis where a limit exists: CPU 0 to 100% (100% = one core) in the list
  and in Stats, and memory as 0 to 100% of the container's limit in Stats.
- Network and disk shapes keep their auto-scale and print the peak of the window as the anchor.
- Zero draws blank, not the smallest block.
- The 120-sample window, the 32-stream cap and the about-one-per-second cadence do not change.

## Capabilities

### New Capabilities

None. The behaviour belongs to capabilities the project already has.

### Modified Capabilities

- `container-operations`: the live resource figures requirement gains fixed axes, the window
  peak for network and disk, and the CPU shape in the container list.
- `resource-browsing`: container rows gain a requirement to show the recent shape of their
  CPU use beside the current percentage. The existing list-content requirement is unchanged.

## Impact

`internal/ui/list.go` (column table and live cells), `internal/ui/details.go` (Stats drawing),
`internal/ui/format.go` (bucketed sparkline and zero handling), the layout and screen tests,
`README.md` and the captures under `docs/screens/`.

No engine, daemon or data-model change: `live.Sample` already carries every field this needs.
