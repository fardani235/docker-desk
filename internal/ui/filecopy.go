package ui

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/escape"
	"github.com/fardani235/docker-desk/internal/files"
	"github.com/fardani235/docker-desk/internal/jobs"
	"github.com/fardani235/docker-desk/internal/plan"
	"github.com/fardani235/docker-desk/internal/session"
)

// Copying one path of a container to a container on another daemon of the
// session, from the Files view (openspec change copy-file-between-daemons,
// D1–D15).
//
// C on the highlighted path captures it — the path, the container, the
// source daemon — and opens the destination chooser: every other member of
// the session, the connected ones choosable. Nothing has been sent. Choosing
// a daemon reads that daemon's container list and opens a second chooser;
// choosing a container opens a form with one field, the destination path,
// filled with the source path. Enter there makes four reads — the source's
// stat, the target container, the destination and its parent — and opens
// the typed confirmation, which names both daemons, both containers, both
// paths, what the source is and what is at the destination. The typed word
// is the destination's base name. Only then does one job start, on both
// daemons (jobs.StartOnPair): plan.ExecuteFileCopy streams the source's
// archive, rewritten entry by entry, into the target's upload and stats the
// result.
//
// With the image copy it is one of the two actions that name a second
// daemon. The source is the daemon focused when C is pressed; both ends are
// identified by their session keys and both engines are looked up from the
// session when the job starts. Read-only refuses it in the key handler,
// before the chooser: the source would only be read, but the target is
// written. A marked set is refused: one path at a time.

// copyRemoteForm is what the destination form is about: everything the three
// answers have fixed so far. It holds identifiers and names, never an
// engine.
type copyRemoteForm struct {
	// gen is the focus generation C was pressed in: a step that finds
	// another one does nothing — the path was another daemon's.
	gen uint64
	// The source: the focused daemon's key, the container and the path.
	srcKey        string
	containerID   string
	containerName string
	path          string
	// The target: the member's key, and the container chosen on it.
	dstKey           string
	dstContainerID   string
	dstContainerName string
	dstState         string
}

// copyRemoteRule is the sentence the destination form states.
const copyRemoteRule = "The path is the destination itself — the copy is written there, not inside it — and its parent must already exist in the target container."

// copyTargets lists the session's other members as a destination chooser's
// items, and how many of them can be chosen now.
func (m *Model) copyTargets() (items []pickItem, usable int) {
	for _, mem := range m.sess.Members() {
		if mem == m.cur {
			continue
		}
		ep := mem.Endpoint().Host
		it := pickItem{id: mem.Key(), label: escape.Name(mem.Name()) + "  " + escape.Name(ep), tone: toneNormal}
		it.more = []string{escape.Name(mem.Name()) + " — " + escape.Name(ep) + " (context " + escape.Name(mem.Endpoint().Context) + ")" + linkWords(mem)}
		if why := usableTarget(mem); why != "" {
			it.disabled, it.reason, it.detail, it.tone = true, escape.Name(why), "unusable", toneDim
			it.more = append(it.more, "cannot be chosen — "+it.reason)
		} else {
			usable++
			info := mem.Info()
			it.detail = "Docker " + escape.Name(info.ServerVersion)
			it.more = append(it.more, "engine "+escape.Name(info.Name)+", Docker "+escape.Name(info.ServerVersion)+", API "+escape.Name(info.APIVersion))
		}
		items = append(items, it)
	}
	return items, usable
}

// noCopyTarget is the refusal when no other member can receive a copy.
func noCopyTarget(what string, listed int) string {
	why := "this session has only this daemon"
	if listed > 0 {
		why = "no other daemon of this session is connected"
	}
	return what + " needs a second connected daemon: " + why + ". " + keyDaemons + " opens the picker to add one. Nothing was sent."
}

// firstUsable is the index of the first item that can be chosen.
func firstUsable(items []pickItem) int {
	for i, it := range items {
		if !it.disabled {
			return i
		}
	}
	return 0
}

// onFilesCopyRemoteKey is C in the Files view: the refusals, each with its
// own sentence, and then the destination chooser. Nothing is sent.
func (m *Model) onFilesCopyRemoteKey(here *files.Row) {
	fs := &m.fs
	switch {
	case fs.kind != KindContainers:
		m.setStatus(toneDim, "A copy to another daemon is between containers on two daemons, and a copy needs a container: open the Files view on one (Containers, then F). Nothing was sent.")
		return
	case m.readOnly:
		m.setStatus(toneWarn, "Read-only mode: copying to another daemon writes to it, and is disabled. Nothing was sent to either daemon.")
		return
	case fs.marks.len() > 0:
		m.setStatus(toneWarn, fmt.Sprintf("A copy to another daemon takes one path at a time: %s marked, and the set is not copied. Unmark (Space) and move to the one path. Nothing was sent.",
			files.Plural(fs.marks.len(), "path is", "paths are")))
		return
	case here == nil:
		m.setStatus(toneDim, "Nothing is highlighted: move to a path first.")
		return
	case m.cur == nil || m.eng == nil:
		return
	}
	n := here.Node
	switch {
	case n.Path == "/" || n.Path == "":
		m.setStatus(toneDim, "A copy to another daemon takes one path inside the container, not its whole root: move to one first. Nothing was sent.")
		return
	case n.Change == files.Deleted || here.Gone:
		m.setStatus(toneDim, files.Escape(n.Path)+" was deleted by the container: there is nothing to copy. Nothing was sent.")
		return
	}
	items, usable := m.copyTargets()
	if usable == 0 {
		m.setStatus(toneWarn, noCopyTarget("Copying a path to another daemon", len(items)))
		return
	}
	cf := &copyRemoteForm{gen: m.gen, srcKey: m.cur.Key(), containerID: fs.containerID, containerName: fs.containerName, path: n.Path}
	m.dlg = &dialog{kind: dlgPicker, openedAt: time.Now(),
		pickTitle: "Copy path to another daemon",
		pickNote:  "Copy " + files.Escape(cf.containerName) + ":" + files.Escape(cf.path) + " from this daemon to a container on:",
		pickVerb:  "list its containers",
		items:     items, pickSel: firstUsable(items),
		onPick: func(m *Model, key string) tea.Cmd { return m.pickCopyRemoteContainer(cf, key) },
	}
}

// copyRemoteEnds finds both members of a copy that is being prepared, or
// says in one sentence why it cannot go on.
func (m *Model) copyRemoteEnds(cf *copyRemoteForm) (src, dst *session.Member, why string) {
	src, dst = m.memberByKey(cf.srcKey), m.memberByKey(cf.dstKey)
	switch {
	case cf.gen != m.gen || src == nil || src != m.cur || m.eng == nil:
		return nil, nil, "The focus moved: the path was another daemon's. Nothing was sent."
	case dst == nil:
		return nil, nil, "That daemon is no longer in this session: nothing was sent."
	case dst == src:
		return nil, nil, "A copy needs two different daemons: nothing was sent."
	}
	if w := usableTarget(dst); w != "" {
		return nil, nil, escape.Name(dst.Name()) + " cannot receive a copy: " + escape.Name(w) + ". Nothing was sent."
	}
	return src, dst, ""
}

// pickCopyRemoteContainer reads the chosen daemon's container list — one
// GET — and opens the container chooser.
func (m *Model) pickCopyRemoteContainer(cf *copyRemoteForm, targetKey string) tea.Cmd {
	cf.dstKey = targetKey
	_, dst, why := m.copyRemoteEnds(cf)
	if why != "" {
		m.setStatus(toneWarn, why)
		return nil
	}
	m.preparing = true
	m.planSeq++
	seq := m.planSeq
	eng := dst.Engine()
	name := escape.Name(dst.Name())
	title := "Copy path to a container on " + name
	note := "Copy " + files.Escape(cf.containerName) + ":" + files.Escape(cf.path) + " into a container on " + name + " (" + escape.Name(dst.Endpoint().Host) + "):"
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), copyReadTimeout)
		defer cancel()
		list, err := eng.Containers(ctx)
		if err != nil {
			return pickMsg{seq: seq, err: fmt.Errorf("could not list the containers of %s: %s. Nothing was sent.", name, escErr(err))}
		}
		if len(list) == 0 {
			return pickMsg{seq: seq, err: &plan.NotApplicable{Reason: name + " has no container: a path is copied into a container's filesystem, and none is created for it. Nothing was sent."}}
		}
		msg := pickMsg{seq: seq, title: title, note: note, verb: "name the destination path", elsewhere: true}
		byID := map[string]engine.Container{}
		for _, c := range list {
			byID[c.ID] = c
			it := pickItem{id: c.ID, label: esc(c.Name), detail: esc(c.State), tone: stateTone(c.State)}
			it.more = []string{esc(c.Name) + " (" + escID(c.ID) + ") — image " + esc(c.Image) + ", " + esc(c.State)}
			msg.items = append(msg.items, it)
		}
		msg.onPick = func(m *Model, id string) tea.Cmd {
			c, ok := byID[id]
			if !ok {
				return nil
			}
			cf.dstContainerID, cf.dstContainerName, cf.dstState = c.ID, c.Name, c.State
			m.openCopyRemoteForm(cf)
			return nil
		}
		return msg
	}
}

// openCopyRemoteForm is the third answer: the destination path, filled with
// the source path. Opening it sends nothing.
func (m *Model) openCopyRemoteForm(cf *copyRemoteForm) {
	if _, _, why := m.copyRemoteEnds(cf); why != "" {
		m.setStatus(toneWarn, why)
		return
	}
	f := textField("Destination path", "/srv/data", 4096)
	f.hint = "an absolute path in the target container"
	f.rows[0].SetValue(cf.path)
	f.rows[0].CursorEnd()
	m.dlg = &dialog{kind: dlgForm, form: formCopyRemote, hasInput: true, openedAt: time.Now(), fields: []formField{f}, cr: cf}
	m.dlg.refocus()
}

// submitCopyRemote is Enter in the destination form. The path is checked
// here, before any request; then four reads — the source's stat, the target
// container, the destination, its parent — decide between keeping the form
// open with the reason and opening the typed confirmation. Nothing that
// changes a daemon is sent.
func (m *Model) submitCopyRemote() tea.Cmd {
	d := m.dlg
	cf := d.cr
	dest, err := plan.CheckFileCopyDest(strings.TrimSpace(d.formText()))
	if err != nil {
		d.formErr = capitalise(err.Error()) + ". Nothing was sent."
		return nil
	}
	src, dst, why := m.copyRemoteEnds(cf)
	if why != "" {
		d.formErr = why
		return nil
	}
	d.formBusy = true
	m.planSeq++
	seq := m.planSeq
	srcEng, dstEng := m.eng, dst.Engine()
	source := plan.FileCopySource{Daemon: copyDaemon(src), ContainerID: cf.containerID, ContainerName: cf.containerName, Path: cf.path}
	target := plan.FileCopyDestination{Daemon: copyDaemon(dst), ContainerID: cf.dstContainerID, ContainerName: cf.dstContainerName, Path: dest}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), copyReadTimeout)
		defer cancel()
		p, err := readFileCopy(ctx, srcEng, dstEng, source, target)
		return planMsg{seq: seq, plan: p, err: err, fromForm: true, confirm: true}
	}
}

// readFileCopy makes the confirmation's four reads and builds the plan. An
// error keeps the form open with its text, which is drawn: every daemon
// string in it is escaped here. What the dialog must say itself — the target
// container is gone, or could not be read — is left to the plan's blockers.
func readFileCopy(ctx context.Context, srcEng, dstEng engine.Engine, source plan.FileCopySource, target plan.FileCopyDestination) (plan.Plan, error) {
	srcAt := files.Escape(source.ContainerName) + ":" + files.Escape(source.Path)
	dstName := files.Escape(target.ContainerName)
	// 1. The source path, as its daemon stats it now.
	st, err := srcEng.StatContainerPath(ctx, source.ContainerID, source.Path)
	switch {
	case engine.IsNotFound(err):
		return plan.Plan{}, fmt.Errorf("the source, %s, no longer exists on its daemon (or its container is gone): there is nothing to copy. Nothing was sent", srcAt)
	case err != nil:
		return plan.Plan{}, fmt.Errorf("could not read %s on the source daemon: %s. Nothing was sent", srcAt, escErr(err))
	}
	source.Stat = st
	// 2. The target container: a HEAD's 404 cannot tell a missing path from
	// a missing container, so the container is asked for first.
	if _, err := dstEng.InspectContainer(ctx, target.ContainerID); err != nil {
		if engine.IsNotFound(err) {
			target.ContainerGone = true
		} else {
			target.ContainerErr = plainError(err)
		}
		return plan.CopyFileBetween(source, target)
	}
	// 3. The destination's parent: it must be there, and a directory.
	parent := path.Dir(target.Path)
	switch ps, err := dstEng.StatContainerPath(ctx, target.ContainerID, parent); {
	case engine.IsNotFound(err):
		return plan.Plan{}, fmt.Errorf("the target daemon answers that %s does not exist in %s (%s): the destination's parent must already exist, and no directory is created above the destination. Nothing was sent",
			files.Escape(parent), dstName, escErr(err))
	case err != nil:
		return plan.Plan{}, fmt.Errorf("could not read %s in %s on the target daemon: %s. Nothing was sent", files.Escape(parent), dstName, escErr(err))
	case !ps.Mode.IsDir():
		return plan.Plan{}, fmt.Errorf("%s is %s in %s, not a directory: the destination's parent must be a directory itself, not a link to one. Nothing was sent",
			files.Escape(parent), plan.PathKind(ps.Mode), dstName)
	default:
		target.Parent = ps
	}
	// 4. The destination itself: what is there now.
	switch ds, err := dstEng.StatContainerPath(ctx, target.ContainerID, target.Path); {
	case err == nil:
		target.Exists, target.Stat = true, ds
	case engine.IsNotFound(err):
		// Nothing there: the copy creates it.
	default:
		target.Err = plainError(err)
	}
	return plan.CopyFileBetween(source, target)
}

// copyEnds is the two daemons a plan names, when it is a copy between two.
func copyEnds(p plan.Plan) (src, dst plan.CopyDaemon, ok bool) {
	switch {
	case p.ImageCopy != nil:
		return p.ImageCopy.Source, p.ImageCopy.Target, true
	case p.FileCopy != nil:
		return p.FileCopy.Source, p.FileCopy.Target, true
	}
	return src, dst, false
}

// runCopyFile starts a confirmed file copy: both members are looked up in
// the session now, by key, and the one job is recorded against both daemons,
// so neither can be removed while it runs (D10, D12).
func (m *Model) runCopyFile(p plan.Plan) int {
	c := p.FileCopy
	if why := m.copyProblem(p); why != "" {
		m.setStatus(toneBad, "Not started: "+p.JobTitle+" "+p.JobTarget+" — "+why)
		return 0
	}
	src, dst := m.memberByKey(c.Source.Key), m.memberByKey(c.Target.Key)
	srcEng, dstEng := src.Engine(), dst.Engine()
	if srcEng == nil || dstEng == nil {
		m.setStatus(toneBad, "Not started: "+p.JobTitle+" — a daemon of the copy is not connected. Nothing was sent.")
		return 0
	}
	target := p.JobTarget // the plan's string: text already
	id, err := m.jobs.StartOnPair(dst.Daemon(), src.Daemon(), p.JobTitle, target, func(ctx context.Context, run *jobs.Run) error {
		return plan.ExecuteFileCopy(ctx, srcEng, dstEng, p, run)
	})
	if err != nil {
		reason := err.Error()
		if errors.Is(err, jobs.ErrDaemonClosing) {
			reason = "one of its daemons is being removed from the session"
		}
		m.setStatus(toneBad, "Not started: "+p.JobTitle+" "+target+" — "+reason+". Nothing was sent.")
		return id
	}
	m.jobSel = id
	m.setStatus(toneAccent, "started: "+p.JobTitle+" "+target+" to "+escape.Name(dst.Name())+" from "+escape.Name(src.Name()))
	return id
}

// fileCopyIdent is the identity block of a file copy's confirmation: each
// daemon — by name, endpoint, context and link — with its container and its
// path beneath it, then what the source is and what is at the destination.
// It replaces the single "daemon" line every other plan has.
//
// The block is never scrolled, so it must leave room for the prompt: when it
// would take more than room lines it is drawn more tightly — first each
// container and path on one line (container:path), then without the Docker
// context's name. Both daemons' names and endpoints, both containers and
// both paths are there in full at every size.
func (m *Model) fileCopyIdent(p plan.Plan, w, room int) []string {
	lines := m.fileCopyIdentAt(p, w, 0)
	for level := 1; level <= 2 && len(lines) > room; level++ {
		lines = m.fileCopyIdentAt(p, w, level)
	}
	return lines
}

func (m *Model) fileCopyIdentAt(p plan.Plan, w, level int) []string {
	c := p.FileCopy
	st := m.st
	var lines []string
	end := func(label string, d plan.CopyDaemon) {
		t := toneDim
		switch {
		case d.Insecure:
			t = toneBad
		case d.Remote:
			t = toneWarn
		}
		lines = append(lines, m.endpointLines(w, endpointIdent{label: label, name: d.Name, host: d.Endpoint, context: d.Context, withContext: level < 2,
			link: d.LinkLabel, linkTone: t})...)
	}
	// A path is wrapped where the line ends; a sentence between its words.
	kv := func(k, v string, title bool) {
		parts := wrapWords(v, max(w-11, 8))
		if title {
			parts = wrapLine(v, max(w-11, 8))
		}
		for i, part := range parts {
			label := strings.Repeat(" ", 11)
			if i == 0 {
				label = st.tone(toneDim, fit(k, 10)) + " "
			}
			if title {
				part = st.dialogTitle.Render(part)
			}
			lines = append(lines, label+part)
		}
	}
	where := func(name, id, path string) {
		if level == 0 {
			kv("container", escape.Name(name)+"  ("+escID(id)+")", false)
			kv("path", escape.Name(path), true)
			return
		}
		kv("path", escape.Name(name)+":"+escape.Name(path), true)
	}
	end("from", c.Source)
	where(c.SourceName, c.SourceID, c.SourcePath)
	kv("source", plan.FileCopySourceWords(c.Stat), false)
	end("to", c.Target)
	where(c.TargetName, c.TargetID, c.DestPath)
	if len(p.Blockers) == 0 {
		there := "nothing yet: it is created"
		switch {
		case c.DestExists && c.DestMode.IsDir():
			there = "a directory already: the copy merges into it — same names replaced, others left alone"
		case c.DestExists:
			there = plan.PathKind(c.DestMode) + " already: it is replaced"
		}
		kv("there", there, false)
	}
	return lines
}

// copyRemoteBody lays out the destination form: both ends as far as they
// are known, the field, the rule and what Enter does.
func (m *Model) copyRemoteBody(d *dialog, w, maxBody int) (string, []string) {
	st := m.st
	cf := d.cr
	var body []string
	kv := func(k, v string, t tone) {
		for i, part := range wrapLine(v, max(w-11, 10)) {
			label := "           "
			if i == 0 {
				label = st.tone(toneDim, fit(k, 10)) + " "
			}
			body = append(body, label+st.tone(t, part))
		}
	}
	srcName, dstName := "this daemon", "a daemon that left the session"
	if mem := m.memberByKey(cf.srcKey); mem != nil {
		srcName = escape.Name(mem.Name()) + "  " + escape.Name(mem.Endpoint().Host)
	}
	if mem := m.memberByKey(cf.dstKey); mem != nil {
		dstName = escape.Name(mem.Name()) + "  " + escape.Name(mem.Endpoint().Host)
	}
	kv("from", srcName, toneNormal)
	kv("container", files.Escape(cf.containerName)+"  ("+escID(cf.containerID)+")", toneNormal)
	kv("path", files.Escape(cf.path), toneNormal)
	kv("to", dstName, toneNormal)
	kv("container", files.Escape(cf.dstContainerName)+"  ("+escID(cf.dstContainerID)+", "+esc(cf.dstState)+")", toneNormal)

	f := &d.fields[0]
	f.rows[0].Width = max(w-4, 10)
	body = append(body, "", st.dialogTitle.Render(f.label))
	m.recordDialogRow(len(body), hitFormRow, 0, 0, "")
	body = append(body, escInput(f.rows[0].View()))

	// What must always be on screen: the refusal, and how to go on. The
	// notes take the room that is left, whole or not at all — on a small
	// terminal the rule alone, or nothing, rather than a dialog whose keys
	// are pushed off the screen.
	var tail []string
	if d.formErr != "" {
		tail = append(tail, "")
		tail = append(tail, bullets(st, "✗", toneBad, []string{d.formErr}, w)...)
	}
	if d.formBusy {
		tail = append(tail, "", st.tone(toneDim, spinnerFrames[m.spinner]+" reading both daemons… Esc stops it"))
	} else {
		tail = append(tail, "", m.hints("Enter", "read both daemons, then confirm", "Esc", "cancel"))
	}
	room := maxBody - len(body) - len(tail) - 1
	for _, note := range []string{
		copyRemoteRule,
		"Files already there with the same names are replaced; other files there are left alone. The next step reads both daemons, shows what will happen and asks you to type the destination's name.",
		"The archive streams from one daemon into the other: no file is written on this machine. Nothing has been sent yet.",
	} {
		lines := bullets(st, "•", toneDim, []string{note}, w)
		if len(lines) > room {
			break
		}
		if room == maxBody-len(body)-len(tail)-1 {
			body = append(body, "")
		}
		body = append(body, lines...)
		room -= len(lines)
	}
	body = append(body, tail...)
	return "Copy path to another daemon", body
}
