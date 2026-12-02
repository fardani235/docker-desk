package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/fardani235/docker-desk/internal/escape"
)

// rect is a pane's position and outer size in terminal cells.
type rect struct{ x, y, w, h int }

// layout places the five panes for a terminal of w×h cells.
//
// Wide (≥ 120 columns): Kinds on the left, List over Details in the centre,
// Events over Jobs on the right — acting on one side, the engine's answer on
// the other, slow work in the bottom corner.
//
// Compact (80–119 columns): the right column becomes a strip under the
// centre so that all five panes stay on screen.
//
// Above the panes, at every size, are two lines: the header naming the
// focused daemon, and the daemon strip listing the session's members.
type layout struct {
	kinds, list, details, events, jobs rect
	wide                               bool
}

const wideMinWidth = 120

// headerLines is the header and the daemon strip.
const headerLines = 2

func computeLayout(w, h int) layout {
	const top = headerLines
	bodyH := h - top - 2 // status line and key hints
	var l layout
	if w >= wideMinWidth {
		l.wide = true
		kindsW := 20
		rightW := clamp(w*32/100, 38, 64)
		centerW := w - kindsW - rightW
		listH := clamp(bodyH*40/100, 6, bodyH-8)
		jobsH := clamp(bodyH*30/100, 6, 14)
		l.kinds = rect{0, top, kindsW, bodyH}
		l.list = rect{kindsW, top, centerW, listH}
		l.details = rect{kindsW, top + listH, centerW, bodyH - listH}
		l.events = rect{kindsW + centerW, top, rightW, bodyH - jobsH}
		l.jobs = rect{kindsW + centerW, top + bodyH - jobsH, rightW, jobsH}
		return l
	}
	stripH := clamp(bodyH*30/100, 6, 10)
	topH := bodyH - stripH
	kindsW := 18
	centerW := w - kindsW
	listH := clamp(topH*42/100, 5, topH-6)
	eventsW := w * 58 / 100
	l.kinds = rect{0, top, kindsW, topH}
	l.list = rect{kindsW, top, centerW, listH}
	l.details = rect{kindsW, top + listH, centerW, topH - listH}
	l.events = rect{0, top + topH, eventsW, stripH}
	l.jobs = rect{eventsW, top + topH, w - eventsW, stripH}
	return l
}

// View returns the current frame. When nothing visible changed since the
// last call the cached frame is returned, and Bubble Tea writes nothing.
func (m *Model) View() string {
	if m.quitting {
		m.hits = nil
		return ""
	}
	if !m.dirty && m.frame != "" {
		return m.frame
	}
	m.dirty = false
	m.frames++
	m.building = nil
	// Whatever was drawn, nothing leaves here that could act on the terminal
	// (guard.go): only characters and colours.
	m.frame = strings.Join(guardFrame(m.render()), "\n")
	m.hits, m.building = m.building, nil
	return m.frame
}

// Frames returns how many frames have been rendered (not merely requested).
func (m *Model) Frames() uint64 { return m.frames }

func (m *Model) render() []string {
	if m.width == 0 || m.height == 0 {
		if m.cur == nil {
			return []string{"Docker Desk — no daemon connected"}
		}
		return []string{"Docker Desk — " + esc(m.endpoint.Host)}
	}
	if m.tooSmall() {
		return m.renderTooSmall()
	}
	if m.cur == nil {
		// No daemon: the panes are not drawn at all — there is nothing in
		// them that could be about one.
		return m.overlayDialog(append([]string{m.renderHeader(), m.renderStrip()},
			append(m.emptyBody(m.width, m.height-headerLines-2), m.renderStatus(), m.renderHints())...))
	}
	l := computeLayout(m.width, m.height)

	pane := func(p Pane, r rect, title, right string, content func(w, h int) []string) []string {
		// The pane first, so that what is drawn in it wins the lookup.
		m.record(hit{r: r, kind: hitPane, pane: p})
		m.org = rect{r.x + 1, r.y + 1, r.w - 2, r.h - 2}
		lines := content(r.w-2, r.h-2)
		m.recordTitle(p, r, title, right)
		return m.st.box(title, right, lines, r.w, r.h, m.focus == p)
	}
	kinds := pane(PaneKinds, l.kinds, "1 Kinds", "", func(w, h int) []string { return m.renderKinds(w, h, m.focus == PaneKinds) })
	lt, lr := m.listTitle()
	list := pane(PaneList, l.list, lt, lr, func(w, h int) []string { return m.renderList(w, h, m.focus == PaneList) })
	dt, dr := m.detailsTitle(l.details.w)
	details := pane(PaneDetails, l.details, dt, dr, m.renderDetails)
	et, er := m.eventsTitle()
	events := pane(PaneEvents, l.events, et, er, func(w, h int) []string { return m.renderEvents(w, h, m.focus == PaneEvents) })
	jt, jr := m.jobsTitle()
	jobsPane := pane(PaneJobs, l.jobs, jt, jr, func(w, h int) []string { return m.renderJobs(w, h, m.focus == PaneJobs) })

	var body []string
	center := append(append([]string{}, list...), details...)
	if l.wide {
		right := append(append([]string{}, events...), jobsPane...)
		body = joinH(kinds, center, right)
	} else {
		body = append(joinH(kinds, center), joinH(events, jobsPane)...)
	}

	overlayOpen := m.pk.open || m.fs.open || m.sp.open || m.rb.open || m.ts.open || m.at.open
	if overlayOpen {
		// The view covers the panes: nothing drawn under it can be clicked.
		m.building = m.building[:0]
		m.record(hit{r: rect{0, headerLines, m.width, len(body)}, kind: hitOverlay})
		m.org = rect{2, headerLines + 1, m.width - 4, len(body) - 2}
	}
	switch {
	case m.pk.open:
		body = m.packagesBox(m.width, len(body))
	case m.fs.open && m.fs.rd != nil:
		// The reader is drawn in place of the tree, and records no row of
		// it: a click has only the reader's own box to land on.
		body = m.readerBox(m.width, len(body))
	case m.fs.open:
		body = m.filesBox(m.width, len(body))
	case m.sp.open:
		// Full screen, under the header that names the daemon; a dialog
		// opened from it is drawn on top, as anywhere else.
		body = m.spaceBox(m.width, len(body))
	case m.ts.open:
		// Over the repository browser too, when it was opened from there.
		body = m.tagSearchBox(m.width, len(body))
	case m.rb.open:
		body = m.repoBox(m.width, len(body))
	case m.at.open:
		// Under the header and the strip, which keep naming the focused
		// daemon and every member: the view is about all of them.
		body = m.attentionBox(m.width, len(body))
	}
	out := make([]string, 0, m.height)
	out = append(out, m.renderHeader(), m.renderStrip())
	out = append(out, body...)
	out = append(out, m.renderStatus(), m.renderHints())
	return m.overlayDialog(out)
}

// overlayDialog draws the open dialog, if any, over the frame.
func (m *Model) overlayDialog(out []string) []string {
	if m.dlg != nil {
		box, w, h := m.renderDialog()
		x := (m.width - w) / 2
		y := (m.height - h) / 2
		if y < headerLines {
			y = headerLines // never cover the header or the strip: the daemon stays visible
		}
		out = m.st.overlay(out, box, x, y, w)
		m.recordDialog(x, y, w, h)
	}
	return out
}

// tooSmall reports whether the terminal cannot hold the desk (or its size is
// not known yet). In that state nothing but quitting is accepted.
func (m *Model) tooSmall() bool {
	return m.width < MinWidth || m.height < MinHeight
}

func (m *Model) renderTooSmall() []string {
	msg := []string{
		"Docker Desk",
		"",
		fmt.Sprintf("This terminal is %d×%d.", m.width, m.height),
		fmt.Sprintf("The desk needs at least %d×%d", MinWidth, MinHeight),
		"to show all its panes.",
		"",
		m.tooSmallDaemon(),
		"",
		"Enlarge the window, or q to quit.",
		"(No other key does anything while",
		"the desk cannot be drawn.)",
	}
	out := make([]string, 0, m.height)
	for i := 0; i < m.height; i++ {
		line := ""
		if i < len(msg) {
			line = msg[i]
		}
		out = append(out, fit(line, m.width))
	}
	return out
}

func (m *Model) tooSmallDaemon() string {
	if m.cur == nil {
		return "daemon: none connected"
	}
	return "daemon: " + esc(m.endpoint.Host) + m.linkSuffix()
}

// renderHeader shows which daemon the desk is pointed at: the focused one.
// The endpoint and the connection state are never dropped; less important
// parts give way first when the terminal is narrow.
func (m *Model) renderHeader() string {
	st := m.st
	if m.cur == nil {
		line := st.header.Render(" Docker Desk") + st.headerKey.Render("  ") + st.headerAlert.Render("no daemon connected")
		if m.readOnly {
			line += st.headerKey.Render("  ") + st.tone(toneWarn, "[READ-ONLY]")
		}
		return fit(line, m.width)
	}
	sep := st.headerKey.Render("  ")
	title := st.header.Render(" Docker Desk")
	// The endpoint, the context and the link are this machine's
	// configuration, not the daemon's — and are drawn as text all the same.
	endpoint := st.tone(toneAccent, esc(m.endpoint.Host))
	ctx := st.headerKey.Render("ctx ") + esc(m.endpoint.Context)
	// The daemon says what it is called and which version it is: drawn as
	// text, never as whatever control characters it chose to send.
	eng := st.headerKey.Render("Engine ") + escape.Name(m.info.ServerVersion)
	host := st.headerKey.Render("on ") + escape.Name(m.info.Name)
	conn := st.tone(toneGood, "● connected")
	connShort := conn
	if !m.hub.Connected() {
		conn = st.headerAlert.Render("✗ DISCONNECTED — retrying")
		connShort = st.headerAlert.Render("✗ DISCONNECTED")
	}
	var flags string
	if m.link.Label != "" {
		// Never dropped, like the endpoint: on a daemon that is not this
		// machine's own socket, that is the first thing to know.
		flags = sep + st.tone(m.linkTone(), "["+esc(m.link.Label)+"]")
	}
	if m.readOnly {
		flags += sep + st.tone(toneWarn, "[READ-ONLY]")
	}
	// Try progressively shorter headers.
	variants := [][]string{
		{title, endpoint, ctx, eng, host, conn},
		{title, endpoint, ctx, eng, conn},
		{title, endpoint, ctx, conn},
		{title, endpoint, conn},
		{endpoint, conn},
		{endpoint, connShort},
	}
	for _, v := range variants {
		line := strings.Join(v, sep) + flags
		if ansi.StringWidth(line) <= m.width {
			return fit(line, m.width)
		}
	}
	// Still too long: the endpoint itself gives way — in its middle. Its
	// beginning says which machine and its end which socket, and what
	// follows it (connected or not, remote, read-only) is never what gets
	// cut off. The whole of it is in the help and in every dialog.
	tail := sep + connShort + flags
	room := max(m.width-ansi.StringWidth(tail), 12)
	return fit(st.tone(toneAccent, middleTruncate(esc(m.endpoint.Host), room))+tail, m.width)
}

// middleTruncate shortens s to w cells by replacing its middle with an
// ellipsis, sharing the room between the beginning and the end.
func middleTruncate(s string, w int) string {
	r := []rune(s)
	if len(r) <= w || w < 5 {
		return s
	}
	tail := (w - 1) / 2
	head := w - 1 - tail
	return string(r[:head]) + "…" + string(r[len(r)-tail:])
}

// linkTone is the colour of the "how is this daemon reached" tag: caution for
// a daemon on another machine, alarm when the link itself is not safe.
func (m *Model) linkTone() tone {
	switch {
	case m.link.Insecure:
		return toneBad
	case m.link.Remote:
		return toneWarn
	}
	return toneDim
}

// linkSuffix is the same tag as plain text, for places without styling.
func (m *Model) linkSuffix() string {
	if m.link.Label == "" {
		return ""
	}
	return "  [" + esc(m.link.Label) + "]"
}

// daemonLines names the daemon inside a dialog of inner width w: the
// endpoint, the context and — when it is not a local socket — how it is
// reached, so that a confirmation says "this is another machine" in its own
// text. Nothing of it is ever cut off: each of the three goes beside what is
// already there when it fits and onto a line of its own when it does not,
// and one that is longer than a line is continued on the next.
func (m *Model) daemonLines(w int, withContext bool) []string {
	context := ""
	if withContext {
		context = m.endpoint.Context
	}
	return m.endpointLines(w, endpointIdent{label: "daemon", host: m.endpoint.Host, context: context, withContext: withContext,
		link: m.link.Label, linkTone: m.linkTone()})
}

// endpointIdent is one daemon as a dialog names it: the focused one
// (daemonLines), or either end of an image copy.
type endpointIdent struct {
	label string // "daemon", "from", "to"
	// name, when set, is the session's name for the daemon; it leads, and
	// the endpoint follows it.
	name        string
	host        string
	context     string
	withContext bool
	link        string // "" for a local socket
	linkTone    tone
}

// endpointLines lays one daemon's identity out by daemonLines' rule: every
// part in full, beside what is there when it fits, else on its own lines.
// The parts are escaped: a name or an endpoint is the operator's, and a
// copy's are carried in a plan.
func (m *Model) endpointLines(w int, e endpointIdent) []string {
	st := m.st
	const label = 11 // "daemon" padded, and a space
	room := max(w-label, 8)
	indent := strings.Repeat(" ", label)

	var lines []string
	first := escape.Name(e.host)
	if e.name != "" {
		first = escape.Name(e.name)
	}
	for i, part := range wrapLine(first, room) {
		if i == 0 {
			if e.name != "" {
				part = st.dialogTitle.Render(part)
			}
			lines = append(lines, st.tone(toneDim, fit(e.label, label-1))+" "+part)
		} else {
			lines = append(lines, indent+part)
		}
	}
	add := func(text string, t tone) {
		last := len(lines) - 1
		if ansi.StringWidth(lines[last])+2+ansi.StringWidth(text) <= w {
			lines[last] += "  " + st.tone(t, text)
			return
		}
		for _, part := range wrapLine(text, room) {
			lines = append(lines, indent+st.tone(t, part))
		}
	}
	if e.name != "" {
		add(escape.Name(e.host), toneNormal)
	}
	if e.withContext {
		add("(context "+escape.Name(e.context)+")", toneDim)
	}
	if e.link != "" {
		add("["+escape.Name(e.link)+"]", e.linkTone)
	}
	return lines
}

func (m *Model) renderStatus() string {
	switch {
	case m.preparing:
		// Takes precedence over any message: a dialog is about to appear.
		return m.st.tone(toneAccent, fit(" "+spinnerFrames[m.spinner]+" reading the daemon's current state — a confirmation will open; any key cancels it", m.width))
	case m.status.text != "":
		return m.st.tone(m.status.tone, fit(" "+m.status.text, m.width))
	}
	return strings.Repeat(" ", m.width)
}

func (m *Model) renderHints() string {
	var pairs []string
	add := func(k, v string) { pairs = append(pairs, k, v) }
	switch {
	case m.pk.open:
		pairs = m.packagesHints()
	case m.fs.open:
		pairs = m.filesHints()
	case m.sp.open:
		pairs = m.spaceHints()
	case m.ts.open:
		pairs = m.tagSearchHints()
	case m.rb.open:
		pairs = m.repoHints()
	case m.at.open:
		pairs = m.attentionHints()
	case m.filtering:
		add("type", "to filter")
		add("Enter", "keep")
		add("Esc", "undo")
	case m.ds.typing:
		m.searchHints(add) // every key is text: no action can be offered
	case m.focus == PaneKinds:
		add("↑↓", "pick a kind")
		add("Enter", "go to list")
	case m.focus == PaneList || m.focus == PaneDetails:
		if m.focus == PaneList {
			add("↑↓", "move")
			if n := len(m.marks[m.kind]); n > 0 {
				add("Esc", fmt.Sprintf("clear %d selected", n))
			} else if selectable(m.kind) {
				add("Space", "select")
			}
			add("/", "filter")
			add("⏎", "actions")
		} else if m.tabName() == tabUpstream {
			add("r", "ask again")
			if _, ok := m.upstreamPinned(); ok && !m.readOnly {
				add("P", "pull by digest")
			}
			if m.up.run != nil || m.up.batch != nil {
				add("c", "cancel")
			}
			add("[ ]", "tab")
		} else if m.tabName() == tabLayers {
			add("↑↓", "step")
			pairs = append(pairs, m.layersHints()...)
			add(keyCapture, "save build")
			add("[ ]", "tab")
		} else if m.tabName() == tabFindings {
			m.searchHints(add)
			add("↑↓", "finding")
			add("o", "order")
			add("v", "reveal")
			add("i", "packages")
			add("w", "export")
			add("[ ]", "tab")
		} else {
			m.searchHints(add)
			add("↑↓", "scroll")
			add("[ ]", "tab")
			if m.tabName() == tabLogs {
				add("f", "follow")
			}
			switch m.tabName() {
			case tabProcesses:
				add("r", "new snapshot")
			case tabDeclared:
				if m.dc.run != nil {
					add("c", "cancel")
				} else if t, ok := m.declaredTarget(); ok && m.declaredBlocked(t) == "" {
					add("⏎", "compare with the file")
				}
			case tabChanges:
				if m.chg.run != nil {
					add("c", "cancel")
				} else if t, ok := m.changesTarget(); ok && t.refusal.None() && t.old != nil && t.new != nil {
					if _, _, done := m.contentFor(t); !done {
						add("⏎", "compare contents")
					}
				}
				if t, ok := m.changesTarget(); ok && !m.readOnly && m.recreateGate(t).ok {
					add("A", "re-create")
				}
			default:
				add("w", "wrap")
			}
			if m.tabName() != tabStats {
				add(keyCapture, "save text")
			}
		}
		for _, a := range kindActions[m.kind] {
			if m.shadowed(a.key) {
				continue // n steps through matches while a search is open
			}
			if a.listOnly && m.focus != PaneList {
				continue // the key means something else here (w wraps)
			}
			add(a.key, strings.TrimSuffix(a.label, "…"))
		}
		if m.kind == KindImages {
			add("U", "upstream")
		}
	case m.focus == PaneEvents && m.evHeld:
		add("↑↓", "move")
		add("⏎", "go to object")
		add("Space", "resume")
		add(keyCapture, "save events")
	case m.focus == PaneEvents:
		add("Space", "hold")
		add("↑", "read back")
		add(keyCapture, "save events")
	case m.focus == PaneJobs:
		add("↑↓", "move")
		add("Enter", "output")
		add("c", "cancel")
		add("x", "clear finished")
		add(keyCapture, "save output")
	}
	left := " " + m.hints(pairs...)
	right := m.hints("Tab", "pane", "?", "keys", "q", "quit") + " "
	switch {
	case m.pk.open:
		right = m.hints("Esc", "close", "?", "keys") + " "
	case m.fs.open && m.fs.rd != nil:
		right = m.hints("Esc q", "close", "?", "keys") + " "
	case m.fs.open && m.fs.typing:
		right = "" // every key is text
	case m.fs.open:
		right = m.hints("F Esc", "close", "?", "keys") + " "
	case m.sp.open:
		right = m.hints("S", "close", "?", "keys") + " " // no pane takes keys behind the view
	case m.ts.open && (m.ts.editing != tsLineNone || m.ts.filtering):
		right = "" // every key is text
	case m.ts.open:
		right = m.hints(keyTagSearch+" Esc", "close", "?", "keys") + " "
	case m.rb.open && (m.rb.editing || m.rb.filtering):
		right = "" // every key is text
	case m.rb.open:
		right = m.hints("B Esc", "close", "?", "keys") + " "
	case m.at.open:
		right = m.hints(keyAttention+" Esc", "close", "?", "keys") + " " // no pane takes keys behind the view
	}
	lw, rw := ansi.StringWidth(left), ansi.StringWidth(right)
	if lw+rw+1 > m.width {
		return fit(left, m.width-rw-1) + " " + right
	}
	return left + strings.Repeat(" ", m.width-lw-rw) + right
}

// helpLines is the content of the help overlay: every key, by pane and kind.
func (m *Model) helpLines(w int) []string {
	st := m.st
	var out []string
	sect := func(title string) { out = append(out, "", st.tone(toneAccent, title)) }
	row := func(k, v string) { out = append(out, "  "+st.hintKey.Render(fit(k, 16))+" "+v) }

	if m.cur == nil {
		out = append(out, wrapWords("No daemon is connected. "+keyDaemons+" opens the picker.", w)...)
	} else {
		out = append(out, wrapWords("Focused daemon: "+m.endpoint.Host, w)...)
		for _, line := range []string{"chosen by: " + m.endpoint.Source, "reached over: " + m.link.Words} {
			for _, part := range wrapWords(line, w) {
				out = append(out, st.tone(toneDim, part))
			}
		}
	}
	if n := m.sess.Len(); n > 1 {
		out = append(out, st.tone(toneDim, fmt.Sprintf("%d daemons in this session; the strip under the header lists them.", n)))
	}

	sect("Daemons")
	row(keyDaemons, "the picker: this session's daemons and this machine's Docker contexts")
	row(keyNextFocus+"  "+keyPrevFocus, "focus the next / previous connected daemon")
	row("in the picker", "⏎ focus a daemon or add a context · d remove · r re-read · Esc close")
	out = append(out,
		"  The panes, actions, Events, statistics and logs are the focused daemon's;",
		"  every action has that one target. The others keep only an event stream and",
		"  a ping: a container exiting there, or the daemon going away or coming back,",
		"  is a notice in the status line, named — never a line in this Events pane.",
		"  A daemon added from the picker never asks anything on the terminal: an ssh",
		"  login that needs a passphrase, a password or a host key fails, and says why.",
		"  A daemon with a running job cannot be removed. --read-only covers all of them.",
		"  One action names a second daemon: Images' C copies the highlighted image",
		"  from the focused daemon to another connected one, which its confirmation",
		"  names. Its job holds both, and the Jobs pane shows it on <target> from <source>.",
	)

	sect("Everywhere")
	row("Tab / Shift+Tab", "next / previous pane")
	row("1 2 3 4 5", "focus Kinds / List / Details / Events / Jobs")
	row("[  ]", "previous / next Details tab")
	row("r", "refresh every list now")
	row("S", "Space: where the bytes went, and what removing something frees")
	row(keyAttention, "Attention: what needs a person, on every connected daemon of the session")
	row("B", "Repository: a registry's tags for the highlighted image's repository")
	row("T", "next colour theme ("+m.st.theme+" now)")
	row("?", "this help")
	row("q, Ctrl+C", "quit (asks first if jobs are running)")
	// Last, so that the first page of this help still ends where it did.
	row(keyTagSearch, "Tag search: one tag across repositories, each result repository:tag")

	sect("Mouse")
	if m.opts.NoMouse {
		out = append(out, "  Off: started with --no-mouse, so the terminal keeps clicks, the wheel",
			"  and text selection. Every binding below is the keyboard's.")
	} else {
		row("click", "focus a pane; pick a kind, row, Details tab, daemon or job")
		row("click a text line", "filter, search, form field, name or path: type there (caret at the end)")
		row("click in a dialog", "a menu entry runs as Enter; a picker row is chosen on a second click")
		row("wheel", "move the pane under the pointer three rows (Kinds: one kind); focus stays")
		out = append(out,
			"  A click never opens a menu, selects a row for an action or confirms anything:",
			"  confirmations take the keyboard only. --no-mouse leaves the mouse to the",
			"  terminal; without it most terminals select text with Shift held.",
		)
	}

	sect("Moving (lists and text)")
	row("↑ ↓  or  k j", "one row")
	row("PgUp PgDn", "one page")
	row("g  G", "first / last (G also resumes following)")

	sect("List pane")
	row("/", "filter rows as you type (Enter keeps, Esc undoes)")
	row("Space", "select / unselect the highlighted row (not Compose)")
	row("a", "select every row the filter shows")
	row("Esc", "clear the selection; then the filter; then back to Kinds")
	row("Enter", "menu of the actions available on the highlighted object or selection")
	out = append(out,
		"  With a selection, an action key applies to every selected object of that",
		"  kind: start, stop, restart, pause, unpause, kill, remove. shell, connect and",
		"  disconnect work on one object only and refuse; prune refuses too.",
	)

	sect("Details pane")
	row("← →  or  h l", "switch tab")
	row("f", "Logs: pause / resume following")
	row("w", "toggle line wrapping (not Processes: one row per process)")
	row(keyCapture, "save this tab's text to a file (asks first): Info, Logs, Processes, Changes,")
	out = append(out,
		"                   Declared, Layers as text; Inspect as the daemon's JSON document",
		"  W writes what the tab holds, not what fits on screen: every held log line",
		"  (or those the filter matches), every process with its whole command, prose",
		"  wrapped at 200 columns, colour removed. It is a capture, not a report: times",
		"  and the daemon's values, environment values included, are kept as they are.",
		"  Nothing is sent to the daemon, so it works in read-only mode. On Layers it",
		"  writes every build step with its facts, not only the rows in view. Not on",
		"  Stats, Findings or Upstream: they are not text.",
	)

	sect("Details pane: search (/)")
	row("/", "Info, Inspect, Processes, Changes: find as you type; Logs: filter")
	row("Enter", "keep the query; jump to the current match")
	row("n  N", "next / previous match, wrapping at either end")
	row("Esc", "clear the search; again, back to the List")
	out = append(out,
		"  Find hides nothing: every match is marked (bold, underlined; the current",
		"  one also reversed; without colour › ‹ and » «), the bar counts them —",
		"  find: q  3 of 9 — and on Inspect names the key: at State.Health.Status.",
		"  Logs filter instead: lines that do not match are hidden, following shows the",
		"  newest that does, scrolling back moves through those only. The count is of",
		"  the lines held here (5000 at most, the last 1000 when the stream opened);",
		"  older output on the daemon is not searched. Case is ignored, colour codes",
		"  are never matched, and a query is plain text, not a pattern. Each tab keeps",
		"  its own query until another object is highlighted. While a search is open",
		"  n and N step through matches, so Volumes' and Networks' n (new) waits.",
		"  Stats and Findings are not text: the bar says there is nothing to search.",
		"  Searching sends nothing to the daemon.",
	)

	sect("Containers › Processes tab")
	row("r", "take a new snapshot (GET /containers/{id}/top, the daemon's default ps)")
	out = append(out,
		"  A snapshot, not a live view: taken when the tab is opened, when the",
		"  highlight moves to another container, and on r — never on a timer.",
		"  Its time is shown; it is marked stale while the daemon is unreachable.",
		"  Only running containers have processes; a stopped one says so.",
		"  Command lines are shown exactly as the daemon reports them, arguments",
		"  included — nothing is masked, and nothing is written to jobs or logs; a",
		"  file only when W is pressed here and its path confirmed.",
	)

	sect("Containers › Changes tab")
	row("Enter", "compare contents: packages and findings of both images (a job)")
	row("c", "cancel the comparison in progress")
	row("A", "re-create the container on the build the tag names now (type recreate)")
	out = append(out,
		"  What differs between the image the container runs and the image its",
		"  reference names now. Identities, layers and config are read at once",
		"  (inspect and history of each image); no archive is read before Enter.",
		"  Environment variables are compared by name; values are never read.",
		"  Restarting keeps the image a container runs; only re-creating it takes",
		"  the new one. When the tag names a newer build of the same platform and",
		"  the configuration is one a re-create reproduces, A stops the container,",
		"  renames it aside, creates the new one under its name and starts it.",
		"  Nothing is deleted. Otherwise the tab says why not; nothing to compare",
		"  is said, why.",
	)

	sect("Compose › Declared tab (Details pane focused)")
	row("Enter", "read the compose file and compare it with what runs (a job); again to re-read")
	row("c", "cancel the read in progress")
	out = append(out,
		"  Also reached from the project's action menu: compare with the compose file.",
		"  Before Enter only the labels are shown: nothing is opened. Enter reads each",
		"  file the config-files label names, on this machine only, a regular file of",
		"  at most 1 MiB. It is parsed and discarded: never run, never interpolated,",
		"  never shown. Rows: declared only, differs, present only, not compared, match.",
		"  An image with ${...} is a template and is not compared; a service with",
		"  profiles is never called missing; `compose run` containers are left out.",
		"  The file is compared as it is now; its write time is a fact, not a verdict.",
		"  Over ssh or tcp, or with --no-compose-files, nothing is read and it says why.",
	)

	sect("Images › Findings tab (Details pane focused)")
	row("↑ ↓  PgUp PgDn", "move between findings")
	row("o", "order by layer, then group, then certainty")
	row("v", "reveal the highlighted secret; it hides when the cursor moves")
	row("i", "the image's packages: what its SBOM declares against what is installed")
	row("w", "export the analysis to a file: json, spdx, cyclonedx or text (asks first)")
	row("Enter", "analyse (when asked first, or after a failure)")
	row("c", "cancel the analysis in progress")
	out = append(out,
		"  Opening the tab reads the image's own archive (GET /images/get) once and",
		"  keeps the report for its ID and platform. Findings name a rule, a source",
		"  (daemon, image, desk), a certainty, the layer and the build instruction.",
	)

	sect("Images › Layers tab (Details pane focused)")
	row("↑ ↓  j k", "move between build steps, oldest first; L1 is the base layer")
	row("g G  PgUp PgDn", "first / last step; a page up / down (Space pages down)")
	row("s", "read every listed image's layers, to say which hold the same layer")
	row("Enter", "analyse (when asked first, or after a failure)")
	row("c", "cancel the analysis in progress")
	row(keyCapture, "save the whole build to a text file (asks first)")
	out = append(out,
		"  One row per step of the image's history; a step that made no layer is a",
		"  row marked config. The steps come from the daemon's history, bound to the",
		"  layers only when exactly as many entries carry a size as there are layers,",
		"  and from the archive's history once the image is analysed (the Findings",
		"  analysis: one job, one report), where empty_layer binds them exactly. A",
		"  layer is shared when another image here holds the same diff ID at any",
		"  depth: content, not stored bytes — the Space view counts those. s sends",
		"  one inspect and one history request per image not read before, as one job",
		"  the Jobs pane cancels. Instructions are shown masked, as on Findings.",
	)

	sect("Images › Upstream tab, and U")
	row("r", "ask the registry again (only while the tab is shown); the answer is replaced")
	row("c", "cancel the check, or the check of every image, in progress")
	row("U", "Images: check every tagged image, one at a time, as one job")
	if !m.readOnly {
		row("P", "on a moved verdict: pull the build the tag names now, by its digest")
	}
	out = append(out,
		"  Does the tag this image carries name a different build upstream today?",
		"  Opening the tab asks the tag's registry once, as a job, after naming the host",
		"  and whether a credential from the Docker configuration is involved. The answer",
		"  is kept with its age; nothing polls, and a list refresh asks nothing.",
		"  current, moved, gone, unknown or not applicable: never newer, never stale.",
		"  moved shows both build times as their producers wrote them, which is later",
		"  and by how much, and the layers the two share. When the desk cannot reach",
		"  the registry the daemon is asked instead; that answer says via the daemon",
		"  and has no build time. U stops at a quota refusal and says when it resets.",
		"  The list's UPSTREAM column is filled only by a check. --no-registry forbids",
		"  every registry request; read-only mode does not, since the check only reads.",
	)

	sect("Repository browser (B, from any pane)")
	row("↑ ↓ PgUp PgDn", "move between tags; the row the highlight rests on is described")
	row("Tab", "ask for the next page of tags (100 a page, 1000 held at most)")
	row("/", "filter the tags held (Enter keeps, Esc undoes)")
	row("e", "edit the repository name: every key is text until Enter asks or Esc")
	row("d", "read the build times of the rows on screen, as one job (c cancels)")
	if !m.readOnly {
		row("Enter", "pull the highlighted build by its digest: type the tag to confirm")
	}
	row("r", "forget what was read about this repository and ask again")
	row("B, Esc", "close: the desk is as it was (Esc clears a filter first)")
	out = append(out,
		"  B on an image lists its repository's tags from its registry: one request",
		"  for the first page, nothing else. When the highlight rests on a tag, one",
		"  manifest request says what it names — digest, platforms — kept with its age.",
		"  HERE joins that digest with the RepoDigests of the images on this daemon:",
		"  here, here, the tag moved upstream, same build as <tag>, or -. Tags are in",
		"  text order (numbers by value), never by date. The pull confirmation names",
		"  name:tag@sha256:…; the daemon fetches the digest, not the tag. A 401 is said",
		"  as the registry's 401: no repository, or a credential not allowed to see it.",
		"  --no-registry: the view does not open. Read-only: it browses; it pulls nothing.",
	)

	sect("Tag search (" + keyTagSearch + ", from any pane and from the repository browser)")
	row("e", "edit the tag: every key is text until Enter searches or Esc")
	row("a", "add a repository to the set, for this session (x clears what was added)")
	row("D", "discover: ask one registry for a page of its catalogue (Tab: the next page)")
	row("↑ ↓ PgUp PgDn", "move between results; the row a key rests on is described")
	row("/", "filter the results (Enter keeps, Esc undoes)")
	row("Enter", "ask now what the highlighted result names")
	row("r", "search again; c cancels a running search")
	if !m.readOnly {
		row("d", "delete the highlighted tag from its registry: type repository:tag to confirm")
	}
	row(keyTagSearch+", Esc", "close: the desk is as it was (Esc clears a filter first)")
	out = append(out,
		"  The set is the repository the browser holds, the repositories of the local",
		"  images, and the ones added here. Enter on the tag line starts one job: one",
		"  tags/list request a repository, an exact match, no manifest, 200 repositories",
		"  at most; a quota refusal or c stops it and keeps what was found. A 401 is that",
		"  repository's answer, never absence. A repository with more tags than one page",
		"  that does not show the tag is said as not known. Discovery reads _catalog only",
		"  when asked, three pages at most, and never on docker.io or ghcr.io.",
		"  d resolves the tag to its digest, names the other tags of that repository on",
		"  the same digest (25 requests at most, and it says what it did not check),",
		"  and asks for the full repository:tag. It then sends one request: DELETE",
		"  /v2/<path>/manifests/<digest>. 202 means the registry accepted the removal:",
		"  layers remain until it collects garbage. docker.io and ghcr.io are refused",
		"  before sending — they delete only through their own web APIs, which the desk",
		"  does not call. --no-registry: the view does not open. Read-only: it searches;",
		"  d is refused.",
	)

	sect("Packages view (i, from Images › Findings)")
	row("↑ ↓ PgUp PgDn", "move between packages; the cursor stays on its package")
	row("/", "search name, version, licence and purl (Enter keeps, Esc undoes)")
	row("o", "order by name, state, layer or licence")
	row("s", "show all, the disagreements, undeclared, version differs, declared only,")
	row("", "not checkable, both — in turn (S shows all again)")
	row("w", "export the packages to a file: spdx, cyclonedx, json or text (asks first)")
	row("Esc, i", "close: the desk is as it was (Esc clears a search first)")
	out = append(out,
		"  Both lists come from the analysis already made: the SBOM's packages, read",
		"  as the archive streamed, and the image's own dpkg, apk or rpm database,",
		"  read in the layers the final filesystem keeps. They are compared within one",
		"  ecosystem: deb with dpkg, apk with apk, rpm with rpm. Anything else is not",
		"  checkable, never undeclared. What cannot be known is said, with the reason.",
	)

	sect("Space view (S, from any pane)")
	row("↑ ↓ PgUp PgDn", "move between images, containers and volumes")
	row("Enter", "close the view and go to the highlighted object in its own kind")
	row("r", "read the daemon's account again (GET /system/df) and refresh the lists")
	row("m", "measure every container's writable layer (GET /containers/json?size=1)")
	row("c", "cancel a measurement in progress")
	row("w", "export the totals and shared groups to a file: json or text (asks first)")
	if !m.readOnly {
		row("d", "the desk's own removal confirmation for the highlighted object")
		row("X", "the desk's own prune preview for its kind (images, volumes)")
		row("b", "prune the build cache: a fresh account's unused records, Tab for all types; the daemon decides the final set")
	}
	row("S, Esc", "close: the desk is as it was")
	out = append(out,
		"  Totals are the daemon's, as `docker system df` prints them. Unique is what",
		"  only that image holds; shared bytes are listed once, against the images that",
		"  hold them, from the daemon's own per-layer sizes. Every figure names its",
		"  source and age; one taken before a refresh that changed something is STALE.",
	)

	sect("Attention view (" + keyAttention + ", from any pane)")
	row("↑ ↓ PgUp PgDn", "move between the listed containers; at an end, scroll")
	row("g  G", "first / last row")
	row("Tab / Shift+Tab", "the next / previous daemon's block")
	row("Enter", "close the view, focus the row's daemon and select the container there")
	row("r", "read every connected daemon's containers again")
	row(keyAttention+", Esc", "close: the pane, the kind and the highlight are as they were")
	row("q  ?  T", "quit (asks first if jobs run) · this help · next colour theme, as everywhere")
	out = append(out,
		"  One block per daemon of the session, the focused one first: its endpoint,",
		"  how it is reached, its engine and when its containers were read. Listed, in",
		"  this order: needs you — restarting, unhealthy, dead, then exited with a",
		"  code other than 0, newest first, an OOM kill named; watch — running but",
		"  restarted 3 times or more, then created and never started. Counted only:",
		"  fine (running and healthy), unknown (no healthcheck, or one still",
		"  starting — never called fine), not a problem (paused, removing, exited 0).",
		"  State and health come from the container list; an exit code, an OOM kill,",
		"  a finish time and a restart count from one inspect each, only of the",
		"  containers that need one, at most 200 a daemon — the rest are counted as",
		"  not inspected, in no class. Until an answer is in, a container is being",
		"  read: neither fine nor needing you. The daemon's status text is shown,",
		"  never parsed. The focused daemon's block is the list the desk holds; every",
		"  other connected daemon is read once when the view opens, and again on r.",
		"  While it is open a daemon is read again only when its own event stream",
		"  reports a container exit, an OOM kill or a health change, at most once a",
		"  second: nothing polls, and each block shows its read time and age. A read",
		"  that fails says so in its block and keeps the rows it had, with their time.",
		"  A daemon that is not connected is named with the reason, without rows.",
		"  The view only reads — container lists and inspects, GET — and has no",
		"  action: it works in read-only mode, and Enter is the way to a container's",
		"  actions. If the container is gone, or its daemon is not connected, the",
		"  desk says so and stays where it was. A key or click while Enter still waits",
		"  for the container ends the wait, says so, and does nothing else. Enter goes",
		"  only to a row on screen: one scrolled away is brought back first. Closing",
		"  ends the reads. Images, disk, compose files and registries are not looked",
		"  at here. A list's first 5000 containers are looked at and at most 500 rows",
		"  listed per daemon; the rest are counted, in words.",
		"  Without the view: the Containers STATE cell carries the health the daemon",
		"  reports, and the Kinds pane and the Containers title count the dead,",
		"  restarting and unhealthy — a subset: "+keyAttention+" reads exit codes and restarts too.",
	)

	sect("Files view (F, on an image or a container)")
	row("F", "open on the highlighted image or container, from any pane; again to close")
	row("Enter", "before the image is read: read its archive and build the index (a job)")
	row("Enter", "a container, on a regular file: read that file and show its text (a job)")
	row("a", "a container: read the image's archive from any row, when Enter is a file's")
	row("↑ ↓  or  k j", "one row")
	row("PgUp PgDn", "one page; Ctrl+F and Ctrl+B too (and Space on an image, where nothing is marked)")
	row("g  G", "first / last row")
	row("Space", "a container: mark the highlighted path for a copy out, or unmark it (sends nothing)")
	row("→  Enter  l", "open a directory (again: to its first entry)")
	row("←  h", "close a directory, or go to the one it is in")
	row("s", "order by name or by size (largest first; directories by their files)")
	row("/", "filter by path, case ignored: matches and the directories holding them")
	row("w", "export the listing: text or json, names escaped (asks first)")
	row("r", "a container: read its change list again (GET /containers/{id}/changes)")
	row("o", "a container: copy the highlighted path out to a path on this machine (a job)")
	row("o", "a container, with paths marked: copy the marked paths out into one new folder (a job)")
	if m.readOnly {
		row("i", "a container: copy a local path in — refused in read-only mode")
	} else {
		row("i", "a container: copy a local path in to the highlighted path (asks first)")
	}
	if m.readOnly {
		row("C", "a container: copy the highlighted path to another daemon — refused in read-only mode")
	} else {
		row("C", "a container: copy the highlighted path to a container on another daemon (asks first)")
	}
	row("c", "cancel the archive read in progress: nothing is kept")
	row("Esc", "clear the filter; again, close: the desk is as it was")
	row("in a file", "↑ ↓ PgUp PgDn g G scroll, w wraps, W saves the text, c cancels, Esc or q closes")
	out = append(out,
		"  Opening reads nothing on an image, and on a container only the daemon's",
		"  change list (what `docker diff` prints). Enter streams the image's archive",
		"  once per session (GET /images/get) and keeps headers only: names, types,",
		"  sizes, modes, owners and the layer that wrote each path. The tree, the",
		"  filter and the export hold no file's contents; names are escaped on screen",
		"  and in the file.",
		"  At most 200,000 entries, 4 KiB a path and 48 MB of path text are kept; the",
		"  header says how many of how many, and the filter says when it may miss.",
		"  Directory sizes are computed from their files and carry no layer. The",
		"  daemon's image size and the tree's total are different measurements: layers",
		"  overlap. On a container, sizes and layers are the image's: a changed file's",
		"  own size and an added directory's contents are not read.",
		"  o and i are the only reads of contents, and only of the path asked for:",
		"  the container's archive is streamed to, or from, the path named — which is",
		"  the destination itself, never a folder to put it in; its parent must exist.",
		"  A local path that exists is never replaced, and a copy out that fails or is",
		"  cancelled removes what it wrote. Modes are copied, ownership is not; links",
		"  stay links; devices, FIFOs and sockets are skipped and listed in the job.",
		"  With paths marked (Space), o copies the set into one new folder, each path",
		"  under its own name: one archive GET per path, in the order marked. Two",
		"  marked paths with the same name, or one inside another, are refused first.",
		"  A path that fails removes what it wrote and the rest are still copied; a",
		"  cancel removes the path in flight and keeps the ones already copied.",
		"  C copies the highlighted path — one path, never the marked set — between",
		"  two containers on two daemons: it asks for another connected daemon, a",
		"  container on it and the destination path, then for the destination's name,",
		"  typed. One job streams the source's archive into the target (GET on one,",
		"  PUT on the other) through this desk's memory: no file here, no registry, no",
		"  helper container. The path named is the destination itself; same-named",
		"  files there are replaced, the others left alone. Set-id bits, ownership and",
		"  extended attributes are not sent; devices, FIFOs, sockets and hard links",
		"  out of the path are dropped and named. The source is only read, and read",
		"  again just before the stream. A cancel or a failure leaves on the target",
		"  what it had already accepted: nothing is rolled back.",
		"  Enter on a regular file of a container reads that one path (one GET of the",
		"  container's archive, allowed in read-only mode) from its filesystem as it",
		"  is now. At most 1 MiB, 10,000 lines and 2 KiB a line are kept, and every",
		"  cut is named. Only valid UTF-8 without NUL bytes is shown, with control",
		"  characters and escape sequences made visible (\\x1b); anything else gets",
		"  its metadata and no bytes — there is no hex view. What is read is drawn in",
		"  the reader only: never exported, searched or logged, written to a file only",
		"  by W and its confirmation, and dropped when it closes.",
		"  An image's files are not read (use a container, or save the archive: w in",
		"  Images); links, devices, FIFOs, sockets and deleted paths are named, never",
		"  followed or opened.",
	)

	for k := Kind(0); k < kindCount; k++ {
		sect(kindNames[k] + " (List or Details pane focused)")
		for _, a := range kindActions[k] {
			key := a.key
			if a.listOnly {
				key += " (List)"
			}
			row(key, a.desc)
		}
		if k == KindContainers {
			out = append(out,
				"  E edits one container's limits in place: memory, memory plus swap, the",
				"  reservation, the CPU count, shares, the cpuset, the process limit and the",
				"  restart policy, pre-filled with the daemon's values. An empty field leaves",
				"  its value: no limit can be removed except the process limit (0 or -1). A",
				"  container whose CPU is set by a quota has no CPU field. Environment, ports",
				"  and mounts need a re-create; compose may reset the values. Enter checks the",
				"  daemon's rules, then y confirms one update; nothing is sent if a value the",
				"  form showed has changed. Not in the action menu; refused on a selection.",
			)
		}
		if k == KindImages {
			out = append(out,
				"  w saves one image (never a selection) to a local tar, also in read-only mode:",
				"  the form names the reference or ID, the platform the image is inspected as",
				"  and the path, ~/docker-desk-image-<object>-<YYYYMMDD>.tar. Enter re-inspects",
				"  the reference and refuses if the tag has moved; the archive then streams",
				"  (GET /images/get) to a hidden file beside the path and gets its name only",
				"  when complete: mode 0600, never over a file, never into a folder created",
				"  for it. A cancel or failure removes the partial file. In the Details pane",
				"  w wraps text; the action menu (Enter) offers save archive from either pane.",
				"  t tags one image (never a selection) with another local reference: the form",
				"  restates it — acme/api is acme/api:latest; a digest or an invalid reference",
				"  is refused — and names the image a tag would move from. The request is for",
				"  the image's ID; the job inspects the target again and tags nothing if it",
				"  names another image than the form showed. u removes this row's reference,",
				"  typed with its tag, only while another reference remains: on the last tag it",
				"  refuses (that would delete the image; use d remove). Both are local: no",
				"  registry is contacted, so --no-registry leaves them available.",
				"  C copies one image (never a selection) to another connected daemon of this",
				"  session: choose the destination, then type the tag — or the short ID of an",
				"  untagged image — and press Enter. The archive streams from this daemon's",
				"  GET /images/get into the other's POST /images/load: no file on this machine,",
				"  no registry, so --no-registry leaves it available; read-only refuses it. Only",
				"  the platform the image is inspected as is sent, under the same tag; an",
				"  untagged or digest-only row arrives untagged. The archive's own list of names",
				"  is read as it passes: one that names any other image or tag is stopped",
				"  before the target has it whole. The dialog names both daemons",
				"  and says whether the tag is created on the target or moved from another",
				"  image there; the same build already there is refused as already present.",
				"  The job holds both daemons — neither can be removed while it runs — checks",
				"  the tag and the target again before streaming, and afterwards inspects the",
				"  target: the layers, platform and config must be the source's (the two",
				"  stores may give the build different IDs). Cancelling closes both streams;",
				"  layers the target already accepted may remain, with no image and no moved",
				"  tag. A disconnected daemon is listed and cannot be chosen; with one daemon",
				"  only, M adds another. This daemon is only read.",
			)
		}
	}

	if !m.readOnly {
		sect("Create container form (n on Containers)")
		row("Tab / Shift+Tab", "next / previous field, wrapping")
		row("↑ ↓", "previous / next entry of the field (or the retry limit)")
		row("Ctrl+N  Ctrl+X", "add an entry / remove the focused one (ports, environment, mounts)")
		row("← →", "choose the restart policy")
		row("Enter", "create and start; Esc closes and sends nothing")
		out = append(out,
			"  Ports [host-address:][host-port:]container-port[/tcp|udp]; environment",
			"  NAME=value; mounts source:destination[:ro], a source starting with / being a",
			"  host path. The form restates all of it, and says whether the image will be",
			"  pulled first. One job pulls (only if missing), creates, then starts; a step",
			"  whose predecessor failed is skipped and named. Environment values are shown",
			"  in the form only.",
		)
	}

	sect("Events pane")
	row("Space or f", "hold the view: a still copy of the history, with a cursor")
	row("↑ ↓ PgUp PgDn", "move the cursor; ↑ PgUp g also hold a live view")
	row("Enter", "held: go to the event's object in its own list")
	row("↓ past the end, G", "resume following (Space and f too)")
	row(keyCapture, "save every event the pane holds to a file, each line whole (asks first)")
	out = append(out,
		"  While held, new events keep being recorded and lists keep refreshing; the",
		"  title counts them (held +N). Enter selects the container, image, volume or",
		"  network the event is about, clearing a filter that hides it. An object not",
		"  listed yet is waited for two seconds. Daemon, plugin and swarm events, and",
		"  the stream's own markers, name no object. Going to one changes nothing.",
	)

	sect("Jobs pane")
	row("Enter", "read the job's full output")
	row("c", "cancel the highlighted running job")
	row("x", "clear finished jobs")
	row(keyCapture, "save the highlighted job's output to a file (asks first)")

	sect("How changes are confirmed")
	out = append(out,
		"  No key changes anything by itself. Every action above opens a dialog that",
		"  names the exact object, the effect and the daemon.",
		"    • start, stop, restart, pause, unpause, kill, connect, disconnect,",
		"      stop project: press y. Enter does nothing.",
		"    • anything that deletes (remove, prune, remove project): type the word",
		"      shown and press Enter.",
		"    • a selection, whatever the action: type the word with the count shown",
		"      (stop 3, remove 7) and press Enter. The dialog lists every object, and",
		"      under \"Not included\" each selected one left out, with the reason.",
		"    • pull, new volume/network, shell, tag: you type the name; Enter submits.",
		"    • untag, push: type the tag shown and press Enter.",
		"    • copy to daemon: type the tag shown — the short image ID for an untagged",
		"      image — and press Enter. The dialog names both daemons.",
		"  A dialog ignores those keys for its first quarter of a second, and a key",
		"  pressed while a confirmation is still being prepared drops it: nothing typed",
		"  ahead, or typed for something else, can consent. Esc always works at once.",
		"  Nothing is ever forced. If something is in use the dialog says by what and",
		"  refuses. A prune lists exactly what it will delete and deletes only that.",
	)
	sect("Inside a shell (e)")
	row("exit, Ctrl-D", "back to the desk")
	row("Ctrl-] ×3", "leave at once, even if the daemon has stopped answering")
	if m.readOnly {
		out = append(out, "", st.tone(toneWarn, "  This desk is READ-ONLY: every action that changes something is disabled."))
	}
	return out
}
