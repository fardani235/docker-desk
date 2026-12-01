# Design

## Context

See `proposal.md` for the problem. The facts that shape the approach:

- `live.Sample` (`internal/live/stats.go:11`) already carries `CPUPercent`, `MemUsed`,
  `MemLimit`, `MemPercent`, the four rates and the sample time. Nothing new is collected.
- `live.Hub` keeps a 120-sample ring per container (`internal/live/hub.go:471`), fed for at
  most `MaxStatsStreams` (32) running containers plus the highlighted one. The history exists
  whether or not the Stats tab is open, so a row can draw it without opening anything.
- The list allocates columns by minimum width and drop priority
  (`internal/ui/list.go:47`, `layoutColumns` at `:540`). At 150 columns the seven container
  columns need exactly 80 content cells. There is no spare width.
- `sparkline` (`internal/ui/format.go:157`) scales to the largest value in the window and
  takes the last N samples. Five cells would show five seconds, not a shape.

## Goals / Non-Goals

**Goals:**

- A per-row shape that compares across rows and against a limit.
- A printed scale wherever a shape has no natural ceiling.
- No new engine request, field or retention window.

**Non-Goals:**

- Longer retention, persisted history, or history across a container restart.
- Daemon-level load, host load average, or alerts.
- A memory shape in the list (no width for it).

## Decisions

### D1: The shape lives inside the CPU cell

`CPU` becomes a 12-cell minimum holding the number, a space, and five blocks. A separate
column was rejected because each column also costs a two-cell gap; title-only was rejected
because the whole point is comparison between rows; "only when room is free" was rejected
because at 150 columns there is never room, so the feature would not appear on the desk's own
capture size.

The width arithmetic (`layoutColumns`, content width):

```
              content 80 (150-wide)                 content 60 (80/120-wide)
today         NAME12 IMAGE10 STATE10 CPU6 MEM8          NAME15 IMAGE13 STATE10 CPU6 MEM8
              STATUS12 PORTS10                         (STATUS and PORTS already dropped)
with CPU12    NAME12 IMAGE10 STATE10 CPU12 MEM8         NAME12 IMAGE10 STATE10 CPU12 MEM8
              STATUS12   (PORTS dropped)
```

At 150 columns PORTS gives way; it is already the first column the layout drops. At 80 and
120 no column is lost, but NAME and IMAGE lose the 3 cells each borrow today.

The number wins width. Compose the cell as the percentage plus whatever remains; draw no
shape when fewer than 3 cells remain. A value such as `12800.0%` takes the cell and leaves no
shape rather than being truncated to fit one. The cell stays right-aligned, so the shape ends
at the column edge.

### D2: CPU uses a fixed 0 to 100% axis in both places

100% means one core, the unit the Stats view already prints. A host-wide axis (cores × 100)
would flatten a one-core container on a many-core host; a per-window maximum, which is what
the code does now, is not comparable between rows. Above 100% the shape stays at full height
and the number carries the true value.

Alternative: a logarithmic axis. Rejected as harder to read at a glance than five blocks.

### D3: Memory is drawn as a percentage of the container's limit

The current memory sparkline plots absolute bytes against its own peak, so a slow leak reads
as a flat line. `MemPercent` is already in the sample. When the daemon reports no limit
(`MemLimit == 0`), fall back to the window maximum and print "no limit" beside the shape.
When there is a limit, print the peak percentage.

### D4: Network and disk keep their own scale, with a printed peak

There is no natural ceiling for a rate. Sharing one axis between receive and transmit (or
read and write) would make the smaller direction disappear whenever the larger one is busy.
Each series keeps its own scale, and the view prints the peak of the window as the anchor.

### D5: The list buckets the ring by maximum

120 samples into 5 cells, taking the maximum of each bucket, so a burst in any bucket still
shows. Taking the last 5 samples would show five seconds; averaging would hide bursts.

### D6: Zero draws blank

With a fixed axis, the lowest block is 1/8 of full height and would make an idle container look
loaded. Zero draws a space; any positive value keeps the normal ramp.

### D7: No new data path

The list and Stats read `Hub.StatsHistory`. The per-frame cost is one copy of at most 120
values per visible running row. If profiling shows allocation churn, fill a reusable buffer
instead of returning a slice; that is an implementation detail, not a spec change.

## Risks / Trade-offs

- **PORTS disappears at 150 columns** -> it is already the first column to drop, and Info still
  lists the ports. Update the README and the captures.
- **Image names lose 3 cells at 80 and 120** -> the name keeps 12 cells, and the image is the
  second clue after the name.
- **Two containers above 100% draw the same shape** -> the percentage is printed and the README
  states the unit.
- **An idle container draws a flat line** -> that is the truth; the peak label carries the
  magnitude.
- **Network and disk rows remain incomparable across containers** -> only CPU and memory claim
  a shared axis; the printed peak is the anchor for the rest.
- **Containers beyond the 32-stream cap show no shape** -> the cell already says `n/c`.
- **Captures and layout tests change** -> recapture `docs/screens/07-stats.txt` and the desk
  captures, and update the README table.
- **Redraw cost** -> one bucketed pass over 120 values per visible running row; well inside the
  50 ms frame tick.

## Migration Plan

None. No data, API or configuration change; reverting the UI commit restores the old drawing.

## Open Questions

- Whether the CPU header should spell the axis out (`CPU 0-100`) or leave it to the README and
  the Stats label. This does not change the required behavior.
