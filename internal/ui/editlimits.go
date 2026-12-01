package ui

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/plan"
)

// Editing a container's limits in place (openspec change
// edit-container-limits; docs/DECISIONS.md, round thirty-four). E on
// Containers reads the container's inspect document (a GET) and opens the
// form pre-filled with the daemon's values; Enter checks the daemon's rules
// on what was typed, reads the container again and opens a `y`
// confirmation; the job re-reads it once more and sends one update.

// editAction is E: one container, never a selection, never from the
// action menu (design D10).
var editAction = action{key: "E", label: "edit limits…", desc: "change memory, CPU, process limit and restart policy in place (one container; no restart)",
	needsRow: true, mutating: true, noMenu: true, run: (*Model).openEditForm,
	oneOnly: "An edit acts on one container, and %d are selected: Esc clears the selection. Nothing was sent."}

// editForm is what the edit form is about: the container as the key named
// it, and the values the daemon reported when the form opened. Nothing
// later re-reads the highlight.
type editForm struct {
	id    string
	name  string // text: escaped once, here
	state string
	shown plan.Limits
	// hostCPUs is the daemon's CPU count (0: not known).
	hostCPUs int
	// idx is each plan field's index in the dialog's fields; a field the
	// form does not offer (the CPU count of a quota container) is absent.
	idx map[plan.Field]int
	// restartChoice and restartRetry are the restart field as it opened:
	// left as they are, the field is the daemon's policy, even one the four
	// choices cannot show.
	restartChoice int
	restartRetry  string
}

// editFormMsg answers openEditForm's read.
type editFormMsg struct {
	seq      uint64
	id       string
	name     string
	state    string
	shown    plan.Limits
	hostCPUs int
	err      error
}

// openEditForm is E on a highlighted container: read-only mode and a
// selection were refused by invokeOn before this. The container is read
// (a GET), and the form opens when the answer comes, unless a key was
// pressed meanwhile.
func (m *Model) openEditForm(r row) tea.Cmd {
	if r.containerID == "" {
		return nil
	}
	m.preparing = true
	m.planSeq++
	seq := m.planSeq
	eng, id, cpus := m.eng, r.containerID, m.info.NCPU
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		msg := editFormMsg{seq: seq, id: id, hostCPUs: cpus}
		d, err := eng.InspectContainer(ctx, id)
		if err != nil {
			if engine.IsNotFound(err) {
				msg.err = errors.New("that container no longer exists. Nothing was sent.")
			} else {
				msg.err = stateErr{err: err, what: "container"}
			}
			return msg
		}
		msg.name = esc(strings.TrimPrefix(d.Name, "/"))
		msg.state = d.State
		msg.shown, msg.err = plan.ReadLimits(d)
		return msg
	}
}

func (m *Model) onEditForm(msg editFormMsg) {
	if msg.seq != m.planSeq {
		return // dropped: a key was pressed, or another action asked since
	}
	m.preparing = false
	if m.dlg != nil {
		return
	}
	if msg.err != nil {
		m.setStatus(toneWarn, "Edit limits: "+msg.err.Error())
		return
	}
	e := &editForm{id: msg.id, name: msg.name, state: msg.state, shown: msg.shown, hostCPUs: msg.hostCPUs}
	d := &dialog{kind: dlgForm, form: formEdit, hasInput: true, openedAt: time.Now(), ed: e}
	d.fields, e.idx = editFields(e)
	d.refocus()
	m.dlg = d
}

// editFields builds the form, every field pre-filled with the daemon's
// value as plan.Prefill writes it: an unset value is an empty field.
func editFields(e *editForm) ([]formField, map[plan.Field]int) {
	pre := plan.Prefill(e.shown)
	var fields []formField
	idx := map[plan.Field]int{}
	add := func(f plan.Field, ff formField, value string) {
		ff.rows[0].SetValue(value)
		ff.rows[0].CursorEnd()
		idx[f] = len(fields)
		fields = append(fields, ff)
	}
	text := func(label, placeholder, hint string, limit int) formField {
		ff := textField(label, placeholder, limit)
		ff.hint = hint
		return ff
	}
	add(plan.FieldMemory, text("Memory", "unset: no limit", "a size: 512m, 1.5g (b, k, m, g); at least 6m. Lowering it can get a container that uses more killed", 24), pre.Memory)
	add(plan.FieldSwap, text("Mem + swap", "unset: not set", "memory plus swap, a size: at least memory, or -1 for unlimited swap; raise it with memory", 24), pre.Swap)
	add(plan.FieldReservation, text("Reservation", "unset: none", "a soft memory limit, a size: at most memory", 24), pre.Reservation)
	if !e.shown.QuotaMode() {
		cpus := "a CPU count, at most three decimals: 2, 1.5, 0.25"
		if e.hostCPUs > 0 {
			cpus += fmt.Sprintf(" (the daemon has %d)", e.hostCPUs)
		}
		add(plan.FieldCPUs, text("CPUs", "unset: no limit", cpus, 12), pre.CPUs)
	}
	add(plan.FieldShares, text("CPU shares", "unset: default 1024", "a relative CPU weight, a whole number from 1 to 262144", 8), pre.Shares)
	add(plan.FieldCpuset, text("Cpuset", "unset: any CPU", "the CPUs it may run on: numbers and ranges, 0-3 or 0,2", 64), pre.Cpuset)
	add(plan.FieldPids, text("Processes", "unset: no limit", "the most processes it may have; 0 or -1 removes the limit", 12), pre.Pids)

	restart := formField{label: "Restart", kind: fieldChoice, choices: plan.RestartPolicies, placeholder: "no limit", limit: 6,
		hint: "← → choose the policy; on-failure takes an optional retry limit (↓, a whole number)"}
	restart.rows = []textinput.Model{restart.newRow()}
	for i, c := range restart.choices {
		if c == e.shown.Restart.Name {
			restart.choice = i
		}
	}
	if e.shown.Restart.Name == "on-failure" && e.shown.Restart.MaximumRetryCount > 0 {
		restart.rows[0].SetValue(strconv.Itoa(e.shown.Restart.MaximumRetryCount))
	}
	e.restartChoice, e.restartRetry = restart.choice, restart.rows[0].Value()
	idx[plan.FieldUpdateRestart] = len(fields)
	fields = append(fields, restart)
	return fields, idx
}

// editInput collects the form's text for plan.ParseUpdate. A field the form
// does not offer is its pre-filled text: unchanged.
func (d *dialog) editInput() plan.UpdateInput {
	e := d.ed
	in := plan.Prefill(e.shown)
	get := func(f plan.Field, dst *string) {
		if i, ok := e.idx[f]; ok {
			*dst = d.fields[i].value()
		}
	}
	get(plan.FieldMemory, &in.Memory)
	get(plan.FieldSwap, &in.Swap)
	get(plan.FieldReservation, &in.Reservation)
	get(plan.FieldCPUs, &in.CPUs)
	get(plan.FieldShares, &in.Shares)
	get(plan.FieldCpuset, &in.Cpuset)
	get(plan.FieldPids, &in.Pids)
	r := d.fields[e.idx[plan.FieldUpdateRestart]]
	if r.choice == e.restartChoice && r.rows[0].Value() == e.restartRetry {
		return in // as it opened: the daemon's own policy
	}
	in.Restart = r.choices[r.choice]
	if r.choiceTakesValue() {
		if v := strings.TrimSpace(r.rows[0].Value()); v != "" {
			in.Restart += ":" + v
		}
	}
	return in
}

// submitEdit is Enter in the edit form. The daemon's rules are checked on
// the text first, so a value the daemon would refuse is refused here, on
// its field, and nothing is read or sent. Otherwise the container is read
// again with the lists, and the confirmation opens.
func (m *Model) submitEdit() tea.Cmd {
	d := m.dlg
	e := d.ed
	if m.readOnly {
		m.dlg = nil
		m.setStatus(toneWarn, `Read-only mode: "edit limits" is disabled. Nothing was sent to the daemon.`)
		return nil
	}
	spec, err := plan.ParseUpdate(e.shown, d.editInput(), e.hostCPUs)
	if err != nil {
		d.placeFieldError(err)
		return nil
	}
	d.formBusy = true
	m.preparing = true
	m.planSeq++
	seq := m.planSeq
	eng, id := m.eng, e.id
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		msg := planMsg{seq: seq, fromForm: true, confirm: true}
		snap, err := plan.Take(ctx, eng)
		if err != nil {
			msg.err = stateErr{err: err}
			return msg
		}
		det, err := eng.InspectContainer(ctx, id)
		if err != nil {
			if engine.IsNotFound(err) {
				msg.err = errors.New("the container no longer exists: it was removed while the form was open. Nothing was sent")
			} else {
				msg.err = stateErr{err: err, what: "container"}
			}
			return msg
		}
		msg.plan, msg.err = plan.UpdateContainer(snap, det, spec)
		return msg
	}
}

// placeEditError focuses the field a refused value is in.
func (d *dialog) placeEditError(fe *plan.FieldError) {
	i, ok := d.ed.idx[fe.Field]
	if !ok {
		return
	}
	d.focus = i
	f := &d.fields[i]
	f.row = 0
	if f.kind == fieldChoice && f.choiceTakesValue() && strings.Contains(fe.Msg, "retry") {
		f.row = 1
	}
	d.refocus()
}

// editHint is the hint line the form always shows: what an empty field does.
const editHint = "An empty field leaves its value as it is: the daemon cannot remove a limit through an update — only the process limit, with 0 or -1."

// editBody lays out the edit form: the container and the daemon, the
// fields, what the form cannot change and why, and the keys. When the
// terminal is short the fields scroll so that the focused one is in view;
// the container, the daemon, the hints and the keys stay put.
func (m *Model) editBody(d *dialog, w, maxBody int) (string, []string) {
	st := m.st
	e := d.ed
	ident := []string{st.tone(toneDim, fit("container", 10)) + " " + st.dialogTitle.Render(e.name) +
		st.tone(toneDim, "  ("+escID(e.id)+")  "+esc(e.state))}
	ident = append(ident, m.daemonLines(w, true)...)

	const lw = 12
	pad := strings.Repeat(" ", lw+2)
	var lines []string
	type fieldRow struct{ field, row int }
	var at []fieldRow
	put := func(l string, field, row int) {
		lines = append(lines, l)
		at = append(at, fieldRow{field, row})
	}
	focusFrom, focusTo := 0, 0
	for i := range d.fields {
		f := &d.fields[i]
		focused := i == d.focus
		mark := "  "
		label := st.tone(toneDim, fit(f.label, lw))
		if focused {
			mark = st.tone(toneAccent, "▸ ")
			label = st.dialogTitle.Render(fit(f.label, lw))
			focusFrom = len(lines)
		}
		switch f.kind {
		case fieldChoice:
			var opts []string
			for j, c := range f.choices {
				if j == f.choice {
					opts = append(opts, st.selected.Render("["+c+"]"))
				} else {
					opts = append(opts, st.tone(toneDim, " "+c+" "))
				}
			}
			cur := "  "
			if focused && f.row == 0 {
				cur = st.tone(toneAccent, "‹ ")
			}
			put(mark+label+cur+strings.Join(opts, ""), i, 0)
			if f.choiceTakesValue() {
				put(pad+st.tone(toneDim, "retry limit ")+escInput(f.rows[0].View()), i, 1)
			}
		default:
			put(mark+label+escInput(f.rows[0].View()), i, 0)
		}
		if focused {
			focusTo = len(lines)
		}
	}

	// What the form does not offer, and why: said here, not discovered in
	// a daemon's refusal.
	var notes []string
	note := func(label, s string) {
		for i, part := range wrapWords(s, max(w-lw-2, 20)) {
			l := pad
			if i == 0 {
				l = "  " + st.tone(toneDim, fit(label, lw))
			}
			notes = append(notes, l+st.tone(toneDim, part))
		}
	}
	if e.shown.QuotaMode() {
		note("CPU", fmt.Sprintf("set by its quota (%s every %s): not editable here. The daemon allows no CPU count beside a quota, and an update cannot remove one.",
			plan.MicrosText(e.shown.CPUQuota), plan.MicrosText(e.shown.CPUPeriod)))
	}
	if e.shown.AutoRemove {
		note("auto-remove", "it is removed when it exits (--rm): the daemon allows no restart policy with it.")
	}
	known := false
	for _, c := range plan.RestartPolicies {
		known = known || c == e.shown.Restart.Name
	}
	if !known {
		note("restart", "the daemon reports "+plan.RestartText(e.shown.Restart)+", which is none of these: it is left as it is unless a policy is chosen.")
	}
	note("not here", "environment, command, ports and mounts cannot change in place: that is a re-create.")

	var tail []string
	for _, part := range wrapWords(editHint, w-2) {
		tail = append(tail, st.tone(toneDim, part))
	}
	if hint := d.fields[d.focus].hint; hint != "" {
		for _, part := range wrapWords(hint, w-2) {
			tail = append(tail, st.tone(toneDim, part))
		}
	}
	if d.formErr != "" {
		tail = append(tail, bullets(st, "✗", toneBad, []string{d.formErr}, w)...)
	}
	pos := st.tone(toneDim, fmt.Sprintf("field %d of %d", d.focus+1, len(d.fields)))
	if d.formBusy {
		tail = append(tail, pos+"  "+st.tone(toneDim, "reading the container again…"))
	} else {
		keys := []string{"Tab ⇧Tab", "field"}
		if d.fields[d.focus].kind == fieldChoice {
			keys = append(keys, "←→", "policy", "↑↓", "row")
		}
		keys = append(keys, "Enter", "review", "Esc", "cancel")
		tail = append(tail, m.packHints(pos, w, keys...)...)
	}

	middle := append(append([]string{}, lines...), "")
	middle = append(middle, notes...)
	room := max(maxBody-len(ident)-1-len(tail)-1, 3)
	rows := func(off, n, top int) {
		for k := off; k < off+n && k < len(at); k++ {
			m.recordDialogRow(top+k-off, hitFormRow, at[k].field, at[k].row, "")
		}
	}
	if len(middle) <= room {
		d.formOff = 0
		rows(0, len(middle), len(ident)+1)
		return "Edit container limits", append(append(append(ident, ""), middle...), append([]string{""}, tail...)...)
	}
	if focusFrom < d.formOff {
		d.formOff = focusFrom
	}
	if focusTo > d.formOff+room {
		d.formOff = focusTo - room
	}
	d.formOff = clamp(d.formOff, 0, len(middle)-room)
	rows(d.formOff, room, len(ident)+1)
	more := st.tone(toneDim, fmt.Sprintf("  lines %d–%d of %d · Tab moves the view with the focus", d.formOff+1, d.formOff+room, len(middle)))
	body := append(append(ident, ""), middle[d.formOff:d.formOff+room]...)
	return "Edit container limits", append(body, append([]string{more}, tail...)...)
}
