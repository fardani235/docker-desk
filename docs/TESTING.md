# How Docker Desk is proven — without touching your containers

The constraint was: prove that a tool which stops, kills and deletes things works, **without
ever mutating the containers that actually exist on this machine**. This file says how that
was done, what was measured, how to repeat it, and — just as important — what is *not* proven.

## The short version

| What | With | Real daemon involved? |
| --- | --- | --- |
| Every rule about what may be changed, and how | pure planner tests | no |
| Every request the desk can send | Docker's own client library against a fake daemon | no |
| The fake daemon itself | the real `docker` CLI driving it, 70 assertions | no |
| Every key, pane and dialog | the UI model driven key by key; the fake's request log is the witness | no |
| Responsiveness under a log flood | model-level and real-binary measurements | no |
| The real program, end to end, including the shell hand-off | the binary on a pseudo-terminal with a terminal emulator | no |
| That it reads a real engine correctly | the engine layer, then the whole program, in read-only mode | **yes — `GET`/`HEAD` only, enforced** |
| That nothing on the real engine changed | before/after comparison of every container, image, volume and network | read-only |
| Remote daemons over TCP and TLS (round two) | the client library and the real binary against the fake daemon on a loopback port, with real certificates | no |
| Remote daemons over SSH (round two) | the real `ssh` client through a real `sshd` on a loopback port to the fake daemon's socket | no |
| The Docker context store and TLS rules (round two) | a context written and used by the real `docker` CLI, then read by the desk | no |
| Themes (round two) | every frame compared across themes; contrast computed; the real binary's colour output | no |
| Container processes (round six) | engine and fake-daemon tests of `/top`; UI lifecycle tests counting `/top` requests; the real binary on a pseudo-terminal | no |
| Disk accounting (round five) | pure accounting tests; the real binary's totals against the real `docker system df` on the fake | opt-in, read-only: once |

`go test ./...` runs 399 tests and subtests — 198 tests, the rest their sub-cases. (Round one
ended at 194 in all.) Two are opt-in and skipped by default. Twelve tests need a real `sshd`
and skip themselves on a machine without OpenSSH's server; on this one none was skipped, and
`DOCKER_DESK_REQUIRE_SSHD=1` turns such a skip into a failure, so that a helper that quietly
stopped working cannot hide behind a green run. Everything passes with and without the race
detector. Packages run in parallel by default; the end-to-end tests wait a few seconds for a
screen to settle, and under that load one can time out while passing alone. For one run with
every package green, use `go test -p 1 ./...`.

The remote transports and the themes have [their own section](#round-two-remote-daemons-and-themes)
below; so do [image findings](#round-four-image-findings) and [Space](#round-five-space). At
the end of round five, `go test ./...` passes 486 tests and subtests, with four opt-in
real-daemon tests skipped.

## Why a fake daemon, and why it can be trusted

`internal/fakeengine` is an in-memory Docker Engine that serves the real Engine HTTP API on a
unix socket. The desk talks to it through the same client library, the same code path, as it
talks to a real daemon — so request encoding, response decoding, the multiplexed log framing
and the hijacked exec connection are all exercised for real.

A fake written alongside the code it tests can agree with that code and still be wrong. It is
therefore checked from both directions:

1. **Docker's client against the fake.** `make crosscheck` runs the real `docker` CLI against
   the fake and asserts on the results: `ps`, `inspect`, `stop`/`start`/`pause`/`kill`/`rm`,
   `events`, `logs -f`, `stats`, `exec`, `exec -it` on a pty, `pull`, `rmi`, volumes,
   networks — including the refusals ("container is running", "volume is in use", "has active
   endpoints", "pre-defined network"). 61 assertions.

   The script cannot reach the real daemon: every `docker` invocation carries an explicit `-H`
   to a socket in a private temporary directory, `DOCKER_HOST`/`DOCKER_CONTEXT` are unset
   first, and it aborts before any mutation unless the server on that socket identifies itself
   as the fake.

   The first run of this script found a real protocol error in the fake (how a process that
   cannot start is reported — see the journal, §4). That is the point of having it.

2. **The desk against Docker's server**, read-only (below).

And the request *encoding* is not ours at all: it is the Moby client's, the one the CLI uses.

## Nothing in the test suite can mutate a real daemon

This is enforced, not promised:

- Every test package that builds an engine calls `engine.InstallTestGuard()` in `TestMain`.
  After that, `engine.New` refuses a read-write connection to any socket outside the system
  temporary directory (`TestGuardRefusesRealSockets`), and `DOCKER_HOST` is pointed at a path
  that cannot exist.
- The same guard covers the ways in that round two added. A TCP address may be opened
  read-write only if the fake engine itself is listening on it — it registers the address when
  it opens the listener (`TestGuardAllowsOnlyTheFakesOwnListeners`). An SSH tunnel may be
  opened only to a remote socket under the temporary directory: the tunnel's *local* end is
  always there, so without that check a tunnel would have been a way around the first rule
  (`TestGuardRefusesTunnelsToRealSockets`).
- The two tests that do visit a real daemon are opt-in (`DOCKER_DESK_REAL_HOST=…`) and open it
  with `ReadOnly: true`. In read-only mode a hook on the HTTP client rejects every request
  that is not `GET` or `HEAD` before it is written to the socket. The test proves the hook
  first, by aiming a `DELETE` at a name that cannot exist.
- The end-to-end harness starts the binary with a minimal environment; your `DOCKER_*`
  variables are never inherited. Since round two that environment also names a daemon that
  cannot exist and a Docker configuration directory that does not: a launch that forgot to say
  which daemon it wants fails, instead of finding yours through your Docker context.

## The safety properties, as tests

All in `internal/ui/safety_test.go` unless noted. The witness in each case is the fake
daemon's request log — what actually arrived — not the UI's opinion of what it did.

- **`TestNoSingleKeystrokeMutates`** — for each of the 18 confirm-tier and typed-tier actions
  (start, stop, restart, pause, unpause, kill, remove container, remove image, untag image,
  remove volume, remove network, connect, disconnect, stop project, remove project, prune
  images/volumes/networks):
  1. the action key alone sends nothing and opens a dialog showing the title, the object, the
     effect and the daemon endpoint;
  2. Esc sends nothing and leaves no job;
  3. for `y` confirmations, Enter, space, `Y`, other letters and Tab send nothing; for typed
     confirmations, Enter on empty input and a mistyped word send nothing and the dialog says
     so;
  4. the deliberate input sends exactly the announced request(s), none carrying `force`.
- **`TestEveryActionKeyIsCovered`** — an action added to the desk without a row in that table,
  or not marked as mutating, fails the build's tests.
- **`TestBlockedDeletionsCannotBeConfirmed`** — ten in-use cases (running and paused
  containers; images used by running and by stopped containers; volumes; networks, including
  one referenced only by stopped containers; a predefined network; a running compose project):
  the dialog says what uses the object, offers no input, and no key proceeds.
- **`TestConfirmationIsBoundToTheObjectItShowed`** — the list is reshuffled under an open
  confirmation and the highlight is even moved elsewhere; confirming acts on the object the
  dialog named.
- **`TestPruneShowsTheExactSetAndDestroysOnlyThat`** and, at the planner level,
  **`TestPruneDeletesExactlyTheListedSet`** — a volume created after the preview survives the
  prune; exactly one `DELETE` per listed object is sent; nothing resembling a prune endpoint.
- **`TestListedObjectThatBecameInUseIsRefusedAndTheRestContinue`** (`internal/plan`) — the
  daemon's refusal is recorded for that object, it is not deleted, the others are.
- **`TestNetworkPruneKeepsNetworksOfStoppedContainers`** — the conservative in-use rule.
- **`TestProjectRemoveTouchesOnlyItsContainers`** — only container `DELETE`s; networks and
  volumes counted before and after.
- **`TestReadOnlyDisablesEveryAction`**, **`TestReadOnlySendsNothing`**,
  **`TestReadOnlyCoversEveryMutation`** (`internal/engine`, by reflection over the interface),
  and **`TestReadOnlyFlag`** (the real binary: every request it sent was `GET`/`HEAD`).
- **`TestNeverForces`** (`internal/engine`) — calls every mutating method and reads the
  queries that went over the wire.

- **`TestAnswersToAbandonedRequestsDoNothing`** — the gaps between asking the daemon and
  getting the answer: a form cancelled while its check was in flight is not submitted; a prune
  preview being recomputed cannot be confirmed; a late confirmation does not replace another
  overlay; and keys typed for something else — a filter word containing `y`, Enter in a
  picker, `t` followed at once by `y` — cannot confirm a dialog that opens late.
- **`TestConfirmationsMustBeReadFirst`** — within the arming delay `y`, the typed word and
  Enter on the pre-filled shell form are ignored (and early text is not kept); afterwards they
  work; Esc is never delayed.
- **`TestNothingActsWhileTheDeskCannotBeDrawn`** — in a too-small terminal sixteen keys send
  no request at all and change no state; a dialog open when the window shrinks cannot be
  confirmed and is back, unconfirmed, when it grows.
- **`TestActionMenuActsOnTheObjectItNames`** — the highlight is moved, and the object removed,
  under an open menu.
- In `internal/plan`: **`TestReferenceMovedAfterConfirmationIsRefused`**,
  **`TestUntagThatWouldNowDeleteIsRefused`**,
  **`TestPruneDoesNotUntagAnImageThatBecameInUse`**,
  **`TestVolumeRecreatedAfterConfirmationIsRefused`** — the name-pinning checks, each asserting
  that zero mutating requests were sent.

**Do these tests have teeth?** They were checked by breaking the code on purpose. Three of the
review fixes were taken out one at a time: without "a key drops the pending action" the filter
test fails with "the confirmation opened under the filter"; without the too-small guard the
fake's log shows a real `POST …/stop`; with the menu re-reading the highlight the plan targets
the wrong container. And for the original rules: Making Enter
count as consent fails `TestNoSingleKeystrokeMutates/stop` with "1 mutating request(s) reached
the daemon"; accepting a prefix of the confirmation word fails `…/remove_volume` the same way.
(Both changes were reverted.)

## The independent review

After the suite was green, the code between a key press and a mutating request was given to a
separate reviewer, with the rules it must obey and nothing about why it was believed to obey
them, and asked for concrete sequences that break a rule. It found eight things worth fixing —
the most serious being a confirmation that could be confirmed by keys typed for something
else, and dialogs that stayed live in a terminal too small to draw them. All are fixed and
have tests; the list, with what was kept as it was and why, is in
[DECISIONS.md](DECISIONS.md#b30--an-independent-review-of-the-mutation-path-before-calling-it-done).

It also recorded what it examined and found sound: Enter never confirms a `y` dialog; the
typed tier needs an exact match; blockers are enforced three times over; no force option is
set anywhere; no prune endpoint is called; project removal emits only container removals;
read-only mode covers every mutation and exec.

The review read code; it ran nothing against any daemon.

## Responsiveness: measurements

All figures are from this machine (4 cores, Linux), with the fake daemon in the same process
or on the same host. They are evidence that the bounds hold by design, not benchmarks to
compare across machines.

**Model level** — `TestFloodDoesNotStarveTheDesk` (`internal/ui/responsive_test.go`). One
container floods its log while nine statistics streams and the event stream run, at the
production frame interval of 50 ms.

| Measured | Result | Bound asserted |
| --- | --- | --- |
| Log lines reaching the desk | ≈ 300,000 per second | ≥ 50,000 for the test to mean anything |
| Frames rendered in 1.5 s | 29 | ≤ 1.5 s ÷ 50 ms + 3 — the frame rate, not the line rate |
| Messages through the UI queue in 1.5 s | 29 | ≤ frame ticks + 30 — i.e. no stream data in the queue |
| Key → new state + full redraw | p50 0.7 ms, p95 1.5 ms, max 2–4 ms | < 100 ms |
| Log buffer after the flood | exactly 5,000 lines | = 5,000 |
| Statistics history per container | ≤ 120 samples | ≤ 120 |

Related: `BenchmarkFrame` — one full redraw at 180×50 while ingesting 200,000 lines/s costs
about 0.66 ms. `BenchmarkLineWriter` — splitting and sanitising log output runs at about
3 million lines per second. `TestEventBurstCausesBoundedRefreshes` — 101 events cause one or
two list requests. `TestIdleDeskDoesNotRedraw` — with nothing streaming, 50+ frame ticks render
zero frames. `TestLongLinesAreBounded` — a 3 MiB line with no newline is split into 2 KiB
pieces.

**Real binary through a real pseudo-terminal** — `TestResponsiveUnderFlood`
(`internal/e2e`). The program runs as a separate process; Tab is pressed 40 times and the time
until the emulated screen shows the focus on the next pane is measured.

| Measured | Result | Bound asserted |
| --- | --- | --- |
| Lines written by the container | ≈ 199,000 per second | — |
| Lines ingested by the desk (from its own counter) | ≈ 196,000 per second | ≥ 50,000 |
| Key → visible on screen | p50 ≈ 12 ms, p95 ≈ 26 ms, max ≈ 27 ms | p95 < 100 ms |

Under the race detector these two timing figures are logged rather than asserted. In the
model-level test, stream ingestion itself runs an order of magnitude slower, so the "≥ 50,000
lines/s" precondition can fail; the frame, queue and buffer bounds are still asserted. In the
real-binary test the program is built without the detector, but the harness measuring it — the
fake daemon generating the flood, the terminal emulator, the polling loop — is slowed several
times over while competing with the other test binaries for four cores, and the latency it
reports (p95 around 100 ms in such a run) is no longer the desk's.

## End to end: the real program on a pseudo-terminal

`internal/ptyscreen` runs a program on a pty and keeps an emulated screen of what it draws;
`internal/e2e` uses it to drive the real `docker-desk` binary the way a person does. (Terminal
multiplexers were not available to the build session; this harness is what replaced them.)

`TestSession` is one continuous sitting, asserting on the screen and on the fake's request log
at each step: the five panes and the endpoint → moving through the kinds → filtering to a
container → `t` opens a confirmation and sends nothing → Enter is not consent → `y` → the
engine's events appear in the Events pane and the job in the Jobs pane → logs of the stopped
container → start it and follow → statistics → inspect → pull an image as a background job
while navigating elsewhere → prune with a preview, a scope toggle, a mistyped word and then the
real one → a refused removal → **the shell**: the terminal is handed over (the desk leaves the
alternate screen), keys reach the process, the container reports the terminal's real size, and
on `exit` the desk is back with the same filter, highlight and focus → help → quit, with the
alternate screen left.

Screens captured during that session are in [`docs/screens/`](screens/) — plain text, exactly
what the emulator showed. `make e2e` regenerates them.

Other end-to-end tests: the 80×24 layout and resizing down to "too small" and back; `NO_COLOR`
(no colour sequence in the entire output, focus still marked); `--read-only`; the daemon
stopping and restarting under a running desk; refusing to open without a daemon, and with a
remote endpoint (the alternate-screen sequence never appears in the output); quitting with a
job running; and `make sandbox` as documented.

The shell's terminal handling has its own pseudo-terminal tests (`internal/shell`): raw mode
during the session, the exact terminal modes restored afterwards (compared field by field),
resize propagation, Ctrl-C delivered to the remote process, the container dying mid-session,
the daemon going away mid-session, a shell that cannot start, a daemon that never starts the
process (bounded wait), the local escape (Ctrl-] three times), `SIGTERM` ending the session
cleanly, terminal modes switched off afterwards, and — the subtle one — that no reader is left
behind to swallow the first key typed back at the desk.

## The real daemon: looked at, never touched

Two opt-in checks talk to the real engine, both read-only:

```sh
make real-readonly-check     # the engine layer: list, inspect, logs tail, stats, events
DOCKER_DESK_REAL_HOST=unix:///var/run/docker.sock \
  go test ./internal/e2e/ -run TestRealDaemonReadOnlyTour -count=1 -v -show-screens
```

The first found three things about real data that changed the code (journal, §3). The second
runs the real binary with `--read-only` against the real daemon and visits every kind, every
Details tab, the Events and Jobs panes and the help, pressing every mutating key on real
objects along the way — each is answered with "Read-only mode… Nothing was sent to the
daemon". On this machine it showed the two real containers with live CPU and memory for the
running one, three images, one volume and four networks; the `minikube` network was shown with
one container although its only container is stopped, which is the conservative rule at work.

**Before and after.** A snapshot of the real daemon was recorded before the first line of code
was written and again after all of the above:

| Compared | Fields | Entries | Result |
| --- | --- | --- | --- |
| Containers | full ID, name, image, state, creation time | 2 | identical |
| Container state | full ID, status, started-at, finished-at, restart count | 2 | identical |
| Images | full ID, repository:tag (including intermediate) | 3 | identical |
| Volumes | name, driver | 1 | identical |
| Networks | full ID, name, driver | 4 | identical |

The running container's started-at is unchanged, its restart count is unchanged, and it has no
exec sessions. To repeat it on your own machine, record the output of these before and after
and `diff` them:

```sh
docker ps -a --no-trunc --format '{{.ID}} {{.Names}} {{.Image}} {{.State}} {{.CreatedAt}}' | sort
docker inspect --format '{{.Id}} {{.State.Status}} {{.State.StartedAt}} {{.State.FinishedAt}} {{.RestartCount}}' $(docker ps -aq) | sort
docker images -a --no-trunc --format '{{.ID}} {{.Repository}}:{{.Tag}}' | sort
docker volume ls --format '{{.Name}} {{.Driver}}' | sort
docker network ls --no-trunc --format '{{.ID}} {{.Name}} {{.Driver}}' | sort
```

## Round two: remote daemons and themes

### The principle: real protocols, fake daemon

The daemon at the far end is always the fake. Everything *between* the desk and it is real
wherever a real implementation exists on the machine:

| Between the desk and the fake daemon | Is it the real thing? |
| --- | --- |
| TCP | yes — a loopback socket |
| TLS | yes — Go's TLS on both ends, a throwaway CA, a server certificate, a client certificate the server requires |
| The ssh client | **yes — `/usr/bin/ssh`**, started by the desk with the command line it uses in production |
| The SSH server | **yes — `/usr/sbin/sshd`**, unprivileged, on a loopback port, with its own host key and one throwaway client key (`internal/sshtest`) |
| The Docker context store | **written by the real `docker` CLI** (`docker context create … --docker host=…,ca=…,cert=…,key=…`) |
| The network | no — everything is on one machine |
| The remote Docker daemon | no — the fake, as in round one |

The throwaway `sshd` accepts public-key logins with the throwaway key only, for the account
running the tests, with no terminal and no agent or X11 forwarding; the client is run with a
configuration file of its own (`-F`), so neither `~/.ssh/config`, nor the agent, nor any real
key or `known_hosts` is read or written. It lives for the duration of a test. Tests that need
it skip themselves where OpenSSH's server is not installed.

### What is proven, by layer

**Resolution and parsing** (`internal/dockerctx`). `TestResolve` — 20 cases of precedence:
both flags, `--context default` not getting past `DOCKER_HOST`, the CLI's
`tcp://localhost:2376` when TLS is asked for and nothing is named, no home directory, control
characters in an endpoint (from the environment and from a context file) refused rather than
printed. `TestResolveTLS` — 15 cases of where TLS settings come from, including "any non-empty
`DOCKER_TLS_VERIFY` counts", "a certificate without its key is left out", "verifying without a
CA is an error", "a context ignores the environment" and "half a key pair in a context is
still TLS, never plain TCP". `TestTarget` — 11 endpoints that parse and 28 that must not:
hosts and users `ssh` would read as an option, plainly and percent-encoded; socket paths with
`${VAR}`, `%` tokens, spaces and escape sequences; hosts with shell metacharacters.
`TestLink` — the tag for each kind of endpoint, and the port that will be dialled.
`TestClassifyTCP` (14 failures), `TestCheckTCP` — each named for what it is, with a hint that
fits where TLS was configured.

**The client library over TCP and TLS** (`internal/engine`). `TestOverTCPAndTLS` — requests, a
long-lived event stream, a mutation and the hijacked exec, over plain TCP and over mutual TLS.
`TestTLSIsActuallyEnforced` — without TLS, without a client certificate, trusting another CA,
or holding a certificate from another CA, the same port lets nothing in; so the passing cases
are not passing by accident. `TestTLSMaterialIsCheckedAtConstruction`.
`TestAttachIsBoundedOverTLS` — a peer that accepts and then says nothing cannot hold a shell's
start beyond its deadline. `TestErrorsNameTheDaemonNotTheTunnel`.

**The tunnel, against a stand-in ssh** (`internal/sshtunnel`). The test binary re-executes
itself as "ssh": it takes ssh's command line, forwards, and fails the ways ssh fails. This
makes every path of the supervisor run on any machine: the exact command line
(`TestCommandLine`), forwarding, ssh's own words on failure and no retry behind the operator's
back, a bounded wait, an immediate failure when the forwarding cannot be set up, interruption,
nothing left behind, reconnection, "keeps trying and says why", batch mode on every
reconnection, `Close` in every state. And, from the review: `TestCheckDestination` (5
destinations that may reach ssh, 20 that may not) and `TestUnsafeDestinationNeverReachesSSH`
(ssh is not started at all, and the same holds for a temporary directory ssh would expand);
`TestBatchRunsHaveNoTerminal` (a reconnection and the remote probe lead a session of their
own; the interactive first connection does not); `TestSSHThatPredatesAnOption`;
`TestSSHThatGoesToTheBackground`; `TestHintsFitTheFailure`.

**The tunnel, with the real ssh and a real sshd** (`internal/sshtunnel/real_test.go`).

- `TestRealSSH` — one tunnel, one login: ping, list 40 containers, a mutation and its event,
  **40 concurrent statistics streams**, an interactive shell; the local socket is `0600` in a
  `0700` directory; ssh was started once. The 40 is the point: it is four times what `sshd`
  allows per connection as *sessions*, and the reason the desk does not use
  `docker system dial-stdio` (DECISIONS R2).
- `TestRealSSHFailures` — a key the server does not accept; an unknown host key; nothing
  listening on the port. Each fails with ssh's sentence.
- `TestRealSSHExplain` — no socket at the path; a file that is not a socket; a socket in a
  directory the user may not enter; a socket the user may not open; a server that forbids
  forwarding; a socket nobody listens on; a server that runs no commands. Each gets the
  message DECISIONS R8 promises — one cause where one can be known, both where two cannot be
  told apart, all where nothing can be asked.
- `TestRealSSHReconnect` — the server and every connection it holds are killed; the tunnel
  reports why it is down; the server returns; the tunnel is back without being touched.

**The launch sequence, in process** (`cmd/docker-desk`). The program's own `run` with `--check`
— flags, resolution, transport, first requests, messages — for a local socket, TCP, TLS (two
ways in, six ways to fail), SSH (works; no socket; cannot log in; no ssh program; a daemon
that accepts and never answers; a socket path ssh would expand), and ten refusals.
`TestDefaultContextFollowsTheCLI`. `TestLaunchLeavesNothingBehind`.
`TestContextWrittenByDockerItself` is the cross-check on the re-implemented context store: the
real CLI writes the context and uses it against the fake, and the desk must then agree with
it. (The CLI's other rules the desk follows — the default port, the default context, the
default TLS host — were each checked by running `docker` against a closed loopback port and
reading where it said it could not connect.)

**The desk** (`internal/ui`). `TestRemoteDaemonIsAnnouncedEverywhere` — for five kinds of
endpoint: the header at three sizes, a confirmation, a form, the picker, the help, the
too-small screen. `TestLocalSocketLooksAsItAlwaysDid`. `TestRemoteTagIsNeverDropped` — six
endpoints at 80 columns, read-only, connected and disconnected: the tag, the flag, the state,
and both ends of the endpoint. `TestLongEndpointNeverHidesTheTag` — a 90-character endpoint.
`TestLongContextNeverHidesTheTag`. `TestFallenTunnelExplainsItself`.
`TestConfirmationsFitTheSmallestTerminal` — nine confirmations at 80×24, on a local socket and
on a long remote endpoint with a long context name: the box fits, the daemon is shown in full,
the prompt and keys are on screen, what is typed is visible, and every listed object can be
scrolled to.

**The real binary on a pseudo-terminal** (`internal/e2e/remote_test.go`).

- `TestRemoteOverTCP`, `TestRemoteOverTLS` — the tag; live statistics; stop a container through
  its confirmation and see the engine's events; a shell; the daemon stopping and returning;
  and, for TLS, the same daemon refused without certificates before anything is drawn.
- `TestRemoteOverSSH` — the launch says it is opening a tunnel, on the ordinary screen; the
  desk shows `[ssh]`; exactly one ssh process; logs follow; a stop and its events; a shell;
  then the `sshd` is killed: `DISCONNECTED`, "The ssh link to … is down — retrying", the desk
  still navigable; the `sshd` returns and the desk reconnects by itself; after quitting, no ssh
  process, no socket, no directory.
- `TestSSHAsksOnTheTerminalBeforeTheDesk` — the client key has a passphrase. ssh asks for it
  on the ordinary screen; the test types it; the desk opens. Then the link is dropped: the
  desk says `Permission denied`, and the raw output contains the prompt exactly once.
- `TestJumpHostNeverAsksUnderTheDesk` — the review's scenario: the target is behind a jump
  host and both logins need the passphrase. Two prompts before the desk opens; the link is
  dropped and restored; four seconds of reconnection attempts later there has been no third
  prompt, the desk still navigates, and `q` quits it.
- `TestSSHFailuresDoNotOpenTheWorkspace`; `TestCtrlCWhileSSHConnects` (exit status 130, and the
  ssh stand-in — which ignores the terminal's own interrupt — ended by the desk);
  `TestHangUpCleansUp` (`SIGHUP`: exit status 0, no ssh, an empty temporary directory);
  `TestKilledDeskTakesItsSSHAlong`.

Screens from these runs are in [`docs/screens/`](screens/): `19` to `23`.

### Themes

- `TestAThemeChangesColourAndNothingElse` — one unmoving desk is drawn in each of the ten
  themes: all five kinds at 140×40 and 80×24, and a refused deletion. With colour stripped,
  every frame is identical to the `dark` one, cell for cell. With colour kept, each theme uses
  at least six distinct colours and no two themes the same set; `mono` uses none.
- `TestDefaultThemeIsTheOriginalPalette` — the seven original colour values.
- `TestThemesAreLegible` — contrast ratios computed as WCAG defines them, against the
  background each palette is meant for: text ≥ 3:1, unfocused borders ≥ 2:1, highlighted row's
  text ≥ 4.5:1 on the highlight, highlight ≥ 1.4:1 against the page. This test changed several
  palettes (DECISIONS T4).
- `TestThemesWithoutColour` — with no colour, all ten themes emit the same bytes, and the
  focus border, the `◆`, the `▸` and the spelled-out states are all there.
- `TestThemeKeyCycles` — the order, the wrap-around, the status line; a letter in the filter;
  nothing under an overlay; bound to no action; no request sent.
- `TestThemes` (the real binary) — with no setting, the original 256-colour accent and a
  reverse-video highlight and not one 24-bit sequence; with `--theme dracula` on a 24-bit
  terminal, Dracula's accent and selection colours; after `T`, Nord's; `DOCKER_DESK_THEME`;
  an unknown name refused before the alternate screen.

### Do these tests have teeth?

Checked by taking things out, as in round one:

- Without the parent-death signal, `TestKilledDeskTakesItsSSHAlong` fails with "ssh (pid …)
  outlived the desk that was killed". (Its first version *passed* without it — the harness was
  hanging up the terminal. See the journal, §16.)
- With a reconnecting ssh left attached to the terminal, `TestJumpHostNeverAsksUnderTheDesk`
  fails with "ssh asked 1 more time(s) after the desk had opened".
- With only `:` and `\` refused in a socket path — the first version's rule —
  `TestTarget` accepts `ssh://evil.example/${AWS_SECRET_ACCESS_KEY}`, its percent-encoded
  form, `%i`, a space and an escape sequence, and fails on each; `TestCheckDestination`
  likewise.
- With the confirmation laid out by the old rule, `TestConfirmationsFitTheSmallestTerminal`
  fails for five dialogs — two of them on a *local* socket, which is the overflow that predates
  round two.
- With the attach left to the library's own dial, `TestAttachIsBoundedOverTLS` does not
  return; the run is ended by the test timeout.
- The remote tag being truncated in a confirmation is how `TestRemoteOverSSH` failed the first
  time it was run; `TestLongEndpointNeverHidesTheTag` was written from that failure.
- The data race between ssh's messages and the program's own was found by the detector in
  `TestCheckOverSSH`, not by reading.

All of the above were restored afterwards; the suite was then run in full, with and without
the race detector.

### The independent review

The new code was given to a separate reviewer with ten rules and no account of why it was
believed to obey them. Unlike round one's, this review *ran* things — scratch tests kept
outside the repository, against the fake daemon, a throwaway sshd, and the `docker` CLI
pointed at listeners of its own. It came back with sixteen findings. Two were serious: the
ssh started for a jump host asking for a passphrase underneath the running desk, and ssh
expanding environment variables into a socket path that it then sends to the server. Both
rest on behaviour of OpenSSH that I did not know, which is the point of asking someone else.

Everything it found was fixed, each fix with a test that replays the reviewer's input —
except two points that were kept, with the reason written down. The table is in
[DECISIONS.md, R13](DECISIONS.md#r13--an-independent-review-of-the-new-ways-in), with what
the review examined and could not break, and what it did not examine.

The fixes themselves have not been reviewed by anyone but their author.

## Round four: image findings

The analyser is pure code over a byte stream, so most of it is proven without a daemon:
`internal/forensics/fixture` writes archives in both layouts a daemon produces, from a short
description, and the tests feed them to `forensics.Analyse`. The fixture's demo image is also
what the fake daemon serves for `shop/api:dev`, so the UI and end-to-end tests see the same
bytes.

| Property | Test |
| --- | --- |
| A credential added in layer 2 and deleted in layer 3 is reported as still in the image bytes, with layer, instruction and masked evidence — in the classic and the OCI layout | `TestDeletedSecretIsStillInTheImageBytes` |
| Both layouts, and manifest-first versus manifest-last order, give the same findings; every layer hashes to its diff ID | `TestBothLayoutsSayTheSame` |
| A present SBOM is one line; a nested index that references absent manifests and attestation blobs is skipped, never fatal | `TestAttestationsAndAbsentBlobs` |
| Without `manifest.json`, `index.json` leads to the config and the layers | `TestIndexOnlyArchive` |
| When the history does not map onto the layers, no instruction is shown | `TestInstructionsAreOmittedWhenTheHistoryDoesNotMap` |
| Config, filesystem, binary and layer rules, each on bytes built to trigger it (ELF headers, Go build info, capability xattrs, whiteouts) | `TestConfigRules`, `TestFilesystemAndBinaryRules`, `TestLayerRules`, `TestPackagedExamplesAreHints` |
| A secret's value prints as `[masked]` in every fmt verb and in JSON; only `Reveal` returns it | `TestSecretsNeverPrint` |
| Broken, truncated and empty input fails in the desk's own words, quoting nothing | `TestBrokenInputFailsInItsOwnWords` |
| Cancellation stops the read; progress counts every byte; bounds are noted, and rules that need complete data decline | `TestCancellation`, `TestProgressAndBounds`, `TestPerRuleCap` |
| The live join: privileged (as root, from the desk), host network, published ports, unpinned and moved tags (both directions), no digest | `TestLiveFindings` |
| Exporting through a read-only engine sends no mutating request and carries the platform | `TestReadOnlyExportsAnImage` (engine) |
| The tab renders and scrolls at 80×24, 120×30 and 120×40 with every frame exactly the terminal's size | `TestFindingsTabRendersAndScrollsAtBothLayouts`, and the existing `TestFrameGeometryAtEverySize`, which now opens the tab on every kind and size |
| A second open is drawn from the cache in the same frame, with no request and no job | `TestSecondOpenIsInstant` |
| One secret is revealed at a time and hides when the cursor moves, the order changes or the pane loses focus | `TestRevealIsOneAtATimeAndHidesWhenTheCursorMoves` |
| No secret in the job's title, status, log or error, in the status line, or in the job output dialog | `TestASecretNeverLeavesTheScreen` |
| Read-only mode completes the analysis and the live join with only GET requests | `TestFindingsInReadOnlyMode`; end to end, `TestImageFindings/25-image-findings-80x24` runs the binary with `--read-only` |
| The live half follows the daemon without re-analysing | `TestLiveJoinFollowsTheDaemon` |
| A remote image over the threshold waits for Enter; the analysis is a cancellable job; moving away cancels it | `TestRemoteLargeImageAsksFirst`, `TestAnalysisIsACancellableJob`, `TestMovingAwayCancelsTheRunningAnalysis` |

**Speed.** `BenchmarkAnalyse` (not part of `make test`) reads an archive of 2,000 plain-text
files: about 125 MB/s on this machine (4 cores, under load).

**Against the real daemon**, `make real-readonly-check` now also exports and analyses the
smallest image under 300 MB through a read-only engine (`TestRealDaemonExportReadOnly`). It
logs rule counts only. Run once during the build: Alpine 3, OCI layout, one layer, verified
against its diff ID — and it is how the `openssl.cnf` example password was found (DECISIONS
F13).

Screens: `docs/screens/24-image-findings.txt` (150×42) and
`docs/screens/25-image-findings-80x24.txt` (80×24, `--read-only`), captured by `TestImageFindings`
with nothing revealed.

## Round five: Space

The accounting is pure code (`internal/space`) over figures the daemon states, so most of it
is proven on small worlds built by hand; the fake daemon now models layers by chain ID, and
the real docker CLI was used to check that it reports them as Docker does.

| Property | Test |
| --- | --- |
| Chain IDs follow the OCI rule; the same layer on another base is another chain | `TestChainIDs` |
| History maps onto layers only by exact count (empty-layer entries skipped; a zero-sized layer that cannot be placed means no mapping) | `TestHistoryMapsOnlyByExactCount` |
| Shared bytes are grouped by the exact set of holders, each byte once | `TestSharedBytesAreListedOnce` |
| What a set frees: own layers, layers only the set holds, never a layer an outsider holds | `TestWhatASetFrees` |
| Layer sizes that do not add up to the daemon's are not used; the set figure becomes a floor from the daemon's unique sizes; an unread image makes every set a floor | `TestAnIndexThatDisagreesWithTheDaemonIsNotUsed`, `TestAnUnreadImageMakesSetFiguresAFloor` |
| `DiskUsage` decodes the account (all GETs, verbose); below API 1.52 it is marked derived and sums to the same totals | `TestDiskUsageAsTheDaemonStatesIt`, `TestLegacyDiskUsageIsMarkedDerived` |
| An ordinary container list never asks for sizes; `ContainerSizes` does, for all or for given IDs | `TestSizesAreOnlyMeasuredWhenAsked` |
| `ImageSizes` and `ImageLayers` (inspect and history, oldest first) | `TestImageLayersAndSharedSizes` |
| The four new methods are read methods; the wrapper still overrides all 18 mutations | `TestReadOnlyCoversEveryMutation` |
| The size format is go-units' `HumanSize`, the reclaimable column the CLI's | `TestCLISize` |
| `S` opens from every pane, keys never reach the panes behind, `S`/Esc restore focus, kind and highlight; S typed into a filter is a letter | `TestSpaceOpensAndClosesWhereItWas` |
| The view fits and scrolls at 80×24, 120×30, 120×40 and 200×50, every frame exactly the terminal's size, with a dialog over it too | `TestSpaceFitsAndScrolls` |
| The totals on screen are the daemon's, from one df request, with no writable-layer walk and no mutation; unique sizes plus the shared groups equal the daemon's image total | `TestSpaceTotalsAreTheDaemons` |
| An image whose layers are shared frees less alone than its size; "together" is exact and larger | `TestSharedImageFreesLessAloneThanItsSize` |
| Writable layers only after `m` — not on opening, not on `r`, not on the periodic refresh — as a job; both measurements cancel | `TestWritableLayersOnlyWhenAsked`, `TestSpaceMeasurementsAreCancellable` |
| Archive attribution from the cached report, no second export, no analysis started for this view | `TestArchiveAttributionReadsNoArchive` |
| A refresh that finds nothing changed ages nothing; a change makes everything older STALE; `r` makes the account current and leaves the old measurement stale | `TestFiguresTurnStaleAfterAChange` |
| Enter goes to an image, a container, a volume; a filter that hid it is cleared | `TestEnterGoesToTheObject` |
| `d` and `X` open the desk's own dialogs, which state what they free (unique size; nothing for an untag; the set; the measured writable layer; the volume's size); the confirmed request is the only mutation and is not forced; no prune endpoint | `TestSpaceReclaimUsesTheExistingDialogs`, `TestRemovalConfirmationStatesWhatItFrees`, `TestRemovalConfirmationWithoutAnAccountSaysSo` |
| Read-only: every figure and both measurements, no `d`/`X`/`b` in hints or help, the keys open nothing, only GET/HEAD | `TestSpaceInReadOnlyMode` |
| An older daemon's totals are labelled as the client library's sums | `TestSpaceOnAnOlderDaemon` |
| Build cache, engine: one `POST /build/prune`, no parameter by default and only `all=1` with all; the daemon's IDs and bytes; in-use kept; internal/frontend only with all; a refusal carries the daemon's words; read-only sends nothing | `internal/engine/buildcache_test.go`, `TestReadOnlySendsNothing`, `TestReadOnlyCoversEveryMutation` |
| Build cache, plan: one step of size 0, typed `prune`, candidates by scope and never in use, largest first, "nothing to prune" (with Tab's hint), no "exactly"; execution logs the daemon's report, names records also removed and records kept, fails with the daemon's message, escapes and bounds IDs | `internal/plan/buildcache_test.go` |
| Build cache, desk: `b` reads only `/system/df`; the preview lists every candidate, scrolls, escapes descriptions, never says the set is exact; Tab re-reads and clears the word, nothing confirms while recomputing; a wrong word sends nothing; `prune` sends one POST, the job shows the report and the account is read again (also after a refusal); `b` inside a dialog and in read-only mode opens nothing | `internal/ui/buildcache_test.go` |
| Build cache, real CLI: `docker builder prune` and `-a` against the fake — reclaimed bytes, deleted IDs, in-use kept | `scripts/cli-crosscheck.sh` |
| Build cache, end to end on a pty: `S`, `b`, `Tab`, `prune`, Enter — one `POST /build/prune?all=1`, the report in the job, the account read again; read-only `b` opens and sends nothing | `TestBuildCachePrune`, `TestBuildCachePruneReadOnly` (screens 62–64) |
| The containerd case — no layer sizes add up — is said, not guessed: `?` for group sizes, floors for sets | `TestSpaceWhenLayerSizesDoNotAddUp` |

**End to end**, `TestSpace` runs the binary at 120×40 and at 80×24 with `--read-only`, and
runs the real `docker system df` against the same fake: every size and reclaimable figure the
CLI prints is on the screen, character for character. It also opens a removal from the view
and checks the confirmation frees the unique size. Screens: `docs/screens/26-space.txt`,
`27-space-remove-frees.txt` and `28-space-80x24-read-only.txt`. Every other screen was
regenerated too, because the demo's images now have layers and new sizes.

**The CLI against the fake**, `make crosscheck`: `system df` (all four lines), `system df -v`
(shared and unique per image), `ps -s` (writable layer and virtual size) and `history` (an
empty-layer entry, and layer sizes). 70 checks pass.

**Against the real daemon**, `make real-readonly-check` now also runs
`TestRealDaemonDiskUsageReadOnly`: the account and every image's inspect and history, through
a read-only engine. Run once during the build, against Docker 29.9.2: df answered in under a
second; 18 images, the history mapped for all of them and their layer sizes added up to the
daemon's for none — the containerd image store (DECISIONS U3). It logs counts and sizes only.


## Round seven: image packages

The riskiest part — rpm's database, read by the desk's own SQLite reader — was built and proven
first, against a database taken from a real image and checked against rpm itself.

| Property | Test |
| --- | --- |
| A real `rpmdb.sqlite` (ubi9-micro, committed) yields exactly the 22 entries rpm 4.16.1.3 reports for it: name, epoch, version, release, arch, licence | `TestRealRPMDBYieldsWhatRPMReports` |
| A database SQLite itself wrote with 512-byte pages — multi-level table and schema b-trees, 40 kB headers through overflow chains, freed pages, epochs — reads as its 1,001 rows; the bound keeps 10 and counts 1,001 | `TestSyntheticRPMDB` |
| Cut short, bytes changed at random, a cycle in the b-tree, UTF-16, a bad header: the read fails whole or reads whole, never part, never a panic | `TestDamagedRPMDBFailsWhole`, `TestSQLiteRefusesWhatItDoesNotRead`, `TestRPMHeaderBounds` |
| 20,000 mutations of a small database through the reader *without* its recover: no panic | `TestMutatedRPMDBNeverPanics`, and `FuzzReadRPMDB` (run for minutes during the build) |
| The demo image: every state, layers 1, 2 and 4 attributed by the database's diff, epochs that one side omits, one undeclared finding naming three packages with layer 4's instruction, one drift hint | `TestDemoPackages` |
| An SBOM above the 4 MiB JSON bound (a 3 MiB string and 20,000 file entries before its packages) is read as it streams and joined | `TestSBOMAboveTheJSONBoundIsStillBrowsable` |
| Capped tables keep their true total, and nothing the cap hides is called undeclared or declared only; a text database above its bound is unknown, with the bound | `TestBoundsAreSaid` |
| A zstd layer's dpkg database is read: installed known, layer 1, joined with the SBOM (three both; with a fourth package, one undeclared and its finding) | `TestZstdImage` |
| A layer that does not decompress: installed unknown for all three managers with the reason, the SBOM's rows listed as not checkable, no package findings | `TestDamagedImage` |
| A deleted database is unknown, not empty | `TestDeletedDatabaseIsUnknownNotEmpty` |
| distroless `status.d`: files add up across layers, whiteouts remove one, `.md5sums` ignored | `TestDistrolessStatusD` |
| apk and CycloneDX (nested component, licence ids), and an npm package that is not checkable | `TestAPKAndCycloneDX` |
| The real database inside an image, streamed: 19 both, `tzdata` undeclared, a declared-only package, `gpg-pubkey` not checkable | `TestRealRPMDBInAnImage` |
| A non-empty `rpmdb.sqlite-wal` makes rpm unknown; Fedora's `/var/lib/rpm` link hides the old copy, with or without a whiteout | `TestRPMWriteAheadLogMakesItUnknown`, `TestFedoraLayoutFollowsTheFinalFilesystem` |
| An unreadable copy between two layers makes the attribution unsure, and says why | `TestAttributionAcrossAnUnreadableCopy` |
| Control characters and bidirectional overrides from a database or an SBOM reach no string | `TestStringsFromTheImageAreSanitised` |
| The JSON scanner: escapes, surrogate pairs, cut-off and broken documents (no partial list), nesting, strings longer than its bound | `TestJSONScanner` |
| purl parsing and version comparison with epochs | `TestPURLAndVersions` |
| The view renders and scrolls at 80×24, 120×30 and 120×40, every frame exactly the terminal's size | `TestPackagesViewRendersAndScrollsAtBothLayouts` |
| Esc closes onto the desk exactly as it was — the screen compared line for line | `TestPackagesViewClosesOntoTheDeskAsItWas` |
| `/` by name, version, licence and purl; Esc while typing undoes; `s` through every state with the right counts; `o` through every order; the cursor stays on its package through all of them, and through a filter that hid it | `TestPackagesSearchOrderAndStateFilter` |
| Undeclared packages are a finding on the Findings tab | `TestUndeclaredIsAFinding` |
| Read-only: only GET/HEAD, no second export | `TestPackagesViewInReadOnlyMode` |
| A zstd image through the fake daemon into the view: the installed side known, every state of the join, no layer called unread | `TestZstdImageJoinsItsSBOM` |
| A damaged layer and a large SBOM, through the fake daemon into the view | `TestDamagedImageBrowsesItsSBOM`, `TestLargeSBOMBrowsesInTheView` |

**End to end**, `TestPackagesView` runs the binary at 120×40 and at 80×24 with `--read-only`:
it opens the view from Findings, cycles the state filter, searches, scrolls to the last row and
closes onto the Findings tab, with one export and no mutating request. Screens:
`docs/screens/31-packages-disagreements.txt` and `32-packages-80x24-read-only.txt`.

**Against the real daemon**, `make real-readonly-check` now also runs
`TestRealDaemonPackagesReadOnly`. Run once, against Docker 29.9.2: ubi9-micro's archive,
streamed through the read-only engine, yields `/var/lib/rpm/rpmdb.sqlite` in layer 1 with the 22
entries rpm reported for it; the image carries no SBOM, so every row is not checkable.


Stated plainly, because a control plane deserves it:

- **No mutating request from the desk has ever been sent to a real Docker daemon.** That is a
  direct consequence of the constraint. What stands in its place: the requests are encoded by
  Docker's own client library; they were tested against a fake; and the fake was validated by
  Docker's own CLI. The first real `stop` or `remove` you confirm will be the first one ever.
  If you want to watch the tool act before trusting it with anything, `make sandbox` is for
  exactly that.
- **The interactive shell has not been opened in a real container.** Exec is a `POST`, so it
  is blocked in read-only mode by design. Its protocol handling was tested against the fake,
  whose exec behaviour was checked with the real `docker exec` and `docker exec -it`.
- **The desk has never been connected to a Docker daemon on another computer.** Every remote
  test ends at the fake daemon on this machine, over loopback. What that leaves untested is
  the network itself: latency, packet loss, a link that stalls without closing (the 30-second
  keep-alive is there for it, and was exercised only by killing the server), NAT, proxies.
- **No real daemon has been reached over TLS or SSH at all** — not even read-only. A real
  `dockerd` with `--tlsverify`, and a real remote `sshd` in front of a real socket, are first
  contacts still to be made; `--check`, then `--read-only`, is the order to make them in.
- **Password logins over SSH were not exercised.** An unprivileged `sshd` cannot check
  passwords. A key with a passphrase stands in for "ssh has a question to ask"; ssh asks both
  the same way, but only one was seen.
- **Jump hosts, agents, certificates and hardware keys were not exercised.** They are ssh's
  business, which is why the desk uses ssh (DECISIONS R3) — but "it is your ssh" was tested
  with one plain key.
- **OpenSSH 9.6 only**, client and server. Forwarding to unix sockets exists since 6.7; the
  messages the failure hints match on ("Permission denied", "Host key verification failed")
  are old and stable, but other versions were not run.
- **The remote probe assumes a POSIX `sh` on the remote machine.** Anything else gets the
  message that lists every possibility.
- **The fixes made after the review were not reviewed again.** They are tested, and the tests
  were seen to fail without them, but the second pair of eyes saw the code before them.
- **What may be in an SSH endpoint is a guess at "safe"**, erring narrow: letters, digits and a
  few marks. It refuses things ssh would accept (a space in a path, a `~`), and it rests on the
  characters it permits meaning nothing to ssh — true of OpenSSH 9.6, and of what its manual
  says about tokens and variables.
- **A `ProxyCommand` that finds another way to ask** — a graphical prompt of its own, say — is
  outside what "no controlling terminal" prevents.
- **Theme colours were computed, not looked at.** Contrast ratios and escape sequences were
  checked; no palette was judged by eye in a terminal, and the backgrounds they were measured
  against are the schemes' published ones, not yours.
- **The light-background detection** relies on the terminal answering a query; it was tested
  only for "no answer means dark".
- **Only Linux was tested**, with Docker Engine 29.8 (API 1.56). macOS exposes the same unix
  socket and should work; it was not run there. Older engines are reached through API
  negotiation, also untested.
- **Screens were checked on a terminal emulator library**, not by eye in iTerm, Kitty,
  Alacritty, tmux, and so on. The frame-geometry and glyph-width tests exist to make that as
  safe as it can be without the eye.
- **Scale beyond the test sizes** (hundreds of containers, tens of thousands of images) was
  not measured. The statistics-stream cap was tested at 40 containers.
- **Image findings were checked against one real archive** (Alpine, OCI layout), read-only.
  The classic layout, gzip layers and attestations were proven on archives built from the
  specifications; images with thousands of layers' worth of files and Windows images were not
  tried. zstd layers are read since round thirty-one, and were proven there on fixtures and on
  streams the reference `zstd` tool wrote, not on a real daemon's image. The secret patterns are
  examples of well-known formats,
  not a complete catalogue, and say nothing about whether a value is live.
- **Space's shared-byte attribution has been seen to work only on the fake.** On the one
  real daemon it met (containerd image store) it correctly declined for every image; a real
  classic-store (overlay2) daemon, where the history's sizes should add up, was not available.
  Multi-platform images, whose `Size` in the containerd store spans the platforms present,
  were not examined, nor were volumes on non-local drivers (reported as not measured).
- **How slow `/system/df` is on a busy engine** was not measured beyond the one real daemon
  (under a second, four containers). The delay was simulated in the fake to prove the
  cancellation, not its timing.
- **Event replay after a reconnect** was tested against the fake's event history; the real
  daemon keeps a similar bounded history, but its behaviour across a daemon *restart* (history
  lost) relies on the full refresh that follows every reconnect.

## Round six: container processes

- `fakeengine.TestTopHTTP` — the fake's `/containers/{id}/top` over raw HTTP: default `ps -ef`
  listing (deterministic), empty, ragged columns, 409 stopped, 404 missing, injected 500, and
  the request log.
- `engine.TestProcesses` — the Moby adapter: mapping, empty rows, variable columns,
  `IsConflict` for a stopped container, `IsNotFound`, the daemon's message preserved, no
  `ps_args` ever sent, pass-through in read-only mode, `IsUnavailable` with the daemon down.
  `readMethods` lists `Processes`, so `TestReadOnlyCoversEveryMutation` still counts 18
  mutations.
- `ui.TestProcessesLifecycle` — the witness is the fake's count of `/top` requests: none
  before the tab opens, one on entry, none while it sits visible across list refreshes, one
  on `r`, one per highlight change (old rows gone first), none on `r` with another tab
  shown and one on the next visit; nothing reaches jobs or the status line; no mutation.
- `ui.TestProcessesStates` — stopped (no request, no dialog), empty, the 409 race, a general
  error replaced by a later `r`, and a crash after a snapshot hiding the rows.
- `ui.TestProcessesStaleOnDisconnect` — rows kept and marked stale with the daemon down,
  taken again after it returns.
- `ui.TestProcessesRejectsLateAnswers` — an answer for the previous container, or an
  overtaken one for the current, is never drawn.
- `ui.TestProcessesTableAndScrolling`, `ui.TestProcessTableCells` — custom titles, a
  300-character command, extra and missing cells, escape and control characters, frame
  geometry at four sizes, and line/page/top/bottom scrolling.
- `TestFrameGeometryAtEverySize` walks the new tab for every kind at all nine sizes.
- `e2e.TestProcessesView` — the real binary at 140×40 and 80×24: open, refresh, another
  container, a stopped one; screens 29 and 30.

## Round eight: image changes

- `changes.TestFindPairRefusals` — the pair from a reference: a moved tag, the default
  registry and `:latest` normalisation, a digest, an image ID (full and short), a tag that no
  longer resolves, the same image; and the platform refusal.
- `changes.TestLineage` — base intact with layers added, divergence, no layer in common, a
  history that does not map (no instruction, the reason said), and a build argument's value
  kept out of the instruction.
- `changes.TestConfigNeverCarriesEnvValues` — every config field, labels added, removed and
  changed, and environment names only: no value in any change.
- `changes.TestContent` — packages added, removed and version changed; a pseudo-package
  skipped; findings that appeared and disappeared, a layer finding whose share changed not
  counted as either; an unknown database said, not compared; an unreadable layer refuses.
- `engine.TestImageFactsKeepsNoEnvValue` — two GETs per image, the decoded fields, and no
  environment value anywhere in the struct, printed every way. `readMethods` lists
  `ImageFacts`, so `TestReadOnlyCoversEveryMutation` still counts 18 mutations.
- `ui.TestChangesMovedTag` (120×40 and 80×24) — the witness is the fake's request log: at most
  four requests on opening, exactly four image reads, no export before Enter; the shared
  prefix, the added layers with their instructions, the config difference; after Enter two
  exports, the package and finding differences, the token masked, the job succeeded; leaving
  and returning draws in the same frame with no request; both reports in Findings' cache.
- `ui.TestChangesEveryTheme` — every theme at 80×24 and 120 columns, frame geometry intact.
- `ui.TestChangesCancelAndRetry` — a slowed export cancelled with `c`, said, and retried.
- `ui.TestChangesRefusals` — on `SeedChanges`: pinned, created from an ID, unresolved, the
  same image, another platform (Enter reads nothing for any of them), a layer that does not
  decompress after Enter (`damaged-svc`), two zstd images compared like any others
  (`zstd-svc`), and a rebuild on another base.
- `ui.TestChangesReadOnly` — the whole flow with `--read-only`: no mutation, only GET/HEAD.
- Every UI test above checks, through `noEnvValue`, that no environment value of either build
  is on screen, in the status line, or in any job's title, status, error or log.
- `e2e.TestChangesView` — the real binary at 120×40 and at 80×24 read-only: no export before
  Enter, the comparison, no environment value on screen, only GET/HEAD; screens 33 and 34.

What these do not show: a real daemon's moved tag. The fake serves the two builds' real
archives, inspect and history consistently, but the comparison has not been run against
images pulled from a registry.

## Round ten: search in the Details pane

- `search.TestFindFoldsCaseAndDoesNotOverlap`, `TestNoRegularExpressions` — case folded rune by
  rune with byte offsets of the text itself (`É`, `ß`, the Kelvin sign); a query is never a
  pattern.
- `search.TestMatchingStripsEscapes` — a word split by a colour change matches; the bytes of a
  sequence (`31m`, `[0m`, ESC) never do.
- `search.TestMarkHighlightOffsetsInStyledText`, `TestMarkWideAndMultibyte`, `TestClip` — marks
  land at stripped offsets inside styled text, a colour inside a mark re-asserts it, the line's
  colour is restored after it; wide runes; the part of a match on one wrapped row.
- `keypath.TestPaths`, `TestClosingLinesAndRoot`, `TestTolerant` — nested objects, arrays and
  arrays of arrays as `[n]`, keys that need quoting, closing lines, fragments and malformed input.
- `ui.TestFindHighlightOffsets` — matches marked in a styled Info-like line, current one apart.
- `ui.TestFindSeeksTheWrappedRow` — a match in the third wrapped row of a line: the handler's
  request leaves the offset alone, `render` brings that row (not the line's first) into view, at
  two widths; a match broken by the wrap is marked on both rows.
- `ui.TestFindNextPrevWrapAround` — `n` past the last goes to the first, `N` before the first to
  the last; presses between frames add up; while typing, the current match is the first below
  the top row.
- `ui.TestFindIsMemoised` — the same lines set again keep the version and the very same matches.
- `ui.TestInspectFind` — the desk: live count, `at State.Status`, Enter, `n` to
  `at State.Health.Status` with its row on screen, wrap-around both ways, a quoted label key,
  `no match in the N lines`, and the bar gone after Esc.
- `ui.TestSearchBarCostsNoRowWhenClosed` — at 80×24, opening and closing the bar leaves the
  frame identical; open, the frame keeps its geometry.
- `ui.TestSearchEscLadder` — Esc while typing clears and stays; Esc again goes to the List; the
  same after Enter.
- `ui.TestSearchTypingNeverActs` — on Containers, Images, Volumes and Networks: every action key
  of the kind, `q ? S T r 1–5 [ ] Tab` and the arrows typed into the bar: no dialog, no plan, no
  quit, no view, no change of pane, tab or theme, no mutation; the keys are the query. With a
  query kept, `n` does not open "new"; after Esc it does.
- `ui.TestSearchClearedWithTheObject` — per-tab queries; another object clears them while the
  bar stays open, and the next `t` typed stops nothing.
- `ui.TestLogsFilterAndFollow` — hidden as typed, `● following · 6 of 61 match`; a new match at
  the bottom, a non-match only counted; scroll-back by matches, holding while a match arrives;
  `g` to the oldest match, `↓` back to following; `no match in the 64 lines held`.
- `ui.TestMatchingStripsANSIWithColourOn` — colour drawn: `error in w` matches across colour
  changes in Logs; `31m` and `[2;` match nothing in Logs or Info; the mark is underlined.
- `ui.TestMatchStyleInEveryTheme`, `ui.TestThemesAreLegible` — bold and underlined in every
  theme, current reversed, accent colour at ≥ 3:1 on each theme's background; brackets with no
  colour.
- `ui.TestSearchSendsNothing` — on a volume's Inspect, normally and with `--read-only`: typing,
  Enter, `n`, `N`, Esc add nothing to the fake's request log, and the bar reads the same.
- `e2e.TestSearchInTheSandbox` — `make sandbox` itself on a pseudo-terminal: find in shop-db-1's
  Inspect (screen 35), filter `error` in noisy-logger's Logs under 20 000 lines a second
  (screen 36), `no match in the 5000 lines held`, and Esc back to every line.

What these do not show: how the marks look on a real terminal (the pseudo-terminal capture is
text only; the unit tests check the sequences written).

## Round eleven: image freshness

No test reaches a real registry. `testguard.CheckRegistry` refuses, loudly, every registry dial
that is not a loopback address once the guard is installed (`registry`, `freshness`, `ui` and
`e2e` install it); `registry.TestGuardRefusesRealRegistry` proves a reach for Docker Hub fails
with *test guard*. Every registry in the suite is `internal/fakeregistry`: an in-process OCI
registry on 127.0.0.1 with indexes, manifests and configs, a Bearer realm on a second port (a
different host), Basic, a stale-token refusal, a quota with `Retry-After`, and a request log.

- `secret.TestSecretNeverFormats`, and the whole existing suite unchanged after `forensics.Secret`
  became an alias.
- `dockerctx.TestConfigDir` — `$DOCKER_CONFIG`, `~/.docker`, blank, neither.
- `registry.TestResolveCredentialKeys`, `TestResolveCredentialTokens` — the three-row key table,
  Docker Hub's legacy key, an empty user name, a password with colons, `identitytoken` and
  `registrytoken`.
- `registry.TestCredentialHelper`, `TestCredentialHelperFailures` — a fake
  `docker-credential-*` on `PATH` that records its standard input (the server key); non-zero
  exit, garbage, a helper that sleeps past its bound, a missing one, a name with `..`: the
  error says how it failed and never contains what it printed.
- `registry.TestParseRef` — bare names, `docker.io/…`, a host with a port, digest-only
  (*not applicable*), tag and digest.
- `registry.TestResolveRequestsAndMediaTypes` — all four media types sent; a current image costs
  one request, a moved one three; the config cached by digest; a platform missing from the index.
- `registry.TestBearerChallengeAndTokenCache`, `TestBasicChallenge` — anonymous, realm, Bearer;
  the token reused; a stale token dropped and fetched once; a wrong credential refused at the
  realm and absent from the error.
- `registry.TestTypedErrors` — not found, quota with its reset, 403, 500, name, TLS (an
  untrusted certificate), timeout, connection refused: asserted by kind, never by message.
- `registry.TestBoundsAndRedirects` — an oversized body cut off; a cross-host redirect that must
  not receive `Authorization`; no redirect to plain HTTP; a config whose bytes do not match its
  digest; `--no-registry` sends nothing.
- `freshness.TestVerdictStates` — current, the explored 13-layer pair (11 shared), earlier,
  identical, absent `created`, the epoch, gone, digest-only, built here; `newer` and `stale`
  appear nowhere.
- `freshness.TestRepoDigestsNotID` — containerd store (ID is the index digest) and classic store
  (ID is the config digest) reach the same verdict; with no `RepoDigests`, not applicable.
- `freshness.TestCaches` — a second open sends no request and keeps the age; `r` replaces it.
- `freshness.TestFallbackDecision` — transport and quota fall back; current, moved, gone, `401`
  and `403` do not; both failing gives one line with both reasons; *cannot ask* is not *gone*.
- `freshness.TestFallbackCredentialEncoding` — `X-Registry-Auth` equals `authconfig.Encode`'s
  output byte for byte.
- `freshness.TestBatch` — the third request refused for quota stops the batch, answers kept;
  cancelled after the first, no second request.
- `engine.TestDistributionInspect`, `TestDistributionInspectReadOnly`, and
  `DistributionInspect` in the read-only coverage list — at the fake's own API version and at
  1.40; gone, denied, and the endpoint not served.
- `ui.TestUpstreamSandboxFallback` — the sandbox's three tags through the daemon; reopening asks
  nothing; `r` asks again; the column's words; an unchecked image is blank.
- `ui.TestUpstreamLayouts` — 80×24, 120 and 200 columns, every theme, read-only and not; the
  column drops before any CLI column.
- `ui.TestUpstreamBatchQuotaAndCancel`, `TestNoRegistry`, `TestUpstreamReadOnlyCompletes`.
- `ui.TestNoCredentialAnywhere` — the tab, Inspect, the list, help, and every job's lines,
  status and error searched for the fixture's secret, its base64 and a rotated password.
- `e2e.TestCredentialsAgreeWithTheCLI` — the real `docker login` (sent to the fake daemon's
  `POST /auth`) into a temporary `DOCKER_CONFIG`: the server keys, the base64 shape and the
  helper path the desk reads are the CLI's. Skipped, saying so, where `docker` is not installed.
- `e2e.TestImageUpstream` — the real binary on the sandbox seed, wide and 80×24 read-only;
  screens `37-image-upstream`, `38-image-upstream-80x24`.

## Round twelve: the repository browser

Every registry in these tests is `fakeregistry` on 127.0.0.1 (the test guard refuses anything
else), counting its requests; the daemon is the fake engine.

- `registry.TestListTagsFollowsLink` — 250 tags in three pages, three requests, queries
  `n=100`, `n=100&last=t099`, `n=100&last=t199`; a cursor for another repository refused with no
  request. `TestListTagsRefusesAnOffHostLink` — a `Link` to another host is not followed.
  `TestListTagsDropsInvalidNames` — an escape sequence in a tag name is dropped and counted.
- `registry.TestRepository401Wording` — a repository answering 401 whatever the credential, on
  the tag list and a manifest, anonymous and credentialed: the sentence, and no claim of
  absence; a 404 says so with its code.
- `registry.TestDescribeIsOneRequest` — an index's platforms in one request; a single manifest.
- `repository.TestNaturalOrder` — a table, and `Less` checked as a total order on it.
- `repository.TestListingCap` — ten pages reach 1000 and stop; a 1500-tag page is cut at 1000;
  a short listing is not capped.
- `repository.TestJoinOutcomes` — here, the tag moved upstream, same build as (the first tag
  naturally), `-`; another repository's digest, an image built here, and an image whose ID equals
  the digest join nothing; a digest-pulled image is here on both stores.
- `repository.TestBuildTimesQuotaAndCancel` — the three-request bound, the epoch, a missing
  platform; a quota of four stops after one tag's three requests and the fourth's refusal, the
  first answer kept; cancelled after two.
- `plan.TestPullPinned` — the exact reference, `TierTyped`, the word is the tag, the effects,
  Docker Hub's familiar name, the platform blocker, and four malformed inputs.
- `ui.TestRepositoryNoRequestOnOpen` — no image: an empty name line, no request; `qdBe?/` typed
  as text; Esc steps out, then closes onto the same pane and kind; a typed name asks one tag list.
- `ui.TestRepositoryOnePerHighlightedRow` — one tag list and one manifest on open; one more per
  row rested on; none on returning; five rows passed quickly cost one; the desk restored on
  close; reopening asks no kept description again.
- `ui.TestRepositoryJoinAndPlatforms` — the sandbox seed's eight rows; the arm64-only tag refused
  before anything is sent; natural order; every theme.
- `ui.TestRepositoryPagingAndFilter`, `TestRepositoryPinnedPull` (a wrong word refused; the tag
  accepted; the fake daemon receives `tag=sha256:…`; the row then says `here`),
  `TestRepositoryReadOnly`, `TestRepositoryNoRegistry`, `TestRepository401`,
  `TestRepositoryBuildTimesQuota`, `TestUpstreamMovedPullsByDigest` (the same plan from `P`),
  `TestRepositoryLayouts` (80×24, 120×40, 200×50, read-only and not, every theme, the name line
  and the filter open).
- `e2e.TestRepositoryBrowser`, `TestRepositoryBrowserCompactReadOnly` — the real binary; screens
  `39-repository`, `40-repository-pinned-pull`, `41-repository-80x24-read-only`.

## Round thirteen: evidence export

The daemon is the fake engine with the sandbox's seed (`SeedDemo`, `SeedUpstream`), through a
read-only engine wherever the test makes its own; every file is written into the test's own
temporary folder (and, end to end, into a `HOME` of the test's own).

- **Golden files per format** — `collect.TestGoldenPerFormat` analyses `python:3.12-slim` (every
  package state) and `shop/api:dev` (every findings group) and takes the Space account, as
  `--report` does, and compares `json`, `spdx`, `cyclonedx` and `text` (Space: `json`, `text`)
  with `internal/report/collect/testdata/` byte for byte. `go test ./internal/report/collect -update`
  rewrites them; a diff in review is a change in what a reader of these files gets. No mutating
  request is sent.
- **Determinism** — `collect.TestTwoExportsAreIdentical`: two analyses of each image, two accounts,
  the same bytes in every format. `report.TestEveryFormatIgnoresInputOrder`: twenty shuffles of
  every list per format, the same bytes, and the caller's slices left in their order.
  `report.TestPackagesByNameThenVersion`, `TestTextIsOneLinePerFinding` (a value with a line break
  and a tab stays on its line; findings of a group by path; masked values said),
  `TestSpaceCarriesMeasures` (exact / at least / unknown and the reason on every figure, in JSON
  and text; SPDX and CycloneDX refused for Space).
- **The formats' shapes** — `report.TestSPDXShape`: every field SPDX 2.3 requires, SPDXIDs unique
  and of the allowed characters, the fixed creation time, a namespace without `#`; a package with
  no version gets no `versionInfo`; npm and no-purl packages stay *not checkable*; a *version
  differs* row carries no purl beside the installed version. `TestCycloneDXShape`: the 1.5 header,
  the schema's serial-number pattern, unique `bom-ref`s, a state on every component, a different
  serial for different content. `TestNoPackageSet`.
- **What a file must not hold** — `collect.TestNothingAFileMustNotHold`: every document of the
  sandbox is searched for the demo's secret values (revealed from the report, the only place they
  exist), environment values, every container ID, the daemon's socket, address and name, and
  today's date. None is there.
- **Refusals** — `report.TestWriteFileRefusals`: an existing file and a symbolic link (unchanged
  afterwards), a folder (with force too), a missing folder, a parent that is a file, no path — each
  a one-line `WriteError`, and nothing left in the folder. `TestWriteFileUnwritableParent`: a 0500
  folder, permission denied, nothing left (skipped as root). `TestWriteFileCreates0600` under a
  umask of 0. `TestWriteFileForceReplaces`. `TestExpandPath`, `TestDefaultPathAndExtensions`.
- **Headless** — `main.TestReportHeadlessWritesAndExits`: `--read-only --report` exits 0, says
  where, writes 0600 and a parseable document, sends no mutation; a second export is the same
  bytes; every format and `:space`. `TestReportHeadlessRefusals`: an existing file (left as it
  was), a folder, a missing folder, an unknown image → exit 1; flags that do not fit → exit 2;
  nothing on stdout, nothing left; `--force` replaces with 0600. `TestReportHeadlessLeavesNoPartialFile`:
  the fake fails `GET /images/get` part-way → non-zero, and the folder is empty; an unwritable
  folder → exit 1, empty.
- **The dialog** — `ui.TestExportFindingsIsTheCommandLinesDocument` (read-only): the prefilled
  name, the formats, the absolute path asked about before anything is written, `y`, mode 0600, and
  the file equal to `collect.FetchImage`'s for the same image; `Tab` to text swaps the extension.
  `TestExportRefusalsNeverBlockTheDesk`: an existing file and a folder refused in the dialog, `~bob`
  refused, the file unchanged; a 0500 folder fails after consent with one sentence on the status
  line, nothing left, and the tab still takes keys. `TestExportConsentIsNotTypedAhead`: with the
  arming delay on, a `y` typed with the question is not consent; `n` goes back.
  `TestExportPackagesAndSpace` (read-only, 80×24): SPDX prefilled in Packages; Space offers json
  and text only and writes `collect.FetchSpace`'s bytes; neither view closes.
- **End to end** — `e2e.TestExportFromTheSandbox` drives `make sandbox` itself with a `HOME` of its
  own: `w` on `python:3.12-slim`'s Findings tab, in its Packages view and in Space, each through the
  confirmation; then the binary make built runs `--report` against the same sandbox, while it runs,
  for the image (json, cyclonedx) and `:space` (text). Every file is parsed: the schema, the
  reference and platform, the three supply findings, `libssl3` *version differs*, `curl`
  *undeclared* in layer 4, `pip` and `requests` *not checkable* (pypi) with a reason, `python`
  *not checkable* for want of a purl; SPDX packages by name then version, as many as the rows;
  CycloneDX 1.5 with as many components; Space's four totals, its groups and figures each with a
  measure; mode 0600; no host path. The TUI's image document and `--report`'s are the same bytes.
  Screens `42-export-findings`, `43-export-confirm`.

## Round fifteen: the Files view

Everything below runs against the fake engine and in-memory archives built by
`internal/forensics/fixture`, except the two opt-in real-daemon checks at the end. Nothing in the
suite can mutate a daemon; the view sends only `GET`s, and the tests say so.

**What is proven**

- **The headers-only mode** — `forensics.TestFilesModeReadsHeadersOnly`: an archive whose files
  carry an AWS key, a setuid binary and a dpkg database yields, in `ModeFiles`, no finding and no
  package list (the same archive in the default mode yields all three, so the silence is the
  mode's); `ModeBoth` makes the same findings as the default and the listing too.
  `TestFilesModeAllocatesNoContentBuffer`: the buffers file bodies are read into do not exist in
  `ModeFiles`. Every analysis test that predates the round passes unchanged: `ModeFindings` is the
  zero value.
- **The listing** — `TestListingPerLayer`: three layers, both layouts, `manifest.json` first and
  last — a replaced file, a whiteout, an opaque directory, a symlink and a hard link give exactly
  the expected entries per layer, in the manifest's order. `TestListingBounds` sets each bound tiny
  and sees each dropped count; `TestListingPathAtLinuxsBound`: a 4,096-byte path is kept, 4,097 is
  dropped as the length bound's. `TestInstructionByLayer`: layer 7 of 12 says its `RUN`, an empty
  history entry and an unmapped history say `unknown`. `TestListingReadsAZstdLayer`: a zstd
  layer's entry and whiteout are listed and no layer is unread. `TestListingNamesADamagedLayer`:
  the layer that does not decompress has no entry and is named; the zstd and plain layers
  beside it are complete.
- **The merge** — `files.TestMerge` (a table): replace (the later layer is the writer), remove
  (the count is the whiteouts that hit a held path, not those that hit nothing), a removed
  directory (what was beneath it goes, and is counted as hidden), opaque (only the marking layer's
  and later entries survive), a directory several layers wrote, a hard link (no bytes of its own),
  a file replaced by a directory and back. `TestMergeNamesAreKeptUnderTheRoot`: `../../etc/passwd`
  is `/etc/passwd`. `TestMergeSymlinkIsNotFollowed`: a symlink to a directory is a leaf even when
  asked to open; a device is typed. `TestDirectorySizes`: three files add up to the directory's
  computed size, and the counts match.
- **Rows, cursor, filter** — `TestFlattenShowsOnlyWhatIsExpanded` (by name, by size);
  `TestCursorFollowsItsPath` (across a re-order, a collapse of its parent and the re-open, and
  every movement); `TestFilterShowsAncestors` (a deep match with its directories, case ignored,
  the number searched, `MayMiss` when the index is cut).
- **The escaping** — `files.TestEscape`: names with ESC, CR, LF, `\xff\xfe`, tab, DEL, a C1 CSI and
  a backslash; no raw control byte is left; real non-ASCII names and a literal U+FFFD are kept.
  On screen: `ui.TestFilesHostileNameIsDrawnEscapedOnOneLine` (the sandbox's
  `\x1b[31mred\nforged-row\xff.html`: escaped, on one line, and the raw sequence nowhere in the
  frame); in the file: `ui.TestFilesExport` (text and JSON, neither holding the raw bytes, nor
  JSON's `\u001b` or U+FFFD in their place); end to end, `e2e.TestFilesInTheSandbox` searches the
  terminal's raw output for the name's raw bytes.
- **The overlay** — `files.TestApplyMarksEachKind` (changed, added, deleted, an added directory
  whose entry beneath is counted and not drawn, an implied directory; the image's own tree left
  exactly as it was), `TestApplyCleansPathsUnderTheRoot`, `TestApplyOverACutIndex` (a deleted path
  the index lacks is counted, not drawn), `TestApplyWithNoImage`. In the view:
  `ui.TestFilesContainerBeforeAndAfterTheImage` — the changes alone, without sizes, before the
  image is read; the tree with the changes over it after, without asking the daemon again; each
  kind's row and detail (the struck-through row checked with colour on); `r` sends one change
  request and no archive request. `TestFilesContainerWithNoChangesAndAFailedList`.
- **The request log** — `ui.TestFilesReadsNothingUntilEnter`: opening the view on an image sends
  **no request at all**; `Enter` sends one `GET /images/get`, and reopening sends none.
  `TestFilesReadIsCancellable`: `c`, and closing the view, cancel the job; no index is kept.
  `TestFilesReadOnlySendsOnlyGETs`: read-only, a container's view, the archive, `r` and `w` —
  every request a `GET`. `engine.TestContainerChanges`: one `GET /containers/{id}/changes`, kinds
  0, 1 and 2 decoded, read-only lets it through, no mutation. `make crosscheck` compares the real
  `docker diff` with the fake's list for `shop-web-1`, line for line.
- **The view** — `TestFilesOpensAndClosesWhereItWas` (both kinds, from every pane, `F` on a volume
  is one sentence), `TestFilesTreeAt80Columns` (expand, order by size, the columns, `←` to the
  parent and closed, a symlink that does not open, the frame's geometry), `TestLeftFitKeepsTheBasename`,
  `TestFilesFilterShowsAncestorsAndClearsOntoThePath`, `TestFilesShowAZstdLayer` (three zstd
  layers: paths attributed to their layer, a whiteout and an opaque directory applied, no layer
  unread, no "may miss"), `TestFilesFilterSaysItMayMiss` (a layer that does not decompress), `TestFilesDetailNamesTheLayerAndItsInstruction` (`7 of 12` and its `RUN`; a changed
  file's size is the image's), `TestFilesHelpAndFooter`.
- **End to end** — `e2e.TestFilesView`, at 120×30 and at 80×24 read-only: `python:3.12-slim` ›
  Files reads nothing on opening; `Enter`, `c` (cancelled, nothing kept), `Enter` again; a filter
  to the deep `requests/__init__.py`; `w` to a text file in a `HOME` of the test's own, parsed;
  then `shop-web-1`'s change list alone, and over its image. Three archive requests in all (one
  cancelled), one change request, nothing but `GET` and `HEAD`. `e2e.TestFilesInTheSandbox` drives
  `make sandbox` itself: the nginx tree's whiteout count, the hostile name escaped, a symlink, a
  device and a FIFO, and every overlay state on `shop-web-1`. Screens `47-files-not-read`,
  `48-files-filter`, `49-files-container-changes-only`, `50-files-container`, and the 80×24 ones.

**Measurements**

- An index at the entry bound — 200,000 entries built from a listing in memory,
  `files.TestTotalsAtTheEntryBound` — is built in **0.4 to 1.2 s** on this machine (three runs:
  1.19, 0.98, 1.02 s; an earlier one 0.40 s) and holds **55 MB** of heap after a collection,
  every run. The design estimated ~25 MB; the node is larger than that estimate assumed (V11). The
  view keeps two, so its worst case is about 110 MB.
- A real image (below): 10,330 entries, 66.6 MB of archive read and indexed in 3.4 s.

**What is not proven**

- **A container's own archive is never read**: no test calls `GET /containers/{id}/archive`, and
  no code does — the engine has no method for it. A changed file's own size and an added
  directory's contents are therefore never shown; the view says so.
- The **suite** touches no real daemon. Two opt-in checks do, read-only:
  `engine.TestRealDaemonFilesReadOnly` (in `make real-readonly-check`) and
  `e2e.TestRealDaemonFilesTour`. They were run once against this machine's Docker 29.9.3 with
  a before/after snapshot of its objects, unchanged; the outcome is in
  `openspec/changes/files-explorer/verification.md`. That is one daemon, one storage driver and
  five images, not a survey.
- The 200,000-entry bound is measured on a synthetic listing, not on an image that large: no such
  image was read.
- Layouts other than the two the fixture writes (the classic archive and Docker's OCI layout) are
  not tested here, beyond what the Findings rounds already test of the same walk.

## Round seventeen: creating a container

The create form is a mutation that adds an object, in three dependent steps. Each layer is proven
where it can be, and the fake daemon's request log is the witness everywhere above the planner.

| What | Proven by | Command |
| --- | --- | --- |
| Parsing each entry: ports (tcp default, `udp`, bracketed IPv6, out of range, unbracketed IPv6), `NAME=value`, mounts (bind/volume, `ro`, relative destination), restart policies (`on-failure:3`, a retry on the wrong policy), the quote-aware command splitter | pure table tests | `go test ./internal/plan -run 'Parse\|Split'` |
| Which field and entry is wrong | `TestParseCreateNamesTheField`, `TestContainerCreateRefuses` | `go test ./internal/plan -run Create` |
| The plan: the pull present only when the image is missing, the dependency indices, `:latest` filled in, a name in use refused, a host port repeated on one address refused, no environment value in any description | `TestContainerCreate*`, `TestCreateNeverDescribesTheEnvironment` | `go test ./internal/plan -run Create` |
| Execution: a failed pull skips create and start; a failed create skips start; the start names the ID the create returned even after a rename and with an impostor under the old name; a start failure leaves a `created` container and says so; a cancel between create and start; a skip that cascades | `TestCreate*` and `TestDependencyOnASkippedStepIsASkip` in `execute_test.go`, against the fake daemon | `go test ./internal/plan -run 'Create\|Dependency'` |
| Existing plans unchanged: prunes, projects, selections, pins still process every object after a failure | the existing plan tests | `go test ./internal/plan` |
| The request body: image, name, ports (`ExposedPorts`, `PortBindings`, a daemon-chosen port), env, typed mounts, restart policy, command — and nothing else in `HostConfig` | `TestCreateContainerRequestBody`, `TestCreateContainerRefusals` | `go test ./internal/engine -run CreateContainer` |
| Read-only refuses it, in the wrapper and in the request hook; the tripwire counts 19 mutations | `TestReadOnlyCoversEveryMutation`, `TestReadOnlySendsNothing` | `go test ./internal/engine -run ReadOnly` |
| The fake's `POST /containers/create`: 404 absent image, 409 name in use, 400 invalid name or relative target (before any volume is made), 201 with the ID, a `created` container, the `container`/`create` event, then start | `TestContainerCreateHTTP` | `go test ./internal/fakeengine` |
| The fake against the real CLI: `docker create` with name, ports, env, mounts (`--mount` and `-v`), restart policy and command, `inspect` of each, a taken name, a relative target, `docker start`, a daemon-chosen name, the CLI's own pull after the 404 | 19 checks in `scripts/cli-crosscheck.sh` | `make crosscheck` |
| The form: opens sending nothing, with or without a selection, and from the menu; Esc records nothing; `Tab`/`Shift+Tab` wrap; `Ctrl+N`/`Ctrl+X` add and remove entries and never reach a text input; the four single-field forms keep their behaviour | `TestCreateFormOpensSendingNothing`, `TestFormTabWrapsAndShiftTabGoesBack`, `TestFormRepeatableRows` | `go test ./internal/ui -run 'Create\|Form'` |
| The summary restates every value before Enter; the job pulls, creates and starts; `TOKEN=s3cret` is in the request and the form, never in the job's title, target, status, error, output or the status line | `TestCreateSummaryThenSubmit`, `TestCreateWithPresentImageSaysSo` | `go test ./internal/ui -run Create` |
| A refused value keeps the form open, says why, and focuses the field and entry at fault: a bad port, a taken name (from the fresh snapshot), `=value`, a relative destination, an unparsable command; an Enter typed ahead of the form sends nothing | `TestCreateRefusedValuesKeepTheFormOpen`, `TestCreateEnterTypedAheadSendsNothing` | `go test ./internal/ui -run Create` |
| Read-only refuses `n` before a form opens | `TestCreateFormReadOnlyRefuses`, `TestReadOnlyDisablesEveryAction` | `go test ./internal/ui -run ReadOnly` |
| 80×24 with every field and three entries per list: the focused field, its hint, `field i of n` and every key stay on screen | `TestCreateFormFitsSmallTerminal` | `go test ./internal/ui -run CreateFormFits` |
| The real binary: a missing image is pulled, then created, then the returned ID started — exactly those three requests — and the row appears running; a present image is not pulled; a failing pull sends nothing else and the job names the skipped steps | `TestCreate`, `TestCreatePullOrNot` | `go test ./internal/e2e -run Create` |

Screens: `docs/screens/54-create-form.txt` (150×42) and `docs/screens/55-create-form-80x24.txt`
(80×24), captured by `TestCreate`.

What is not proven: the create was never sent to a real daemon — the suite cannot, by design, and
no opt-in check was added for a mutation. The request body is proven against the client library
and the fake, and the fake against the real CLI's `docker create`; that is the same chain of
evidence as every other mutation.

## Round eighteen: copying files between a container and this machine

A copy is the one place the desk reads or writes a file's contents, and copy in is a mutation.
The host-side rules live in one package and are proven there with hostile archives; above it, the
fake daemon's request log and its upload record are the witness, and the fake is held to the real
`docker cp`.

| What | Proven by | Command |
| --- | --- | --- |
| The walk: files, directories, links, bytes and skipped special files counted; a missing source, `/`, a FIFO root and an unreadable directory refused | `TestScanCountsTheTree`, `TestScanRefuses` | `go test ./internal/transfer -run Scan` |
| The tar: entries rooted at the name given, PAX long names, modes, no owners, a symlink as a link, a hard link as a file, a round trip to the same tree, a cancel mid-file | `TestTarRoundTrip`, `TestTarOneFileIsOneEntry`, `TestTarSendsAHardLinkAsAFile`, `TestTarStopsWhenCancelled` | `go test ./internal/transfer -run Tar` |
| The extraction: a file and a directory land at exactly the destination; an existing file, folder or link is refused and untouched; a missing parent is not created; links made last; an entry beneath the archive's own symlink refused whichever comes first | `TestExtract*` | `go test ./internal/transfer -run Extract` |
| Hostile archives: absolute names, `..` (also one that cleans inside), two top-level entries, a name twice, a file then a directory, hard links out of the destination, to another top, to a link; an empty archive; devices and FIFOs skipped and named, escaped — each asserting nothing changed in a temporary root | `TestExtractHostileNames`, `TestExtractSkipsSpecialFilesAndNamesThem`, `TestCheckName` | `go test ./internal/transfer` |
| Clean-up: a cancelled context and an injected `ENOSPC` remove everything written, a read-only directory included, walking the parent before and after | `TestExtractCleansUpWhenCancelled`, `TestExtractCleansUpAfterAWriteError` | `go test ./internal/transfer -run CleansUp` |
| The engine: the stream and the stat (name, size, mode, link target); a missing path is `KindNotFound`; the upload's query is `path=<parent>`, `noOverwriteDirNonDir=true`, no `copyUIDGID`; the tar the fake received; a missing parent is the daemon's 404; `/` and relative destinations refused before a request | `TestCopyFromContainer`, `TestCopyToContainer` | `go test ./internal/engine -run Copy` |
| Read-only: copy out streams; copy in is refused by the wrapper and by the request hook; the tripwire counts 20 mutations | `TestReadOnlyCopy`, `TestReadOnlyCoversEveryMutation` | `go test ./internal/engine -run ReadOnly` |
| The fake's `GET`/`HEAD`/`PUT /containers/{id}/archive`: a file, a directory, a symlink, a FIFO, a path through a symlinked directory, a missing path, an unknown container; uploads that replace, merge and record themselves and the change list; refusals (missing parent, not a directory, file over directory and the reverse, traversal, absolute) that change nothing | `TestArchiveGet`, `TestArchiveStatHEAD`, `TestArchivePut`, `TestArchivePutRefuses` | `go test ./internal/fakeengine -run Archive` |
| The fake against the real CLI: `docker cp` of a file, a directory (with a link) and a symlink out, modes kept, a missing path; a file and a directory (with a link) in, a missing parent, a file over a directory | 10 checks in `scripts/cli-crosscheck.sh` | `make crosscheck` |
| The plan: the walk's counts and words; `TierConfirm`; refusals with no steps built; the job copies a tree into the fake exactly; a file to another name is not nested; the daemon's refusals are the job's error; a source gone since the confirmation is the local error; no file's contents in the title, target, effects, description, status or output (a sentinel file) | `TestCopyIn*` | `go test ./internal/plan -run CopyIn` |
| The view: `o` and `i` on a container, the image sentence, a deleted path, read-only refusing `i` and offering `o`; the forms' prefilled destination, rule sentence, container and daemon; the local refusals (exists, missing parent, parent a file, `~user`) before any archive request; the absolute path shown for `~/x` and a relative path; copy out of a file, a directory with its link, a FIFO skipped and named, a daemon refusal leaving nothing; a cancel mid-stream leaving nothing; copy in confirmed only by `y`; the change list read once after the job, and not at all once the view is closed; the footer, the help and the README agreeing | `TestFilesCopy*`, `TestFilesHelpAndFooter`, `TestCopyKeysAreDocumented` | `go test ./internal/ui -run 'FilesCopy\|FilesHelp\|CopyKeys'` |
| The real binary: a file copied out of `shop-web-1` in read-only mode has the container's bytes and mode, with one archive `GET` and no mutation; a local directory copied in, captured form and confirmation, exactly one `PUT`, the fake's tree, the change list read again; an existing local destination refused before any archive request | `TestCopyOut`, `TestCopyIn` | `go test ./internal/e2e -run Copy` |
| A real daemon, read-only: one path of a named container copied out by the desk and by the real `docker cp`, the two trees identical (names, types, permission bits, link targets, bytes); copy in refused before the wire | `TestRealDaemonCopyReadOnly` (opt-in) | `DOCKER_DESK_REAL_HOST=… DOCKER_DESK_REAL_COPY_CONTAINER=<name> go test ./internal/engine -run TestRealDaemonCopyReadOnly` |

Screens: `docs/screens/56-copy-in-form.txt` and `docs/screens/57-copy-in-confirm.txt` (150×42),
captured by `TestCopyIn`.

What is not proven: a copy **in** was never sent to a real daemon. The test guard refuses, for
every test, to open a real daemon read-write (B3), and this round did not change that. The upload's
shape is proven against the client library and the fake, and the fake against the real CLI's
`docker cp`, which sends the same request (`PUT` at the destination's parent with the entry
renamed); that is the same chain of evidence as every other mutation. The way out was checked
against a real daemon (`TestRealDaemonCopyReadOnly`, on a symlink and a directory).

## Round nineteen: re-creating a container

A re-create stops a container, renames it and creates another from a configuration the desk
derived; the risk is a setting lost on the way. The derivation is pure and proven field by field
and family by family; the plan runs against the fake with every failure injected; the fake is
held to the real `docker create` and `docker rename`; and the derivation is checked, read-only,
against every container of a real daemon.

| What | Proven by | Command |
| --- | --- | --- |
| The derivation: identity, process, environment (every `NAME=value`), labels, health check, stop signal and timeout; what the old image supplied left to the new image (environment entries, command, entrypoint, labels, working directory, stop signal, each part of the health check, exposed ports); the entrypoint and command rules | `TestCloneLeavesTheOldImagesDefaultsToTheNewImage`, `TestCloneCarriesTheContainersOwnSettings`, `TestCloneEntrypointAndCommandRules`, `TestCloneHealthCheckKeepsOnlyWhatDiffers` | `go test ./internal/plan -run Clone` |
| Ports, storage, networks, restart and limits: a binding with address and port, one the daemon picks, exposed-only ports not published, a read-only bind, a named and an anonymous volume by its name; two networks with aliases (not the old short ID), host and none; the restart policy and every limit, unset staying unset | `TestClonePortsAndStorage`, `TestCloneNetworks`, `TestCloneRestartAndLimits`, `TestCloneOptionsMapsEveryField` | `go test ./internal/plan -run Clone` |
| Refusals: one container per family (29 cases) and per family the field review added (20 cases), three families named at once, the daemon's own defaults not refused | `TestCloneRefusesEachFamily`, `TestCloneRefusesTheReviewedFamilies`, `TestCloneNamesEverySetting`, `TestCloneDaemonDefaultsAreNotRefused` | `go test ./internal/plan -run Clone` |
| No environment value in a refusal, the image summary or an error, a broken document included | `TestCloneNeverQuotesAnEnvironmentValue` | `go test ./internal/plan -run NeverQuotes` |
| The previous name: free, taken, a third choice, shortened to 128, exhausted; a set-aside name recognised | `TestPreviousName` | `go test ./internal/plan -run PreviousName` |
| The engine: the create form's body byte for byte as the previous engine sent it; every clone field on the wire (config, host config, networking config, exposed-only ports unbound); an unparseable port refused before the wire; rename, a taken name (409), an unknown container (404), the request recorded | `TestCreateFormRequestIsUnchanged`, `TestCreateCloneRequestBody`, `TestCreateCloneRefusesAnUnparseablePort`, `TestRenameContainer` | `go test ./internal/engine -run 'CreateForm\|CreateClone\|Rename'` |
| Read-only: rename refused by the wrapper and the request hook; the tripwire counts 21 mutations | `TestReadOnlyCoversEveryMutation`, `TestReadOnlySendsNothing` | `go test ./internal/engine -run ReadOnly` |
| The fake: rename's 204, 400 (invalid, unchanged), 404, 409 and its event; create then inspect reports every clone field, merged over the image as the daemon stores it; a missing network and an alias on the default bridge refused before anything is created | `TestContainerRenameHTTP`, `TestContainerCreateThenInspectReportsTheCloneFields` | `go test ./internal/fakeengine -run 'Rename\|CreateThenInspect'` |
| The fake against the real CLI: `docker create` with every carried field, compared with `docker inspect` field by field; `docker rename`, a taken name, an invalid name | 22 checks in `scripts/cli-crosscheck.sh` | `make crosscheck` |
| The plan: four steps (three for a stopped container) with their dependencies and no removal; the original name held by another container, a missing network, a taken derived name, a set-aside container; the reading with a sentinel value across title, target, effects, warnings, blockers, step descriptions and notes | `TestRecreatePlanSteps`, `TestRecreatePlanChecks`, `TestRecreatePlanReading` | `go test ./internal/plan -run RecreatePlan` |
| Execution: success, the request log in order, the job naming both containers, the new container derived again to the same configuration and re-created again; a stopped container gets no stop; the tag moved before the first step (nothing sent) or gone; the tag moved between the rename and the create (nothing created); stop, rename, create and start each refused, with what remains and no deletion; cancelled after the rename | `TestRecreateSucceeds`, `TestRecreateOfAStoppedContainerSendsNoStop`, `TestRecreatePinnedTagMovedSendsNothing`, `TestRecreateTagMovedBeforeTheCreateCreatesNothing`, `TestRecreateFailures`, `TestRecreateCancelledAfterTheRename` | `go test ./internal/plan -run Recreate` |
| The tab and the key: the offer and its note; no offer, and the reason, for refused settings, a digest, an ID, the same image, another platform, an unresolved tag; `A` refused with no request in read-only mode and with a selection; the reads behind the key and their outcomes; the dialog's content, Enter, `y` and a wrong word sending nothing, Escape; the word typed ahead; a sentinel value nowhere — tab, dialog, job, status, a refused create's message — while the create carried it; after the job, the new row and the old row; help and README agreeing | `TestRecreate*` | `go test ./internal/ui -run Recreate` |
| The real binary: report-job's tab, `A`, `recreate`, the three requests in order, the old container stopped under its derived name, the new one running; a privileged container refused with nothing sent; captured at 100 and 80 columns | `TestRecreate`, `TestRecreateRefused` | `go test ./internal/e2e -run TestRecreate` |
| A real daemon, read-only: a clone derived from every container, each carried field equal to the daemon's document decoded independently, the old image's defaults accounted for, no environment value in a shown line, the containers unchanged | `TestRealDaemonRecreateReadOnly` (opt-in) | `make real-readonly-check` |

Screens: `docs/screens/58-recreate-confirm.txt` (100×40), `docs/screens/59-recreate-confirm-80x24.txt`,
`docs/screens/60-recreate-refused.txt` (100×40) and `docs/screens/61-recreate-refused-80x24.txt`,
captured by `TestRecreate` and `TestRecreateRefused`.

On this machine `make real-readonly-check` derived a clone from all eight containers of Docker
29.10.0 with no field differing; two were refused, rightly (`extra_hosts`, and the `none` log
driver). `TestRealDaemonReadOnly` fails there, before and after this round, on the unchanged
`HEAD` too: it reads every container's logs, and the daemon refuses for the container whose log
driver is `none`. That is the machine, not the desk, and it was not changed here.

What is not proven: **no re-create has been sent to a real daemon.** The test guard refuses, for
every test, to open a real daemon read-write (B3), and this round did not change that. The
create's and the rename's shapes are proven against the client library and the fake, and the
fake against the real CLI's `docker create` and `docker rename`; the derivation is proven against
real inspect documents. The closed model covers the fields of the pinned API (moby `api`
v1.56.1, docs/DECISIONS.md G18): **a setting a newer daemon adds is not detected**, and would
not be carried.

`make crosscheck` has the same three red checks as rounds fifteen to eighteen — `dangling
images`, `system df images`, `system df containers` — which were recorded, not fixed, here.

## Round twenty: the daemon's default mode on a named volume

A named volume the daemon mounted without a mode reports `Mode: "z"`; that is the daemon's
default, not an SELinux relabel the operator chose. The clone accepts it for a volume and still
refuses `Z` on a volume and any label on a bind. The evidence is the clone tables, a fake that
reports the daemon's default, the real CLI's inspect, and the read-only derivation.

| What | Proven by | Command |
| --- | --- | --- |
| A default named volume is carried, alone and combined with `ro`; `Z` on a volume and `z` on a bind still refuse | `TestClonePortsAndStorage`, `TestCloneRefusesTheReviewedFamilies` | `go test ./internal/plan -run Clone` |
| The re-create path against the daemon's real shape: a container created with a named volume through the fake's create is inspected and derived without a refusal; the test fails if the volume exception is removed | `TestCloneCarriesADefaultVolumeFromTheFake` | `go test ./internal/plan -run DefaultVolumeFromTheFake` |
| The fake records the mode each spelling carried and reports the daemon's default for a volume with none (`Mounts` volume `z`, `Mounts` bind empty, `-v …:ro` `ro`, `-v …:Z` `Z`, empty bind mode empty) | `TestContainerCreateReportsMountModes` | `go test ./internal/fakeengine -run MountModes` |
| The desk re-creates a moved-tag container that has a named volume, at 100 columns, and the new container still mounts it | `TestRecreateCarriesADefaultVolume` | `go test ./internal/e2e -run DefaultVolume` |
| The real CLI records the mode and the fake matches it | the create and re-create sections of `scripts/cli-crosscheck.sh` compare `{{.Mode}}` | `make crosscheck` |
| The derivation against a real daemon: every container decoded, with a refused storage family logged rather than skipped | `TestRealDaemonRecreateReadOnly` | `make real-readonly-check` |

The rule is proven at the clone, the fake, the re-create plan, the real CLI and the read-only
derivation. **No re-create was sent to a real daemon:** the test guard forbids it (B3), and the
read-only check sends GET/HEAD only. The rule covers the mode strings the pinned API's daemon
records; a mode a future daemon invents is not classified, and one that newly becomes a default
would be visible in the read-only check's logged refusal.

`make crosscheck` has the same three red checks as rounds fifteen to nineteen — `dangling
images`, `system df images`, `system df containers` — which were recorded, not fixed, here.
`TestRealDaemonReadOnly` keeps its pre-existing failure on this machine (a container whose log
driver is `none`, B37).


## Round twenty-one: saving an image's archive

Saving is a read that writes one local file, so it is proven on both sides: the fake daemon's
request log says only the pin and the archive `GET` were sent, and the folder written to is
listed after every outcome — nothing may be left in it but the archive, and after a cancel or
a failure nothing at all.

| Property | Tests | Run |
| --- | --- | --- |
| One writer: `WriteStream` shares `WriteFile`'s rules — 0600, no replacement, folder must exist, hidden temporary file, hard-link publication; a source error comes back as itself and leaves nothing; a local write error is a `WriteError`; a refused path never calls the source; a file that appears meanwhile is not replaced | `TestWriteStream*`, `TestWriteFile*` | `go test ./internal/report` |
| The action: `w` sends nothing with the details loaded, one inspect without them (a second `w` adds none), a failed inspect opens nothing, a stale answer is dropped; the menu offers it from List and Details, `w` in Details wraps | `TestSaveArchiveKey*`, `TestSaveArchiveInspect*`, `TestSaveArchiveFailedInspect*`, `TestSaveArchiveMenuAndDetailsKey` | `go test ./internal/ui -run SaveArchive` |
| The job: one pin by the reference, one `GET /images/get` with the reference and the inspected platform (`linux/arm64/v8` too), the file is the fixture byte for byte at 0600; untagged is saved by ID; the tag moved, the image gone, a daemon error, a write failure, a destination taken meanwhile and a cancel mid-stream each leave nothing and say why | `TestSaveArchiveWritesTheFixture`, `…Untagged…`, `…Platform`, `…TagMoved`, `…ImageGone`, `…DaemonError`, `…WriteFailure`, `…DestinationTaken…`, `…CancelMidStream` | `go test ./internal/ui -run SaveArchive` |
| The form: the prefilled path for a tagged and an untagged row, the platform, the whole resolved path (wrapped, never cut), no size quoted; `~`, a missing folder, a folder, a file, a symlink, `~user` refused with nothing sent; bound to its image when the highlight moves; a selection refused; read-only saves with GETs only | `TestSaveArchiveForm*`, `TestSaveArchivePathRefusals`, `…TildeExpansion`, `…HighlightMoves`, `…RefusesASelection`, `…ReadOnly` | `go test ./internal/ui -run SaveArchive` |
| The safety tables: every action is mutating unless it is listed as a read (only Images' `w`), and read-only refuses every other | `TestEveryActionKeyIsCovered`, `TestReadOnlyDisablesEveryAction` | `go test ./internal/ui -run 'EveryActionKey\|ReadOnlyDisables'` |
| End to end: the real binary saves nginx:1.27, wide and at 80×24 read-only; the tar is the fixture, names the tag, mode 0600, one archive GET with the platform; a cancel from the Jobs pane leaves the folder empty | `TestSaveImageArchive`, `TestSaveImageArchiveCancel` | `go test ./internal/e2e -run SaveImageArchive` |

Screens: `docs/screens/65-save-image-form.txt` (150×42),
`docs/screens/66-save-image-form-80x24-read-only.txt` and
`docs/screens/67-save-image-cancelled.txt`.

## Round twenty-three: pushing one tag to its registry

A push is the first request whose effect lands outside every daemon the desk watches, and the
first that carries a credential *to* the daemon. It is proven from four directions: Docker's
client library against the fake (the request, the header, the stream), the real `docker` CLI
against the fake (the endpoint's shape), the UI model key by key (consent, credential sources,
refusals), and the real binary on a pseudo-terminal. The fake's push log is the witness: it
records every push request with its tag and its `X-Registry-Auth` exactly as received, so
"nothing was sent" and "this credential was sent" are both assertions, not claims.

| Property | Tests | Run |
| --- | --- | --- |
| The request: one `POST /images/{name}/push?tag=<tag>`, the credential as `X-Registry-Auth` (none when there is none), aggregated layer progress that never moves backwards, the daemon's digest and size, a second push reporting the layers already present, nothing local changed | `TestPushImage` | `go test ./internal/engine -run Push` |
| Refused before sending: no tag (no `:latest` fallback), a digest, a tag with a digest, surrounding spaces, an empty or invalid reference | `TestPushImageRefusesBeforeSending` | `go test ./internal/engine -run Push` |
| Read-only: refused by the wrapper and by the HTTP hook beneath it, no progress callback, no mutation | `TestPushImageReadOnly`, `TestReadOnlySendsNothing`, `TestReadOnlyCoversEveryMutation` (23 mutating methods) | `go test ./internal/engine -run 'Push\|ReadOnly'` |
| Failures in the daemon's words, classified: a tag the daemon lacks (`KindNotFound`), a registry refusal in the stream and a 401 (`KindDenied`); a daemon that quotes the credential back — in the stream and in an HTTP error — has it scrubbed from the message and every wrapped error | `TestPushImageFailures`, `TestScrubber` (a two-character secret too), `TestPushDigestParsing`, `TestPushImageIgnoresAnotherTagsDigest` (a canned daemon reporting a digest for another tag: "not known", never claimed) | `go test ./internal/engine -run 'Push\|Scrubber'` |
| Cancel closes the stream and the registry holds no manifest | `TestPushImageCancel` | `go test ./internal/engine -run PushImageCancel` |
| The plan: typed with the tag, one step pinned to the image ID, the registry, every effect (created or moved, cannot be undone, local unchanged, nothing built, other tags stay); untagged, not-its-tag and gone refused; a push mixed with another step refused | `TestPushPlan`, `TestIsPushPlan` | `go test ./internal/plan -run Push` |
| Execution: the credential read first, then the pin, which is the last request before the push; the credential resolved once and sent, the digest and the unchanged line logged, no credential in the log or status; a moved tag, a gone image and a failing helper send nothing (and a moved tag reads no credential); no credential still pushes; a refusal claims nothing and its escape sequence is neutralised; a cancel says layers may remain and never "not attempted"; a daemon that goes away mid-stream says whether the tag moved is not known; read-only reads no credential | `TestExecutePush*` | `go test ./internal/plan -run ExecutePush` |
| The action: `p` and the menu open the typed confirmation with nothing sent; `y`, a bare Enter and the wrong word send nothing; untagged, a selection, read-only and `--no-registry` refused with nothing sent (read-only and `--no-registry` with a counting credential helper that must not run); the dialog names the reference, short ID, registry and login source and no credential value | `TestPushKeyConfirmAndPush`, `TestPushFromTheMenu`, `TestPushRefusals` | `go test ./internal/ui -run Push` |
| Credential sources: `auths`, a `credHelpers` helper that answers, none (warned, still pushable), a registry that then refuses, a helper that fails (refused, its output never shown), a helper that answers for the dialog and fails — printing a secret — when the job reads it again (nothing sent, nothing shown), a helper not installed, a source that changed after the dialog (nothing sent), a re-login from the same source (honoured) | `TestPushCredentialSources` | `go test ./internal/ui -run PushCredential` |
| The link: unencrypted `tcp://` and unverified TLS warned (not blocked); verified TLS and a unix socket not | `TestPushLinkWarning` | `go test ./internal/ui -run PushLink` |
| Arming: the tag typed and Enter in the dialog's first moments are ignored | `TestPushConfirmationMustBeArmed` | `go test ./internal/ui -run PushConfirmation` |
| The job: layer progress and the fraction while it runs, the digest at the end; cancel; a registry refusal with the local tags unchanged | `TestPushJob` | `go test ./internal/ui -run PushJob` |
| The safety tables: push is in `TestNoSingleKeystrokeMutates` (key alone, decline, Enter, mistyped word, then exactly one `POST …/push`) and `TestEveryActionKeyIsCovered` | `TestNoSingleKeystrokeMutates/push_image` | `go test ./internal/ui -run 'NoSingleKeystroke\|EveryActionKey'` |
| The fake against Docker's own CLI, with a private `DOCKER_CONFIG`: the repository line, layers pushed, the digest line, the local tag kept, `Layer already exists` on a second push, `No such image`, a registry refusal leaving the tag | the push section of `scripts/cli-crosscheck.sh` (8 assertions) | `make crosscheck` |
| End to end: the real binary at 150×42 opens the confirmation (registry, `login auths`), refuses `y`, pushes on the typed tag; exactly one push request with the tag and a decodable `X-Registry-Auth`; progress, the digest on screen, no credential on screen; read-only and `--no-registry` at 80×24 send nothing | `TestPushImage`, `TestPushImageRefused` | `go test ./internal/e2e -run PushImage` |

Screens: `docs/screens/68-push-confirm.txt` (150×42), `docs/screens/69-push-done.txt` and
`docs/screens/70-push-80x24-read-only.txt`. The Images hints now list `p push`, so the eight
captures that show them were regenerated with `make e2e`.

**No push was sent to a real daemon or a real registry.** The test guard forbids a read-write
connection to any daemon but the fake, the fake asks no registry, and the cross-check's push
names `registry.sandbox.invalid`, which never resolves. What is not proven: a real registry's
behaviour behind a real daemon (blob mounts across repositories, a manifest list, a quota
refusal's exact words), which the desk passes through as the daemon reports them.

**What was run, on this machine, and what it showed.**

- `go vet ./...` and `gofmt -l` — clean.
- `go test ./...` — every package passes except `internal/e2e`, which failed once in two full
  runs, each time in a different test unrelated to push (`TestMouseWheelConfirmation` in the
  first run was this round's fault — a test picks the safety table by index and push had been
  inserted mid-table; it is now appended — and `TestRecreateCarriesADefaultVolume` in the
  second). Run alone on an idle machine, `go test ./internal/e2e` passed twice in a row (87 s,
  91 s), as it did twice on an untouched export of `HEAD`.
- `go test -race ./...` — green on the final code. An earlier race run, under load, failed
  `TestReadOnlyFlag`, `TestHubLogBufferIsBounded` and `TestSaveArchiveImageGone`, none of them
  in code this round touched; they did not recur.
- `make crosscheck` — 141 passed, 0 failed (8 of them the new push section), with a private
  `DOCKER_CONFIG` for the whole script.
- `make e2e` — **not green, and not because of push.** `TestRecreateCarriesADefaultVolume`
  fails under `-update-screens` on this branch *and* on an untouched export of `HEAD` (two runs
  each); other timing-sensitive tests (`TestComposeDeclared`, `TestProcessesView`,
  `TestRemoteOverTCP`, `TestSpace`) fail in some runs under load, on both. The push tests
  (`TestPushImage`, `TestPushImageRefused`) passed in every run. Only the captures this round
  changes were kept — the three new ones and the eight existing ones whose Images hint line now
  lists `p push`; every other rewritten capture differed only in socket paths, clock times and
  CPU figures and was restored, so no capture from a failed run is committed.

## Round twenty-four: reading one file of a container

The reader is the first place the desk draws bytes a container chose. It is proven from three
directions: the pure preview (bounds, classification, escaping) byte by byte; the read job
against a stub daemon that answers with everything except the file asked for; and the UI model
and the real binary against the fake daemon, whose request log is the witness for "one `GET`,
for exactly that path" and "nothing was sent".

| Property | Tests | Run |
| --- | --- | --- |
| The preview: a 40-line script whole; an empty file (empty, not binary); 3 MiB cut at 1 MiB with no more than one byte read past the bound; exactly 1 MiB whole and 1 MiB + 1 cut; a stream longer than its header's size cut, a shorter one an error; 20,000 lines cut at 10,000; a 3 KiB line cut at 2 KiB, on a character boundary; NUL, invalid UTF-8, an ELF header binary with no bytes kept; a NUL past the bound not judged; a cut inside a character not binary | `TestPreviewText`, `TestPreviewEmptyFile`, `TestPreviewLargeFileIsCutAtTheByteBound`, `TestPreviewExactSizeRead`, `TestPreviewManyLines`, `TestPreviewLongLine`, `TestPreviewBinary` | `go test ./internal/files -run Preview` |
| Escaping: CSI, OSC title and clipboard, BEL, a lone CR, DEL, BS, FF, VT, C1 CSI, NEL, bidirectional overrides and isolates, line separators and the BOM are visible escapes; CRLF is a line end; tabs expand; a backslash is kept; every byte value comes out inert or binary, and every Unicode code point comes out of the line escaper as neither a control nor a format character | `TestPreviewEscapesControls`, `TestPreviewEveryByteIsInert` | `go test ./internal/files -run Preview` |
| Cancellation and failure: a cancelled read returns the context's error and an empty preview; cancelled before it starts, nothing is read; a reader's own error keeps nothing | `TestPreviewCancellation` | `go test ./internal/files -run Preview` |
| Names: `escape.Name` escapes format characters (bidirectional, zero-width, soft hyphen, tags) as it does C1 controls; no code point leaves it as a control or a format character | `TestNameIsInert` | `go test ./internal/escape` |
| Nothing before Enter: moving, ordering and opening directories send nothing; Enter sends one archive `GET` for exactly the path; the image's archive is not read | `TestReaderNothingIsSentBeforeEnter` | `go test ./internal/ui -run Reader` |
| Before the image's tree is built: an added file and a changed file open from the container, no image archive is requested; Enter on a directory, and `a`, still read the archive | `TestReaderOpensAnAddedFileBeforeTheTreeIsBuilt` | `go test ./internal/ui -run Reader` |
| Refusals, each with its type and "Nothing was sent": symlink, hard link, character and block device, FIFO, another archive type, a deleted path, a path beneath a deleted directory; a directory is opened as before; an image's file says image files are not read, and an image's link is named — no archive request and no job in any case | `TestReaderRefusesWhatIsNotARegularContainerFile`, `TestReaderDoesNotReadImageFiles` | `go test ./internal/ui -run Reader` |
| The answer is exactly the one regular file asked for — twenty answers from a stub daemon: the file (accepted, with the header's size, mode and owner); a stat for another name, a directory, a symlink, a FIFO, a socket, a device; a tar whose first entry is a directory, symlink, hard link, FIFO, device, another name, a path (`../app.conf`), a hostile name; two entries; an empty archive; not an archive; a cut archive; no trailer. One request each, the stream closed each time, nothing kept on refusal, no contents and no raw escape in any error | `TestReaderAcceptsOnlyTheOneRegularFileAskedFor` | `go test ./internal/ui -run Reader` |
| Failures: a 404 path and a vanished container ("not there any more", the daemon's words), a 500 (the daemon's message, escaped), a path that became a link or a directory since the tree was read (refused, the link's target not read), a cancel mid-stream (the context's error, stream closed) — no contents kept or drawn, the tree unchanged | `TestReaderReportsADaemonFailureAndACancellation`, `TestReaderFailures` | `go test ./internal/ui -run Reader` |
| Cancel: `c` while reading cancels the job and the reader says so with nothing kept; Esc while reading cancels, closes and the job hands nothing over; a run dropped before its job ends keeps nothing, and a result taken is moved out | `TestReaderCancel`, `TestReaderRunDroppedKeepsNothing` | `go test ./internal/ui -run Reader` |
| Read-only: the same bytes, and the only container request is the archive `GET` | `TestReaderInReadOnlyMode` | `go test ./internal/ui -run Reader` |
| The box: path, container, type, mode, owner, time, size in the container now, the image's size for a changed path, the source and its not-a-snapshot note, what is shown; Esc and `q` close onto the same cursor, expansion, order, filter and offset, the tree drawn line for line as it was, no contents left; bounds named on screen (1 MiB, 10,000 lines, 2 KiB); scroll keys; wrap on and off; an empty file; binary files with metadata and no bytes; 80×24 and a resize keep the frame's geometry | `TestReaderHeaderAndClosing`, `TestReaderBoundsAndBinary`, `TestReaderAt80Columns` | `go test ./internal/ui -run Reader` |
| Input: 44 keys — the tree's, the desk's and the action keys — leave the tree, the desk, the daemon and this machine untouched and open no dialog; `?` opens the keys over the reader; the hit map holds no tree row and no text row behind the reader; a click reaches nothing; the wheel scrolls the reader alone | `TestReaderTakesEveryKey`, `TestReaderMouse` | `go test ./internal/ui -run Reader` |
| The content boundary: a marker in a file is on screen in the reader and nowhere else — not what the filter searches, not any job's title, target, status, log or error, not the status line, not the export of the listing, not on screen after closing; one file is written on this machine, the export | `TestReaderContentStaysInTheReader`, `TestReaderJobLogsNoContent` | `go test ./internal/ui -run Reader` |
| Escaping, end to end: a file of clear-screen, cursor-home, colour, title, clipboard, C1 and bidi sequences is drawn as visible escapes, wrapped and unwrapped, and the frame written to the terminal carries none of them raw; NUL and invalid UTF-8 give binary metadata with no bytes; a path with an escape sequence, a newline and an override is asked for byte for byte and drawn escaped in the reader, the job and the status line | `TestReaderEscapesHostileContentAndPath` | `go test ./internal/ui -run Reader` |
| From the independent review: a megabyte of daemon error, or of archive entry name, is repeated as 400 bytes and says it was cut, with no raw byte at the cut; the focused daemon changing mid-read cancels the job, which hands nothing over | `TestReaderRepeatsOnlyASentenceOfWhatTheDaemonSays`, `TestReaderIsDroppedWhenTheDaemonChanges` | `go test ./internal/ui -run Reader` |
| The keys are documented | `TestReaderIsDocumentedInTheKeys`, `TestFilesHelpAndFooter` | `go test ./internal/ui -run 'Reader\|FilesHelp'` |
| End to end: the real binary at 140×40 reads a changed file before the image's archive was ever read (one `GET`, that path), keys behind it do nothing, a binary file shows no bytes, a slow read is cancelled and leaves the tree, an image's file is refused with nothing sent, nothing is written on this machine; at 80×24 in read-only mode the same bytes, GETs only | `TestFileReader` | `go test ./internal/e2e -run FileReader` |

Screens: `docs/screens/71-file-reader.txt` (140×40), `docs/screens/72-file-reader-binary.txt`
and `docs/screens/73-file-reader-80x24-read-only.txt`. The Files captures whose footer now
offers `⏎ read the file` were regenerated.

**What is not proven.** A real daemon's archive for a single file has been read by this
project's copy-out against a real daemon (round eighteen) and has the shape the reader checks
— one entry, named as the path's last element — but the reader itself was run only against the
fake: the test guard forbids anything else. A daemon that followed a path's final symlink and
named the target's contents with the link's own name could not be told from a regular file;
no daemon is known to do so (`docker cp` copies a link as a link).

WHAT_WAS_RUN

## Round twenty-five: tagging and untagging an image

A tag is the first request that can take a name away from an image nobody was looking at —
Docker moves a tag without a word — and an untag is one reference away from a deletion. Both
are proven from four directions: Docker's client library against the fake (the request, and
what is refused before one is built), the real `docker` CLI against the fake (the endpoint's
shape, the silent move), the plan and its job against the fake (what the job re-checks), and
the UI model and the real binary key by key. The fake's request log and its tag log
(`TagRequests`: the source as sent, the image it resolved to, the image the tag was moved
from) are the witnesses, so "nothing was sent" and "this image, by its ID" are assertions.

| Property | Tests | Run |
| --- | --- | --- |
| The request: one `POST /images/sha256:<id>/tag` with exactly `repo` and `tag` (no force, nothing else), a registry host and port kept in `repo`; no tag means `tag=latest`; a tag another image holds is moved and that image keeps its data and other tags; tagging what is there changes nothing; no pull, push, distribution or auth request | `TestTagImageSendsOneRequestByID`, `TestTagImageDefaultsToLatestAndMoves` | `go test ./internal/engine -run Tag` |
| A missing source is the daemon's 404 in its own words, with the store unchanged and nothing in the fake's tag log; the fake emits the daemon's image `tag` event with the image's ID and the new reference | `TestTagImageMissingSource`, `TestTagImageEvent` | `go test ./internal/engine -run Tag` |
| Refused before a request is built — twelve shapes: an empty source or target, a digest target, a tag and a digest, an upper-case repository, a space, a newline, a bad tag, and a source carrying a path traversal, a query, an extra path segment or a space. Zero requests of any kind reach the daemon | `TestTagImageRefusesBadRequestsBeforeSending` | `go test ./internal/engine -run Tag` |
| Read-only: the wrapper returns `ErrReadOnly`, the HTTP hook refuses the `POST` behind it, the store is unchanged; the wrapper covers every mutating method (24) | `TestTagImageReadOnly`, `TestReadOnlyCoversEveryMutation`, `TestReadOnlySendsNothing` | `go test ./internal/engine -run 'Tag\|ReadOnly'` |
| Normalisation — ten accepted forms (`acme/api` → `acme/api:latest`, `docker.io/library/alpine:3` → `alpine:3`, `localhost:5000/team/api`, a host with a port and a tag, surrounding blanks trimmed, a 128-character tag), each a fixed point; eighteen refused: empty, blank, a space, a tab, a newline, an escape sequence, a digest, a tag and a digest, upper case, a bad tag, an empty tag, a 129-character tag, two colons, a path traversal, a query, a scheme, a bare image ID, non-ASCII | `TestNormalizeTag` | `go test ./internal/plan -run NormalizeTag` |
| The owner lookup: free; this image (a target that is also one of its repository tags); another image, with its ID, short ID and references; the same target asked for its holder; an untagged source; the same repository with another tag is free; a daemon that lists the long form names the same target | `TestTagOwner` | `go test ./internal/plan -run TagOwner` |
| The tag plan: one `OpTagImage` step whose ID is the image's ID and which records the target and the image shown as holding it; the move warning names the other image; an untagged source; already this image, a missing image and an ID that is not a `sha256` digest are not applicable with "nothing was sent"; a digest target is the form's error | `TestImageTagPlan` | `go test ./internal/plan -run ImageTagPlan` |
| The tag job: creates (one mutation, by ID, never forced); moves what was shown; **refuses a target that changed** — absent → another image, image B → image C — with zero mutations and the new holder untouched; a target that already names this image sends nothing and succeeds; a target freed meanwhile is a plain create; a vanished source is the daemon's 404 with the store unchanged; eight malformed steps (no target, a source by reference, a source with a path, a target not normalised, with a digest, with white space, a recorded holder that is not an image ID) send no request at all; read-only sends no request at all, the inspect included; an inspect answer that carries no image ID is a refusal, not "the target is free" | `TestExecuteTagCreates`, `TestExecuteTagRefusesAnAnswerWithoutAnID`, `TestExecuteTagMovesWhatWasShown`, `TestExecuteTagRefusesATargetThatChanged`, `TestExecuteTagAlreadyThisImageSendsNothing`, `TestExecuteTagTargetFreedMeanwhile`, `TestExecuteTagSourceGone`, `TestExecuteTagRefusesMalformedSteps`, `TestExecuteTagReadOnlySendsNothing` | `go test ./internal/plan -run ExecuteTag` |
| The untag plan: one removal of the reference, pinned to the image, `KeepsData`, size 0, typed word = the tag (the tag, not the port, of `localhost:5000/team/api:v1`), effects naming what remains; the last reference refused with "would delete the image" and `d remove`; a missing image, a missing reference, another image's tag and an untagged row refused with "nothing was sent"; a digest reference, a path-shaped reference, an upper-case one and one carrying an escape sequence refused, the sequence never repeated raw | `TestImageUntagPlan` | `go test ./internal/plan -run ImageUntagPlan` |
| From the independent review: the other references named in the untag confirmation are escaped (an escape sequence and a bidirectional override among them are never drawn raw); a digest reference is not another tag — `u` refuses when only one remains, `d` on the same row is unchanged, and a job whose other tag vanished leaving only a digest reference fails with zero mutations; a holder whose ID is not the daemon's form is refused by the plan and by the job | `TestImageUntagPlanOtherReferences`, `TestImageTagPlanRefusesAnOddHolder`, `TestExecuteUntagRefusesWhenOnlyADigestReferenceRemains`, `TestExecuteTagRefusesMalformedSteps` | `go test ./internal/plan -run 'OtherReferences\|OddHolder\|DigestReference\|Malformed'` |
| The untag job: one `DELETE /images/<reference>`, never forced, the image left under its other reference, no deletion logged; a moved tag refuses with "the tag moved" and zero mutations; a reference that became the last one refuses with zero mutations and the image intact, and planned afresh is refused before any dialog | `TestExecuteUntagKeepsTheImage`, `TestExecuteUntagRefusesAMovedTag`, `TestExecuteUntagRefusesWhatBecameTheLastReference` | `go test ./internal/plan -run ExecuteUntag` |
| `t`: the form opens bound to the image's ID and references with nothing sent; typing sends nothing and restates `acme/web` as `acme/web:latest`; Enter starts one job, one request by ID, the row appears, the fake logged the tag and the Events pane shows `img tag`; an explicit tag with a registry port | `TestTagKeyFormAndJob`, `TestTagExplicitTagAndRegistryPort` | `go test ./internal/ui -run 'TestTag'` |
| Eight refused targets (empty, digest, tag and digest, upper case, bad tag, space, path, image ID): the form says why before Enter and shows no "will create"; Enter keeps the form, says "Nothing was sent", starts no job and sends no mutation | `TestTagRefusedTargetsSendNothing` | `go test ./internal/ui -run TagRefused` |
| An untagged image is tagged by its ID; read-only and a selection refuse `t` and `u` with nothing sent and no job, and a selection's menu offers neither; a form open on a desk that became read-only refuses on Enter | `TestTagUntaggedImageByID`, `TestTagAndUntagRefusals`, `TestTagFormRefusesWhenReadOnly` | `go test ./internal/ui -run 'TestTag'` |
| The owner branches: already this image — the form says so, Enter keeps it and sends nothing; another image — named with its short ID, what it keeps and "the tag will MOVE", and Enter completes the move with the other image's data and other tag intact; **the target changed after the form** (absent → another image, B → C, the list not yet caught up) — the job fails with "the target changed", names the new holder and sends no mutation | `TestTagAlreadyThisImageSendsNothing`, `TestTagMoveIsNamedAndCompletes`, `TestTagTargetChangedAfterTheForm` | `go test ./internal/ui -run 'TestTag'` |
| A move must have been on screen: with the arming delay on, a held target typed and entered in one motion is not taken ("has only just appeared", the holder named, no mutation, no job, the tag where it was), nor is a repeated Enter in the same moment; after the delay Enter completes the move; a plain create typed and entered at once is taken. The same when the image list changes what the target names under an open form | `TestTagMoveTypedAndEnteredAtOnceIsNotTaken`, `TestTagOwnerChangeUnderTheFormMustBeRead` | `go test ./internal/ui -run 'TagMoveTyped\|OwnerChange'` |
| The source is the image's ID: the row's own reference moving to another image between `t` and Enter does not redirect the tag; a source that vanished is the daemon's 404 and nothing else is tagged | `TestTagSourceIsTheImageIDNotItsReference`, `TestTagSourceGone` | `go test ./internal/ui -run TagSource` |
| `u`: the typed confirmation names the reference, the image, what remains and that nothing goes to a registry; `y`, a bare Enter, a wrong tag, `remove`, another of the image's tags and the full reference send nothing and say so; the tag removes exactly that reference, the image stays under the other, the row goes, no deletion is logged | `TestUntagTypedTagKeepsTheImage`, `TestNoSingleKeystrokeMutates/untag_(u)` | `go test ./internal/ui -run 'Untag\|NoSingleKeystroke'` |
| `u` refused before any dialog: the last tag ("only tag", "would delete the image", `d remove`), an untagged row (no request at all), and a tag that became the last one since the list was drawn; a tag that moved after the confirmation, and one that became the last after it, fail the job with zero mutations and the image intact | `TestUntagRefusedBeforeAnyDialog`, `TestUntagRefusesAMovedTag`, `TestUntagCannotBecomeADeletion` | `go test ./internal/ui -run Untag` |
| The local boundary: under `--no-registry`, with a credential helper configured, both actions work, no pull, push, distribution or auth request is sent, nothing is forced and the helper is never run | `TestTagAndUntagUnderNoRegistry` | `go test ./internal/ui -run NoRegistry` |
| Both keys work from the Details pane and the action menu; the form fits 80×24 with its longest warning and an error; every action key has a safety test (`t` is a form, `u` is in the table); the keys list and the README document both | `TestTagAndUntagFromDetailsAndMenu`, `TestTagFormFitsTheMinimumTerminal`, `TestEveryActionKeyIsCovered`, `TestTagAndUntagAreDocumented` | `go test ./internal/ui -run 'Tag\|EveryActionKey'` |
| The real `docker` CLI against the fake: `docker tag` by image ID with no tag (`:latest`), with a registry host and port, tagging what is there, a move from another image (that image keeps its data and other tags), a missing source, a digest target; `docker rmi` of one of several tags only untags | the `== tag` section (11 checks) | `make crosscheck` |
| End to end: the real binary at 150×42 under `--no-registry` tags an image (the form, one request by ID, the new row, the `img tag` event), shows the move warning and declines it, untags with the tag typed (`y` refused), and the image stays; the last tag is refused before any dialog; at 80×24 in read-only mode both keys are refused with nothing sent | `TestTagAndUntagImage`, `TestUntagLastTagRefused`, `TestTagAndUntagReadOnly` | `go test ./internal/e2e -run 'Tag\|Untag'` |

Screens: `docs/screens/74-tag-form.txt`, `75-tag-done.txt`, `76-tag-move-warning.txt`,
`77-untag-confirm.txt`, `78-untag-done.txt`, `79-untag-last-tag-refused.txt` (150×42) and
`80-tag-80x24-read-only.txt`. The captures whose Images hint line now lists `t tag  u untag`
were regenerated.

**What is not proven.** Between the job's inspect of the target and the tag request there is
no lock: the Engine API has no compare-and-swap for a tag, so another client moving the target
inside those few milliseconds is not noticed (the same window every pinned action of the desk
has). The real daemon was not sent a tag: the test guard forbids a mutation on anything but
the fake, and the endpoint's shape is what `make crosscheck` checks with Docker's own CLI.
A daemon that lists a digest reference (`repo@sha256:…`) among an image's tags was stood in
for by the fake only; `u` treats such a reference as not keeping the image, which is the safe
reading whatever a given daemon does with it.

What was run for this round, on Linux with Go 1.26.5 and Docker CLI against the fake only.
The test suite needs a short temporary directory: the fake daemon listens on a unix socket
under `os.TempDir()`, and a path longer than 108 bytes cannot be bound — every command below
was run with `TMPDIR=/tmp`.

- `gofmt -l`, `go vet ./...` — clean.
- `go test ./...` — every package passed, `internal/e2e` (96 s) and `internal/ui` (184 s)
  included.
- `go test -race -p 1 ./...` — every package passed except one test in `internal/ui`,
  `TestReaderTakesEveryKey` (round twenty-four's reader; it presses neither `t` nor `u`), which
  saw one stray container-inspect `GET`. It is a timing flake that this round did not cause:
  under the race detector it failed 1 run in 40 on this branch and 2 in 80 on an untouched
  checkout of `HEAD`, and 0 in 40 without the detector. It was left as found. No data race was
  reported anywhere; the new tests passed under the detector in every run.
- `make crosscheck` — 152 passed, 0 failed (11 of them the new `== tag` section).
- `make e2e` — **not green, and not because of this round.** `TestRecreateCarriesADefaultVolume`
  failed in both full runs on this branch and in a full run on an untouched checkout of `HEAD`
  (as round twenty-three recorded); `TestComposeDeclared` failed in both runs here and passed
  on `HEAD`'s one run, and both pass when run alone on this branch, with and without
  `-update-screens`. The same package passed in full, twice, without `-update-screens` (above).
  The three tag tests passed in every run. Only the captures this round changes were kept —
  the seven new ones and the nine existing ones whose Images hint line now lists
  `t tag  u untag` (08, 24, 27, 37, 42, 43, 52, 65, 68); every other rewritten capture was
  restored, so no capture from a failed test is committed. Task 5.3 of the change is therefore
  left open rather than ticked.

## Round twenty-six: copying an image between daemons

A copy is the first action that writes to a daemon the operator is not looking at, with bytes
another daemon wrote. It is proven from five directions: Docker's client library against the
fake and against a stub daemon (the request, the decoding and its bounds); the real `docker`
CLI against the fake (`docker save | docker load` between two fakes: the endpoint's shape);
the plan and its two-engine executor against two fakes (what is re-checked, what is refused,
what is claimed); the archive guard against archives built for the purpose and against
archives a **real** daemon writes, read-only; and the UI model and the real binary key by
key. The fakes' request logs and the target's load log (`LoadRequests`: the bytes that
arrived, the image registered, every reference moved and from which image) are the witnesses,
so "the source is only read", "nothing was sent" and "no tag moved" are assertions.

| Property | Tests | Run |
| --- | --- | --- |
| The request: one `POST /images/load` with `application/x-tar`, the archive reaching the daemon byte for byte, `platform` sent to API 1.48+ and omitted for 1.47; messages decoded (progress never past its total, an unknown JSON message ignored, a non-JSON line passed on as text), "Loaded image" and "Loaded image ID" collected | `TestLoadImageRequest`, `TestLoadImagePlatformGuard`, `TestLoadImageIntoTheFake` | `go test ./internal/engine -run Load` |
| A daemon's error is the load's error in its words: inside a 200 answer (`errorDetail`, or `error` alone) and as an HTTP refusal; nothing is reported loaded | `TestLoadImageStreamError`, `TestLoadImageHTTPError` | `go test ./internal/engine -run Load` |
| The answer is bounded: a 2 MiB message ends the load instead of being buffered; of 1000 "Loaded image" lines 64 are kept; a 100 kB status is cut at 4 KiB | `TestLoadImageBoundsTheStream` | `go test ./internal/engine -run Load` |
| Cancelling closes the request, during the answer and during the upload (the fake sees the archive stop and registers nothing); the result is the context's error | `TestLoadImageCancel` | `go test ./internal/engine -run Load` |
| Read-only: `LoadImage` returns `ErrReadOnly` without reading a byte of the archive or sending a request; the wrapper covers every mutating method (25) | `TestLoadImageReadOnly`, `TestReadOnlyCoversEveryMutation` | `go test ./internal/engine -run 'Load\|ReadOnlyCovers'` |
| The fake's load: both archive layouts register the image under its reference with the config's diff IDs and platform, named by the config's digest; a second load changes nothing; an existing tag is moved and its image keeps its data; an untagged archive loads untagged; four malformed archives load nothing; a refusal before the archive and a failure inside the answer register nothing | `TestLoadRegistersTheArchive`, `TestLoadMovesAnExistingTag`, `TestLoadUntagged`, `TestLoadRefusesAMalformedArchive`, `TestLoadInjectedFailure` | `go test ./internal/fakeengine -run Load` |
| The plan: typed, the word is the tag or the short ID; effects name the image, size, platform and both daemons; tag new / named by another image (warned, recorded) / the same build already there (blocked, by content, under another ID) / target unreadable (blocked) / target ID not a digest (blocked); untagged and digest-only rows go by ID; insecure links warned for each end; no platform said | `TestCopyImagePlan` | `go test ./internal/plan -run CopyImagePlan` |
| Refused before a dialog: image gone, an ID that is not a digest, a reference not the image's, a reference that does not read back as itself, an answer for another image, the same daemon twice, a platform that is not plain words (six shapes: a query, a traversal, a space, an escape sequence, 33 characters, JSON) | `TestCopyImagePlanRefusals`, `TestCopyPlanRefusesAnOddPlatform` | `go test ./internal/plan -run 'CopyImagePlanRefusals\|OddPlatform'` |
| The comparison: the same build under two IDs is the same; nil and empty are equal; platform, a layer, fewer, more, reordered layers, command, entrypoint, user, environment names, labels and ports each differ and are named; a hostile layer ID is escaped | `TestSameBuild` | `go test ./internal/plan -run SameBuild` |
| One copy's requests: the source gets its pin and exactly one `GET /images/get` (the reference, the platform) and no mutation; the target its state, exactly one `POST /images/load` and, after it, one inspect and its history; no push, pull, distribution or auth request to either; **no file on this machine** — the job runs with a temporary directory, home and working directory that are one empty folder and leaves it empty | `TestExecuteCopySuccess` | `go test ./internal/plan -run ExecuteCopySuccess` |
| The image arrives: under the tag, as the same build, under another ID than the source's; an untagged one untagged; a tag another image held is moved, named before and reported after, and that image keeps its other names; the target's other images untouched | `TestExecuteCopySuccess`, `TestExecuteCopyUntagged`, `TestExecuteCopyMovesTheTargetTag` | `go test ./internal/plan -run ExecuteCopy` |
| Nothing is streamed when: the source tag moved, the source image is gone, the source cannot be read, the target gained the tag, the target's tag moved to another image or to none, the target cannot be read, the source refuses the archive — each with zero loads and zero mutations on either daemon | `TestExecuteCopyRefusesBeforeTheStream`, `TestExecuteCopyTargetChangedFromTheDialog` | `go test ./internal/plan -run ExecuteCopy` |
| Failures are attributed: the source's stream breaking mid-way names the source and the bytes; the target refusing (HTTP) or failing (in its answer) names the target with its message; the target stopped mid-load is "became unreachable … after N were streamed"; none produces an image, none claims one, the source is unchanged | `TestExecuteCopySourceFailsMidStream`, `TestExecuteCopyTargetFails`, `TestExecuteCopyTargetDisconnects` | `go test ./internal/plan -run ExecuteCopy` |
| Cancel mid-stream: the job is cancelled, both streams closed (the target sees its request end and registers nothing), layers "may remain", no ✓ | `TestExecuteCopyCancel` | `go test ./internal/plan -run ExecuteCopyCancel` |
| Verification: another layer chain, another platform, another config, nothing under the name, and a target that cannot be read afterwards each fail the job, named, with no ✓; an image without layers says what was compared | `TestExecuteCopyVerification`, `TestExecuteCopyOfALayerlessImage` | `go test ./internal/plan -run 'ExecuteCopyVerification\|Layerless'` |
| **The archive guard.** Passed, in pieces of 1, 7, 512, 513, 4096, 32768 bytes and whole, with every byte handed on: both layouts tagged and untagged, the manifest first, the long form of a tag, zero padding, and the exact shape a containerd-store daemon writes for one platform (two descriptors, one an attestation). Refused, each before the last byte of the file at fault is handed on: another tag beside or instead of the confirmed one, any tag on an untagged copy, a digest reference, two images, none, a second `manifest.json`, `a/../manifest.json`, `./manifest.json`, `Manifest.JSON`, a naming file that is a symlink, a hard link or a directory, an entry placed through a link to the root, `index.json` and `repositories` naming another, a hostile name (escaped), not a tar, data after the end, a truncated archive, an 8 MiB naming file | `TestArchiveGuardPassesWhatADaemonWrites`, `TestArchiveGuardRefuses`, `TestArchiveGuardReleasesItsReader` | `go test ./internal/plan -run ArchiveGuard` |
| A source that sends more than was confirmed: an archive naming the target's `resident:1` beside or instead of the copy's tag is stopped — `resident:1` still names its image, the target registered nothing, no ✓; a truncated archive is the source's failure; a target that reports a reference beyond the confirmed one fails the job; an untagged image is found by the IDs the archive carries when the target reports none | `TestExecuteCopyRefusesAnArchiveThatNamesMore`, `TestExecuteCopyRefusesATruncatedArchive`, `TestExecuteCopyChecksWhatTheTargetSaysItLoaded`, `TestExecuteCopyFindsAnUntaggedImageByTheArchivesOwnIDs` | `go test ./internal/plan -run ExecuteCopy` |
| What a daemon says is text: an escape sequence, a title change, a bell, a forged "✓" line and a carriage return from the target's load stream reach the job's log, status and error escaped | `TestExecuteCopyEscapesTheTarget`, `noControl` in every failure test | `go test ./internal/plan -run ExecuteCopy` |
| Read-only (either engine): refused before any request to either daemon. `plan.Execute` refuses a copy plan, and a copy step smuggled into another plan, with nothing sent. A malformed copy plan — no specification, blocked, two steps, another operation, an odd image ID, a pin that differs, an odd target owner, one daemon twice, a step naming something else, a tag not normalised, a path in the tag, an odd platform, not typed — is refused with nothing sent; one engine twice is not two daemons | `TestExecuteCopyReadOnly`, `TestExecuteRefusesACopyPlan`, `TestExecuteCopyRefusesAMalformedPlan`, `TestCopyPlanRefusesAnOddPlatform` | `go test ./internal/plan -run 'Copy'` |
| One job on two daemons: recorded under the target with the source in `From`; "running on" both; removing either is refused, names the job and marks nothing; a third daemon is not held; never started when either is closing, or when the pair is not two different daemons; single-daemon jobs unchanged | `TestPairHoldsBothDaemons`, `TestPairRefusedWhenEitherDaemonIsClosing`, `TestPairNeedsTwoDifferentDaemons`, `TestSingleDaemonJobsAreUnchanged` | `go test ./internal/jobs -run 'Pair\|Daemon'` |
| The session: removing the source or the target of a running copy is a `RefusedError` naming it; a focus change does not interrupt it; afterwards both can be removed, and a copy cannot start on them | `TestRemovalRefusedForEitherDaemonOfACopy` | `go test ./internal/session -run Removal` |
| The action: with one daemon, or with only disconnected others, `C` says a second connected daemon is needed and names `M`, with zero requests; a selection refuses; read-only refuses from the key and from the menu with zero requests to either daemon; `--no-registry` copies | `TestCopyNeedsASecondConnectedDaemon`, `TestCopyRefusesASelectionAndReadOnly`, `TestCopyIsAvailableUnderNoRegistry` | `go test ./internal/ui -run Copy` |
| The chooser: opening it asks neither daemon about the image; connected members are listed with name, endpoint, engine and version; a disconnected one is listed as unusable with its reason and Enter on it does nothing and sends nothing; choosing one builds the confirmation with reads only | `TestCopyChooserListsMembers` | `go test ./internal/ui -run CopyChooser` |
| The confirmation: both daemons by name, endpoint and context, the image, short ID, platform and tag carried; tag created / moved (the other image's short ID) / already present (refused; typing and `y` send nothing) / target unreadable (refused); an untagged row's word is its short ID; Enter alone, `y` and a wrong word send nothing and the dialog stays; a chooser and a confirmation that have only just appeared ignore input typed ahead | `TestCopyConfirmationTagEffect`, `TestCopyUntaggedImage`, `TestCopyConfirmationIsTyped`, `TestCopyConfirmationMustBeReadFirst` | `go test ./internal/ui -run Copy` |
| The session changing under the dialog: the target removed, or its daemon lost, turns the open confirmation into a refusal — "The target is gone" — that no key gets past; a focus change drops the dialog; a daemon being removed when the word is completed gets no job that runs | `TestCopyTargetRemovedWhileTheDialogIsOpen`, `TestCopyFocusChangeDropsTheDialog`, `TestCopyNotStartedOnADaemonBeingRemoved` | `go test ./internal/ui -run Copy` |
| Long endpoints and small terminals: with the longest socket path a unix socket allows and a 43-character context name, at 80×24, 100×30 and 140×40, every frame is exactly the terminal's size, both endpoints are in the identity block in full, no identity line is wider than the dialog, the prompt and the input are on screen, and the copy completes | `TestCopyConfirmationFitsLongEndpointsAndTheMinimumTerminal` | `go test ./internal/ui -run CopyConfirmationFits` |
| The job in the desk: the image appears on the target and in its list once focused; the source has no mutation and the same images and references; the job is recorded against both daemons, listed and announced as `on <target> from <source>`, its output names both endpoints; while it runs the bytes are shown, neither daemon can be removed, a third is not held, focus moves without interrupting it; `c` cancels it and the target registers nothing; a target failure is announced with both names and the daemon's escape sequence as text | `TestCopyJobCopiesTheImage`, `TestCopyJobCancelAndHeldDaemons`, `TestCopyFailureIsAnnouncedWithBothDaemons`, `TestTwoDaemonJobIsNamedWithBoth` | `go test ./internal/ui -run 'Copy\|TwoDaemonJob'` |
| A daemon's own name is text: a target whose `/info` name carries an escape sequence, a title change and a bell reaches no frame as control characters — in the chooser, the header or the "connected" notice (the last two were raw before this round) | `TestCopyEscapesTheTargetsOwnName` | `go test ./internal/ui -run CopyEscapes` |
| The safety tables and the documents: every action key is covered; the help, the action menu and README name `C` and say what it does and does not do | `TestEveryActionKeyIsCovered`, `TestCopyIsDocumented` | `go test ./internal/ui -run 'EveryActionKey\|Documented'` |
| End to end, the real binary and two fake daemons: the chooser, the confirmation, `y` and Enter without the word sending nothing, the job, exactly one load on the target and no mutation on the source, no registry request, **an empty home and temporary directory afterwards**, "Already present" on the second attempt, the target's list after focusing it; at 80×24 a copy whose tag will move, neither daemon removable from the picker while it runs, a cancel that leaves the tag where it was; `--read-only` refusing before the chooser | `TestCopyImageBetweenDaemons`, `TestCopyImageMovesATagAndCancels`, `TestCopyImageReadOnly` | `go test ./internal/e2e -run CopyImage` |
| The real CLI against the fake: `docker save` on one fake piped into `docker load` on another prints the daemon's "Loaded image" line, the image has the saved layers and is listed under its tag, the same archive again changes nothing, and what is not an archive is refused | the `== image load` section | `make crosscheck` |
| A real daemon's archives, read-only (opt-in): saved by tag and by ID for the inspected platform, three images, each passes the guard for what was asked and is refused for an untagged copy and for another reference | `TestRealDaemonImageCopyGuardReadOnly` | `make real-readonly-check` |

Screens, from the real binary: `docs/screens/81-copy-image-destination.txt`,
`82-copy-image-confirm.txt`, `83-copy-image-done.txt`, `84-copy-image-already-present.txt`
(160×44), and at 80×24 `85-copy-image-tag-moves-80x24.txt` and
`86-copy-image-cancelled-80x24.txt`.

**The `image-copy` scenarios, walked (task 6.2).** Every scenario of the change's four spec
files has a test above: *the key*, *several selected*, *read-only*, *no registry* (the action
tests); *one daemon only*, *choosing a destination*, *a disconnected destination*, *the chosen
daemon is removed before confirming* (the chooser and dialog tests); *a tagged image*, *an
untagged image*, *the wrong word*, *`y` is not consent*; *the tag is new / names another image
/ the image is already there / the target cannot be read*; *tag moved*, *gone*, *platform*,
*the source is unchanged*; *success*, *cancelled*, *the source fails mid-stream*, *the target
refuses or fails*, *the target disconnects*; *the same build, whatever the store calls it*,
*different content*, *nothing to inspect*; *removing the source / the target*, *focus moves*;
and from the modified capabilities *a copy spans two daemons*, *removing either daemon of a
copy*, *a copy names its target* and *an existing target tag moves*. One thing no scenario
can be automated for: **a load into a real daemon**. The test guard refuses a read-write
connection to anything but a fake, by design, so the real daemon's handling of `POST
/images/load` — and of its `platform` parameter on a classic image store — is known from
Docker's API documentation, from the real CLI driving the fake, and from real archives read
through the guard, not from a real load.

**What is not proven.** Between the job's inspect of the target and the daemon's own load
there is no lock (the Engine API has no conditional load). A hostile target can answer the
verification as it likes. A hostile source can add unnamed manifests to an OCI archive, which
a containerd target keeps as untagged images: no name is created or moved. An untagged copy
between two real daemons depends on the target answering for one of the IDs the archive
carries, or reporting its own; that was exercised against the fake and against the real
daemon's archives, not against a real load. The fake's size-only images are not
self-consistent (DECISIONS K5) and do not copy.

What was run for this round, on Linux with Go 1.26.5, Docker CLI 29 against the fake, and —
read-only — Docker 29.10 (containerd image store, API 1.57). As before, every command needs a
short temporary directory, and `internal/ui` has a test that names `/tmp` itself: all were run
with `TMPDIR=/tmp`.

- `gofmt -l cmd internal`, `go vet ./...` — clean.
- `make test` (`go test ./...`) — three full runs. The first failed two existing UI tests
  this round had to answer for: `TestEveryActionKeyIsCovered` (the new action had no entry in
  the safety table) and `TestSaveArchiveMenuAndDetailsKey` (the new hint pushed
  `w save archive` off the 140-column hint line — which is why `C` is now the last Images
  action). The second, with the feature and the archive guard complete, passed every package
  (27; `internal/e2e` 109 s, `internal/ui` 192 s). The third, after the last small change to
  the guard, passed every package but `internal/e2e`, which lost `TestSpace` for the reason
  in the next point but one; `internal/plan` and `internal/ui` passed in it.
- An untouched checkout of `HEAD` (a separate worktree) — every package passed, once, before
  anything was changed: the baseline.
- `go test -race -p 1 ./...` — 26 packages passed, `internal/ui` included, and **no data race
  was reported anywhere**; the changed packages (`engine`, `fakeengine`, `jobs`, `plan`,
  `session`) passed under the detector again on the finished tree. `internal/e2e` lost two
  tests in that run (see next).
- `internal/e2e` is **flaky on this machine, on this branch and on `HEAD`**, and the three
  new tests are not among the failures. The package was green in four full runs on this
  branch (118, 109, 103 and 101 s) and lost one to three tests in seven others — a different
  test nearly every time (`TestComposeDeclared` most often; `TestSession`,
  `TestPackagesView`, `TestSpace`, `TestFilesView`, `TestFilesInTheSandbox`,
  `TestSaveImageArchiveCancel`, `TestRecreateCarriesADefaultVolume`, `TestMouseClickAndWheel`
  once each). Four full runs of an untouched `HEAD`, back to back in the same hour, were
  green twice and lost `TestComposeDeclared` twice and `TestRecreateCarriesADefaultVolume`
  once; `TestComposeDeclared` alone fails about one run in four on both. The one failure
  read in full was not a wrong screen: the harness had sent `Esc`, `Esc`, `q` 15 ms apart,
  the view was still open and "the program did not exit within 8s". The likely reading —
  not proven — is that the loaded machine delivered the keys in one read and the terminal
  layer took an `Esc` and the key after it for one chord. Run alone, `TestSpace` passed 8 of 8 and `TestMouseClickAndWheel` 12 of 12 on both
  trees; `TestSession`, `TestPackagesView`, `TestFilesInTheSandbox` and
  `TestSaveImageArchiveCancel` 4 of 4; `TestFilesView` 3 of 4, the failure just described.
  `TestCopyImageBetweenDaemons`, `TestCopyImageMovesATagAndCancels` and
  `TestCopyImageReadOnly` passed in every run, full or alone. The harness's key pacing was
  left as found: it is not this round's, and changing it would touch every e2e test.
- `make crosscheck` — 157 passed, 0 failed (5 of them the new `== image load` section).
- `make e2e` — **not green, and not because of this round**: `TestComposeDeclared` and
  `TestRecreateCarriesADefaultVolume` failed in its one run, as rounds twenty-three and
  twenty-five recorded. Only the captures this round changes were kept — the six new ones
  (81–86) and the eleven existing ones whose Images hint line now ends
  `… w save archive  C copy to daemon` (08, 37, 52, 65, 68, 74–79), all from tests that
  passed; every other rewritten capture was restored, so no capture from a failed test is
  in the tree.
- `DOCKER_DESK_REAL_HOST=unix:///var/run/docker.sock go test ./internal/plan -run
  TestRealDaemonImageCopyGuardReadOnly -v` — the opt-in read-only check (GET and HEAD only,
  enforced below the engine) against the machine's real daemon. Its **first run failed**:
  the guard refused every real archive, because a containerd-store daemon lists an unnamed
  attestation manifest beside the platform's (DECISIONS K6). With the rule corrected it
  passes: three images, each saved by ID and by tag for its platform (about 250 MB read and
  discarded), each passed for what was asked and refused for an untagged copy and for another
  reference. Nothing was written to that daemon, by this test or by anything else in this
  round; the test logs byte counts only. The archive metadata of the smallest local image
  (`hello-world`) was looked at with `docker save | tar -xO index.json manifest.json` to see
  the shape.
- README's "Trying it safely" steps for a copy were walked with the built binaries:
  `fake-dockerd` twice, `docker context create second …` under a scratch `DOCKER_CONFIG`
  (the operator's own configuration untouched), the desk on the first; `acme/report:1.4`
  copied and verified, `redis:7` — a size-only image — loaded and refused by the
  verification, as the text says.
- The independent review (DECISIONS K6): nothing critical or high; one medium and four low
  findings, all fixed, each with a test named in the table above.

## Round twenty-seven: the Attention view

The view is the first thing that reads a daemon the operator is not looking at, and it draws
what that daemon says. It is proven from four directions: the rules alone, with no daemon
(`internal/attention`, 99.0% of statements); the read run against two fake daemons, with their
request logs as witnesses of what was asked, how often and when it stopped
(`internal/session`); the UI model key by key, click by click and frame by frame
(`internal/ui`); and the real binary on a pseudo-terminal with two daemons
(`internal/e2e`). No real daemon was contacted in this round, by a read or otherwise.

### What each layer shows

| | Tests | Shows |
| --- | --- | --- |
| The ladder | `TestClassifyLadder` (32 cases, the precedence conflicts among them), `TestNothingIsFineWithoutEvidence` (every state × health × detail), `TestCertainIsTheCheapSubset` | one class per container; nothing fine without a healthy probe and a read restart count; the cue never disagrees with the view |
| Order and counts | `TestBuildOrdersAndCounts`, `TestBuildSpecScenarios`, `TestBuildEmptyAndClear`, `TestExitedTiesAndZeroTimes`, `TestCountsPartitionTheList` | restarting, unhealthy, dead, exits newest first, then watch; the counts add up to the list, whatever is read |
| Reading | `TestReadingIsNeitherAndSettles`, `TestSkippedIsNeverClassified`, `TestCandidatesOrder` | an unread exit is neither fine nor needing you, and settles on the answer; what is not inspected is in no class |
| The read run | `TestAttentionReadsEveryConnectedMember`, `…OneMemberFailsTheRestStaysUsable`, `…CloseStopsReads`, `TestSessionCloseEndsAttention`, `TestSessionCloseWaitsForAClosedRun` | one list and only the candidates' inspects per daemon; a failure stays in its block; closing stops the requests and the goroutines |
| The focused daemon | `TestAttentionSeedIsInstantAndAsksNoList` (session), `TestAttentionFocusedBlockIsInstant`, `…ReadsTheFocusedDaemonWhenItsListIsNotHeld` (ui) | its block is whole on the frame of the key, before any other daemon answers, and no list request reaches it |
| Bounds | `TestAttentionStopsAtTheBound`, `…InspectFailureIsCounted`, `…ListBeyondTheBoundIsCounted`, `TestConvertContainersBoundsADaemonsList`, `TestAttentionSaysWhatWasNotInspected`, `…SaysWhatWasNotLookedAt`, `…ListsABoundedNumberOfRows` | inspects stop at the bound and rows fill as answers arrive; the list, the strings and the rows are bounded, and what is left out is counted in words |
| Events | `TestAttentionRereadsOnTellingEventsOnly`, `…DebouncesABurst`, `…QuietViewSendsNothing`, `…FollowsABackgroundDaemonsEvents` | `die`, `oom` and `health_status` re-read that daemon and no other; 30 exits in 300 ms are at most one read per gap; a quiet view sends nothing but the ping it always sent |
| Evidence | `TestAttentionDoesNotClassifyOnAStaleDetail`, `…ListAndInspectDisagree` | nothing is classed on a detail an event has overtaken; a container that changes mid-read is in no class and costs one follow-up read, not a loop |
| Members coming and going | `TestAttentionMemberRemovedMidRead`, `…MemberDisconnectedMidRead`, `…UnreachableMemberHasNoRows` (session); `…MemberRemovedWhileOpen`, `…SurvivesAFocusChange`, `…DisconnectedMemberHasAReasonAndNoRows` (ui) | a removed member's read is cancelled and its block goes; a lost one keeps its reason and no rows, and is read again when it returns |
| The view | `TestAttentionOpensAndClosesWhereItWas` (four desk states × both close keys, three daemons), `…TitleTotalsHintsAndHelp`, `…EmptyAnswerIsSaidOnce`, `…SingleDaemon`, `…LongEndpointFits`, `…FailedReadKeepsTheRest` | restoration of pane, kind and highlight; every frame exactly the terminal's size at 140×40 and 80×24 |
| Moving | `TestAttentionNavigatesAndScrolls` (80×24 and 150×30), `…CursorSurvivesAReRead`, `…EnterNeedsItsRowOnScreen`, `TestAttentionMouse` | the cursor is always on screen, crosses blocks, survives a re-read; a click highlights and never jumps; nothing behind the view can be clicked |
| Enter | `TestAttentionJumpToAnotherDaemon`, `…OnTheFocusedDaemon`, `…ToAContainerThatIsGone`, `…ToADisconnectedMember`, `…IsDroppedByAKey` | the happy path, both failures with the desk put back, and typed-ahead keys that do nothing |
| Read-only | `TestAttentionIsReadOnly` (every printable key and 16 special ones, on a row of each daemon, with and without `--read-only`), `TestAttentionReadOnlySessionSendsOnlyReads` | no mutation, no confirmation, no job; the unfocused daemon receives only its ping, its event stream, container lists and inspects |
| Hostile text | `TestAttentionDrawsHostileTextAsText`, `TestDeskDrawsHostileContainerTextAsText`, `TestGuardLine`, `TestGuardLeavesTheDesksOwnFramesAlone`, `TestClipText` | an OSC title, a screen clear, a newline, a right-to-left override, a 5000-byte error and a hostile health word reach no frame — in the view, on the desk the jump lands on, in every Details tab and in a confirmation |
| The cue | `TestContainersStateCellShowsReportedHealth`, `TestAttentionCueCountsOnlyTheCertainSignals`, `TestCueTitleForms` | health in the STATE cell, warn-toned, never invented, never at a column's cost; the count is of dead, restarting and unhealthy only, follows the list and clears |
| The texts | `TestAttentionIsDocumented` | README and the help name the key, the view and its bounds — and the bounds are the code's |
| The real binary | `TestAttentionAcrossDaemons`, `TestAttentionCompactReadOnly` | two daemons, the cue, `H`, an exit on the unfocused daemon read unasked, Enter to its container, `--read-only` at 80×24 |

### The spec's scenarios, one by one (task 6.2)

Every scenario of the `container-attention` and `daemon-session` deltas has a covering test; none
was left to manual checking.

| Scenario | Covered by |
| --- | --- |
| Opening with several daemons | `TestAttentionOpensAndClosesWhereItWas` (three daemons, focused first, no mutation) |
| A disconnected member | `TestAttentionDisconnectedMemberHasAReasonAndNoRows`; `TestAttentionMemberDisconnectedMidRead`, `…UnreachableMemberHasNoRows` |
| Read-only | `TestAttentionIsReadOnly`; `TestAttentionReadOnlySessionSendsOnlyReads`; e2e `TestAttentionCompactReadOnly` |
| A restart loop · A failing probe · A failed exit · A clean exit · No healthcheck | `TestClassifyLadder`; `TestNothingIsFineWithoutEvidence`; shown as a count only: `TestBuildEmptyAndClear`, `TestAttentionTitleTotalsHintsAndHelp` |
| Out of memory | `TestAttentionRereadsOnTellingEventsOnly` (the fake's OOM kill: row, code 137, listed first); `TestAttentionTitleTotalsHintsAndHelp` (`exited 137 · OOM-killed · finished …`) |
| Several failures | `TestBuildOrdersAndCounts`, `TestExitedTiesAndZeroTimes`; `TestAttentionNavigatesAndScrolls` |
| An exited row while its code is read · The answer arrives | `TestReadingIsNeitherAndSettles`; `TestAttentionFocusedBlockIsInstant` |
| The focused daemon is instant | `TestAttentionFocusedBlockIsInstant`; `TestAttentionSeedIsInstantAndAsksNoList` |
| A background daemon changes | `TestAttentionRereadsOnTellingEventsOnly`; `TestAttentionFollowsABackgroundDaemonsEvents`; e2e |
| Nothing happened | `TestAttentionQuietViewSendsNothing`; `TestAttentionFollowsABackgroundDaemonsEvents`; e2e (1.5 s of silence) |
| A read fails | `TestAttentionOneMemberFailsTheRestStaysUsable`; `TestAttentionFailedReadKeepsTheRest` |
| Details fill in · The bound is reached | `TestAttentionStopsAtTheBound`; `TestAttentionSaysWhatWasNotInspected` |
| Mixed problems · Counts | `TestBuildSpecScenarios`; `TestAttentionTitleTotalsHintsAndHelp` |
| Jump to another daemon | `TestAttentionJumpToAnotherDaemon`; e2e |
| The container is gone | `TestAttentionJumpToAContainerThatIsGone` (on another daemon, and on the focused one) |
| Closing | `TestAttentionOpensAndClosesWhereItWas` |
| Nothing wrong | `TestAttentionEmptyAnswerIsSaidOnce` |
| An unhealthy row · No healthcheck is not healthy | `TestContainersStateCellShowsReportedHealth` |
| The count | `TestAttentionCueCountsOnlyTheCertainSignals` (two restarting, one unhealthy: three) |
| No actions | `TestAttentionIsReadOnly`; e2e `TestAttentionCompactReadOnly` |
| Out of scope | `TestAttentionTitleTotalsHintsAndHelp` (no image, volume, disk or registry text); `TestAttentionIsReadOnly` (no such request) |
| *daemon-session:* Attention reads a background daemon | `TestAttentionReadsEveryConnectedMember`, `…QuietViewSendsNothing`; e2e |
| *daemon-session:* Attention closes | `TestAttentionCloseStopsReads`; `TestAttentionFollowsABackgroundDaemonsEvents` (after Esc: no container request, and the exit is a notice again) |

### What was run, and what it said

The machine's `TMPDIR` is a long path under which a unix socket cannot be bound (the 108-byte
limit: `bind: invalid argument`), so every test command was run with `TMPDIR=/tmp` — where the
tests' sockets go on any machine that does not set it.

- `go vet ./...` — clean. `gofmt -l .` — nothing.
- `TMPDIR=/tmp make test` — three full runs (about four minutes each). **Every package passed
  in each except `internal/e2e`, which lost one test per run to failures that are not this
  round's:** `TestRecreateCarriesADefaultVolume` in the first two, `TestComposeDeclared` in the
  third. Both are named as intermittent in rounds twenty-three, twenty-five and twenty-six.
  - `TestRecreateCarriesADefaultVolume` was measured on an untouched checkout of `HEAD` in a
    separate worktree: 5 failures in 10 runs there, against 1 in 10 here. Its cause is its own:
    it types before the desk has drawn its first frame, when no key is accepted; every other
    caller of the same helper waits first. One line was added to wait as they do — a test-only
    change outside this round's scope, made because the cause was plain: 24 runs of it then
    passed.
  - `TestComposeDeclared` passed 8 of 8 alone on this tree. Its `scrollTo` helper pages down
    until text appears and can page past it under load; it was left as found.
  - `go test ./internal/e2e/ -count=1 -update-screens` alone: all of it passed (100 s).
- `TMPDIR=/tmp go test -race ./internal/attention/ ./internal/session/` — passed (three runs of
  the session package after the review's changes). `go test -race ./internal/ui/ -run
  'Attention|StateCell|Cue|ClipText|Guard|DeskDraws|Daemon|Mouse'` — passed. `make race` over
  the whole tree was not run: the UI package takes several times its four minutes under the
  detector.
- `make crosscheck` (the real `docker` CLI against the fake daemon only; the script refuses a
  server that is not the fake) — run 15 times because the fake's inspect changed (restart
  count, OOM kill, `State.Error`, `Dead`): **157 passed, 0 failed in 13 runs; 156 and 1 in two.**
  The one failure, captured in the second of them, is `create: environment`: the script expects
  `"LOG_LEVEL=info","EMPTY="` in that order and the CLI sometimes sends the two the other way
  round. It is the script's assertion and the CLI's ordering, not the fake's inspect; left as
  found, named here.
- **Screens.** Four new captures from tests that passed: `87-attention-cue`, `88-attention`,
  `89-attention-jump` (160×44) and `90-attention-80x24-read-only`. Five existing captures were
  kept because this round changes what they show — `shop-db-1`'s STATE cell now reads
  `● healthy` (01, 20, 23, 35, 64); the other 83 rewritten by the run differ only in clock
  times and statistics and were restored. **These are captures of two *fake* daemons on one
  machine: there is no screenshot of the view on a real multi-daemon session**, and none was
  attempted — the test guard keeps every test on the fake.
- The independent review (DECISIONS AT16): nothing critical; one high finding that predates
  the round and that Enter made reachable, four medium, four low — all fixed, each with a test
  named in that table.

### Not proven

- The view against a **real** daemon: what a real engine's list and inspect say about health,
  OOM kills and restart counts is known from Docker's own client library decoding them and from
  the real CLI driving the fake — not from a real container that was OOM-killed. `--read-only`
  with `H` is the careful first look: the view sends nothing but `GET`.
- Whether three restarts is the right threshold, and whether 200 inspects, 5000 containers and
  one read a second are the right bounds, on a daemon the size of a real production host.
- The frame guard on terminals other than the emulated one: it removes bytes, so the worst a
  wrong rule could do is drop a sequence the desk itself meant to send — and
  `TestGuardLeavesTheDesksOwnFramesAlone` shows the desk sends none.

## Round twenty-eight: a daemon's text, drawn as text

OpenSpec change `escape-daemon-text`. What had to be shown is negative — that nothing a daemon
chose reaches a frame as anything but text — so the instrument is a fixture and a sweep, not a
list of cases. No real daemon was contacted in this round, by a read or otherwise.

### The fixture

`fakeengine.SeedHostile` (not part of `SeedDemo`): one running container with its image, a
volume and a network. Each field carries a different class of value — a label with SGR 8
(conceal), a label with one backslash, a mount destination with a newline, a compose project
label with a C1 control, a command with a right-to-left override, an image tag with a plain
colour sequence, a name with a backslash and an OSC, a working directory with a byte that is
not UTF-8, and a user, a health word and an error with conceal.
`TestHostileFixtureReachesTheDecodedTypes` (`internal/engine`) prints every field as the
engine decoded it and finds its sequence there — and finds U+FFFD where the byte that is no
character was seeded, because JSON cannot carry one (DECISIONS ED5).

### The check

`bench.inert` (`internal/ui/hostile_test.go`) looks at the frame **as the desk drew it,
before the frame guard**: no line may hold anything the guard would remove, the fixture's
conceal or colour sequence, or a character that reorders text. A string drawn raw fails here
although the guard would have made it harmless. It then looks at the frame as written, and at
its geometry (every line exactly the terminal's width, exactly its height in lines). Every
test below runs at 120×40 and 80×24 unless it says otherwise.

| Test | Shows |
| --- | --- |
| `TestGuardEndsEveryColouredLineWithAReset` | a line carrying `ESC[8m` ends with a reset and the line after it is unchanged; fails against round twenty-seven's guard |
| `TestGuardLeavesTheDesksOwnFramesAlone` | every line of the desk's own frames is unchanged, or unchanged plus a reset it needed — asserted, not tolerated |
| `TestInfoDrawsHostileTextAsText` | Details › Info for all five kinds draws the literal escaped text (`note=shown\x1b[8mhidden-note`, `/data\nforged-line`, `proj\u009b2Jx`, `path=C:\\dir`…); a newline adds no line; nothing is escaped twice; an image's label is text in its Inspect document |
| `TestEveryViewDrawsHostileTextAsText` | every tab of every kind, the action menu, and whatever each action opens or says |
| `TestConfirmationsAndJobsOverHostileObjects` | a refused removal, a selection, a stop (`y`, the status line, the job's output, `POST …/<id>/stop`), a removal (typed, `DELETE …/<id>`), a volume and a network prune |
| `TestProjectNamedByAHostileLabelIsStopped` | a project whose label carries a C1 control is drawn as text and its container is found and stopped by the label's real value |
| `TestPickersOverHostileObjects`, `TestImageCopyPickerOverAHostileImage` | the connect, disconnect, daemon and image-copy pickers; a disconnect sent for the network's and the container's IDs |
| `TestEventsDrawHostileTextAsText` | an event's action, exit code, name and attributes as text; a failing `die` still toned bad and a look-alike of `kill` given neither its tone nor its column |
| `TestOverlayViewsDrawHostileTextAsText` | Space, Attention, Files (container and image, archive read) and analysed Findings |
| `TestFindingsDrawHostileArchiveNamesAsText`, `TestFindingsExportSaysWhatTheScreenSays` | an archive whose entry names carry conceal, a backslash and an override: the row, the detail block and every export format say the same text, and the secret beside them stays masked |
| `TestCopyInDrawsTypedPathsAsTextAndSendsThemRaw` | an ESC cannot be put into an input; a typed backslash and override are drawn as text in the form and the confirmation; the upload carries `a\b` with one backslash |
| `TestRecreateConfirmationOverAHostileContainer`, `TestHostileTextWithColourDisabled` | a re-create's confirmation; the `mono` theme |
| `TestUnreachableDaemonsReasonIsDrawnAsText`, `TestReviewFindingsStayFixed` | what the review found (DECISIONS ED15) |
| `internal/plan`: `TestPlansOverTheHostileFixtureAreText` | every plan constructor over the fixture: every shown string is text, escaped once; every word can be typed as shown; every sent identifier is the daemon's |
| `internal/plan`: `TestStepDescriptionsAreEscapedOnce` | one backslash is two in a target, a job target, a step and the job's log — and four if escaped again |
| `internal/plan`: `TestRequestsCarryRawBytes`, `TestDaemonRefusalIsEscapedInTheJob`, `TestSentErrMakesAForeignErrorText` | a stop, a rename to a typed name and a volume removal reach the fake under the raw identifiers; a daemon's refusal is text in the job's log and error |
| `internal/forensics`, `internal/changes`, `internal/report`, `internal/session` | live findings, evidence composed from file bytes, the Changes rows, the export's fields and a background daemon's notice |

### The spec's scenarios

| Scenario | Held by |
| --- | --- |
| A label carrying a colour sequence; a newline in a mount path | `TestInfoDrawsHostileTextAsText` |
| A confirmation restates the object | `TestConfirmationsAndJobsOverHostileObjects` |
| Colour disabled | `TestHostileTextWithColourDisabled` |
| Operator input drawn back; a path with a backslash is copied in | `TestCopyInDrawsTypedPathsAsTextAndSendsThemRaw` |
| A line the desk composed badly; the desk's own styling survives; an escaped line needs no repair | `TestGuardLine`, `TestGuardLeavesTheDesksOwnFramesAlone`, and `bench.inert` itself (an escaped line is one the guard has nothing to do to) |
| A project named by a label | `TestProjectNamedByAHostileLabelIsStopped` |
| A rename uses what was typed | `TestRequestsCarryRawBytes` |
| A name in a view and in a file; every byte is accounted for | `TestFindingsExportSaysWhatTheScreenSays`, `TestFindingsDrawHostileArchiveNamesAsText`, `TestNameIsInert` |

### What was run, and what it said

- `gofmt -l ./cmd ./internal` — nothing. `go vet ./...` — clean.
- `go test ./...` — **28 packages ok**, on the final tree. (Of three such runs during the
  round, one had a single end-to-end subtest, `TestProcessesView/29-processes`, time out at its
  8 s bound while the UI package ran beside it; it passed 12 of 12 alone, half of them under
  the race detector.)
- `./scripts/cli-crosscheck.sh` (the real `docker` CLI against the fake only) — **157 passed,
  0 failed.**
- `make e2e` — ok. **`docs/screens` is as committed**: the run rewrites the captures with new
  clock times, statistics and temporary paths, and they were restored. To tell a real change
  from that noise, the same run was made on the unmodified tree and the two sets compared
  with digits, padding and sparklines ignored: 16 of 93 differ, each by what the capture's
  moment decides — whether the inspect had landed (in either direction), a scroll position, a
  path wrapping one character earlier — and none by a word the change introduced. A first
  version of the change did change `02-images` (ED11); it was taken out for that reason.
  Found, not caused: 45 of the committed captures predate the Daemons strip and no longer
  match what the desk draws at HEAD.
- **`make race` did not pass as a whole, on this machine, in three runs** — and it does not
  pass on the unmodified tree either (one run: `TestReaderMouse`). No run reported a data
  race. What fails is a different timing-bounded test each time (`TestComposeDeclared`,
  `TestHubLogBufferIsBounded`, `TestReaderTakesEveryKey`, `TestProcessesView`,
  `TestAttentionMemberDisconnectedMidRead`), each of which passes alone under the race
  detector. Run one package at a time (`go test -race -p 1 ./...`), 27 of 28 packages pass
  and only the end-to-end package fails, on its 8 s waits; that package alone under the race
  detector passed 2 of 4 runs with the change and 3 of 3 without, and its `TestComposeDeclared`
  — a scroll that can overshoot when a frame is late — fails 3 times in 16 on the unmodified
  tree. So: the packages this round changed (`ui`, `plan`, `forensics`, `changes`, `report`,
  `session`, `engine`, `fakeengine`) pass under the race detector; the suite's own timing
  bounds are too tight for the detector on this machine, before and after.
- The temporary directory: the fake daemon listens on a unix socket under `TMPDIR`, and a
  socket path is at most 108 bytes. The session's own `TMPDIR` was longer than that, so the
  runs above were made with `TMPDIR=/tmp`.
- The independent review (DECISIONS ED15): nothing critical; eleven findings — one
  medium-high, three medium, one medium-low, five low, one informational, one of them this
  round's own regression — all fixed, eight with a test and three stated as fixed without one.

### Not proven

- **Any view the fixture does not reach.** The sweep proves what it draws; the review read the
  rest, and found seven sites that way.
- Text from a **registry** (the Upstream tab's reasons, the repository browser): not converted
  to the one mapping, and not in this change's threat model.
- A **real** daemon's strings: every value in this round came from the fake. What a real
  engine allows in a name is narrower than what the fixture seeds; what a hostile one sends is
  not.
- The per-line reset on terminals other than the emulated one: it is four bytes of SGR, which
  every terminal the desk's own styling works on honours.

## Round twenty-nine: a pane's text to a file

OpenSpec change `capture-pane-text`. What had to be shown: `W` writes what a pane **holds**
(not what fits), the same bytes from any terminal width, nothing that can act on a terminal,
through the one consent and the one writer, and with no request to the daemon. No real daemon
was contacted in this round.

### The tests

| Test | Shows |
| --- | --- |
| `internal/capture`: `TestTextIsPlainAndTrimmed` | SGR (`;` and `:` forms), OSC 0 and 52 (BEL, ST, C1 ST, unterminated), DCS, cursor moves, short escapes, a lone ESC, the 8-bit CSI, C0 controls, invalid UTF-8, a bidi override and isolate, a line separator and a tag character: none is raw in the file; visible escapes (`\x1b`) survive; padding is trimmed; one trailing newline; every header line is a `#` comment |
| `internal/capture`: `TestHeaderValuesStayOnTheirLine`, `TestTextSplitsEmbeddedNewlines` | no header value can end the header or forge a body line |
| `internal/capture`: `TestJSONIsTheDocument`, `TestJSONRefusesWhatDoesNotParse` | indented, first byte `{`, one newline, the same decoded document; U+202E, NEL, DEL and a tag character as `\u` escapes; empty, truncated, trailing and raw-control inputs are refused with no bytes |
| `internal/capture`: `TestStandardLibraryOnly` | `go list -deps` names no package of the desk's |
| `TestCaptureLogsAsksThenWritesOneFile` | `W` on Logs: the dialog, one format, `Tab` changes nothing, nothing before `y`, exactly one `0600` file after it, the status sentence, the bytes collected at `W` |
| `TestCaptureNeverReplaces` | an existing file refused at review; one that appears after review refused by the writer; a missing folder refused and not created |
| `TestCaptureRefusesAnEmptyPane` | Inspect loading, no log stream, Changes not built, Declared not compared, a job with no output: no dialog, no file, one sentence; Stats, Findings and the List: nothing at all, and no request |
| `TestCaptureInReadOnlyModeSendsNothing` | `--read-only`: written, and the fake's request count is unchanged |
| `TestCaptureInfoIsTheSameAtAnyWidth`, `TestCaptureLogsHoldsTheBuffer`, `TestCaptureProcessesKeepsEveryCellWhole`, `TestCaptureChangesWrapsAtThePage`, `TestCaptureDeclaredAfterTheComparison` | each captured at 80 and at 200 columns: identical bytes |
| `TestCaptureInspectIsTheDaemonsDocument` | `.json`, parses, names the highlighted container, is `capture.JSON` of the daemon's bytes |
| `TestCaptureLogsHoldsTheBuffer` | scrolled back to the top, every held line is in the file, oldest first; with a filter, only the matches and `2 of 5` in the header |
| `TestCaptureLogsRefusesAnotherContainersStream` | a stream that is not the highlighted container's is never written under its name |
| `TestCaptureEventsHoldsEveryEventWhole` | 40 events in a pane that shows fewer: all of them, no `…` |
| `TestCaptureProcessesKeepsEveryCellWhole` | a 5,600-character Java command line and a 41-character user name whole; no new `/top` |
| `TestCaptureJobOutputIsWhatTheViewerShows`, `TestCaptureReaderIsThePreview` | the job's output as the viewer builds it; the reader's preview |
| `TestCaptureOfHostileLogIsInert` | a container that writes OSC 52, an OSC title, a screen clear, an 8-bit CSI, BEL, CR and a bidi override: the file holds none of them raw, and the text around them |
| `TestCaptureKeyIsInTheFooterAndTheHelp`, `TestDocumentedCaptureKey` | the footers, the help next to `w`, and the README (it failed before the README was written) |
| `internal/e2e`: `TestCaptureFromTheSandbox` | the built binary in a pseudo-terminal, `--read-only`, its own HOME: Logs and Inspect captured through `y`; the log file's body byte for byte with its OSC gone; the inspect file parses and names the container; no request was sent by either capture; two files and no more |

### What was run, and what it said

This machine's default `TMPDIR` is longer than a unix socket path allows (108 bytes), so every
test that starts the fake daemon fails to bind under it, before and after this change. The
runs below use `TMPDIR=/tmp`.

- `go vet ./...`, `gofmt -l`: clean.
- `TMPDIR=/tmp make test`: every package passes except `internal/e2e`'s `TestCopyIn` and
  `TestFileReader`, which timed out (8 s) under the whole suite's load (load average about 9).
  Both pass alone, three times in a row, and in `make e2e`.
- `TMPDIR=/tmp make e2e`: passes; `docs/screens` regenerated (91 and 92 are new; twelve screens
  now show `W save text`; the rest differ in socket paths and times, as every run does).
- `-race` over `internal/capture`, `internal/report` and the capture, processes, events, reader
  and export tests of `internal/ui`: pass. The capture tests also passed four times in a row
  under `-race`.
- `openspec validate capture-pane-text --strict`: valid.
- Found failing on the unchanged tree too, with `TMPDIR=/tmp/cpt` (a short folder of its own):
  `TestAddedDaemonDownThenUp` and `TestFilesCopyOutRefusesLocalPaths` (`internal/ui`) and
  `TestTLSMaterialIsCheckedAtConstruction` (`internal/engine`) — the test guard's and the
  dialog's view of a temporary folder that is not `/tmp`. They pass with `TMPDIR=/tmp`.

### Not proven

- A capture of a full 5,000-line log of 2 KiB lines (about 10 MB) is collected on the UI's
  goroutine; its time was not measured. The design accepts the size and shows it before `y`.
- How an editor or pager renders a text capture holding characters outside the basic plane was
  not looked at; only that nothing in it can act on a terminal.

## Round thirty: the Layers tab

OpenSpec change `add-layers-tab`. What had to be shown: one row per build step; a step bound to
a layer only from evidence that cannot be wrong; sharing by layer content, with the image
itself never counted; nothing read engine-wide before `s`; the Findings analysis reused, not
repeated; the daemon's `created_by` never shown raw; `GET` only, in read-only mode too; and the
whole build in one file, the same at any width.

### The tests

| Test | Shows |
| --- | --- |
| `internal/forensics`: `TestStepsKeepEveryHistoryEntry` | a 5-entry history over 3 layers, in both archive layouts: order, the `Empty` flags, layers 1, 0, 2, 3, 0 |
| `internal/forensics`: `TestStepsDoNotBindWhenTheCountDisagrees` | two layer-making entries for three layers: `Layer` 0 on every step, the flags kept |
| `internal/forensics`: `TestStepsAndInstructionsAgree` | for every step that made a layer, `Report.Instruction(step.Layer)` and the layer's own instruction are the step's |
| `internal/forensics`: `TestStepsHoldNoBuildArgumentValue` | `RUN |1 TOKEN=…`: the step names the argument and the command and holds no value |
| `internal/report/collect`: `TestExportedImageReportHasNoStepList` | a config-only step is in the analysis and in none of the four exported formats; the JSON has no step field; no golden file changed |
| `internal/space`: `TestContentHoldersIgnoreDepth` | the same diff ID at the base's second depth and the app's third, fifth and sixth: each names the other, once; holders sorted; chain sharing finds nothing; an unread image has no answer |
| `internal/space`: `TestContentHoldersAreCopies`, `TestDiffsDoNotChangeTheByteAccounting` | a returned slice cannot change the index; `Groups`, `Frees` and `Agrees` are the same with and without diff IDs |
| `internal/fakeengine`: `TestSeedLayersServesStepsAndASharedLayerAtTwoDepths`, `TestImageHistoryOverride` | the sandbox's two images: 8 entries for 5 layers, newest first, 3 with a size, `EmptyLayer` never set; the base layer at one depth and the empty layer at different ones; one shared chain |
| `TestSpaceOpenedTwiceReadsNoLayersAgain`, `TestLayersTabUsesWhatSpaceRead` | the second open and `r` make no history request; the tab states holders from the Space view's read without `s` |
| `TestLayerReadFetchesOnlyWhatTheCacheLacks`, `TestLayerReadProgressLine` | three images, one cached: two inspects and two histories; `layers of image 12 of 412`; a second read starts nothing |
| `TestLayersFirstOpenSecondOpenAndMovingOn` | nothing asked while the tab is hidden; first open: one history, one archive; second open: neither; moving to another image cancels the first analysis |
| `TestLayersDrawsTheFindingsReport` | analysed on Findings first: exact steps at once, no second archive request |
| `TestLayersDaemonListBindsOnlyByCount` | 18 entries, 7 layers, 7 sized: 11 `config` rows, `L1`–`L7` in order, the header says the binding was counted, no archive requested |
| `TestLayersDaemonListRefusesAMismatch` | 3 sized entries for 5 layers and `EmptyLayer` false on all 8: no row names a layer or is called config, and the header and the block say why |
| `TestLayersExactListReplacesTheCountedOne`, `TestLayersCursorIsClampedWhenTheListShrinks` | Enter gives consent; the exact list replaces the daemon's; the cursor stays on the same index; a shorter list clamps it |
| `TestLayersRowsAtThreeWidths` | at 120, 80 and 60 cells and at 7, 12 and 30 rows: which columns are drawn, no line wider than the pane, the instruction and layer always there, the block's figures at 60; the frame's geometry on every step at 120×40 and 80×24 |
| `TestLayersBlockForALayerAConfigStepAndAnUnreadLayer`, `TestLayersBlockBeforeTheArchive` | a layer step's every figure with its source; a config step's sentence and no digest, size or holders; a zstd layer: what it wrote and deleted, both byte figures, `(zstd)` and a matching `diff_id`; a layer that does not decompress: the reason, the daemon's size, no file count or archive bytes; before the archive: the daemon's figures and "not known yet" |
| `TestLayersSummary`, `TestLayersSummaryOfAnIncompleteRead` | before `s`; a shared base with both figures and their sources; nothing shared, not "0 of"; three images that cannot be inspected: `at least`, the count, and `s` reads only those three |
| `TestLayersStatesWithNothingToShow` | no history; no layers; the image's own layers unreadable (not retried by a frame, read again by `s`); the analysis running and cancelled; a failed analysis and Enter; an archive of other layers — one line each, no row invented |
| `TestLayersManyHolders` | 40 holders: the row says 40, the block names what fits and `+N more` adding up to 40, the file names all 40, the untagged one by short ID |
| `TestLayersTabPositionAndCursorKeys` | the strip, `]` four times from Info, `[` back; `G g j k ↑ ↓ Home End Space PgUp PgDn`; no mutating request |
| `TestLayersKeysStartConsentAndCancel`, `TestLayersKeysAreInTheHelpAndTheFooter` | `s` starts one job for 17 images and says so; a second `s` starts nothing; cancelled: not known, and `s` again; Enter on a remote 2.4 GB image; `c`; the help section and the footer |
| `TestLayersInReadOnlyModeSendsOnlyGets` | `--read-only`: steps, sharing, analysis and capture; every request is a GET or HEAD |
| `TestLayersNeverHoldTheDaemonsRawInstruction` | a history carrying a build argument's value, a token and terminal escapes: none is in the cache, the frame, the capture, a job or the status line |
| `TestCaptureLayersIsTheWholeBuildAtAnyWidth`, `TestCaptureLayersWithoutTheArchive`, `TestCaptureOffersLayersAndNotTheTabsThatAreNotText` | 80 and 200 columns: identical bytes; scrolled to the last step, the file holds the first; the prefilled `layers-` name; independent of the cursor; without the archive it says so; `W` still does nothing on Findings and Upstream |
| `TestDocumentedLayersTab` | the README names the tab, its position, both sources, the content rule and every key, and the tab handles each key listed (it failed before the README was written) |
| `internal/e2e`: `TestImageLayers` | the built binary in a pseudo-terminal at 120×42 and at 80×24 `--read-only`: the steps and the config rows, `s`, the holders, the same content at another depth; one archive request, 18 history requests for 18 images, no request that is not a GET |
| `internal/space`: `TestRealDaemonLayersReadOnly` (opt-in) | a real daemon through the read-only engine: per image, layers, history entries and sized entries; sharers by chain and by content; chain sharing implies content sharing |

### What was run, and what it said

As in round twenty-nine, the runs use `TMPDIR=/tmp`: this machine's default is longer than a
unix socket path allows.

- `go vet ./...`, `gofmt -l`: clean.
- `TMPDIR=/tmp make test`: run three times. The first and the last passed whole. The second
  failed in this round's own `TestLayersKeysStartConsentAndCancel`: under the whole suite's
  load the analysis it meant to cancel had already finished. The three tests that must catch
  an analysis while it runs now slow the fake's archive to 500 ms a chunk instead of 40; they
  passed four times in a row, and then the whole suite did.
- `TMPDIR=/tmp make e2e`: run three times. The first failed in one test whose name was not
  kept (the output was cut to its last lines — a mistake of the run, not of the test); the
  second and third passed whole, and `TestImageLayers` passed six times in a row alone. Taken
  with the two e2e tests earlier rounds name as intermittent under load, it is recorded as
  not diagnosed rather than as fixed. `docs/screens` regenerated: 93 and 94 are new; the image
  tabs' screens now read `3/5` and show `Layers` in the strip; the rest differ in socket paths
  and times, as every run does.
- `-race`, by the reviewer, over the layer read, summary, states, cursor and raw-instruction
  tests of `internal/ui`: pass.
- `openspec validate add-layers-tab --strict`: valid.
- `make sandbox`: not opened interactively. `fake-dockerd -layers` was started as the target
  starts it and answered `GET /images/acme/steps:1/history` and the image list over its socket.
- `make crosscheck`: not run; the default sandbox it drives is unchanged (DECISIONS LY19).

**The real daemon** (Docker 29.10.0, containerd image store, 11 images), read only:

- `TestRealDaemonLayersReadOnly`, through the read-only engine (GET and HEAD only, refused
  below the wrapper too): one image list, and one inspect and one history per image. All 11
  histories bind by counting; 6 images share a layer by chain and 7 by content; one 26-layer
  image shares 5 layers by content and none by chain, and holds one diff ID more than once.
- The built binary, `--read-only`, in a pseudo-terminal, on `nginx`: 18 steps, 7 layers, 11
  config-only rows; bound by counting before the archive and exactly after; `L1` held by
  `redis:latest`; 2,855 files and a matching `diff_id` on the base layer. This streamed that
  one image's archive (`GET /images/get`, 243 MB, to memory, nothing written) and, after `s`,
  made one inspect and one history request for each of the other 10 images. Nothing else was
  asked, and nothing that changes the daemon can be sent in that mode. The probe was a
  temporary test and is not in the tree.

### Not proven

- The `?` rows — a history that does not bind — on a real engine: this one binds everywhere
  (DECISIONS LY21). The state is shown by the fake, which reports 0 for a layer holding
  nothing.
- A read of hundreds of images: the largest engine read had 18 (the fake) and 11 (real).
  The job is sequential and cancellable; its time on a large remote engine was not measured.
- A daemon on another machine: the consent path is tested with the fake presented as remote.
- The two block lines no UI test reaches (DECISIONS LY23): a digest that does not match the
  config, and a layer the archive lacks.

## Round thirty-one: reading zstd layers

OpenSpec change `read-zstd-layers`. What had to be shown: a zstd layer decoded as it streams,
with its diff ID the decompressed tar's; a blob that begins with a skippable frame still taken
for zstd; a stream that does not decode, or asks for a window above the bound, unread in the
desk's words and costing only its own layer; and every view that called a zstd layer unread
now showing what it holds — with the unread paths still tested, on a layer that really cannot
be read.

### The decode path (`internal/forensics/zstd_test.go`)

| Test | What it shows |
| --- | --- |
| `TestZstdLayerIsWalkedAndVerified` | between a plain and a gzip layer: compression `zstd`, the stored bytes the archive's, the content size and the counts the tar's, the diff ID the fixture's and verified, no layer unread; a setuid file and an AWS credential found inside it |
| `TestZstdImageFindsWhatGzipFinds` | the demo image stored all-gzip and all-zstd gives the same findings, key for key, and every layer verifies |
| `TestZstdSkippableFrameIsRecognised` | a blob that begins with skippable frame `0x50`, `0x57` or `0x5f` is a zstd layer, read and verified; a skippable frame after the data (where zstd:chunked keeps its table) is passed over; bytes one off the magic are not zstd |
| `TestZstdWindowBoundIsSaid` | six bytes asking for 128 MiB, and for the format's largest window, are refused in the window's sentence with under 16 MiB allocated; a real 1 MiB-window stream and a one-segment frame under a 64 KiB bound likewise; a second frame above the bound likewise; two damaged frames that the library reports with the same error are *not* said to be large; the frame header parser, case by case; the same stream is read when the bound allows it |
| `TestLimitsKeepTheZstdWindowInRange` | zero and negative take 64 MiB, one byte becomes 1 KiB, 2^50 becomes 512 MiB, and the decoder starts for each; a caller that leaves the bound zero reads zstd |
| `TestZstdStreamThatDoesNotDecodeIsUnread` | nine streams — the magic alone, the magic then something else, cut in half, a failed checksum, a flipped byte, bytes after the frame, an unknown dictionary, a skippable frame with no end, a reserved block — each `the layer is marked zstd but does not decompress`, no diff ID, and the layers on both sides complete and verified; a stream that decodes to something that is no tar draws the tar's sentence |
| `TestZstdOutputIsNotHeld` | 8 kB that decode to 256 MiB are read as a layer with under 32 MiB allocated |
| `TestZstdReaderStopsOnCancellation` | a cancelled read returns `context.Canceled`, decodes nothing and is not called a failure of the stream; through `Analyse`, a 32 kB stream of a gibibyte cancelled on the read that delivers it ends as cancelled within a second |
| `TestZstdDecoderFaultCostsOneLayer` | a panic inside the decoder is the desk's sentence, repeated on the next read, and the decoder is not reused; the layer after it decodes; a panic from the archive's reader beneath the decoder fails the analysis as `internal error while reading the archive`, without the panic's text |
| `TestZstdDecoderIsOnePerArchive` | 300 nine-byte blobs each declaring 64 MiB are all read with under 160 MiB allocated in all (a decoder each allocated 20 GB); a zstd layer after a damaged one is read and verified |
| `TestMutatedZstdLayerCostsOnlyItself` | 4,000 damaged copies of a real stream, from a fixed seed: each analysis ends with a report, the other layers verified, the layer read with a diff ID or unread in one of the desk's sentences without one, and no library phrase anywhere |
| `FuzzZstdLayer` | the same property under the fuzzer; its six seeds run with every `go test` |
| `TestZstdFixtureVerifies`, `TestDamagedFixtureIsUnread` | the fixture's zstd blob decodes, with the library's own one-shot decoder, to the layer's tar, and is smaller than it; the damaged blob has gzip's media type and magic, is unread with gzip's sentence, and wins over `Zstd` |

Every reason is held against a list of the library's and the standard library's error phrases
(`saysNothingOfTheLibrary`), in the layers, the notes, the listing and the package databases.

### The views

| Test | What it shows |
| --- | --- |
| `forensics.TestListingReadsAZstdLayer`, `TestListingNamesADamagedLayer` | the listing of a zstd layer: its entry, mode and whiteout; the damaged layer: no entry, named, the zstd layer after it complete |
| `forensics.TestZstdImage`, `TestDamagedImage` | dpkg read from a zstd layer and joined; an undeclared package found; the damaged image unknown for all three managers |
| `changes.TestZstdImagesAreComparedAndADamagedOneIsRefused` | two zstd builds compare exactly as the same builds uncompressed; a damaged last layer refuses with the layer and reason; a damaged database layer is unknown, not empty |
| `fakeengine.TestSeedCompressedServesAZstdAndADamagedImage` | the sandbox's two images, as the fake serves them: every zstd layer verified against the daemon's own diff IDs, packages and findings read; the damaged image's last layer unread and the rest verified |
| `ui.TestFilesShowAZstdLayer`, `TestFilesFilterSaysItMayMiss` | three zstd layers: paths attributed `L2` and `L3` without `?`, a removed path and an opaque directory gone, nothing unread, no "may miss"; the damaged layer: named, `L1?`, the filter's warning |
| `ui.TestZstdImageJoinsItsSBOM`, `TestDamagedImageBrowsesItsSBOM` | both, version differs, undeclared and not checkable on one zstd image; the damaged image: three managers unknown, the SBOM still listed |
| `ui.TestLayersBlockForALayerAConfigStepAndAnUnreadLayer` | a zstd step: `wrote 2 files · 1 directory · deleted 1 path`, both byte figures, `(zstd)`, a matching `diff_id`; a damaged step: the reason, the daemon's size, no count |
| `ui.TestChangesRefusals` | `damaged-svc` refused after Enter with the layer and reason; `zstd-svc` compared: packages and findings, no refusal, both reports all-zstd and verified |
| `e2e.TestZstdImageInTheSandbox` | `make sandbox` itself at 150×42 on `acme/zstd-app:1`: Layers, Findings, Packages and Files each show what was read and none of six unread phrases; `acme/damaged-app:1` in Files names layer 4. Screens 95–99 |

### What was run

- `go test ./...` with `TMPDIR=/tmp`: all 29 packages pass, on the untouched tree and on the
  changed one. With this session's own temporary directory (108 characters) every test that
  starts the fake daemon fails on the socket's path length, before and after the change
  (DECISIONS ZS10). No zstd test is skipped.
- `go vet ./...`: clean. `gofmt -l`: nothing.
- `go test -race` over `internal/forensics`, `internal/changes`, `internal/files` and
  `internal/fakeengine`: pass. The whole suite under `-race` was not run (B25, B32).
- Mutations: twelve guards removed one at a time (the context check against both versions) — the context check, the second error in
  the window's match, the window option, the `recover`, the skippable-frame sniff, the
  decoder's reason, the diff hash on the decoded side, the header re-read (two ways), the
  scoped `recover`, the decoder reuse, the dropped faulted decoder — each failed a test.
- `FuzzZstdLayer` for 120 s and again for 90 s: about 4,700 executions, no failure. Its rate
  is low because mutations of the run-length seeds decode megabytes each; every input it kept
  analyses in about 2 ms.
- Streams written by the reference `zstd` 1.5.5, by a temporary test that is not in the tree:
  levels 1, 3 and 19, `--no-check` and `-T2 -B1M` are read and verified; `--long=27` and
  `--long=31` are refused in the window's sentence.
- `make build`: builds; the binary is 262 kB larger. `go mod verify`: all modules verified.
  `govulncheck ./...`: the same advisories before and after, none against the decoder.
- `openspec validate read-zstd-layers --strict`: valid.
- `make sandbox`: run by `e2e.TestZstdImageInTheSandbox`, eight times in a row without a
  failure; `docs/screens` 95–99 are new and no other screen was regenerated.
- An independent review (DECISIONS ZS9): no vulnerability; seven findings, five fixed.
- `make crosscheck`, `make e2e` (the full regeneration of screens) and
  `make real-readonly-check`: not run.

### Not proven

- A zstd image exported by a real daemon. No daemon was asked anything in this round; the
  layers read were the fixture's (the same library's encoder) and the reference tool's.
- zstd:chunked and eStargz-style layers from a real builder: a trailing skippable frame is
  tested, their real layout is not.
- A layer that takes long because it decodes to very much: the time is not bounded, only
  cancellable (DECISIONS ZS6). Measured by the review: 2 GiB from 65 kB in 10.6 s.
- That no library text reaches a job record is held through the report; no test reads the
  job's own text for it.
- Layers above 64 MiB of window from a real build: none was found to try.

## Round thirty-three: searching a tag across repositories, and deleting one

OpenSpec change `search-and-delete-registry-tags`. What had to be shown: one tag asked across
a set of repositories with one `tags/list` request each and no manifest; every result named
`repository:tag`; a catalogue read only when asked and never on the two vendors; and the
desk's first registry mutation — one `DELETE` of one digest, after naming the tags that share
it, typed with the full reference, bound to the digest and the credential source it showed,
reported as acceptance and never as space. Every row below names the test that asserts it.

### The wire (`internal/registry/delete_test.go`, `internal/fakeregistry/fakeregistry_test.go`)

| Test | What it shows |
| --- | --- |
| the existing registry suite | every read still sends `repository:<path>:pull` (task 1.1): `TestBearerChallengeAndTokenCache` asserts the scope on the token request, unchanged |
| `TestListCatalogPagesAndScope` | `GET /v2/_catalog?n=100`; the token asked with `registry:catalog:*`; the second page only by the cursor the `Link` gave; a cursor that is not the catalogue's sends nothing |
| `TestListCatalogRefusesAForeignLink` | a `Link` on another host is not followed and is said |
| `TestListCatalog401IsNotAbsence` | a 401 is "this registry does not allow listing its repositories", and none of `none`, `no repositories`, `empty`, `holds no` |
| `TestListCatalogVendorsSendNothing` | `docker.io`, `registry-1.docker.io` and `ghcr.io`: refused with their sentences and zero requests; `--no-registry` likewise |
| `TestListCatalogDropsInvalidAndExcessNames` | names outside the grammar (traversal, upper case, an escape sequence, a space, empty) counted and not kept; one answer cut at 100 |
| `TestHeadDigest` | one `HEAD`, the manifest `Accept` header, the digest returned; a 404; a name that is not a tag sends nothing; a missing or malformed `Docker-Content-Digest` is unreadable, not a digest |
| `TestDeleteManifestStatuses` | 405 → `KindUnsupported` with its sentence and no word of absence, the tag still there; 202 → exactly `DELETE /v2/acme/api/manifests/<digest>`, the repository's tags gone and the same digest in another repository untouched; 404; a 401 on the delete scope → the credential sentence, the token asked with `pull,delete`, no password in the error |
| `TestDeleteScopeIsNotThePullToken` | after a read, the delete asks its own token: one realm request, for `pull,delete` |
| `TestDeleteManifestRefusesBeforeSending` | a tag, an empty, short, upper-case, sha512 or suffixed digest; a path with traversal, upper case, `//`, a query or a fragment; `--no-registry`; `alpine` and `ghcr.io/…` with a credential — each refused with zero requests |
| `TestDeleteNeverLeavesTheRegistryHost` | 301, 302, 303, 307 and 308: not followed, nothing reaches the other host; a token realm on another host: refused, no `Authorization` and no realm request leave, the tag stays; the same registry with its realm on its own host deletes |
| `TestDeleteManifestOtherStatuses` | 200, 204 and 500 are "not known", 403 is the credential limit, 429 the quota |
| `TestVendorOf`, `TestParseRegistry` | Docker Hub by domain, wire host and configuration key; GHCR with a port, in any case, with a trailing dot; hand-built references; look-alike hosts not taken for a vendor; what is and is not a registry host |
| `fakeregistry.TestCatalogPaging` | the fake: two pages with `n` and `last`, the `Link`, a foreign link base, a refused catalogue (task 6.1) |
| `fakeregistry.TestDeleteSwitch` | off: `405 UNSUPPORTED`, nothing removed; on: a delete by tag is 400, by digest 202, the manifest and its tags gone in that repository only, a second delete 404; no other `DELETE` or `POST` is served (task 6.2) |
| `fakeengine.TestSeedSearchRelationships` | the fixtures: `latest` in exactly three repositories; `latest` and `stable` — and only they — on one digest in `acme/web`; that digest also `acme/base:latest`, and not `acme/api`'s (task 6.3) |

### The search (`internal/repository/search_test.go`)

| Test | What it shows |
| --- | --- |
| `TestBuildSetDeduplicatesAndReportsInvalid` | browsed, local, added, in that order; `acme/web`, `docker.io/acme/web:latest` and a digest reference are one repository; `Not A Name` is reported and not asked; `<none>:<none>` is passed over; no tag is kept (task 2.1) |
| `TestSearchOneRequestARepositoryExactMatch` | one `tags/list` a repository, `GET` only, no manifest; `latest-2` and `LATEST` do not match; a concealed repository carries the 401 sentence and the others are still searched; a 404 is that repository's answer |
| `TestSearchSaysWhenTheListGoesOn` | 150 tags, the tag past the first page: `More`, not found and not absent, one request |
| `TestSearchBudget` | 207 repositories: 200 asked, 7 counted as not asked, the hits kept (task 2.2) |
| `TestSearchQuotaAndCancel` | a 429 on the fourth repository: stopped, the first three kept, the reset known, four requests; a cancel after two answers: two requests, two kept, six not asked (task 2.2) |
| `TestSearchRefusesBeforeAnyRequest` | `--no-registry`, and eleven strings that are not tags (a space, traversal, a leading `-` or `.`, a slash, a query, an escape sequence, 129 characters, `*`): refused with zero requests (task 2.4) |
| `TestCatalogRefusedForVendors` | discovery on `docker.io` and `ghcr.io` reads no credential and sends nothing |
| `ui.TestTagSearchThreeRepositoriesThreeRows` | `latest` in three repositories is three rows, each `repository:tag`; one `tags/list` each; no manifest after the answer, none after the pointer moves the highlight, exactly one after a key; `here` on `acme/web` only — though `acme/base:latest` is the same digest (task 2.3) |
| `ui.TestTagSearch401IsNotAbsence` | the 401 row is a row with the 401 sentence, the two other results are found, and `d` on it sends nothing |
| `ui.TestTagSearchNoRegistry`, `e2e.TestTagSearchNoRegistry` | `--no-registry`: `L` does not open, a delete prepared or run by any path is refused, zero requests (task 2.4) |

### The sibling check (`internal/repository/search_test.go`)

| Test | What it shows |
| --- | --- |
| `TestSiblingsFindsASharedDigest` | `3.28.3`, `stable` and `3` on one digest: both siblings found; two tags compared from kept descriptions at no request, two asked by `HEAD` in text order, one `tags/list`; a kept description that is no longer fresh is asked again; no sibling is "complete" (task 3.1) |
| `TestSiblingsStopsAtItsBudget` | 40 other tags: 25 `HEAD` requests, 15 counted as not checked, not complete — and the real sibling, last in text order, is *not* claimed absent; a list longer than one page says so; a refused list is an error, not an empty answer (task 3.2) |
| `plan.TestRemoteDeleteConfirmationText` | the bound in words: "3 other tags of this repository were not checked", "more tags than the one page", and never "is the only tag" beside them |

### The delete (`internal/plan/remotedelete_test.go`, `internal/repository/search_test.go`)

| Test | What it shows |
| --- | --- |
| `TestRemoteDeletePlan` | `TierTyped`; the word is the whole `host/acme/api:3.28.3`; one step whose ID is exactly `/v2/acme/api/manifests/<digest>` and whose pin is the digest; `latest` in three repositories is three different words (task 4.1) |
| `TestRemoteDeleteConfirmationText` | the digest in full, the `DELETE` path, the scope, the registry host, the sibling by name, the tags not checked, that every tag on the digest stops resolving, the garbage-collection sentence, that the desk cannot undo it, the re-resolve, the credential source — and none of `freed`, `frees`, `reclaim`, `released`, `space`, `bytes`, `MB`, `GB`, `disk` (task 4.2) |
| `TestRemoteDeleteRefusedPlans` | `alpine`, `docker.io/…`, `index.docker.io/…` and `ghcr.io/…` give no plan, with the vendor sentence; a tag as the digest, a short digest, an invalid tag, another host or key on the reference, a traversal in the path give none either (task 4.3) |
| `TestExecuteRemoteDeleteAccepted` | one `DELETE` of the confirmed digest; the log says accepted, `202 Accepted`, the tag and its sibling, layers remain; no word for space in the log or the status; the same digest in another repository stays |
| `TestExecuteRemoteDeleteTagMoved` | the tag moved, or gone, since the confirmation: no `DELETE`, "the tag moved" / "no longer in the registry" |
| `TestExecuteRemoteDeleteRegistryRefusals` | 405: the unsupported sentence, and none of `no such`, `absent`, `not found`, `gone`; a 401 on the delete scope: the credential sentence, no password anywhere in the job; a credential from another source than confirmed: nothing sent (task 4.3) |
| `TestExecuteRemoteDeleteModes` | `--read-only`, `--no-registry`, and no client: zero requests each (task 4.4) |
| `TestExecuteRemoteDeleteRefusesTamperedPlans` | fifteen plans that differ from what `RemoteDelete` builds — another digest, path, pin, repository, host or credential key, a short word, a `y` tier, a second step, a tag as the digest, … — send nothing; `Execute`, the daemon's executor, refuses a remote delete; a stray delete step makes a plan not runnable |
| `TestRemoteDeleteVerb` | `OpDeleteRemoteTag` is `delete` in the operation table, and every operation has a verb (task 4.5) |
| `repository.TestDeleteTagIsBoundToTheConfirmedDigest` | moved, gone, another credential source, a tag as the digest: no `DELETE`; otherwise exactly one, in that repository, the kept descriptions of its tags dropped |
| `repository.TestDeleteTagRefusals`, `TestDeleteTagRegistryAnswers` | the vendors and `--no-registry` before a credential is read; a 405 and a 401 kept as the registry's answer |

### The view (`internal/ui/tagsearch_test.go`)

| Test | What it shows |
| --- | --- |
| `TestTagSearchKeyIsFreeAndReadOnly` | no action of any kind uses `L`; it opens from every kind and every pane and puts the desk back; opening sends nothing; read-only searches; the help has the section and, read-only, does not offer the delete (task 5.1) |
| `TestTagSearchTypedLinesTakeEveryKey` | `qdLea?/DxrTc` on the tag line, a repository named `…/dlq/e-a.x_r` on the add line, `dqLweb` in the filter: text, no quit, no dialog, no request; an invalid tag and an invalid name refused in the line; Esc leaves the line, then clears the filter, then closes; the added list outlives the view (task 5.2) |
| `TestTagSearchDeleteNeedsTheFullReference` | 70 single keys on a result send no `DELETE`; `d` opens a `TierTyped` dialog with nothing sent; `y`, Enter, `latest`, `web:latest`, `acme/web:latest`, the reference with a trailing space and another repository's reference do not confirm, and the dialog says the text does not match the full reference; the full reference sends exactly one `DELETE`; the row leaves, nothing is listed again, the daemon is sent nothing (task 5.3) |
| `TestTagSearchDeleteIsBoundToTheDigestShown` | the tag moved while the dialog was open: the job fails with "the tag moved", no `DELETE`, the row stays |
| `TestTagSearchDeleteUnsupported` | a registry with deletion off: the job fails with the unsupported sentence and the row stays |
| `TestTagSearchVendorRefusals` | `ghcr.io/…`, `alpine` and `docker.io/…` rows: the vendor sentence is in the view before `d`, `d` opens no dialog and prepares nothing, the status says the sentence and "Nothing was sent", zero requests (task 5.4) |
| `TestTagSearchDeleteFollowsTheMutationRules` | read-only: the search runs, `d` is refused, the footer does not offer it, a plan run by hand does not start; a selection on the desk: refused as one object at a time, nothing sent (task 4.4) |
| `TestTagSearchDiscovery` | nothing is asked on opening; `ghcr.io` and `docker.io` say their sentences with zero requests; a repository is not a host; one page a request, the second only on `Tab`; no repository is asked by discovery; a refused catalogue is "does not allow listing", never `none` |
| `TestTagSearchFromTheBrowser` | `L` in the browser: the browsed repository first in the set, the highlighted tag on the line, Esc back to the browser; the browser sends no `_catalog` |
| `TestTagSearchLayouts` | 80×24, 120×40 and 200×50, read-only and not: every state — the three lines, results, a description, a filter with no match, the help, the confirmation — is exactly the terminal's size, and the prompt is on screen |
| `TestTagSearchDroppedPreparation` | a key pressed while the confirmation is being built drops it: no dialog, no `DELETE` |

### End to end (`internal/e2e/tagsearch_test.go`)

The real binary on a pseudo-terminal, against the fake daemon and the fake registry. It runs
without the test guard, so the session sets `HTTPS_PROXY` to a closed loopback port: nothing
can leave the machine (DECISIONS RD27).

| Test | What it shows |
| --- | --- |
| `TestTagSearchAndDelete` | opening sends nothing; `latest` found in three repositories with one `tags/list` each and no manifest; a key describes `acme/web:latest`, `here`; `d` names the sibling `stable`; the tag alone does not match; the full reference sends one `DELETE` of that digest in `acme/web`; `1.9.0` stays, `acme/base:latest` keeps the same digest, `acme/api:latest` stays; the job says `202 Accepted`, `latest, stable`, layers remain, and neither `freed` nor `reclaimed`; the `ghcr.io` row says the vendor sentence and sends nothing; the daemon is sent nothing (task 6.4). Screens 102–106 |
| `TestTagSearchCompactReadOnly` | 80×24, `--read-only`: it searches and describes, `d` is refused, only `GET` reaches the registry. Screen 107 |
| `TestTagSearchNoRegistry` | `--no-registry`: the view does not open, zero requests |

### Against a real `registry:2` (task 7.3)

Run once, by hand, with a temporary session that is not in the tree: `registry:2` in a
container published on a loopback port, `REGISTRY_STORAGE_DELETE_ENABLED=true`, no
authentication; the desk's own daemon was the fake one. Two repositories were pushed with
`curl`: `acme/api` with `3.28.3` and `stable` on one manifest (`sha256:cb8b446e…`) and
`3.28.2` on another; `acme/web` with `stable` and `2.0.0` on **the same manifest** as
`acme/api:stable`.

- `D` on the registry: "Page 1 of 127.0.0.1:32768's catalogue: 2 names, 2 new on the list.
  That is every name the registry lists." — Distribution's real `_catalog`.
- The search for `stable`: "stable: 2 found in 2 repositories asked", two rows,
  `…/acme/api:stable` and `…/acme/web:stable`. **Search found both.**
- `d` on `acme/api:stable`: the confirmation showed the manifest's digest and "Deleting stable
  also removes 3.28.3 from the registry: it names the same digest." **The delete named the
  sibling.**
- The typed reference, then the job: "✓ the registry accepted the removal of manifest
  sha256:cb8b446e… (202 Accepted)", "no longer resolving in …/acme/api: stable, 3.28.3", and
  "layers remain in the registry until it collects garbage; the desk does not know when, or
  whether, that happens". **The accepted-not-collected sentence.**
- The registry's own log: one `DELETE`, of
  `/v2/acme/api/manifests/sha256:cb8b446e59b4de40531c588183b7a2644865a622c0ea655814f15aee9a3bfd65`,
  answered 202.
- Afterwards, asked with `curl`: `acme/api` lists `3.28.2` only, `stable` and `3.28.3` answer
  404, `3.28.2` 200; `acme/web` still lists `2.0.0` and `stable`, and both still answer 200
  with `sha256:cb8b446e…`. **The second repository was untouched**, though it holds the digest
  that was deleted in the first.

The container and the `registry:2` image were removed afterwards.

### What was run

RUN_SECTION_PLACEHOLDER

### Not proven

- Docker Hub's and GHCR's real answers to a protocol `DELETE`: neither was contacted, by
  design; both are refused before sending (DECISIONS RD8).
- A real registry with token authentication. The delete scope, a refused scope, and the
  same-host rule for the token service are shown on the fake only; the real `registry:2` ran
  without authentication.
- A registry that answers a delete with 200 or 204: reported as "not known" (RD20), on a
  stand-in server only.
- A credential helper in the delete path: the resolution is the push's and the browser's,
  whose helper tests stand; no test runs a helper through a delete.
- That garbage collection later removes the layers: the desk says it does not know, and
  nothing was collected here.

## Round thirty-five: copying a path between daemons

OpenSpec change `copy-file-between-daemons`. What had to be shown: one path of a container on
one daemon streamed into a container on another, with one archive `GET`, one archive `PUT`, no
file on this machine and no other mutation; an archive from another daemon held to the desk's
rules entry by entry; a typed confirmation naming both ends; a source and a target that are
checked again before the stream; a result that is stat-ed and not over-claimed; and both
daemons held for the job. Every row below names the test that asserts it.

### The engine read (`internal/engine/copy_test.go`, `readonly_test.go`)

| Test | What it shows |
| --- | --- |
| `TestStatContainerPath` | `HEAD /containers/{id}/archive`: a file's name, size and mode, a directory, a symlink reported as a link with its target (the last component is not followed), a FIFO; a missing path and a missing container are both not-found; six `HEAD`s, no mutation; the same through the read-only engine |
| `TestReadOnlyCoversEveryMutation` | `StatContainerPath` is a read: the count of mutating methods is unchanged at 26 |

### The rewriter (`internal/transfer/rebase_test.go`)

| Test | What it shows |
| --- | --- |
| `TestRebaseRenamesTheTopEntry` | one file under the new name; a tree `data/…` arriving as `srv/…` with no nested `data/`, modes, a link pointing out of the tree and a relative one kept as they are; a directory called like the top entry inside it; the counts |
| `TestRebaseDropsWhatIsNotContent` | set-uid, set-gid and sticky bits, uid and gid, user names and a `security.capability` record do not cross |
| `TestRebaseRefusesHostileNames` | seventeen archives, each stopped at the entry at fault with nothing after it written and the archive left unterminated: a traversal (also at the top), an absolute name (also beneath the top), a NUL (name and link target), a second top-level entry, a name that only starts like the top, an entry with no name, a child first, an entry beneath a written symlink (also deep, also the top itself), a parent that was not sent, a parent that is a file, a name twice, the top twice |
| `TestRebaseRefusesANULItself` | the rewriter's own NUL check, which the tar reader's refusal would otherwise hide |
| `TestRebaseDropsSpecialFilesAndNamesThem` | a FIFO, a character and a block device dropped and named, a name with an escape sequence named escaped; a source that is itself a FIFO, and an empty archive, send nothing and say so |
| `TestRebaseHardLinks` | a hard link to a file already sent is kept with its target renamed; one outside the tree, absolute, climbing, to a file not yet sent, to a directory and to another hard link are each dropped and named; the file that holds the data arrives |
| `TestRebaseRefusesBadRoots` | a root that is empty, `/`, `.`, `..`, has a slash or a NUL: refused with nothing written |
| `TestRebaseBoundsTheNamedDrops` | 552 dropped entries: 512 named, 552 counted in `Tree.Dropped`; the list does not stand in for the total |
| `TestRebaseRefusesSparseEntries` | a 1 TiB sparse entry in a few kilobytes: refused before its header is written, nothing of it passed on |
| `TestRebaseBoundsNames` | a 900 kB name, dropped name, link target and hard-link target: refused, with an error and dropped lines of under 2 kB; a 1000-byte name passed on whole and quoted clipped, with its length |
| `TestRebaseTopPinsTheFirstEntry` | ten archives whose first entry is not what was confirmed — a link, a directory, a larger or smaller file, a FIFO, a hard link, another link target — each refused with nothing written; what was confirmed passes; a second entry after a confirmed file is refused |
| `TestRebaseStreams` | the input blocks after the first file: the directory and that file, whole, are already out, and the call has not returned (task 2.2) |
| `TestRebaseStopsWhenCancelled` | a cancel inside a large file: the tree counts what passed, the dropped entry is named, the last progress report agrees, no later entry is written; already cancelled writes nothing |
| `TestRebaseStopsOnABrokenStream` | the source breaks inside a file (the entry is named, the error kept); a truncated archive; a writer that has gone away |

### The plan and the executor (`internal/plan/filecopy_test.go`)

| Test | What it shows |
| --- | --- |
| `TestCopyFileBetweenPlan` | a file to a new path: typed, the word is the destination's base name, one `OpCopyFile` step, the specification, the job's title and target, fourteen sentences of the effects; over an existing file ("it is replaced"); a renamed destination and cleaned paths |
| `TestCopyFileBetweenPlanDirectory` | a directory: its type alone, no size and no count; onto an existing directory, the merge rule |
| `TestCopyFileBetweenPlanSymlink` | the target named, escaped; "sent as a link" |
| `TestCopyFileBetweenPlanInsecureLinks` | one warning per unsecured end, naming which way the contents go |
| `TestCopyFileBetweenPlanRefusals` | thirteen requests that are not plans: the root, relative paths, a NUL, a stat for another name, a FIFO, a device, a socket, a negative size, container IDs that are not IDs |
| `TestCopyFileBetweenBlockers` | one test per blocker (task 3.2): the same daemon, a container that is gone, one that cannot be read, a missing, unreadable, file or symlink parent, an unreadable destination, a file onto a directory, a directory onto a file and onto a symlink, a name with a control character and one with an invisible one — each not runnable, each refused again by the plan's own check |
| `TestTypeableAndDestCheck` | which names can be typed; the form's check of the path |
| `TestExecuteRefusesAFileCopyPlan` | `Execute` names the two-daemon path and sends nothing, on either engine; `ExecuteCopy` does not take it; a stray step, a plan marked twice and a step without its specification are not runnable |
| `TestExecuteFileCopyRefusesAMalformedPlan` | twenty-five malformed plans and three wrong engine pairs: refused with nothing sent |
| `TestExecuteFileCopyReadOnly` | either engine read-only: no request to either daemon |
| `TestExecuteFileCopyAFile` | the bytes and mode on the target, a file and not a directory holding it, a neighbour untouched, the log's lines, the job on both daemons, no contents in the log, the source untouched; again over an existing file |
| `TestExecuteFileCopyADirectoryMerges` | the target's tree exactly: same-named file replaced, another left, the link a link, the FIFO dropped and named, the target's own `/etc/passwd` its own; "a byte-by-byte match is not claimed" |
| `TestExecuteFileCopyRenamesTheTopEntry` | `assets` to `/srv/data/site`: the upload's entries are `site/…`, nothing nested |
| `TestExecuteFileCopyASymlink` | a link arrives as a link; its target was not read |
| `TestExecuteFileCopySourceChanged` | another size, gone, a file that became a directory, a directory that became a file, a link's new target: nothing streamed, no archive request on either side, the target unchanged |
| `TestExecuteFileCopyADirectoryThatGrew` | a file added after the confirmation: the copy proceeds and reports what it sent |
| `TestExecuteFileCopyTargetChangedFromTheDialog` | something appeared at the destination, it became a link or a directory, its container went, **its parent became a link**: nothing streamed, what appeared is not replaced, nothing went through the link |
| `TestExecuteFileCopyTargetRefuses` | the daemon's message, escaped; the target named; how far the stream had got; no file; no success claimed |
| `TestExecuteFileCopyATypeThatCannotReplace` | blocked by the plan; and when neither read saw it, the daemon's own refusal, with `noOverwriteDirNonDir=true` and no `copyUIDGID` in the query |
| `TestExecuteFileCopyResultCheck` | after a successful upload: nothing there, a symlink, a device, a file where a directory was sent, another size, another link, an unreadable target — each a failure with no `✓` |
| `TestExecuteFileCopyCancel` | cancelled mid-stream: the note, how much was sent, one `GET` and one `PUT`, the target's request ended with an error, no whole file, the source untouched |
| `TestExecuteFileCopyTargetDisconnects` | the target stops mid-upload: the job names the target and says what was written is not known |
| `TestExecuteFileCopyHostileArchive` | a source daemon that sends a traversal, an absolute name, another top entry, an entry beneath its own link, an unlisted parent, another path's name, an escape sequence, a file larger or smaller than the confirmed one, a link or a file where a file or a tree was confirmed, another link target, a second entry after a file: the job fails naming the source and the entry, the target is unchanged, nothing hostile reached it |
| `TestExecuteFileCopyDoesNotReplaceWithWhatWasNotConfirmed` | over an existing file, a source that sends a symlink, a larger file or a sparse entry of the right declared size: the target's file is the one it had, and its upload received no entry at all |
| `TestCappedReader` | the cap on what is read from the source for a one-file copy |
| `TestExecuteFileCopyHardLinksAndDrops` | an inside link kept, an outside one, a FIFO and a device dropped and listed by name; the set-uid bit gone |
| `TestExecuteFileCopyCountsEveryDrop` | 600 FIFOs: 200 named in the log, 400 counted as not listed, and the total reported as 600, not the 512 the list holds |
| `TestExecuteFileCopySourceFailsMidStream` | the source breaks: named, the target's request closed with an error |
| `TestExecuteFileCopyEscapesNames` | escape sequences in both containers' names and both paths: none in the plan's text, the log or the error |
| `TestExecuteFileCopyProgress` | a file has a fraction below one while it streams; a directory has none |
| `TestExecuteFileCopyLeavesNoFileWhenItDoesNotComplete` | refused, broken and cancelled: `HOME`, `TMPDIR` and the working directory are as they were |
| `TestExecuteFileCopyRequestSet` | task 3.5, for a file and a directory: the source receives exactly `HEAD`, `GET`; the target exactly `HEAD` (the parent), `HEAD` (the destination), `PUT`, `HEAD`; one mutation in all; no file here |
| `TestRealDaemonFileCopyReadOnly` | opt-in, read-only: a real daemon's archive passes the rewriter (see below) |

### The UI (`internal/ui/filecopy_test.go`)

| Test | What it shows |
| --- | --- |
| `TestCopyFileKeyOpensTheChooserAndSendsNothing` | `C` opens the chooser with no request to either daemon; a disconnected member is listed with its reason and Enter does nothing on it; Esc returns to the tree as it was |
| `TestCopyFileKeyRefusals` | three marks, a deleted path, the root, an image: one sentence each, no dialog, no request |
| `TestCopyFileNeedsASecondConnectedDaemon` | one daemon, and a second that is down: refused, naming the picker key |
| `TestCopyFileReadOnly` | no chooser, no request to either daemon, the footer without the key, the help saying so; a plan that reaches the model another way is not run |
| `TestCopyFileChoosingTheDestination` | choosing the daemon sends one `GET /containers/json` there and nothing to the source; the container chooser names the daemon its rows are on; the form is filled with the source path and has sent no archive request |
| `TestCopyFileFormRefusals` | relative, empty, the root (twice), an invisible character: refused with no request; a missing parent and a parent that is a file: refused from the target's answers, with no mutation; then the corrected path's four reads, exactly |
| `TestCopyFileGoneBeforeTheConfirmation` | the container removed after it was chosen (blocked, no way on); the source path gone (the form says so); the target unreadable (blocked, its message escaped) |
| `TestCopyFileSessionChangesUnderTheDialogs` | the target removed under the confirmation, disconnected under it, removed under the form; a focus change drops the dialog |
| `TestCopyFileConfirmationNamesBothEnds` | both daemons through the identity lines, both containers with short IDs, both paths, a file's size, "nothing yet: it is created"; a directory with the merge rule and no size or count; a symlink with its target |
| `TestCopyFileConfirmationIsTyped` | Enter alone, `y`, the source's name: nothing sent; the destination's name starts the job |
| `TestCopyFileConfirmationMustBeReadFirst` | the word typed ahead of the dialog is ignored |
| `TestCopyFileConfirmationFitsTheMinimumTerminal`, `…FitsLongEndpoints` | at 80×24, 100×30 and 140×40, with the longest socket path there is: the prompt and keys on screen, both endpoints in full, the copy completes |
| `TestCopyFileJobCopiesThePath` | the file on the target, the source's whole tree unchanged, one `GET`, one `PUT`, one mutation, the job named with both daemons in the pane and in its output |
| `TestCopyFileJobMergesADirectory` | replaced, left alone, a link a link, nothing nested |
| `TestCopyFileJobCancelAndHeldDaemons` | neither daemon can be removed while it runs (the refusal names the job), a third is not held, focus moves and the copy goes on, a cancel closes both streams and leaves no whole file, then the target can leave |
| `TestCopyFileNotStartedOnADaemonBeingRemoved` | no job that runs |
| `TestCopyFileFailureIsAnnouncedWithBothDaemons` | the status line names both; no escape sequence on screen |
| `TestCopyFileIsDocumented` | the footer on a container and not on an image, the help's row and paragraph, the README's key row and section |

### The real binary (`internal/e2e/filecopy_test.go`)

| Test | What it shows |
| --- | --- |
| `TestCopyFileBetweenDaemons` | `C`, the daemon chooser, the container chooser, the form, the typed confirmation, the job: a directory arrives under a new name; one archive `GET` and no mutation on the source; one archive `PUT` and no other mutation on the target; no registry request, no container created; `HOME` and `TMPDIR` empty; captures `111`–`115` |
| `TestCopyFileRefusedExistsAndCancelled` | at 80×24: the form's refusals with no request, the "already a file: it is replaced" echo, both daemons held, a cancel that leaves the target's file as it was; captures `116`–`118`, each inside the terminal |
| `TestCopyFileReadOnly` | `--read-only`: no chooser, the key not in the footer, no archive request and no mutation |

### The spec's scenarios (task 7.2)

Every scenario of `daemon-file-copy` has a test above. The requirement-by-requirement walk:

| Requirement | Test(s) |
| --- | --- |
| The action is on the highlighted path | `TestCopyFileKeyOpensTheChooserAndSendsNothing`, `TestCopyFileKeyRefusals`, `TestCopyFileReadOnly` |
| The destination is one connected daemon and one of its containers | `TestCopyFileChoosingTheDestination`, `TestCopyFileNeedsASecondConnectedDaemon`, `TestCopyFileGoneBeforeTheConfirmation`, `TestCopyFileSessionChangesUnderTheDialogs` |
| The destination path is absolute and its parent exists | `TestCopyFileFormRefusals`, `TestTypeableAndDestCheck` |
| The confirmation names both ends and the exact effect | `TestCopyFileConfirmationNamesBothEnds`, `TestCopyFileConfirmationIsTyped`, `TestCopyFileConfirmationMustBeReadFirst`, `TestCopyFileConfirmationFitsTheMinimumTerminal`, `TestCopyFileConfirmationFitsLongEndpoints` |
| An unsecured connection is named before the copy | `TestCopyFileBetweenPlanInsecureLinks` |
| The copy streams the archive directly between the daemons | `TestExecuteFileCopyRequestSet`, `TestExecuteFileCopyAFile`, `TestExecuteFileCopyADirectoryMerges` |
| The destination is the exact path named, and the copy merges | `TestExecuteFileCopyAFile`, `TestExecuteFileCopyADirectoryMerges`, `TestExecuteFileCopyRenamesTheTopEntry`, `TestExecuteFileCopyATypeThatCannotReplace` |
| Archive entries cannot escape the destination | `TestRebaseRefusesHostileNames`, `TestRebaseHardLinks`, `TestExecuteFileCopyHostileArchive` |
| The archive's shape is checked before an entry is written | `TestRebaseRefusesHostileNames`, `TestRebaseRefusesSparseEntries`, `TestRebaseBoundsNames` |
| The archive must carry what was confirmed | `TestRebaseTopPinsTheFirstEntry`, `TestExecuteFileCopyDoesNotReplaceWithWhatWasNotConfirmed` |
| A source that changed is refused before the stream | `TestExecuteFileCopySourceChanged`, `TestExecuteFileCopyADirectoryThatGrew` |
| The destination is checked again before the stream | `TestExecuteFileCopyTargetChangedFromTheDialog` |
| The job reports progress, cancellation and failure honestly | `TestExecuteFileCopyProgress`, `TestExecuteFileCopyCancel`, `TestExecuteFileCopySourceFailsMidStream`, `TestExecuteFileCopyTargetRefuses`, `TestExecuteFileCopyTargetDisconnects` |
| Dropped entries are counted and named | `TestExecuteFileCopyHardLinksAndDrops`, `TestExecuteFileCopyCountsEveryDrop`, `TestRebaseBoundsTheNamedDrops` |
| The result is stat-ed on the target | `TestExecuteFileCopyResultCheck` |
| Both daemons are held for the job | `TestCopyFileJobCancelAndHeldDaemons`, `TestCopyFileNotStartedOnADaemonBeingRemoved`, `TestCopyFileJobCopiesThePath`, `TestCopyFileRefusedExistsAndCancelled` |
| The job names paths, never contents | `TestCopyFileJobCopiesThePath`, `TestExecuteFileCopyEscapesNames`, `TestExecuteFileCopyHardLinksAndDrops` |

The ones that needed a second look:

- *No file here … fails or is cancelled*: `TestExecuteFileCopyLeavesNoFileWhenItDoesNotComplete`
  was added for it.
- *No fraction for a directory*: `TestExecuteFileCopyProgress` was added for it.
- *A copy names its target, not whatever daemon has focus when the job starts*: the job starts
  on the key that completes the word, and a focus change drops the dialog; both are tested,
  and there is no moment between them to test.
- *A control character in the name*: the field cannot hold one (the input drops it); the
  form's check is tested with a reordering character, and the plan's with both.

### What is not shown

- **An upload to a real daemon.** The test guard refuses a read-write connection to anything
  but the fake, in every test, by design: a mutating test against a real daemon would write
  into a real container. The target half is shown on the fake, whose `PUT` reads the whole
  body, validates it and only then applies it. So the following are Docker's behaviour by its
  documentation and source, not by a test here: extraction as the stream arrives (and so a
  partial tree after a cancel), `noOverwriteDirNonDir` refusing a directory over a link, and
  the header's uid and gid being applied when `copyUIDGID` is not sent.
- **The source half on a real daemon is shown**, read-only: `TestRealDaemonFileCopyReadOnly`
  on Docker 29.10.0, `/etc`, `/usr/bin` and `/var` of two containers that were already there —
  474, 262, 508, 81, 144 and 19 entries, every one accepted by the rewriter, one real hard link
  kept and renamed, and every header out of it carrying no owner, no set-id bit and no
  attribute. It is in `make real-readonly-check` when `DOCKER_DESK_REAL_COPY_CONTAINER` names a
  container: the target sets the host, and the test skips without the container.
- A source directory being written while it is read, and a target container reading a tree
  half written: stated in the dialog and the README, not reproduced.

## Running everything

```sh
make test              # go test ./...            (fake daemon only)
make race              # the same under the race detector
make crosscheck        # the real docker CLI against the fake daemon
make e2e               # the scripted sessions, remote ones included; rewrites docs/screens/
make real-readonly-check   # optional: GET/HEAD-only check against your real daemon
make sandbox           # try it yourself against the fake
```
