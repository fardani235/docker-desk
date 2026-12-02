package ui

import (
	"context"
	"errors"
	"fmt"
	"github.com/fardani235/docker-desk/internal/escape"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/jobs"
	"github.com/fardani235/docker-desk/internal/plan"
	"github.com/fardani235/docker-desk/internal/shell"
)

type dialogKind int

const (
	dlgPlan   dialogKind = iota // confirmation of a mutation
	dlgForm                     // pull / create / shell command
	dlgPicker                   // choose a container to connect or disconnect
	dlgMenu                     // actions available on the highlighted object
	dlgHelp
	dlgJob // a job's full output
	dlgQuit
	dlgExport  // format, path and consent for writing a file
	dlgDaemons // the session's daemons and this machine's contexts (M)
)

type formKind int

const (
	formPull formKind = iota
	formVolume
	formNetwork
	formShell
	formCreate
	formCopyOut   // the Files view's o (copy.go)
	formCopyIn    // the Files view's i
	formSaveImage // Images' w (saveimage.go)
	formTag       // Images' t (tag.go)
	formEdit      // Containers' E (editlimits.go)
	// formCopyRemote is the Files view's C: the destination path of a copy
	// to a container on another daemon (filecopy.go).
	formCopyRemote
)

type pickItem struct {
	id     string
	label  string
	detail string
	tone   tone
	// disabled marks an item that is listed and cannot be chosen: it is
	// drawn dim, Enter and a second click on it do nothing, and reason
	// says why, beneath the list, while it is highlighted.
	disabled bool
	reason   string
	// more is the highlighted item in full, beneath the list: what a row
	// of the list has no room for (an endpoint is never cut off there).
	more []string
}

// dialog is whatever overlay is open. Only one can be open at a time, and
// while it is open it receives every key.
type dialog struct {
	kind dialogKind
	// openedAt is when the dialog appeared; see Model.armed.
	openedAt time.Time

	// dlgPlan
	plan  plan.Plan
	scope func(plan.Snapshot, bool) plan.Plan // set for prunes with two scopes
	// rebuild, set for the build-cache prune, prepares the other scope's
	// preview from a fresh account (not a list snapshot).
	rebuild  func(m *Model, all bool) tea.Cmd
	scopeAll bool
	listOff  int
	mismatch bool
	// recomputing is set while a prune preview is being rebuilt for the other
	// scope. Until the new preview arrives nothing can be confirmed: what is
	// on screen is about to be replaced.
	recomputing bool
	// fromSet marks the confirmation of a selection (of setKind); starting
	// its job clears that selection.
	fromSet bool
	setKind Kind

	// text input (typed confirmations and forms)
	hasInput bool
	input    textinput.Model

	// dlgForm
	form     formKind
	fields   []formField // see form.go
	focus    int         // the focused field
	formOff  int         // first line of the create form's scrolled window
	formErr  string
	formBusy bool
	target   row        // shell: the container
	cp       *copyForm  // the copy forms: the container and its path
	si       *saveImage // the save form: the image it is bound to
	tg       *tagForm   // the tag form: the image it is bound to
	ed       *editForm  // the edit form: the container and the values shown
	// cr is the cross-daemon copy's destination form: both ends so far.
	cr *copyRemoteForm

	// dlgPicker
	pickTitle string
	pickNote  string
	items     []pickItem
	pickSel   int
	// pickVerb is what Enter is said to do; "" means the usual
	// "continue to confirmation".
	pickVerb string
	onPick   func(m *Model, id string) tea.Cmd
	// pickElsewhere marks a chooser whose items are another daemon's (the
	// containers a copy can go into): the focused daemon's line is not
	// drawn above them, and the note names the daemon they are on.
	pickElsewhere bool

	// dlgMenu
	menu       []action
	menuSel    int
	menuRow    row
	menuHasRow bool
	menuSet    []row

	// dlgExport
	exp *exportDialog

	// dlgDaemons
	dm *daemonPicker

	// dlgHelp, dlgJob
	title  string
	text   textView
	jobID  int
	follow bool
}

// planMsg carries a freshly built plan (or the reason there is none).
type planMsg struct {
	// seq identifies the request this answers. An answer to anything but
	// the latest request is dropped: a dialog must never appear — or a form
	// be submitted — because of something the operator has since moved on
	// from.
	seq      uint64
	plan     plan.Plan
	err      error
	fromForm bool
	// confirm, with fromForm, opens the plan dialog instead of running
	// the plan: the form named the copy, the dialog asks for y (W6).
	confirm  bool
	scope    func(plan.Snapshot, bool) plan.Plan
	rebuild  func(m *Model, all bool) tea.Cmd
	scopeAll bool
	fromSet  bool
	setKind  Kind
}

type pickMsg struct {
	seq    uint64
	title  string
	note   string
	items  []pickItem
	err    error
	onPick func(m *Model, id string) tea.Cmd
	// verb is what Enter is said to do; "" means the usual.
	verb string
	// elsewhere: the items are another daemon's (dialog.pickElsewhere).
	elsewhere bool
}

type shellDoneMsg struct {
	session *shell.Session
	name    string
	err     error
}

func newInput(placeholder string, limit int) textinput.Model {
	in := textinput.New()
	in.Prompt = "> "
	in.Placeholder = placeholder
	in.CharLimit = limit
	in.Focus()
	return in
}

// prepare reads a fresh snapshot of the engine and builds a plan from it.
// Nothing is sent that could change the daemon.
func (m *Model) prepare(build func(plan.Snapshot) (plan.Plan, error), tmpl planMsg) tea.Cmd {
	m.preparing = true
	m.planSeq++
	tmpl.seq = m.planSeq
	eng := m.eng
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		snap, err := plan.Take(ctx, eng)
		if err != nil {
			// The daemon's own words, as text; the error is kept beneath.
			tmpl.err = stateErr{err: err}
			return tmpl
		}
		tmpl.plan, tmpl.err = build(snap)
		return tmpl
	}
}

// stateErr is why a plan could not be built: the daemon's current state
// could not be read. Its text names the daemon's reason escaped — it is
// drawn on the status line and in a form — and the error itself is still
// there for whoever asks what it was.
type stateErr struct {
	err error
	// what was being read, when it was not the lists: "" means them.
	what string
}

func (e stateErr) Error() string {
	what := e.what
	if what == "" {
		what = "current state"
	}
	return "could not read the daemon's " + what + ": " + escErr(e.err)
}
func (e stateErr) Unwrap() error { return e.err }

func (m *Model) onPlan(msg planMsg) tea.Cmd {
	if msg.seq != m.planSeq {
		return nil // an answer to a request that has been superseded or abandoned
	}
	m.preparing = false
	if msg.fromForm {
		if m.dlg == nil || m.dlg.kind != dlgForm || !m.dlg.formBusy {
			return nil // the form was closed while the check ran: do nothing
		}
		m.dlg.formBusy = false
		if msg.err != nil {
			m.dlg.placeFieldError(msg.err)
			return nil
		}
		if msg.confirm {
			m.dlg = &dialog{kind: dlgPlan, plan: msg.plan, openedAt: time.Now()}
			m.dlg.armTyped()
			return nil
		}
		m.dlg = nil
		m.runPlan(msg.plan)
		return nil
	}
	// A confirmation may only appear where the operator expects one: on a
	// clear desk, or in place of the prune preview they asked to recompute.
	replacing := m.dlg != nil && m.dlg.kind == dlgPlan && m.dlg.recomputing
	if m.dlg != nil && !replacing {
		return nil
	}
	if msg.err != nil {
		if replacing {
			m.dlg.recomputing = false
		}
		var na *plan.NotApplicable
		if errors.As(msg.err, &na) {
			m.setStatus(toneWarn, na.Reason)
		} else {
			m.setStatus(toneBad, msg.err.Error())
		}
		return nil
	}
	d := &dialog{kind: dlgPlan, plan: msg.plan, scope: msg.scope, rebuild: msg.rebuild, scopeAll: msg.scopeAll, openedAt: time.Now(),
		fromSet: msg.fromSet, setKind: msg.setKind}
	d.armTyped()
	m.dlg = d
	return nil
}

// armTyped gives a confirmation whose plan is typed the input its word is
// typed into. Every way a plan dialog opens goes through here: a typed plan
// without its input could only be dismissed.
func (d *dialog) armTyped() {
	if d.plan.Tier == plan.TierTyped && d.plan.Runnable() {
		d.hasInput = true
		// No placeholder: nothing may look pre-typed. Room for the word as
		// it is shown: a pinned pull's is a tag, up to 128 characters, and a
		// path's name can be longer still.
		d.input = newInput("", max(24, len(typedWord(d.plan))+8))
	}
}

// armed reports whether the open dialog has been on screen long enough to
// accept the input that proceeds. A dialog that has only just appeared
// cannot have been read: a `y` or Enter arriving in its first moments was
// typed for something else, or ahead of it, and is ignored.
func (m *Model) armed() bool {
	if m.dlg == nil {
		return false
	}
	if m.opts.ArmDelay < 0 {
		return true
	}
	return time.Since(m.dlg.openedAt) >= m.opts.ArmDelay
}

func (m *Model) onPick(msg pickMsg) {
	if msg.seq != m.planSeq {
		return
	}
	m.preparing = false
	if m.dlg != nil {
		return // something else was opened meanwhile; do not replace it
	}
	if msg.err != nil {
		var na *plan.NotApplicable
		if errors.As(msg.err, &na) {
			m.setStatus(toneWarn, na.Reason)
		} else {
			m.setStatus(toneBad, msg.err.Error())
		}
		return
	}
	m.dlg = &dialog{kind: dlgPicker, pickTitle: msg.title, pickNote: msg.note, pickVerb: msg.verb, pickElsewhere: msg.elsewhere, items: msg.items, onPick: msg.onPick, openedAt: time.Now()}
}

// runPlan starts the job that executes exactly this plan. It is reached only
// from a completed confirmation or form.
func (m *Model) runPlan(p plan.Plan) int {
	if !p.Runnable() {
		return 0
	}
	if p.ImageCopy != nil {
		// A plan with two daemons: its own job, on both.
		return m.runCopyImage(p)
	}
	if p.FileCopy != nil {
		// The other one: a container path, streamed between two daemons.
		return m.runCopyFile(p)
	}
	if p.RemoteDelete != nil {
		// The one plan with no daemon: a request to a registry.
		return m.runRemoteDelete(p)
	}
	eng := m.eng
	id := m.startJob(p.JobTitle, p.JobTarget, func(ctx context.Context, run *jobs.Run) error {
		return plan.Execute(ctx, eng, p, run)
	})
	m.jobSel = id
	// The plan's strings are text already (plan's package documentation).
	m.setStatus(toneAccent, "started: "+p.JobTitle+" "+p.JobTarget)
	return id
}

func (m *Model) onShellDone(msg shellDoneMsg) tea.Cmd {
	m.pending |= 0xf // everything may have changed while the terminal was away
	res := msg.session.Result
	// The tail is what the process wrote: the container's bytes, as text.
	lastLine := func() string {
		lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(res.Tail, "\r", "")), "\n")
		return esc(strings.TrimSpace(lines[len(lines)-1]))
	}
	switch {
	case msg.err != nil:
		m.setStatus(toneBad, "Shell in "+msg.name+" could not start: "+escErr(msg.err))
	case (res.ExitCode == 126 || res.ExitCode == 127) && res.Duration < 2*time.Second:
		// The daemon reports a process that cannot start inside the stream
		// and through these exit codes, not as an error.
		m.setStatus(toneBad, fmt.Sprintf("Shell in %s could not start (exit %d): %s", msg.name, res.ExitCode, lastLine()))
	case res.Detached:
		m.setStatus(toneWarn, "Detached from the shell in "+msg.name+"; the process is still running in the container.")
	case res.ExitCode == 0:
		m.setStatus(toneGood, fmt.Sprintf("Back from the shell in %s (%s).", msg.name, humanDuration(res.Duration)))
	case res.ExitCode < 0:
		m.setStatus(toneWarn, "The shell in "+msg.name+" ended; its exit code could not be read.")
	default:
		m.setStatus(toneWarn, fmt.Sprintf("The shell in %s ended with exit code %d.", msg.name, res.ExitCode))
	}
	return nil
}

func plainError(err error) string {
	var e *engine.Error
	if errors.As(err, &e) {
		return e.Msg
	}
	return err.Error()
}

// splitShellCommand is the shell form's reading of its text: the quote-aware
// splitter shared with the create form, and a command is required.
func splitShellCommand(s string) ([]string, error) {
	args, err := plan.SplitCommand(s)
	if err != nil {
		return nil, err
	}
	if len(args) == 0 {
		return nil, errors.New("enter the command to run, e.g. sh")
	}
	return args, nil
}

// ---- rendering ---------------------------------------------------------------------------

const dialogMaxWidth = 86

// renderDialog returns the dialog as a box and its size.
func (m *Model) renderDialog() (lines []string, w, h int) {
	d := m.dlg
	m.dlgHits = nil // the body functions record this drawing's rows
	w = clamp(m.width-4, 40, dialogMaxWidth)
	inner := w - 4
	maxBody := m.height - 6
	if maxBody < 6 {
		maxBody = 6
	}
	var body []string
	title := ""
	switch d.kind {
	case dlgPlan:
		title, body = m.planBody(d, inner, maxBody)
	case dlgForm:
		title, body = m.formBody(d, inner, maxBody)
	case dlgPicker:
		title, body = m.pickerBody(d, inner, maxBody)
	case dlgMenu:
		title, body = m.menuBody(d, inner)
	case dlgHelp:
		title = "Keys"
		d.text.set(m.helpLines(inner))
		body = d.text.render(inner, maxBody-2)
		pos := d.text.position(maxBody - 2)
		body = append(append([]string{}, body...), "", m.hints("↑↓ PgUp PgDn", "scroll", "Esc", "close")+"  "+m.st.tone(toneDim, pos))
	case dlgJob:
		title, body = m.jobBody(d, inner, maxBody)
	case dlgQuit:
		title, body = m.quitBody(inner)
	case dlgExport:
		title, body = m.exportBody(d, inner)
	case dlgDaemons:
		title, body = m.daemonsBody(d, inner, maxBody)
	}
	padded := make([]string, 0, len(body)+2)
	padded = append(padded, "")
	for _, l := range body {
		padded = append(padded, " "+fit(l, inner))
	}
	h = len(padded) + 2
	return m.st.box(title, "", padded, w, h, true), w, h
}

func (m *Model) hints(pairs ...string) string {
	var sb strings.Builder
	for i := 0; i+1 < len(pairs); i += 2 {
		if i > 0 {
			sb.WriteString("  ")
		}
		sb.WriteString(m.st.hintKey.Render(pairs[i]))
		sb.WriteString(" ")
		sb.WriteString(m.st.hintText.Render(pairs[i+1]))
	}
	return sb.String()
}

func bullets(st styles, glyph string, t tone, items []string, w int) []string {
	var out []string
	for _, it := range items {
		parts := wrapWords(it, w-2)
		for i, p := range parts {
			prefix := "  "
			if i == 0 {
				prefix = glyph + " "
			}
			out = append(out, st.tone(t, prefix+p))
		}
	}
	return out
}

// planBody lays out a confirmation so that it always fits the terminal.
//
// Three parts are never scrolled or cut: what is acted on and where (ident),
// and how to proceed — the refusal, or the prompt, the input and the keys
// (tail). What lies between them — the effects, the warnings, and for a set
// the exact objects — takes the room that is left. Normally that is enough
// for everything but a long list, which then scrolls by itself. On a small
// terminal with a long confirmation it is not; then the whole middle scrolls
// as one, rather than pushing the prompt and the input off the screen.
func (m *Model) planBody(d *dialog, w, maxBody int) (string, []string) {
	p := m.livePlan(d.plan)
	st := m.st
	var ident, info, tail []string

	// What, exactly, and where. Everything read from the plan below — its
	// target, effects, warnings, blockers, steps and skipped entries — is
	// text the plan composed and escaped once (D3): it is drawn as it is,
	// and escaping it here would double every backslash.
	if p.Target.Name != "" {
		line := st.tone(toneDim, fit(p.Target.Kind, 10)) + " " + st.dialogTitle.Render(p.Target.Name)
		if p.Target.ID != "" {
			line += st.tone(toneDim, "  ("+p.Target.ID+")")
		}
		ident = append(ident, line)
	}
	if p.ImageCopy != nil {
		// A copy names two daemons, each in full: never just "the daemon".
		ident = append(ident, m.copyIdent(p, w)...)
	} else if p.FileCopy != nil {
		// So does a file copy, with each end's container and path.
		// The prompt, the input and the keys take six lines beneath it,
		// and what lies between them at least four.
		ident = append(ident, m.fileCopyIdent(p, w, maxBody-10)...)
	} else if rd := p.RemoteDelete; rd != nil {
		// A remote delete names no daemon — it sends nothing to one — but
		// the manifest, in full: that digest is what is deleted.
		for i, part := range wrapLine(rd.Digest, max(w-11, 8)) {
			label := strings.Repeat(" ", 11)
			if i == 0 {
				label = st.tone(toneDim, fit("manifest", 10)) + " "
			}
			ident = append(ident, label+part)
		}
	} else {
		ident = append(ident, m.daemonLines(w, true)...)
	}
	if p.Registry != "" {
		// A push: where it goes and with which credential — its source,
		// never a value.
		ident = append(ident,
			st.tone(toneDim, fit("registry", 10))+" "+escape.Name(p.Registry),
			st.tone(toneDim, fit("login", 10))+" "+plan.CredLabel(p.CredSource))
	}
	if p.Scope != "" {
		line := st.tone(toneDim, fit("scope", 10)) + " " + p.Scope
		ident = append(ident, line)
		if d.scope != nil || d.rebuild != nil {
			other := "all unused"
			if d.scopeAll {
				other = "the default scope"
			}
			ident = append(ident, strings.Repeat(" ", 11)+m.hints("Tab", "switch to "+other))
		}
	}

	// What it does.
	info = append(info, "")
	if p.Nothing != "" {
		info = append(info, p.Nothing)
	}
	info = append(info, bullets(st, "•", toneNormal, p.Effects, w)...)
	// What it frees, from the Space account, with that figure's age.
	for _, f := range m.freesLines(p) {
		for i, part := range wrapWords(f.text, w-11) {
			label := strings.Repeat(" ", 11)
			if i == 0 {
				label = st.dialogTitle.Render(fit("frees", 10)) + " "
			}
			info = append(info, label+st.tone(f.tone, part))
		}
	}
	if len(p.Warnings) > 0 {
		info = append(info, "")
		info = append(info, bullets(st, "▲", toneWarn, p.Warnings, w)...)
	}

	// How to proceed.
	switch {
	case d.recomputing:
		tail = append(tail, "", st.tone(toneDim, spinnerFrames[m.spinner]+" recomputing the list for the other scope…"), "", m.hints("Esc", "cancel"))
	case len(p.Blockers) > 0:
		tail = append(tail, "", st.danger.Render("✗ REFUSED — nothing will be sent to the daemon"))
		tail = append(tail, bullets(st, " ", toneBad, p.Blockers, w)...)
		tail = append(tail, "", m.hints("Esc", "close"))
	case p.Nothing != "":
		tail = append(tail, "", m.hints("Esc", "close"))
	case p.Tier == plan.TierTyped:
		// The word is compared as it is shown (typedWord): what has to be
		// typed is what can be read.
		word := typedWord(p)
		prompt := "Type " + st.dialogTitle.Render(word) + " and press Enter to proceed:"
		if d.fromSet {
			// The word carries the count: what has to be read is how many.
			prompt = "Type " + st.dialogTitle.Render(word) + " to confirm, then press Enter:"
		}
		tail = append(tail, "", prompt, escInput(d.input.View()))
		switch {
		case d.mismatch && p.RemoteDelete != nil:
			tail = append(tail, st.tone(toneBad, fmt.Sprintf("That does not match the full reference %q: the repository and the tag. Nothing was sent.", word)))
		case d.mismatch:
			tail = append(tail, st.tone(toneBad, fmt.Sprintf("That is not %q. Nothing was sent.", word)))
		}
		tail = append(tail, "", m.hints("Enter", "proceed", "Esc", "cancel"))
	default:
		tail = append(tail, "", m.hints("y", "proceed", "n / Esc", "cancel")+st.tone(toneDim, "   (Enter does nothing here)"))
	}

	// The exact objects, when the plan is a set — and, for a selection, the
	// selected objects it leaves out, each with its reason.
	steps := len(p.Steps)
	var skipLines []string
	if len(p.Skipped) > 0 {
		skipLines = append(skipLines, st.tone(toneWarn, fmt.Sprintf("Not included (%d) — nothing is sent for these:", len(p.Skipped))))
		for _, sk := range p.Skipped {
			for i, part := range wrapWords(sk.Name+" — "+sk.Reason, w-4) {
				prefix := "  ✗ "
				if i > 0 {
					prefix = "    "
				}
				skipLines = append(skipLines, st.tone(toneDim, prefix+part))
			}
		}
	}
	listed := p.Listed && steps+len(skipLines) > 0
	// A build-cache prune lists its candidates, not its steps: its one
	// request acts on a set the daemon chooses.
	var cache []engine.BuildCacheUsage
	if p.BuildCache != nil && p.Runnable() {
		cache = p.BuildCache.Candidates
		steps = len(cache)
		listed = steps > 0
	}
	total := steps
	if len(skipLines) > 0 {
		total += len(skipLines)
		if steps > 0 {
			total++ // a blank line between the two
		}
	}
	headline := ""
	if cache != nil {
		headline = st.dialogTitle.Render(fmt.Sprintf("These %d were unused at the last account; the daemon decides the final set:", steps))
	} else if listed && steps > 0 {
		outcome := "acted on"
		switch p.Steps[0].Op {
		case plan.OpRemoveContainer, plan.OpRemoveImage, plan.OpRemoveVolume, plan.OpRemoveNetwork:
			outcome = "deleted"
		case plan.OpStop:
			outcome = "stopped"
		case plan.OpStart:
			outcome = "started"
		case plan.OpRestart:
			outcome = "restarted"
		case plan.OpPause:
			outcome = "paused"
		case plan.OpUnpause:
			outcome = "unpaused"
		case plan.OpKill:
			outcome = "killed"
		}
		// No sum of sizes here: images share layers, and a sum would
		// count shared bytes once per image. What is freed is on the
		// "frees" line, from the Space account.
		headline = fmt.Sprintf("Exactly these %d will be %s:", steps, outcome)
		headline = st.dialogTitle.Render(headline)
	}
	row := func(i int) string {
		if i >= steps {
			i -= steps
			if steps > 0 {
				if i == 0 {
					return ""
				}
				i--
			}
			return skipLines[i]
		}
		if cache != nil {
			r := cache[i]
			flag := ""
			if r.Shared {
				flag = "  shared"
			}
			meta := escape.Name(r.Type) + "  " + humanBytes(r.Size) + flag
			line := "  " + escape.Name(r.Description)
			return fit(line, w-len([]rune(meta))-2) + "  " + st.tone(toneDim, meta)
		}
		s := p.Steps[i]
		line := fmt.Sprintf("  %-7s %s", s.Op.String(), s.Name)
		meta := s.Detail
		if s.Size > 0 {
			meta = strings.TrimSpace(meta + "  " + humanBytes(s.Size))
		}
		if meta != "" {
			line = fit(line, w-len([]rune(meta))-2) + "  " + st.tone(toneDim, meta)
		}
		return line
	}

	fixed := len(ident) + len(info) + len(tail)
	listRoom := maxBody - fixed - 3 // a blank line, the headline, the position
	var middle []string
	switch {
	case !listed && fixed <= maxBody:
		middle = info

	case listed && listRoom >= min(total, 3):
		// The usual case: everything is shown, and a long list scrolls.
		d.listOff = clamp(d.listOff, 0, max(total-listRoom, 0))
		middle = append(append(middle, info...), "", headline)
		if headline == "" {
			middle = middle[:len(middle)-1]
		}
		last := min(d.listOff+listRoom, total)
		for i := d.listOff; i < last; i++ {
			middle = append(middle, row(i))
		}
		if total > listRoom {
			middle = append(middle, st.tone(toneDim, fmt.Sprintf("  rows %d–%d of %d · ↑↓ PgUp PgDn scroll the list", d.listOff+1, last, total)))
		}

	default:
		// Not enough room: the effects, the warnings and the list scroll
		// together, between an identity and a prompt that stay put.
		all := append([]string{}, info...)
		if listed {
			all = append(all, "")
			if headline != "" {
				all = append(all, headline)
			}
			for i := 0; i < total; i++ {
				all = append(all, row(i))
			}
		}
		room := max(maxBody-len(ident)-len(tail)-1, 3)
		d.listOff = clamp(d.listOff, 0, max(len(all)-room, 0))
		last := min(d.listOff+room, len(all))
		middle = append(middle, all[d.listOff:last]...)
		middle = append(middle, st.tone(toneDim, fmt.Sprintf("  lines %d–%d of %d · ↑↓ PgUp PgDn scroll — read all of it", d.listOff+1, last, len(all))))
	}
	body := append(append(ident, middle...), tail...)
	return p.Title, body
}

func (m *Model) formBody(d *dialog, w, maxBody int) (string, []string) {
	st := m.st
	if d.form == formCreate {
		return "Create container", m.createBody(d, w, maxBody)
	}
	if d.form == formCopyOut || d.form == formCopyIn {
		return m.copyBody(d, w, maxBody)
	}
	if d.form == formCopyRemote {
		return m.copyRemoteBody(d, w, maxBody)
	}
	if d.form == formSaveImage {
		return m.saveBody(d, w)
	}
	if d.form == formTag {
		return m.tagBody(d, w)
	}
	if d.form == formEdit {
		return m.editBody(d, w, maxBody)
	}
	daemon := strings.Join(m.daemonLines(w, true), "\n")
	var title, prompt, verb string
	var notes []string
	text := d.formText()
	switch d.form {
	case formPull:
		title, prompt, verb = "Pull image", "Image reference:", "pull"
		if strings.TrimSpace(text) != "" {
			if ref, err := plan.NormalizeRef(text); err == nil {
				notes = append(notes, "Will pull exactly: "+st.dialogTitle.Render(esc(ref)))
			} else {
				notes = append(notes, st.tone(toneWarn, err.Error())) // the plan's text
			}
		} else {
			notes = append(notes, st.tone(toneDim, "A name without a tag means :latest — one tag, never all of them."))
		}
		notes = append(notes, st.tone(toneDim, "The image is downloaded into this daemon's image store, as a background job."))
	case formVolume:
		title, prompt, verb = "Create volume", "Volume name:", "create"
		notes = append(notes, st.tone(toneDim, "An empty volume with the local driver is created on this daemon."))
	case formNetwork:
		title, prompt, verb = "Create network", "Network name:", "create"
		notes = append(notes, st.tone(toneDim, "A bridge network is created on this daemon; the engine assigns its subnet."))
	case formShell:
		title, prompt, verb = "Open a shell", "Command to run inside the container:", "open the shell"
		daemon = st.tone(toneDim, fit("container", 10)) + " " + st.dialogTitle.Render(d.target.name) +
			st.tone(toneDim, "  ("+escID(d.target.containerID)+")") + "\n" + daemon
		notes = append(notes,
			st.tone(toneDim, "The desk hands your terminal to this process. When it exits — or the"),
			st.tone(toneDim, "container stops — you are back here, exactly where you left."),
		)
	}
	body := strings.Split(daemon, "\n")
	body = append(body, "", prompt)
	m.recordDialogRow(len(body), hitFormRow, 0, 0, "")
	body = append(body, escInput(d.fields[0].rows[0].View()), "")
	body = append(body, notes...)
	if d.formErr != "" {
		body = append(body, "")
		body = append(body, bullets(st, "✗", toneBad, []string{d.formErr}, w)...)
	}
	if d.formBusy {
		body = append(body, "", st.tone(toneDim, "checking the daemon's current state…"))
	} else {
		body = append(body, "", m.hints("Enter", verb, "Esc", "cancel"))
	}
	return title, body
}

func (m *Model) pickerBody(d *dialog, w, maxBody int) (string, []string) {
	st := m.st
	var body []string
	if !d.pickElsewhere {
		body = m.daemonLines(w, false)
	}
	if d.pickNote != "" {
		// Wrapped, never cut: the note can name a path and an endpoint.
		for _, part := range wrapWords(d.pickNote, w) {
			body = append(body, st.tone(toneDim, part))
		}
	}
	body = append(body, "")
	room := clamp(maxBody-len(body)-3, 3, 14)
	off := 0
	if d.pickSel >= room {
		off = d.pickSel - room + 1
	}
	for i := off; i < len(d.items) && i < off+room; i++ {
		it := d.items[i]
		line := fit(it.label, w-22) + "  " + fit(it.detail, 18)
		m.recordDialogRow(len(body), hitPickerRow, i, 0, it.id)
		switch {
		case i == d.pickSel && it.disabled:
			// Highlighted, and plainly not choosable: no selection bar.
			body = append(body, st.tone(toneDim, "▸ "+line))
		case i == d.pickSel:
			body = append(body, st.selected.Render("▸ "+line))
		case it.disabled:
			body = append(body, "  "+st.tone(toneDim, line))
		default:
			body = append(body, "  "+st.tone(it.tone, line))
		}
	}
	if len(d.items) > room {
		body = append(body, st.tone(toneDim, fmt.Sprintf("  %d of %d", d.pickSel+1, len(d.items))))
	}
	verb := d.pickVerb
	if verb == "" {
		verb = "continue to confirmation"
	}
	if d.pickSel < len(d.items) {
		it := d.items[d.pickSel]
		if len(it.more) > 0 {
			body = append(body, "")
		}
		for i, text := range it.more {
			t := toneDim
			if it.disabled && i == len(it.more)-1 {
				t = toneWarn
			}
			for _, part := range wrapWords(text, w) {
				body = append(body, st.tone(t, part))
			}
		}
		if it.disabled {
			body = append(body, "", m.hints("↑↓", "choose another", "Esc", "cancel")+st.tone(toneDim, "   (Enter does nothing on this one)"))
			return d.pickTitle, body
		}
	}
	body = append(body, "", m.hints("↑↓", "choose", "Enter", verb, "Esc", "cancel"))
	return d.pickTitle, body
}

func (m *Model) menuBody(d *dialog, w int) (string, []string) {
	st := m.st
	var body []string
	lw := 22
	for _, a := range d.menu {
		lw = clamp(ansi.StringWidth(a.label), lw, 30)
	}
	for i, a := range d.menu {
		line := fit(a.key, 3) + " " + fit(a.label, lw) + " " + a.desc
		line = fit(line, w-2)
		m.recordDialogRow(len(body), hitMenuRow, i, 0, "")
		if i == d.menuSel {
			body = append(body, st.selected.Render("▸ "+line))
		} else {
			body = append(body, "  "+line)
		}
	}
	body = append(body, "", st.tone(toneDim, "Every action that changes something asks for confirmation first."))
	body = append(body, m.hints("↑↓", "choose", "Enter", "run", "Esc", "close"))
	title := "Actions"
	switch {
	case len(d.menuSet) > 0:
		title += fmt.Sprintf(": %d selected", len(d.menuSet))
	case d.menuRow.name != "":
		title += ": " + d.menuRow.name
	}
	return title, body
}

func (m *Model) jobBody(d *dialog, w, maxBody int) (string, []string) {
	j, ok := m.jobs.Get(d.jobID)
	if !ok {
		return "Job", []string{m.st.tone(toneDim, "This job was cleared."), "", m.hints("Esc", "close")}
	}
	viewH := maxBody - 2
	d.text.set(jobOutput(j, m.st))
	d.text.layout(w)
	if d.follow {
		d.text.off = max(len(d.text.wrapped)-viewH, 0)
	}
	body := append([]string{}, d.text.render(w, viewH)...)
	hint := m.hints("↑↓ PgUp PgDn", "scroll", "Esc", "close")
	if j.State == jobs.Running {
		hint = m.hints("↑↓ PgUp PgDn", "scroll", "c", "cancel job", "Esc", "close")
	}
	body = append(body, "", hint+"  "+m.st.tone(toneDim, d.text.position(viewH)))
	return fmt.Sprintf("Job #%d output", j.ID), body
}

func (m *Model) quitBody(w int) (string, []string) {
	st := m.st
	body := []string{st.tone(toneWarn, "Jobs are still running:"), ""}
	for _, j := range m.jobs.List() {
		if j.State == jobs.Running {
			body = append(body, "  "+spinnerFrames[m.spinner]+" "+j.Title+" "+j.Target+st.tone(toneDim, "  "+jobProgress(j)))
		}
	}
	body = append(body, "")
	body = append(body, bullets(st, "•", toneNormal, []string{
		"Quitting cancels them: no further requests are sent.",
		"A request the daemon has already accepted completes or fails on the daemon's side; multi-object jobs stop where they are.",
	}, w)...)
	body = append(body, "", m.hints("y", "quit anyway", "n / Esc", "stay"))
	return "Quit Docker Desk?", body
}
