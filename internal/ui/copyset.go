package ui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/escape"
	"github.com/fardani235/docker-desk/internal/files"
	"github.com/fardani235/docker-desk/internal/jobs"
	"github.com/fardani235/docker-desk/internal/transfer"
)

// Copying a marked set out of a container (docs/DECISIONS.md, round
// thirty-two, MK1–MK12).
//
// The rules that keep the copy inside the folder it names:
//
//   - The folder is new. The form refuses one that exists, and the job makes
//     it with Mkdir, which refuses one that appeared since.
//   - A source is written at folder/base(source) and nowhere else. The base
//     is checked before anything is sent (copySourceRefusal) and again where
//     the local path is made (copySetDest): one element, never "." or "..",
//     no separator of this machine.
//   - Two sources with one base, and a source inside another, are refused in
//     the form (copySetConflict): no source can overwrite another's tree.
//   - Each source is extracted by transfer.Extract, which creates its own
//     destination (O_EXCL, Mkdir), keeps every entry beneath it and removes
//     what it made when it fails or the job is cancelled.
//   - The folder is removed only when no source was kept, with os.Remove:
//     a folder that is not empty is never removed.

// copySetSource is one marked path that will be copied.
type copySetSource struct {
	path string // the container path, raw: Escape it before showing it
	base string // its last element: the name it gets in the folder
	note string // what its type means for the copy, or ""
}

// copySetLeft is one marked path that will not be copied, and why.
type copySetLeft struct{ path, why string }

// copySetNotes are what the tree's type says of a marked path's copy.
const (
	copyNoteLink = "a symlink: the link is copied, and its target is not read"
	copyNoteDir  = "a directory: read from the container's current filesystem, so it may hold paths the tree does not show"
	copyNoteAny  = "its type is not in the tree, and is known when the daemon answers: a directory is copied with everything it holds now"
)

func copyNote(n *files.Node) string {
	switch {
	case n.Type == files.TypeSymlink:
		return copyNoteLink
	case n.IsDir():
		return copyNoteDir
	case n.FromChanges && n.Type == files.TypeUnknown:
		return copyNoteAny
	}
	return ""
}

// copyDeletedAbove returns the nearest directory above p that the container
// deleted, or "": what the tree draws as (deleted) beneath it.
func copyDeletedAbove(ix *files.Index, p string) string {
	for a := files.Parent(p); a != ""; a = files.Parent(a) {
		if n := ix.Lookup(a); n != nil && n.Change == files.Deleted {
			return a
		}
	}
	return ""
}

// copySourceRefusal is why one container path cannot be a source of a set,
// or "". The tree's paths are clean and absolute already; this is the gate
// that does not depend on it.
func copySourceRefusal(p string) string {
	switch {
	case p == "" || p == "/":
		return "A copy takes paths inside the container, not its whole root: unmark it."
	case strings.IndexByte(p, 0) >= 0:
		return copyShort(p) + " holds a NUL byte: it cannot be named on this machine. Unmark it."
	case !strings.HasPrefix(p, "/"):
		return copyShort(p) + " is not an absolute path in the container: unmark it."
	case path.Clean(p) != p:
		return copyShort(p) + " is not a plain path (it holds . or .. or a doubled or trailing slash): unmark it."
	}
	if b := path.Base(p); !copyBaseOK(b) {
		return copyShort(p) + " ends in a name that cannot be a file name on this machine (" + copyShort(b) + "): unmark it."
	}
	return ""
}

// copyBaseOK reports whether a source's last element can be the name of one
// entry of the new folder on this machine.
func copyBaseOK(b string) bool {
	return b != "" && b != "." && b != ".." && !strings.ContainsAny(b, "/\x00") &&
		!strings.ContainsRune(b, filepath.Separator) && filepath.IsLocal(b) && filepath.Base(b) == b
}

// copySetConflict is the set form's refusal, in one sentence that names the
// paths, or "": a path that cannot be a source, two sources that would be
// written under one name, or a source inside another.
func copySetConflict(paths []string) string {
	in := make(map[string]bool, len(paths))
	for _, p := range paths {
		if why := copySourceRefusal(p); why != "" {
			return why
		}
		if in[p] {
			return copyShort(p) + " is marked twice: unmark it and mark it once."
		}
		in[p] = true
	}
	byBase := make(map[string]string, len(paths))
	for _, p := range paths {
		b := path.Base(p)
		if q, ok := byBase[b]; ok {
			return fmt.Sprintf("%s and %s would both be written as %s in the folder: unmark one, and copy it on its own. Nothing was sent.",
				copyShort(q), copyShort(p), copyShort(b))
		}
		byBase[b] = p
	}
	for _, p := range paths {
		for a := files.Parent(p); a != ""; a = files.Parent(a) {
			if in[a] {
				return fmt.Sprintf("%s is inside %s, which is marked too: the same files would be copied twice. Unmark one. Nothing was sent.",
					copyShort(p), copyShort(a))
			}
		}
	}
	return ""
}

// copySetDest is where one source of a set is written: folder/base, and
// only that. It is the second gate behind copySourceRefusal.
func copySetDest(folder, base string) (string, error) {
	if !copyBaseOK(base) {
		return "", fmt.Errorf("%s cannot be a file name on this machine: refused, nothing was written for it", files.Escape(base))
	}
	dest := filepath.Join(folder, base)
	if filepath.Dir(dest) != filepath.Clean(folder) || filepath.Base(dest) != base {
		return "", fmt.Errorf("%s would not be written directly inside the folder: refused, nothing was written for it", files.Escape(base))
	}
	return dest, nil
}

// openCopySet is o with paths marked: the set form, built from the marks as
// they are now. Opening it sends nothing.
func (m *Model) openCopySet() {
	fs := &m.fs
	_, ix := m.filesView() // a mark whose path left the tree has been swept
	cp := &copyForm{containerID: fs.containerID, containerName: fs.containerName, set: true}
	for _, p := range fs.marks.list() {
		n := ix.Lookup(p)
		switch {
		case n == nil:
			cp.left = append(cp.left, copySetLeft{p, "no longer in the tree"})
		case n.Change == files.Deleted:
			cp.left = append(cp.left, copySetLeft{p, "deleted by the container: there is nothing to copy"})
		default:
			if a := copyDeletedAbove(ix, p); a != "" {
				cp.left = append(cp.left, copySetLeft{p, "beneath " + files.Escape(a) + ", which the container deleted"})
				continue
			}
			cp.sources = append(cp.sources, copySetSource{path: p, base: path.Base(p), note: copyNote(n)})
		}
	}
	if len(cp.sources)+len(cp.left) == 0 {
		m.setStatus(toneDim, "No path is marked any more: Space marks the highlighted one.")
		return
	}
	f := textField("New local folder", "~/copied-files", 4096)
	f.hint = "a folder on this machine that does not exist yet; ~ is your home folder, a relative path is taken from " + m.workDir()
	m.dlg = &dialog{kind: dlgForm, form: formCopyOut, hasInput: true, openedAt: time.Now(), fields: []formField{f}, cp: cp}
	m.dlg.refocus()
}

func (cp *copyForm) sourcePaths() []string {
	out := make([]string, len(cp.sources))
	for i, s := range cp.sources {
		out[i] = s.path
	}
	return out
}

// copySetRefusal is what stops the set whatever folder is named: nothing
// left to copy, or names that would be ambiguous.
func (cp *copyForm) copySetRefusal() string {
	if len(cp.sources) == 0 {
		return "Every marked path was left out: there is nothing to copy. Esc closes; mark a path the container still holds."
	}
	return copySetConflict(cp.sourcePaths())
}

// submitCopySet is Enter in the set form: the refusals, then the job.
// Nothing is sent, and nothing is made on this machine, before they pass.
func (m *Model) submitCopySet() tea.Cmd {
	d := m.dlg
	cp := d.cp
	if why := cp.copySetRefusal(); why != "" {
		d.formErr = why
		return nil
	}
	abs, err := m.copyLocal(d.formText())
	if err != nil {
		d.formErr = capitalise(esc(err.Error())) + "."
		return nil
	}
	if why := checkCopyOutDest(abs); why != "" {
		d.formErr = why
		return nil
	}
	m.dlg = nil
	m.startCopySet(cp, abs)
	return nil
}

// copyErrText is a failure as text for a job's output and error. The names
// in it are the container's and the words may be the daemon's: the daemon's
// message is escaped (jobErrText), and — because a local error carries the
// path it failed on, raw, and the extractor can put one inside its own
// sentence — whatever control or reordering character is still there is
// made visible (copyVisible). No such character leaves this function.
func copyErrText(err error) string { return copyVisible(jobErrText(err)) }

// copyVisible shows every control character, invalid byte and invisible
// reordering character of s as an escape, and leaves the rest — a backslash
// included — as it is: text that was escaped already is not escaped twice.
func copyVisible(s string) string {
	clean := true
	for i := 0; i < len(s) && clean; i++ {
		clean = s[i] >= 0x20 && s[i] < 0x7f
	}
	if clean {
		return s
	}
	var sb strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && n <= 1:
			fmt.Fprintf(&sb, `\x%02x`, s[i])
		case r == '\n':
			sb.WriteString(`\n`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&sb, `\x%02x`, r)
		case unicode.IsControl(r) || escape.Reorders(r):
			sb.WriteString(escape.Rune(r))
		default:
			sb.WriteString(s[i : i+n])
		}
		i += max(n, 1)
	}
	return sb.String()
}

// copyShort is an escaped path cut in its middle when it is long: a refusal
// names two paths in one sentence that must fit beside the keys. The
// mapping above it shows every path whole.
func copyShort(p string) string {
	r := []rune(files.Escape(p))
	if len(r) <= 64 {
		return string(r)
	}
	return string(r[:24]) + "…" + string(r[len(r)-36:])
}

// copySkippedShown is how many skipped entries of one source the job lists
// by name; the rest are counted. A directory of devices must not push the
// other sources' results out of the job's bounded output.
const copySkippedShown = 20

// copySetEngine is what the set job asks of the daemon: one archive read.
type copySetEngine interface {
	CopyFromContainer(ctx context.Context, id, path string) (engine.Archive, error)
}

// startCopySet is the set job (MK6–MK10): the new folder, then one archive
// request and one extraction per source, in mark order. Its title, target
// and output name paths and counts only.
func (m *Model) startCopySet(cp *copyForm, folder string) int {
	eng, readOnly := m.eng, m.readOnly
	name, id := files.Escape(cp.containerName), cp.containerID
	sources := append([]copySetSource(nil), cp.sources...)
	left := append([]copySetLeft(nil), cp.left...)
	count := files.Plural(len(sources), "path", "paths")
	jobID := m.startJob("copy out of "+count, name+": "+count, func(ctx context.Context, r *jobs.Run) error {
		return runCopySet(ctx, r, eng, copySetJob{container: name, id: id, folder: folder, sources: sources, left: left, readOnly: readOnly})
	})
	m.jobSel = jobID
	m.setStatus(toneAccent, "started: copy out of "+count+" from "+name+" into the new folder "+esc(folder))
	return jobID
}

type copySetJob struct {
	container string // escaped
	id        string
	folder    string
	sources   []copySetSource
	left      []copySetLeft
	readOnly  bool
}

// runCopySet is the set job's body. A failed source removes what it wrote
// and the loop goes on; a cancelled one removes what it wrote and the loop
// stops. The job succeeds when a source was kept and nothing stopped it,
// is Cancelled when the cancel stopped it, and fails when nothing was kept.
func runCopySet(ctx context.Context, r *jobs.Run, eng copySetEngine, j copySetJob) error {
	n := len(j.sources)
	folder := esc(j.folder)
	r.Logf("from %s — %s, one archive request each, in the order marked", j.container, files.Plural(n, "path", "paths"))
	r.Logf("to the new folder %s", folder)
	for _, l := range j.left {
		r.Logf("left out %s: %s", files.Escape(l.path), l.why)
	}
	r.Status("making the folder")
	if err := os.Mkdir(j.folder, 0o755); err != nil {
		r.Logf("nothing was written on this machine, and nothing was asked of the daemon")
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s already exists: nothing is replaced, and nothing was written", folder)
		}
		return fmt.Errorf("the folder could not be made — %s: nothing was written", copyErrText(err))
	}

	var (
		total      transfer.Tree // of the sources kept; its Skipped stays empty
		skipped    int           // entries skipped, over the sources kept
		kept       int
		failed     int
		firstErr   error
		firstSrc   string
		leftover   int // sources whose partial tree could not be removed
		stopped    bool
		notStarted []string
		last       time.Time
	)
	status := func(i int, t transfer.Tree) string {
		s := fmt.Sprintf("source %d of %d · wrote %s · %s", i+1, n, humanBytes(total.Bytes+t.Bytes), files.Plural(total.Entries+t.Entries, "entry", "entries"))
		if failed > 0 {
			s += fmt.Sprintf(" · %d failed", failed)
		}
		return s
	}
	for i, src := range j.sources {
		if ctx.Err() != nil {
			stopped = true
			notStarted = append(notStarted, src.path)
			continue
		}
		shown := files.Escape(src.path)
		r.Status(status(i, transfer.Tree{}))
		dest, tree, err := copySetOne(ctx, eng, j.id, j.folder, src, func(t transfer.Tree) {
			if now := time.Now(); now.Sub(last) >= 100*time.Millisecond {
				last = now
				r.Status(status(i, t))
			}
		})
		removed := "nothing of it was written"
		if tree.Removed > 0 {
			removed = fmt.Sprintf("removed what it wrote (%s)", files.Plural(tree.Removed, "path", "paths"))
			// Said only when it is so: what the extractor made and could
			// not remove again is still there, and is named.
			if _, lerr := os.Lstat(dest); err != nil && !errors.Is(lerr, fs.ErrNotExist) {
				leftover++
				removed = "what it wrote could not all be removed: " + esc(dest) + " is left, incomplete"
			}
		}
		switch {
		case err == nil:
			kept++
			total.Entries += tree.Entries
			total.Files += tree.Files
			total.Dirs += tree.Dirs
			total.Links += tree.Links
			total.Bytes += tree.Bytes
			skipped += len(tree.Skipped)
			r.Logf("copied %s to %s — %s, %s", shown, esc(dest), humanBytes(tree.Bytes), copyWords(tree))
			for k, s := range tree.Skipped {
				if k == copySkippedShown {
					r.Logf("skipped %d more of %s, not listed: each %s", len(tree.Skipped)-k, shown, "is not a regular file, directory or symlink")
					break
				}
				r.Logf("skipped %s", copyVisible(s))
			}
		case ctx.Err() != nil && errors.Is(err, ctx.Err()):
			// Stopped by the cancel. A source that failed for a reason of
			// its own while the cancel arrived keeps that reason, below.
			stopped = true
			r.Logf("cancelled %s: %s", shown, removed)
		default:
			failed++
			if firstErr == nil {
				firstErr, firstSrc = err, shown
			}
			r.Logf("failed %s: %s; %s", shown, copyErrText(err), removed)
		}
	}

	for _, p := range notStarted {
		r.Logf("not started %s: the job was cancelled", files.Escape(p))
	}
	said := "nothing was changed on the daemon: its archives were only read (GET)"
	if j.readOnly {
		said += ", as read-only mode allows"
	}
	if kept == 0 {
		// The folder holds nothing of ours. Remove takes an empty folder
		// only: one that still holds something is left and named.
		if err := os.Remove(j.folder); err != nil {
			r.Logf("the folder %s was left: %s", folder, copyErrText(err))
		} else {
			r.Logf("removed the new folder %s: no source was kept", folder)
		}
		r.Logf("kept 0 of %s; %d failed", files.Plural(n, "source", "sources"), failed)
		r.Logf("%s", said)
		r.Status(fmt.Sprintf("kept 0 of %d · nothing of the copy is on this machine", n))
		if leftover > 0 {
			r.Status(fmt.Sprintf("kept 0 of %d · %s could not be removed", n, files.Plural(leftover, "incomplete source", "incomplete sources")))
		}
		if stopped {
			return ctx.Err()
		}
		return fmt.Errorf("no source was copied; the first failure, %s: %s", firstSrc, copyErrText(firstErr))
	}
	sum := fmt.Sprintf("kept %d of %s in %s — %s, %s", kept, files.Plural(n, "source", "sources"), folder, humanBytes(total.Bytes), copyWords(total))
	if skipped > 0 {
		sum += fmt.Sprintf(", %d skipped", skipped)
	}
	if failed > 0 {
		sum += fmt.Sprintf("; %d failed", failed)
		if leftover == 0 {
			sum += " and left nothing"
		}
	}
	if stopped {
		sum += fmt.Sprintf("; cancelled with %d not copied", n-kept-failed)
	}
	if leftover > 0 {
		sum += fmt.Sprintf("; %s could not be removed and %s named above", files.Plural(leftover, "incomplete source", "incomplete sources"), map[bool]string{true: "is", false: "are"}[leftover == 1])
	}
	r.Logf("%s", sum)
	r.Logf("%s", said)
	end := fmt.Sprintf("kept %d of %d · %s · %s", kept, n, humanBytes(total.Bytes), files.Plural(total.Entries, "entry", "entries"))
	if failed > 0 {
		end += fmt.Sprintf(" · %d failed", failed)
	}
	r.Status(end)
	if stopped {
		return ctx.Err() // Cancelled: the sources listed as copied are kept
	}
	return nil
}

// copySetOne copies one source of a set: the request, the check of what the
// daemon answered for, and the extraction at folder/base. What it wrote is
// gone again when it returns an error (transfer.Extract).
func copySetOne(ctx context.Context, eng copySetEngine, id, folder string, src copySetSource, prog transfer.Progress) (string, transfer.Tree, error) {
	dest, err := copySetDest(folder, src.base)
	if err != nil {
		return "", transfer.Tree{}, err
	}
	a, err := eng.CopyFromContainer(ctx, id, src.path)
	if err != nil {
		return dest, transfer.Tree{}, err
	}
	defer a.Content.Close()
	if a.Stat.Name != src.base {
		return dest, transfer.Tree{}, fmt.Errorf("the daemon answered for %s, not %s", files.Escape(a.Stat.Name), files.Escape(src.base))
	}
	tree, err := transfer.Extract(ctx, a.Content, dest, prog)
	return dest, tree, err
}

// ---- drawing ------------------------------------------------------------------------

// copySetBody lays out the set form so that it fits the terminal: the
// container, the daemon, the count and the folder field on top; the error
// and the keys at the bottom; and between them a window on the mapping —
// every source beside the path it will be written at — the paths left out,
// and the rules. PgUp and PgDn move the window.
func (m *Model) copySetBody(d *dialog, w, maxBody int) (string, []string) {
	const title = "Copy the marked paths out of the container"
	st := m.st
	cp := d.cp
	var head []string
	kv := func(k, v string, t tone) {
		for i, part := range wrapLine(v, max(w-11, 10)) {
			label := "           "
			if i == 0 {
				label = st.tone(toneDim, fit(k, 10)) + " "
			}
			head = append(head, label+st.tone(t, part))
		}
	}
	kv("container", files.Escape(cp.containerName)+"  ("+escID(cp.containerID)+")", toneNormal)
	head = append(head, m.daemonLines(w, true)...)
	count := files.Plural(len(cp.sources), "marked path", "marked paths") + " to copy"
	if len(cp.left) > 0 {
		count += " · " + fmt.Sprint(len(cp.left)) + " left out"
	}
	kv("paths", count, toneNormal)

	f := &d.fields[0]
	f.rows[0].Width = max(w-4, 10)
	head = append(head, "", f.label)
	m.recordDialogRow(len(head), hitFormRow, 0, 0, "")
	head = append(head, escInput(f.rows[0].View()))
	folder := ""
	switch abs, err := m.copyLocal(d.formText()); {
	case strings.TrimSpace(d.formText()) == "":
		head = append(head, st.tone(toneDim, "  name a folder that does not exist: the copy creates it"))
	case err != nil:
		head = append(head, st.tone(toneWarn, "  "+capitalise(esc(err.Error()))+"."))
	default:
		folder = abs
		head = append(head, fit("  "+st.tone(toneDim, "will create")+" "+st.dialogTitle.Render(esc(abs)), w))
	}

	// The middle: the mapping, what is left out, the rules.
	var mid []string
	for _, s := range cp.sources {
		dest := "<the folder>/" + files.Escape(s.base)
		if folder != "" {
			dest = esc(filepath.Join(folder, s.base))
		}
		from := files.Escape(s.path)
		if one := "  " + from + "  →  " + dest; ansi.StringWidth(one) <= w {
			mid = append(mid, "  "+from+st.tone(toneDim, "  →  ")+st.dialogTitle.Render(dest))
		} else {
			for _, part := range wrapLine(from, max(w-2, 10)) {
				mid = append(mid, "  "+part)
			}
			for i, part := range wrapLine(dest, max(w-6, 10)) {
				lead := "      "
				if i == 0 {
					lead = st.tone(toneDim, "    → ")
				}
				mid = append(mid, lead+st.dialogTitle.Render(part))
			}
		}
		if s.note != "" {
			for _, part := range wrapWords(s.note, max(w-6, 10)) {
				mid = append(mid, st.tone(toneDim, "      "+part))
			}
		}
	}
	if len(cp.left) > 0 {
		if len(mid) > 0 {
			mid = append(mid, "")
		}
		mid = append(mid, st.tone(toneWarn, "Left out — not copied, and nothing is asked of the daemon for them:"))
		for _, l := range cp.left {
			for i, part := range wrapLine(files.Escape(l.path)+" — "+l.why, max(w-4, 10)) {
				lead := "    "
				if i == 0 {
					lead = "  ✗ "
				}
				mid = append(mid, st.tone(toneWarn, lead+part))
			}
		}
	}
	mid = append(mid, "")
	mid = append(mid, bullets(st, "•", toneDim, []string{
		"The folder is created by the copy and must not exist; its parent must. Each path is written inside it under its own name. Nothing else on this machine is written, and nothing is replaced.",
		"One archive is read per path (GET), in the order marked, and nothing in the container changes. Contents and modes are copied, not ownership: what is written is yours. Symlinks are copied as links and never followed; devices, FIFOs and sockets are skipped and listed.",
		"A path that fails removes what it wrote, and the others are still copied. Cancelling stops the path being read and removes it; the paths already copied are kept. The folder is removed only when nothing was kept.",
	}, w)...)

	// What stays put at the bottom.
	var tail []string
	why := d.formErr
	if why == "" {
		why = cp.copySetRefusal() // said as soon as the form opens, not only on Enter
	}
	if why != "" {
		// At most four lines: the keys beneath it must stay on screen
		// whatever a path's length (a refusal's own paths are cut short).
		lines := bullets(st, "✗", toneBad, []string{why}, w)
		if len(lines) > 4 {
			lines = append(lines[:3], st.tone(toneBad, "  … the paths are listed above"))
		}
		tail = append(tail, lines...)
	}
	verb := "copy " + files.Plural(len(cp.sources), "path", "paths")

	room := max(maxBody-len(head)-1-len(tail)-2, 1)
	cp.mapPage = room
	body := append(append([]string{}, head...), "")
	if len(mid) <= room {
		cp.mapOff = 0
		body = append(body, mid...)
		body = append(body, "")
		body = append(body, tail...)
		return title, append(body, m.hints("Enter", verb, "Esc", "cancel"))
	}
	cp.mapOff = clamp(cp.mapOff, 0, len(mid)-room)
	body = append(body, mid[cp.mapOff:cp.mapOff+room]...)
	body = append(body, st.tone(toneDim, fmt.Sprintf("  lines %d–%d of %d · PgUp PgDn show the rest", cp.mapOff+1, cp.mapOff+room, len(mid))))
	body = append(body, tail...)
	return title, append(body, m.hints("Enter", verb, "PgUp PgDn", "scroll", "Esc", "cancel"))
}
