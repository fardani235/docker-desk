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

## Decisions made during implementation

Recorded where the code departs from, or settles something left open by, the text above.

### I1: The shape costs the list nothing but PORTS; the cell is 12, 10 or 6 cells

The width arithmetic in D1 counts the pane's inside as content. The list also spends two cells
on the cursor gutter, so the real content width is 58 at 80 and 120 columns, 72 at 140 and 78
at 150, not 60 and 80. Measured against the code:

- At 150, PORTS is already not drawn today (seven columns need 80, the list has 78). With
  CPU 12 the six remaining columns need 74: nothing more is lost.
- At 80 and 120, five columns with CPU 12 need 60 and the list has 58: a fixed 12 would push
  IMAGE out, which the proposal and task 2.1 both rule out. At 140 it would push STATUS out.
- A health word widens STATE (`● unhealthy` is 11 cells), which moves every one of these
  thresholds. QA found the first version of this rule, which ignored health, dropping IMAGE
  at 80 and 120 columns as soon as one container was unhealthy.

So the column minimum is 12, as specified, and `containerColumns` decides the CPU cell and the
STATE form together, against the list as it is with the bare six-cell number:

1. 12 cells (five of shape), if the list keeps every column and the same STATE form;
2. else 10 cells (three of shape), on the same condition;
3. else 12, then 10, at the cost of PORTS only — the column D1 names as giving way;
4. else 6 cells: the number alone, as before this change.

The result is what D1 promised and a little more: no column lost at 80 and 120 (NAME 12,
IMAGE 10), only PORTS ever gives way, and the full health word is never traded for the shape.
`TestCPUShapeCostsTheListNothing` holds this at every width from 0 to 240 for every health.

The price is that some rows show no shape. With an unhealthy container at 80 or 120 columns
the list is one cell short of the narrow cell, and the number is drawn alone: there, the
choice is between the shape and the IMAGE column, and the design chose IMAGE. The same
happens in a few width bands where the shape would cost STATUS (for example 90 to 93 and 134
to 139 columns without health). The Stats tab draws the shape at every size.

Spare width is not protected, only columns: where NAME, IMAGE and STATUS borrowed cells
beyond their minimum, the shape takes them first, as D1 says. At 140 columns NAME goes from
13 cells to 12, which cuts a 13-character name (`old-migrati…`);
`TestSelectionSurvivesRefreshAndDropsVanishedObjects` looked for that name in full and now
accepts the cut form.

Rejected: a fixed 12 (loses IMAGE at the two most common sizes); a fixed 10 (the five-cell
shape would not appear at the desk's own capture size); taking the missing cell from MEM,
whose widest ordinary value is 7 of its 8 cells (a second column changing width for the
shape, and `100.0MiB` is 8).

### I2: The number keeps six cells; the shape is 5 (or 3) cells for every row

D1's rule is implemented as: shape cells = min(cell − 6 − 1, cell − number − 1), none below 3.
Every row whose number fits six cells gets the same shape width, so numbers and shapes line
up down the list. D1's example is one off against its own rule: `12800.0%` is 8 cells and
leaves 3 of 12, so it draws a three-cell shape. The rule (and task 2.2) wins over the example.
In the 10-cell cell a number of 7 cells or more (`1000.0%`) leaves no shape.

### I3: Zero draws blank on both scales

D6 argues from the fixed axis; the proposal says it without qualification. One drawing
function serves both the fixed and the auto-scaled path, and zero is a space in both, so an
idle network direction is not a row of low blocks either. The printed peak (`peak 0B/s`)
says why the row is empty. A NaN or a negative value also draws a space, an infinity a full
block, and neither is used as a scale.

### I4: A printed peak is the peak of what the shape draws

A pane narrower than the 120-sample history draws the newest samples, one per cell. Every
peak in Stats (CPU, memory, and the four rates) is taken over exactly those samples, per the
scenario "each shape prints the peak rate of the window it covers" — not over the whole
history, as the CPU peak was before. The four rate peaks sit on the shape rows, left of the
shape, so the shapes still end at the same right edge as CPU and memory and one column is
one moment in all six. They are therefore shown when the shapes are (pane height 12 and 15),
as before.

### I5: Without a limit the memory line prints the peak as an amount

`MEM 684MiB   peak 700MiB   no limit: own scale` — no `/ 0B` and no `0.0% of limit`, which
read as figures; short enough for the 60 cells the Details pane has at 80 and 120 columns. Real daemons report the host's memory as the limit of an
unlimited container, so this path is for the daemons that report zero.

### I6: The open question

The CPU header stays `CPU`. The axis is said in the Stats view and in the README.

### I7: The fake daemon can report a memory limit

`fakeengine.ContainerSpec.MemLimit` (test and sandbox only): 0 keeps the host's memory, a
positive value is the limit, a negative value reports none. Needed by task 3.2's test.

### I8: Memory is drawn against the limit that is printed

Task 3.2 says "from `Sample.MemPercent`". The shape and the peak are computed as
`MemUsed / limit` with the newest sample's limit, which is the same number whenever the limit
did not change in the window. When it did (`docker update`, or a limit appearing), the stored
percentages are against different limits: memory from before a limit existed would draw as
zero, and the peak would be a percentage of a limit that is no longer the one on the line.

### I9: Figures from the daemon are not trusted (security review)

A remote daemon controls the statistics stream. Found by the security review and fixed here:

- A counter jump over a nanosecond gives a rate beyond `int64`; the new peak label printed it
  as `-/s`. `humanRate` now clamps before converting and prints `9.2EB/s`.
- The no-limit memory peak converted a float back to `uint64`, out of range near the top;
  it is now taken over the integers.
- A percentage beyond 99999.9 prints `>99999%`, and one that is not a number prints `?` with
  no shape, for CPU and memory alike: a 33-digit figure lost its unit and pushed the axis
  legend off the line.

Not fixed here, because they are in the data path this change does not touch (see the
proposal: "No engine, daemon or data-model change") and both predate it:

- `live.Derive` accepts any positive interval between two samples, so a daemon can amplify a
  rate by 1e9 with two timestamps a nanosecond apart, and fill the 120-sample ring in less
  than a second. One such sample flattens an auto-scaled network or disk shape for as long
  as it is in the window; the printed peak now says why. A floor on the interval is the fix.
- A stream is called stale by the daemon's own `read` timestamp, so a far-future timestamp
  keeps a stalled row from ever showing `?`. Stamping samples at receipt is the fix.
