package ui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fardani235/docker-desk/internal/jobs"
	"github.com/fardani235/docker-desk/internal/live"
	"github.com/fardani235/docker-desk/internal/plan"
)

// onKey routes one key press. Order matters: an open dialog gets everything
// (so no key can reach an action behind it), then the filter input, then
// global keys, then the focused pane.
func (m *Model) onKey(k tea.KeyMsg) tea.Cmd {
	// Runes typed faster than the desk reads them arrive as one key message.
	// They are keys in the order typed: the first may open a view (the list
	// filter) and the rest are its text. A paste is one insertion, not a run
	// of key presses, and must never be read as commands.
	if k.Type == tea.KeyRunes && !k.Paste && len(k.Runes) > 1 {
		var cmds []tea.Cmd
		for _, r := range k.Runes {
			if cmd := m.onKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}, Alt: k.Alt}); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
		return tea.Batch(cmds...)
	}
	key := k.String()

	if key == "ctrl+c" {
		return m.requestQuit()
	}
	// A key means the operator has taken over: a jump from the Attention
	// view still waiting for its container must not move the highlight —
	// or the focus — under whatever is typed next. The key that ends the
	// wait does nothing else: it was typed before the container was there.
	if m.dropAttentionJump() {
		return nil
	}
	// A terminal too small to draw the desk cannot show a dialog either.
	// Nothing may be acted on, or confirmed, that is not on screen.
	if m.tooSmall() {
		if key == "q" {
			return m.requestQuit()
		}
		return nil
	}
	if m.dlg != nil {
		return m.onDialogKey(k)
	}
	// With no daemon focused there is nothing to act on: only the picker,
	// help, the theme and quitting answer.
	if m.cur == nil {
		return m.onEmptyKey(key)
	}
	// A key pressed while a confirmation is still being prepared means the
	// operator has moved on. Drop the pending request, so that its dialog
	// cannot appear under keys typed for something else — the `y` of a
	// filter word must never land in a "stop container?" that opened late.
	dropped := m.preparing
	if m.preparing {
		m.planSeq++
		m.preparing = false
		m.setStatus(toneDim, droppedNotice)
	}
	if m.filtering {
		return m.onFilterKey(k)
	}
	// The Details pane's search bar, likewise: while it is typed in, every
	// key is text.
	if m.ds.typing {
		return m.onSearchKey(k)
	}
	// The Packages view covers the panes too.
	if m.pk.open {
		return m.onPackagesKey(k)
	}
	// So does the Files view.
	if m.fs.open {
		return m.onFilesKey(k)
	}
	// The Space view covers the panes: no key reaches them behind it.
	if m.sp.open {
		return m.onSpaceKey(k)
	}
	// The tag search covers them too — and the repository browser, when it
	// was opened from there; while one of its lines is typed in, every key
	// is text.
	if m.ts.open {
		return m.onTagSearchKey(k)
	}
	// So does the repository browser; while its name line or its filter is
	// typed in, every key is text.
	if m.rb.open {
		return m.onRepoKey(k)
	}
	// And the Attention view: it has no actions, so no key behind it either.
	if m.at.open {
		return m.onAttentionKey(k)
	}

	switch key {
	case "q":
		return m.requestQuit()
	case "?":
		m.dlg = &dialog{kind: dlgHelp}
		m.dlg.text.wrap = true
		return nil
	case keyDaemons:
		// The session's daemons: add, focus, remove. A read: nothing it
		// does changes a daemon, so it works in read-only mode.
		m.openDaemons()
		return nil
	case keyNextFocus:
		return m.cycleFocus(1)
	case keyPrevFocus:
		return m.cycleFocus(-1)
	case "S":
		return m.openSpace()
	case keyAttention:
		// A read, like S: it changes nothing on any daemon, and works in
		// read-only mode. It is the one view that reads every member.
		return m.openAttention()
	case "F":
		// A read, like S and B: it works in read-only mode, and opening it
		// reads nothing expensive (an image: nothing at all).
		return m.openFiles()
	case "B":
		// A read, like U: not among the guarded actions, and it works in
		// read-only mode. Its pull goes through them.
		return m.openRepository()
	case keyTagSearch:
		// A read, like B: the search sends reads only and works in
		// read-only mode. Its delete goes through the guarded actions.
		return m.openTagSearch()
	case "tab":
		m.focus = (m.focus + 1) % paneCount
		return nil
	case "shift+tab":
		m.focus = (m.focus + paneCount - 1) % paneCount
		return nil
	case "1", "2", "3", "4", "5":
		m.focus = Pane(key[0] - '1')
		return nil
	case "]":
		m.cycleTab(1)
		return nil
	case "[":
		m.cycleTab(-1)
		return nil
	case "r":
		m.pending |= live.DirtyAll
		for i := range m.lastStart {
			m.lastStart[i] = time.Time{}
		}
		// The process snapshot is taken again now if it is shown, or on the
		// next visit to its tab — never in the background.
		m.invalidateProcesses()
		m.setStatus(toneDim, "Refreshing every list…")
		// The Upstream tab's answer is asked again only when the tab is
		// on screen: r there is a request the operator makes.
		if m.upstreamVisible() {
			m.askUpstreamAgain()
			m.setStatus(toneDim, "Refreshing every list, and asking upstream again…")
		}
		return nil
	case "U":
		// A read, not an action: it changes nothing on the daemon, so it
		// is not among the kind's guarded actions and works read-only.
		if m.kind == KindImages && (m.focus == PaneList || m.focus == PaneDetails) {
			m.startUpstreamBatch()
			return nil
		}
	case "T":
		m.setTheme(nextTheme(m.st.theme))
		if dropped {
			// Changing the theme writes to the status line too; that an
			// action was dropped is the more important thing to have read.
			m.setStatus(toneWarn, droppedNotice+" (Theme: "+m.st.theme+".)")
		}
		return nil
	}

	switch m.focus {
	case PaneKinds:
		return m.onKindsKey(key)
	case PaneList:
		return m.onListKey(key)
	case PaneDetails:
		return m.onDetailsKey(key)
	case PaneEvents:
		return m.onEventsKey(key)
	case PaneJobs:
		return m.onJobsKey(key)
	}
	return nil
}

// keyCapture writes the focused pane's text to a file (capture.go).
const keyCapture = "W"

const droppedNotice = "Dropped the pending action: a key was pressed before its confirmation appeared."

// setTheme repaints the desk in another palette. Nothing is stored: every
// frame is drawn from the styles, so the next one is in the new colours.
func (m *Model) setTheme(t Theme) {
	m.st = newStyles(t)
	note := ""
	if !m.st.color {
		note = " This terminal shows no colour (NO_COLOR?), so themes look alike."
	}
	m.setStatus(toneAccent, "Theme: "+t.Name+" — keep it with --theme "+t.Name+" or DOCKER_DESK_THEME="+t.Name+"."+note)
}

// requestQuit quits, or asks first when jobs are still running.
func (m *Model) requestQuit() tea.Cmd {
	if m.jobs.RunningCount() > 0 && (m.dlg == nil || m.dlg.kind != dlgQuit) {
		m.dlg = &dialog{kind: dlgQuit}
		return nil
	}
	if m.dlg != nil && m.dlg.kind == dlgQuit {
		return nil // Ctrl+C again is not consent; `y` is
	}
	m.quitting = true
	return tea.Quit
}

func (m *Model) setKind(k Kind) {
	m.kind = Kind(clamp(int(k), 0, int(kindCount)-1))
	m.ensureRows(m.kind)
}

func (m *Model) onKindsKey(key string) tea.Cmd {
	switch key {
	case "down", "j":
		m.setKind(m.kind + 1)
	case "up", "k":
		m.setKind(m.kind - 1)
	case "g", "home":
		m.setKind(0)
	case "G", "end":
		m.setKind(kindCount - 1)
	case "enter", "right", "l":
		m.focus = PaneList
	}
	return nil
}

func (m *Model) onListKey(key string) tea.Cmd {
	page := max(m.listHeight-1, 1)
	// A key here means the operator has taken over: a jump from the Events
	// pane still waiting for its row must not move the highlight later.
	m.evJump = nil
	switch key {
	case "down", "j":
		m.moveSelection(1)
	case "up", "k":
		m.moveSelection(-1)
	case "pgdown", "ctrl+f":
		m.moveSelection(page)
	case "pgup", "ctrl+b":
		m.moveSelection(-page)
	case "g", "home":
		m.selectIndex(0)
	case "G", "end":
		m.selectIndex(len(m.rows[m.kind]) - 1)
	case "left", "h":
		m.focus = PaneKinds
	case "right", "l":
		m.focus = PaneDetails
	case "/":
		m.filtering = true
		m.filterPrev = m.filter[m.kind]
		m.filterIn.SetValue(m.filter[m.kind])
		m.filterIn.CursorEnd()
		m.filterIn.Focus()
	case " ":
		m.toggleMark()
	case "a":
		m.markAll()
	case "esc":
		// One step back at a time: the selection, then the filter, then
		// the pane.
		switch {
		case m.clearMarks(m.kind):
			m.setStatus(toneDim, "Selection cleared.")
		case m.filter[m.kind] != "":
			m.filter[m.kind] = ""
			m.invalidateRows(m.kind)
		default:
			m.focus = PaneKinds
		}
	case "enter":
		m.openMenu()
	default:
		if a, ok := m.actionFor(key); ok {
			return m.invoke(a)
		}
	}
	return nil
}

func (m *Model) openMenu() {
	r, ok := m.currentRow()
	set := m.markedRows(m.kind)
	var items []action
	for _, a := range kindActions[m.kind] {
		if a.noMenu {
			continue
		}
		if len(set) > 0 {
			// With a selection, offer what applies to it.
			if !a.setCapable && !a.ignoresSet {
				continue
			}
		} else if a.needsRow && !ok {
			continue
		}
		items = append(items, a)
	}
	if len(set) == 0 && ok {
		items = append(items, kindViews[m.kind]...)
	}
	if len(items) == 0 {
		return
	}
	m.dlg = &dialog{kind: dlgMenu, menu: items, menuRow: r, menuHasRow: ok, menuSet: set, openedAt: time.Now()}
}

// onFilterKey edits the list filter. Rows are filtered as the text changes;
// Enter keeps the filter, Esc restores the one that was there before.
func (m *Model) onFilterKey(k tea.KeyMsg) tea.Cmd {
	switch k.String() {
	case "enter":
		m.filtering = false
		m.filterIn.Blur()
		return nil
	case "esc":
		m.filtering = false
		m.filterIn.Blur()
		m.filter[m.kind] = m.filterPrev
		m.invalidateRows(m.kind)
		return nil
	}
	var cmd tea.Cmd
	m.filterIn, cmd = m.filterIn.Update(k)
	m.filter[m.kind] = strings.TrimSpace(m.filterIn.Value())
	m.invalidateRows(m.kind)
	return cmd
}

func (m *Model) onDetailsKey(key string) tea.Cmd {
	if key == "/" {
		m.openSearch()
		return nil
	}
	if m.onSearchOpenKey(key) {
		return nil
	}
	if key == keyCapture {
		// The pane's text to a file (capture.go). Before the tabs' own
		// keys: no tab gives W another meaning, and Stats, Findings and
		// Upstream, which are not text, do nothing with it. Layers hands
		// over its whole build, not the rows in view.
		m.captureDetails()
		return nil
	}
	if m.tabName() == tabFindings && m.onFindingsKey(key) {
		return nil
	}
	if m.tabName() == tabChanges {
		if handled, cmd := m.onChangesKey(key); handled {
			return cmd
		}
	}
	if m.tabName() == tabDeclared && m.onDeclaredKey(key) {
		return nil
	}
	if m.tabName() == tabUpstream && m.onUpstreamKey(key) {
		return nil
	}
	if m.tabName() == tabLayers && m.onLayersKey(key) {
		return nil
	}
	page := max(m.detailHeight-2, 1)
	scroll := m.scrollTab
	switch key {
	case "down", "j":
		scroll(1)
	case "up", "k":
		scroll(-1)
	case "pgdown", "ctrl+f", " ":
		scroll(page)
	case "pgup", "ctrl+b":
		scroll(-page)
	case "g", "home":
		scroll(-1 << 30)
	case "G", "end":
		scroll(1 << 30)
		if m.tabName() == tabLogs {
			m.logFollow = true
		}
	case "f":
		if m.tabName() == tabLogs {
			if m.logFollow {
				m.scrollLogs(-1)
			} else {
				m.logFollow = true
			}
		}
	case "w":
		switch m.tabName() {
		case tabLogs:
			m.logWrap = !m.logWrap
		case tabInspect:
			m.inspect.toggleWrap()
		case tabInfo:
			m.info1.toggleWrap()
		}
	case "right", "l":
		m.cycleTab(1)
	case "left", "h":
		m.cycleTab(-1)
	case "esc":
		m.focus = PaneList
	default:
		// The Details pane describes the highlighted object, so that
		// object's actions work from here too — except those whose key
		// is the List pane's alone.
		if a, ok := m.actionFor(key); ok && !a.listOnly {
			return m.invoke(a)
		}
	}
	return nil
}

// scrollTab scrolls the current Details tab's text by delta rows: the keys'
// mover and the wheel's.
func (m *Model) scrollTab(delta int) {
	switch m.tabName() {
	case tabLogs:
		m.scrollLogs(delta)
	case tabInspect:
		m.inspect.scroll(delta)
	case tabProcesses:
		m.proc.view.scroll(delta)
	case tabChanges:
		m.chg.view.scroll(delta)
	case tabDeclared:
		m.dc.view.scroll(delta)
	case tabInfo:
		m.info1.scroll(delta)
	}
}

// scrollDetails is the wheel over the Details pane: the findings move on
// Findings, the text scrolls elsewhere.
func (m *Model) scrollDetails(delta int) {
	if _, ok := m.currentRow(); !ok {
		return
	}
	switch m.tabName() {
	case tabFindings:
		m.moveFindingsCursor(delta)
		return
	case tabLayers:
		m.moveLayersCursor(delta)
		return
	}
	m.scrollTab(delta)
}

// onEventsKey: live, the pane follows; any key that reads back holds it
// first. Held, the movement keys move a cursor over the snapshot, and going
// past its newest entry resumes.
func (m *Model) onEventsKey(key string) tea.Cmd {
	page := max(m.eventHeight-1, 1)
	switch key {
	case "up", "k":
		m.readBack(-1)
	case "pgup", "ctrl+b":
		m.readBack(-page)
	case "g", "home":
		m.readBack(-1 << 30)
	case "down", "j":
		if m.evHeld {
			if m.evCur >= len(m.evSnap)-1 {
				m.resumeEvents()
			} else {
				m.moveEventCursor(1)
			}
		}
	case "pgdown", "ctrl+f":
		if m.evHeld {
			m.moveEventCursor(page)
		}
	case "G", "end":
		m.resumeEvents()
	case " ", "f":
		if m.evHeld {
			m.resumeEvents()
		} else {
			m.holdEvents()
		}
	case "enter":
		m.jumpToEvent()
	case keyCapture:
		m.captureEventsPane()
	case "esc":
		m.focus = PaneList
	}
	return nil
}

func (m *Model) onJobsKey(key string) tea.Cmd {
	switch key {
	case "down", "j":
		m.moveJob(1)
	case "up", "k":
		m.moveJob(-1)
	case "g", "home":
		m.moveJob(-1 << 20)
	case "G", "end":
		m.moveJob(1 << 20)
	case "enter":
		list := m.jobs.List()
		if i, ok := m.selectedJob(list); ok {
			m.dlg = &dialog{kind: dlgJob, jobID: list[i].ID, follow: true}
			m.dlg.text.wrap = true
		}
	case keyCapture:
		m.captureJobPane()
	case "c":
		m.cancelSelectedJob()
	case "x":
		if n := m.jobs.ClearFinished(); n > 0 {
			m.setStatus(toneDim, "Cleared finished jobs.")
		}
	case "esc":
		m.focus = PaneList
	}
	return nil
}

func (m *Model) cancelSelectedJob() {
	list := m.jobs.List()
	i, ok := m.selectedJob(list)
	if !ok {
		return
	}
	j := list[i]
	if j.State != jobs.Running {
		m.setStatus(toneDim, "That job has already finished.")
		return
	}
	// Cancelling only ever stops further requests; it changes nothing on
	// the daemon, so it needs no confirmation.
	m.jobs.Cancel(j.ID)
	m.setStatus(toneWarn, "Cancelling: "+j.Title+" "+j.Target)
}

// ---- dialogs ---------------------------------------------------------------------------

func (m *Model) onDialogKey(k tea.KeyMsg) tea.Cmd {
	d := m.dlg
	key := k.String()
	switch d.kind {
	case dlgPlan:
		return m.onPlanKey(k)

	case dlgExport:
		return m.onExportKey(k)

	case dlgDaemons:
		return m.onDaemonsKey(key)

	case dlgForm:
		return m.onFormKey(k)

	case dlgPicker:
		switch key {
		case "esc", "q":
			m.dlg = nil
		case "down", "j":
			d.pickSel = clamp(d.pickSel+1, 0, len(d.items)-1)
		case "up", "k":
			d.pickSel = clamp(d.pickSel-1, 0, len(d.items)-1)
		case "enter":
			if d.pickSel < len(d.items) && m.armed() && !d.items[d.pickSel].disabled {
				id, pick := d.items[d.pickSel].id, d.onPick
				m.dlg = nil
				return pick(m, id)
			}
		}
		return nil

	case dlgMenu:
		switch key {
		case "esc", "q":
			m.dlg = nil
		case "down", "j":
			d.menuSel = clamp(d.menuSel+1, 0, len(d.menu)-1)
		case "up", "k":
			d.menuSel = clamp(d.menuSel-1, 0, len(d.menu)-1)
		case "enter":
			a, r, had := d.menu[d.menuSel], d.menuRow, d.menuHasRow
			m.dlg = nil
			return m.invokeOn(a, r, had, d.menuSet)
		default:
			for _, a := range d.menu {
				if a.key == key {
					r, had := d.menuRow, d.menuHasRow
					m.dlg = nil
					return m.invokeOn(a, r, had, d.menuSet)
				}
			}
		}
		return nil

	case dlgHelp, dlgJob:
		page := max(m.height-10, 1)
		switch key {
		case "esc", "q", "?", "enter":
			m.dlg = nil
		case "down", "j":
			d.text.scroll(1)
		case "up", "k":
			d.text.scroll(-1)
			d.follow = false
		case "pgdown", " ", "ctrl+f":
			d.text.scroll(page)
		case "pgup", "ctrl+b":
			d.text.scroll(-page)
			d.follow = false
		case "g", "home":
			d.text.off = 0
			d.follow = false
		case "G", "end":
			d.text.off = 1 << 30
			d.follow = true
		case "c":
			if d.kind == dlgJob {
				if j, ok := m.jobs.Get(d.jobID); ok && j.State == jobs.Running {
					m.jobs.Cancel(d.jobID)
				}
			}
		}
		return nil

	case dlgQuit:
		switch key {
		case "y":
			m.quitting = true
			return tea.Quit
		case "n", "esc", "q":
			m.dlg = nil
		}
		return nil
	}
	return nil
}

// closeDialog dismisses the open dialog and abandons any plan still being
// prepared for it, so that its answer cannot open or submit anything later.
func (m *Model) closeDialog() {
	if m.dlg != nil && m.dlg.cp != nil && m.dlg.cp.cancel != nil {
		m.dlg.cp.cancel() // copy-in's walk of the source
	}
	if m.dlg != nil && (m.dlg.recomputing || m.dlg.formBusy) {
		m.planSeq++
		m.preparing = false
	}
	m.dlg = nil
}

// onPlanKey handles a confirmation. This function and submitForm are the
// only places from which a mutation can start.
func (m *Model) onPlanKey(k tea.KeyMsg) tea.Cmd {
	d := m.dlg
	// A copy is judged as the session is now: a target that has left
	// since the dialog opened leaves nothing to confirm.
	p := m.livePlan(d.plan)
	key := k.String()

	// Keys that never confirm anything.
	switch key {
	case "esc":
		m.closeDialog()
		return nil
	case "up":
		d.listOff--
		return nil
	case "down":
		d.listOff++
		return nil
	case "pgup":
		d.listOff -= 8
		return nil
	case "pgdown":
		d.listOff += 8
		return nil
	case "tab":
		if d.scope != nil && !m.preparing {
			// Recompute the preview for the other scope from a fresh
			// snapshot. Until it arrives this dialog confirms nothing.
			d.recomputing = true
			return m.preparePrune(d.scope, !d.scopeAll)
		}
		if d.rebuild != nil && !m.preparing {
			// The build cache's other scope: a fresh account, read now.
			// The new preview replaces this dialog, typed word and all.
			d.recomputing = true
			return d.rebuild(m, !d.scopeAll)
		}
		return nil
	}
	if d.recomputing {
		return nil
	}

	if !p.Runnable() {
		// Refused or nothing to do: any of the usual "go away" keys closes.
		switch key {
		case "enter", "n", "q":
			m.dlg = nil
		}
		return nil
	}
	if !m.armed() {
		// Too soon to have been read. Declining is always allowed; anything
		// that would proceed — including text for the typed word — is not.
		if key == "n" && p.Tier != plan.TierTyped {
			m.dlg = nil
		}
		return nil
	}

	switch p.Tier {
	case plan.TierTyped:
		if key == "enter" {
			if d.input.Value() == typedWord(p) {
				m.confirmed(d)
				return nil
			}
			d.mismatch = true
			return nil
		}
		d.mismatch = false
		var cmd tea.Cmd
		d.input, cmd = d.input.Update(k)
		return cmd
	default:
		switch key {
		case "y":
			m.confirmed(d)
		case "n", "q":
			m.dlg = nil
		}
		// Enter, space and everything else do nothing: consent is `y`.
		return nil
	}
}

// confirmed closes a confirmation that received its consent and starts the
// job. A selection that was confirmed is used up: it is cleared as the job
// starts, so that the next action key means the highlighted row again.
func (m *Model) confirmed(d *dialog) {
	m.dlg = nil
	id := m.runPlan(d.plan)
	if d.plan.BuildCache != nil {
		m.buildCachePruneStarted(id)
	}
	m.watchCopyIn(id, d.plan)
	if d.fromSet {
		m.clearMarks(d.setKind)
	}
}
