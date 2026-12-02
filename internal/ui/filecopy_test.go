package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/fakeengine"
	"github.com/fardani235/docker-desk/internal/files"
	"github.com/fardani235/docker-desk/internal/jobs"
	"github.com/fardani235/docker-desk/internal/plan"
	"github.com/fardani235/docker-desk/internal/session"
)

// The Files view's C: copy one path to a container on another daemon of the
// session (openspec change copy-file-between-daemons, tasks 4.1–4.5).

const (
	fcSource    = "shop-web-1" // the demo's container, with DemoContainerFiles
	fcTarget    = "stage-web"  // the container on beta
	fcState     = "/var/lib/nginx/state.db"
	archivePath = `^/containers/[^/]+/archive$`
)

type fileCopyBench struct {
	*multiBench
	beta   *fakeengine.Server
	target *session.Member
}

func fcBig() []byte {
	b := make([]byte, 1<<20)
	for i := range b {
		b[i] = byte(i * 7)
	}
	return b
}

// newFileCopyBench is a desk focused on the demo daemon with a second
// connected daemon "beta", whose container stage-web has /srv/data, an
// assets directory with two files, and a file that is not a directory.
func newFileCopyBench(t *testing.T, o benchOpts) *fileCopyBench {
	t.Helper()
	b := &fileCopyBench{multiBench: newMultiBench(t, o)}
	b.srv.SeedFiles(fcSource, fakeengine.FileSpec{Path: "/var/lib/nginx/big.bin", Mode: 0o644, Content: fcBig()})
	b.beta = b.daemon("beta", func(s *fakeengine.Server) {
		s.AddContainer(fakeengine.ContainerSpec{Name: fcTarget, Image: "app:1"})
		s.AddContainer(fakeengine.ContainerSpec{Name: "stage-db", Image: "app:1"})
		s.SeedFiles(fcTarget,
			fakeengine.FileSpec{Path: "/srv/data", Mode: fs.ModeDir | 0o755},
			fakeengine.FileSpec{Path: "/srv/data/a-file", Mode: 0o644, Content: []byte("x")},
			fakeengine.FileSpec{Path: "/etc/nginx", Mode: fs.ModeDir | 0o755},
			fakeengine.FileSpec{Path: "/etc/nginx/nginx.conf", Mode: 0o644, Content: []byte("old\n")},
			fakeengine.FileSpec{Path: "/etc/nginx/keep.conf", Mode: 0o644, Content: []byte("keep\n")},
		)
	})
	b.target = b.add("beta", b.beta)
	return b
}

// filesRootRow is the container's root as a row; filesRowFor is any path.
var filesRootRow = files.Row{Node: &files.Node{Path: "/"}}

func filesRowFor(p string) files.Row { return files.Row{Node: &files.Node{Path: p}} }

func mustStat(t *testing.T, b *fileCopyBench, p string) engine.PathStat {
	t.Helper()
	st, err := b.eng.StatContainerPath(context.Background(), b.srv.ContainerID(fcSource), p)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func st2dir() engine.PathStat { return engine.PathStat{Name: "data", Mode: fs.ModeDir | 0o755} }

func (b *fileCopyBench) gets() int { return b.srv.CountRequests(http.MethodGet, archivePath) }
func (b *fileCopyBench) puts() int { return b.beta.CountRequests(http.MethodPut, archivePath) }

// at opens the Files view on the source container and highlights a path.
func (b *fileCopyBench) at(p string) {
	b.t.Helper()
	if !b.m.fs.open {
		b.openFilesOn(KindContainers, fcSource)
		b.until("the change list", func() bool { return b.m.fs.chgRead })
	}
	b.filesGo(p)
}

// chooser presses C on a path and waits for the daemon chooser.
func (b *fileCopyBench) chooser(p string) *dialog {
	b.t.Helper()
	if !b.m.fs.open {
		b.at(fcState)
	}
	if v, _ := b.m.filesView(); v.Has(p) {
		b.at(p)
		b.keys("C")
	} else {
		// A path the change list does not name is not a row until the
		// image's archive is read: the handler is given the row itself.
		row := filesRowFor(p)
		b.m.onFilesCopyRemoteKey(&row)
	}
	if b.m.dlg == nil || b.m.dlg.kind != dlgPicker {
		b.t.Fatalf("C on %s opened no chooser: status %q\n%s", p, b.m.status.text, b.screen())
	}
	return b.m.dlg
}

// form chooses beta and then the container name, and waits for the
// destination form.
func (b *fileCopyBench) form(p, container string) *dialog {
	b.t.Helper()
	b.chooser(p)
	b.keys("enter")
	b.until("the container chooser", func() bool {
		return b.m.dlg != nil && b.m.dlg.kind == dlgPicker && strings.Contains(b.m.dlg.pickTitle, "a container on")
	})
	for i, it := range b.m.dlg.items {
		if it.label == container {
			b.m.dlg.pickSel = i
		}
	}
	b.keys("enter")
	if b.m.dlg == nil || b.m.dlg.kind != dlgForm || b.m.dlg.form != formCopyRemote {
		b.t.Fatalf("no destination form:\n%s", b.screen())
	}
	return b.m.dlg
}

// dest replaces the form's text and submits it.
func (b *fileCopyBench) dest(p string) {
	b.t.Helper()
	in := &b.m.dlg.fields[0].rows[0]
	in.SetValue(p)
	in.CursorEnd()
	b.keys("enter")
	b.until("the form's answer", func() bool { return b.m.dlg == nil || !b.m.dlg.formBusy })
}

// confirmation drives C to the typed confirmation for from → to on stage-web.
func (b *fileCopyBench) confirmation(from, to string) *dialog {
	b.t.Helper()
	b.form(from, fcTarget)
	b.dest(to)
	if b.m.dlg == nil || b.m.dlg.kind != dlgPlan {
		b.t.Fatalf("no confirmation for %s → %s:\n%s", from, to, b.screen())
	}
	return b.m.dlg
}

func (b *fileCopyBench) job() jobs.Job {
	b.t.Helper()
	var out jobs.Job
	b.until("the copy job to end", func() bool {
		for _, j := range b.m.jobs.List() {
			if j.Title == "copy file between daemons" && j.State.Finished() {
				out, _ = b.m.jobs.Get(j.ID)
				return true
			}
		}
		return false
	})
	return out
}

func (b *fileCopyBench) quiet(when string) {
	b.t.Helper()
	if n := b.gets() + b.puts() + len(b.srv.Mutations()) + len(b.beta.Mutations()); n != 0 {
		b.t.Fatalf("%s: archive requests or mutations were sent: %v / %v", when, b.srv.Requests(), b.beta.Requests())
	}
}

// ---- 4.1 the key and its refusals ---------------------------------------------------

func TestCopyFileKeyOpensTheChooserAndSendsNothing(t *testing.T) {
	b := newFileCopyBench(t, benchOpts{})
	gamma := b.daemon("gamma", nil)
	down := b.add("gamma", gamma)
	gamma.Stop()
	b.until("gamma to be seen down", func() bool { return down.State() != session.Connected })
	b.at(fcState)
	b.settle()
	b.srv.ResetRequests()
	b.beta.ResetRequests()

	d := b.chooser(fcState)
	if len(b.srv.Requests()) != 0 || len(b.beta.Requests()) != 0 {
		t.Fatalf("the chooser sent requests: %v / %v", b.srv.Requests(), b.beta.Requests())
	}
	if len(d.items) != 2 || d.items[0].id != b.target.Key() || d.items[0].disabled || !d.items[1].disabled || d.items[1].id != down.Key() {
		t.Fatalf("items %+v", d.items)
	}
	s := b.screen()
	for _, want := range []string{
		"Copy path to another daemon", "Copy shop-web-1:" + fcState + " from this daemon to a container on:",
		"beta", b.beta.Host(), "Docker " + fakeengine.EngineVersion, "engine beta", "gamma", "unusable", "list its containers",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("the chooser lacks %q:\n%s", want, s)
		}
	}
	// A disconnected member is listed with its reason and cannot be chosen.
	b.keys("down")
	if s = b.screen(); !strings.Contains(s, "cannot be chosen — not connected") || !strings.Contains(s, "Enter does nothing on this one") {
		t.Fatalf("the unusable member:\n%s", s)
	}
	b.keys("enter")
	if b.m.dlg == nil || b.m.dlg.kind != dlgPicker || b.m.preparing || len(b.beta.Requests()) != 0 {
		t.Fatalf("Enter chose an unusable member:\n%s", b.screen())
	}
	b.keys("esc")
	if b.m.dlg != nil || !b.m.fs.open || b.m.fs.cursor != fcState {
		t.Fatal("Esc did not return to the tree as it was")
	}
}

func TestCopyFileKeyRefusals(t *testing.T) {
	b := newFileCopyBench(t, benchOpts{})
	refused := func(when string, wants ...string) {
		t.Helper()
		if b.m.dlg != nil {
			t.Fatalf("%s: a dialog opened:\n%s", when, b.screen())
		}
		for _, w := range append(wants, "Nothing was sent") {
			if !strings.Contains(b.m.status.text, w) {
				t.Fatalf("%s: status %q lacks %q", when, b.m.status.text, w)
			}
		}
	}
	b.at(fcState)
	b.srv.ResetRequests()
	b.beta.ResetRequests()

	// A marked set: one path at a time.
	b.keys(" ")
	b.filesGo("/etc/nginx/nginx.conf")
	b.keys(" ")
	b.filesGo("/etc/nginx")
	b.keys(" ")
	b.keys("C")
	refused("three marks", "takes one path at a time", "3 paths are marked", "the set is not copied")
	for _, p := range []string{"/etc/nginx", "/etc/nginx/nginx.conf", fcState} {
		b.filesGo(p)
		b.keys(" ")
	}
	if b.m.fs.marks.len() != 0 {
		t.Fatal("the marks were not cleared")
	}

	// A path the container deleted (drawn once the image's tree is read).
	b.filesGo("/etc/nginx") // a directory: Enter there reads the image's archive
	b.readArchive()
	b.srv.ResetRequests()
	b.filesGo("/tmp/seed")
	b.keys("C")
	refused("a deleted path", "/tmp/seed was deleted by the container: there is nothing to copy")

	// The root row.
	b.m.onFilesCopyRemoteKey(&filesRootRow)
	refused("the root", "not its whole root")
	b.quiet("the refusals")

	// An image: the copy is between containers.
	b.keys("esc")
	b.openFilesOn(KindImages, "nginx:1.27")
	b.keys("C")
	refused("an image", "between containers on two daemons", "a copy needs a container")
	b.keys("esc")
	if len(b.beta.Requests()) != 0 {
		t.Fatalf("a refusal asked the other daemon: %v", b.beta.Requests())
	}
}

func TestCopyFileNeedsASecondConnectedDaemon(t *testing.T) {
	b := &fileCopyBench{multiBench: newMultiBench(t, benchOpts{})}
	b.at(fcState)
	b.srv.ResetRequests()
	b.keys("C")
	st := b.m.status.text
	if b.m.dlg != nil || !strings.Contains(st, "needs a second connected daemon: this session has only this daemon") ||
		!strings.Contains(st, keyDaemons+" opens the picker") || !strings.Contains(st, "Nothing was sent") {
		t.Fatalf("status %q, dialog %v", st, b.m.dlg != nil)
	}
	if n := len(b.srv.Requests()); n != 0 {
		t.Fatalf("requests were sent: %v", b.srv.Requests())
	}
	// A second member that is not connected does not make a destination.
	b.keys("esc")
	beta := b.daemon("beta", nil)
	mem := b.add("beta", beta)
	beta.Stop()
	b.until("beta to be seen down", func() bool { return mem.State() != session.Connected })
	b.at(fcState)
	b.keys("C")
	if b.m.dlg != nil || !strings.Contains(b.m.status.text, "no other daemon of this session is connected") {
		t.Fatalf("status %q, dialog %v", b.m.status.text, b.m.dlg != nil)
	}
}

func TestCopyFileReadOnly(t *testing.T) {
	b := newFileCopyBench(t, benchOpts{readOnly: true})
	b.at(fcState)
	b.settle()
	b.srv.ResetRequests()
	b.beta.ResetRequests()
	b.keys("C")
	if b.m.dlg != nil {
		t.Fatalf("read-only opened a dialog:\n%s", b.screen())
	}
	if !strings.Contains(b.m.status.text, "Read-only mode") || !strings.Contains(b.m.status.text, "Nothing was sent to either daemon") {
		t.Fatalf("status %q", b.m.status.text)
	}
	if len(b.srv.Requests()) != 0 || len(b.beta.Requests()) != 0 {
		t.Fatalf("read-only sent %v / %v", b.srv.Requests(), b.beta.Requests())
	}
	// The footer does not offer it, and the help says why.
	lines := b.screenLines()
	if foot := lines[len(lines)-1]; strings.Contains(foot, "copy to daemon") || strings.Contains(foot, "i copy in") {
		t.Fatalf("the read-only footer: %q", foot)
	}
	if help := ansi.Strip(strings.Join(b.m.helpLines(120), "\n")); !strings.Contains(help, "copy the highlighted path to another daemon — refused in read-only mode") {
		t.Fatal("the read-only help does not say C is refused")
	}
	// A plan that reached the model another way is still not run.
	st := mustStat(t, b, fcState)
	p, err := plan.CopyFileBetween(
		plan.FileCopySource{Daemon: copyDaemon(b.m.cur), ContainerID: b.srv.ContainerID(fcSource), ContainerName: fcSource, Path: fcState, Stat: st},
		plan.FileCopyDestination{Daemon: copyDaemon(b.target), ContainerID: b.beta.ContainerID(fcTarget), ContainerName: fcTarget, Path: "/srv/data/state.db",
			Parent: st2dir()})
	if err != nil || !p.Runnable() {
		t.Fatal(err, p.Blockers)
	}
	b.srv.ResetRequests()
	if id := b.m.runPlan(p); id != 0 || !strings.Contains(b.m.status.text, "Read-only mode") {
		t.Fatalf("read-only started job %d: %q", id, b.m.status.text)
	}
	if lp := b.m.livePlan(p); lp.Runnable() {
		t.Fatal("a file copy is runnable in read-only mode")
	}
	b.quiet("read-only")
}

// ---- 4.2 the three answers and the form's refusals ----------------------------------

func TestCopyFileChoosingTheDestination(t *testing.T) {
	b := newFileCopyBench(t, benchOpts{})
	b.chooser(fcState)
	b.srv.ResetRequests()
	b.beta.ResetRequests()
	b.keys("enter")
	b.until("the container chooser", func() bool { return b.m.dlg != nil && b.m.dlg.kind == dlgPicker && len(b.m.dlg.items) == 2 })
	// One read of the target's container list, and nothing else anywhere.
	if got := b.beta.Requests(); len(got) != 1 || got[0].Method != http.MethodGet || !strings.HasSuffix(got[0].Path, "/containers/json") {
		t.Fatalf("the target received %v", got)
	}
	if len(b.srv.Requests()) != 0 {
		t.Fatalf("the source received %v", b.srv.Requests())
	}
	s := b.dialogText()
	for _, want := range []string{"Copy path to a container on beta", "into a container on beta (" + b.beta.Host() + ")", fcTarget, "stage-db", "image app:1", "name the destination path"} {
		if !strings.Contains(s, want) {
			t.Errorf("the container chooser lacks %q:\n%s", want, s)
		}
	}
	// It lists the target's containers: the focused daemon's own line,
	// which every other chooser has, is not drawn above them.
	if strings.Contains(s, "daemon "+b.srv.Host()) {
		t.Fatalf("the container chooser names the source as its daemon:\n%s", s)
	}
	b.keys("esc")

	// The form: filled with the source path, the container named, and
	// still nothing sent.
	b.beta.ResetRequests()
	d := b.form(fcState, fcTarget)
	if d.formText() != fcState || d.cr.dstContainerName != fcTarget || d.cr.dstContainerID != b.beta.ContainerID(fcTarget) || d.cr.dstKey != b.target.Key() {
		t.Fatalf("form %+v text %q", d.cr, d.formText())
	}
	text := b.dialogText()
	for _, want := range []string{
		"Copy path to another daemon", "from " + b.m.cur.Name(), "container shop-web-1", "path " + fcState,
		"to beta " + b.beta.Host(), "container stage-web", "Destination path",
		"The path is the destination itself", "its parent must already exist in the target container",
		"same names are replaced; other files there are left alone", "no file is written on this machine", "Nothing has been sent yet",
		"Enter read both daemons, then confirm",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the form lacks %q:\n%s", want, text)
		}
	}
	b.quiet("opening the form")
	b.keys("esc")
	if b.m.dlg != nil || !b.m.fs.open {
		t.Fatal("Esc did not close the form")
	}
}

func TestCopyFileFormRefusals(t *testing.T) {
	b := newFileCopyBench(t, benchOpts{})
	b.form(fcState, fcTarget)
	b.srv.ResetRequests()
	b.beta.ResetRequests()
	for _, tc := range []struct {
		dest  string
		wants []string
		reads bool // the refusal came from the target's answers
	}{
		{"state.db", []string{"must be absolute (start with /)"}, false},
		{"", []string{"must be absolute"}, false},
		{"/", []string{"the container's root cannot be replaced"}, false},
		{"/srv/..", []string{"the container's root cannot be replaced"}, false},
		// (A control character cannot be typed into the field at all: the
		// input drops it. One that draws nothing and reorders can be pasted.)
		{"/srv/data/a\u202eb", []string{`The destination's name, a\u202eb, holds a control or invisible character`, "the confirmation asks you to type that name, and it cannot ask for this one"}, false},
		{"/srv/none/state.db", []string{"The target daemon answers that /srv/none does not exist in stage-web", "the destination's parent must already exist"}, true},
		{"/srv/data/a-file/state.db", []string{"/srv/data/a-file is a file in stage-web, not a directory"}, true},
	} {
		b.dest(tc.dest)
		d := b.m.dlg
		if d == nil || d.kind != dlgForm || d.formBusy {
			t.Fatalf("%q: the form did not stay open:\n%s", tc.dest, b.screen())
		}
		for _, w := range append(tc.wants, "Nothing was sent") {
			if !strings.Contains(d.formErr, w) {
				t.Errorf("%q: the form says %q, lacks %q", tc.dest, d.formErr, w)
			}
		}
		if strings.ContainsAny(d.formErr, "\u202e") {
			t.Errorf("%q: the refusal carries the character raw", tc.dest)
		}
		if !tc.reads && len(b.srv.Requests())+len(b.beta.Requests()) != 0 {
			t.Fatalf("%q sent requests: %v / %v", tc.dest, b.srv.Requests(), b.beta.Requests())
		}
		b.quiet(tc.dest)
		if len(b.m.jobs.List()) != 0 {
			t.Fatalf("%q started a job", tc.dest)
		}
	}
	// The refusal is drawn, and the form can be corrected.
	b.see("is a file in stage-web, not a directory")
	b.srv.ResetRequests()
	b.beta.ResetRequests()
	b.dest("/srv/data/state.db")
	if b.m.dlg == nil || b.m.dlg.kind != dlgPlan || !b.m.dlg.plan.Runnable() {
		t.Fatalf("a corrected path opened no confirmation:\n%s", b.screen())
	}
	// The four reads, and nothing else: the source's stat, the target
	// container, the destination's parent and the destination.
	src, dst := b.srv.Requests(), b.beta.Requests()
	if len(src) != 1 || b.srv.CountRequests(http.MethodHead, archivePath) != 1 || len(dst) != 3 ||
		b.beta.CountRequests(http.MethodHead, archivePath) != 2 || b.beta.CountRequests(http.MethodGet, `^/containers/[^/]+/json$`) != 1 {
		t.Fatalf("the reads: %v / %v", src, dst)
	}
	b.quiet("building the confirmation")
}

func TestCopyFileGoneBeforeTheConfirmation(t *testing.T) {
	// The target container is removed after it was chosen: the dialog says
	// so and offers no way to proceed.
	b := newFileCopyBench(t, benchOpts{})
	b.form(fcState, fcTarget)
	b.beta.RemoveContainer(fcTarget)
	b.dest("/srv/data/state.db")
	if b.m.dlg == nil || b.m.dlg.kind != dlgPlan {
		t.Fatalf("no dialog:\n%s", b.screen())
	}
	s := b.dialogText()
	if b.m.dlg.plan.Runnable() || !strings.Contains(s, "REFUSED") || !strings.Contains(s, "The container is gone: beta no longer has stage-web") || strings.Contains(s, "press Enter to proceed") {
		t.Fatalf("a container that is gone:\n%s", s)
	}
	b.typeText("state.db")
	b.keys("y", "enter")
	if b.m.dlg != nil || len(b.m.jobs.List()) != 0 {
		t.Fatal("the refusal was not dismissed, or a job started")
	}
	b.quiet("a container that is gone")

	// The source path is gone: the form says so.
	b2 := newFileCopyBench(t, benchOpts{})
	b2.form(fcState, fcTarget)
	b2.srv.FailNext(http.MethodHead, archivePath, 404, "", 1)
	b2.dest("/srv/data/state.db")
	if d := b2.m.dlg; d == nil || d.kind != dlgForm || !strings.Contains(d.formErr, "The source, shop-web-1:"+fcState+", no longer exists on its daemon") {
		t.Fatalf("a source that is gone: %q", b2.m.dlg.formErr)
	}

	// The target daemon cannot be read: the dialog says so, blocked.
	b3 := newFileCopyBench(t, benchOpts{})
	b3.form(fcState, fcTarget)
	b3.beta.FailNext(http.MethodGet, `^/containers/[^/]+/json$`, 500, "graph driver is locked\x1b[2J", 1)
	b3.dest("/srv/data/state.db")
	s = b3.dialogText()
	if b3.m.dlg == nil || b3.m.dlg.kind != dlgPlan || b3.m.dlg.plan.Runnable() || !strings.Contains(s, "REFUSED") || !strings.Contains(s, "could not be read") ||
		!strings.Contains(s, `graph driver is locked\x1b[2J`) {
		t.Fatalf("an unreadable target:\n%s", s)
	}
}

func TestCopyFileSessionChangesUnderTheDialogs(t *testing.T) {
	// The chosen daemon is removed while the confirmation is open.
	b := newFileCopyBench(t, benchOpts{})
	b.confirmation(fcState, "/srv/data/state.db")
	b.srv.ResetRequests()
	b.beta.ResetRequests()
	if _, err := b.m.sess.Remove(b.target.ID()); err != nil {
		t.Fatal(err)
	}
	s := b.dialogText()
	if !strings.Contains(s, "REFUSED") || !strings.Contains(s, "The target is gone") || !strings.Contains(s, "no longer in this session") || strings.Contains(s, "press Enter to proceed") {
		t.Fatalf("after the target left:\n%s", s)
	}
	b.typeText("state.db")
	b.keys("y")
	if len(b.m.jobs.List()) != 0 || b.gets() != 0 {
		t.Fatal("a copy started for a target that is gone")
	}
	b.keys("enter")
	if b.m.dlg != nil || len(b.m.jobs.List()) != 0 {
		t.Fatal("the refusal was not dismissed, or a job started")
	}

	// A target that only lost its daemon blocks the same way.
	b2 := newFileCopyBench(t, benchOpts{})
	b2.confirmation(fcState, "/srv/data/state.db")
	b2.beta.Stop()
	b2.until("beta to be seen down", func() bool { return b2.target.State() != session.Connected })
	if s := b2.dialogText(); !strings.Contains(s, "REFUSED") || !strings.Contains(s, "cannot receive a copy now") {
		t.Fatalf("after the target disconnected:\n%s", s)
	}
	b2.typeText("state.db")
	b2.keys("enter")
	if len(b2.m.jobs.List()) != 0 {
		t.Fatal("a copy started on a disconnected target")
	}

	// The daemon leaves while the form is open: Enter says so, in the form.
	b3 := newFileCopyBench(t, benchOpts{})
	b3.form(fcState, fcTarget)
	if _, err := b3.m.sess.Remove(b3.target.ID()); err != nil {
		t.Fatal(err)
	}
	b3.srv.ResetRequests()
	b3.dest("/srv/data/state.db")
	if d := b3.m.dlg; d == nil || d.kind != dlgForm || !strings.Contains(d.formErr, "no longer in this session") || len(b3.srv.Requests()) != 0 {
		t.Fatalf("after the daemon left the form:\n%s", b3.screen())
	}

	// A focus change drops the confirmation.
	b4 := newFileCopyBench(t, benchOpts{})
	b4.confirmation(fcState, "/srv/data/state.db")
	b4.exec(b4.m.focusMember(b4.target.ID()))
	b4.settle()
	if b4.m.dlg != nil || b4.m.cur != b4.target || b4.puts() != 0 {
		t.Fatalf("the dialog survived a focus change:\n%s", b4.screen())
	}
}

// ---- 4.3 the confirmation -----------------------------------------------------------

func TestCopyFileConfirmationNamesBothEnds(t *testing.T) {
	b := newFileCopyBench(t, benchOpts{width: 140, height: 60})
	d := b.confirmation(fcState, "/srv/data/state.db")
	s := b.dialogText()
	src := b.m.cur.Name()
	for _, want := range []string{
		"Copy path to another daemon",
		"from " + src + " " + b.srv.Host() + " (context default)",
		"container shop-web-1 (" + b.srv.ContainerID(fcSource)[:12] + ")",
		"path " + fcState,
		"source a file of 4.1 kB (4096 bytes)",
		"to beta " + b.beta.Host() + " (context beta)",
		"container stage-web (" + b.beta.ContainerID(fcTarget)[:12] + ")",
		"path /srv/data/state.db",
		"there nothing yet: it is created",
		"on " + src + " to stage-web:/srv/data/state.db on beta.",
		"/srv/data/state.db does not exist in stage-web: the file is created there",
		"no file is written on this machine",
		"Files with the same names there are replaced; other files are left alone",
		"Type state.db and press Enter to proceed",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("the confirmation lacks %q:\n%s", want, s)
		}
	}
	c := d.plan.FileCopy
	if d.plan.Tier != plan.TierTyped || d.plan.Word != "state.db" || !d.hasInput || c == nil || c.Target.Key != b.target.Key() || c.Source.Key != b.m.cur.Key() {
		t.Fatalf("plan %+v", c)
	}
	b.keys("esc")
	b.keys("esc")

	// A directory onto an existing directory: its type alone — no count, no
	// total — and the merge rule, with the name to type.
	d = b.confirmation("/etc/nginx", "/etc/nginx")
	s = b.dialogText()
	for _, want := range []string{
		"source a directory, with everything beneath it",
		"there a directory already: the copy merges into it — same names replaced, others left alone",
		"/etc/nginx already exists in stage-web as a directory: the copy merges into it. Files there with the same names are replaced; other files there are left alone.",
		"Type nginx and press Enter to proceed",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("a directory's confirmation lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "4096") || strings.Contains(s, "entries") && !strings.Contains(s, "reports the entries and bytes it actually sent") {
		t.Fatalf("a directory's confirmation claims a size or a count:\n%s", s)
	}
	b.keys("esc")
	b.keys("esc")

	// A symlink: its target too.
	b.srv.SeedFiles(fcSource, fakeengine.FileSpec{Path: "/var/lib/nginx/current", Mode: fs.ModeSymlink | 0o777, Link: "state.db"})
	b.confirmation("/var/lib/nginx/current", "/srv/data/current")
	if s = b.dialogText(); !strings.Contains(s, "source a symlink to state.db, sent as a link") || !strings.Contains(s, "Type current and press Enter") {
		t.Fatalf("a symlink's confirmation:\n%s", s)
	}
}

func TestCopyFileConfirmationIsTyped(t *testing.T) {
	b := newFileCopyBench(t, benchOpts{})
	b.confirmation(fcState, "/srv/data/copy.db")
	b.srv.ResetRequests()
	b.beta.ResetRequests()
	// Enter alone, y, the wrong word: nothing is sent and the dialog stays.
	b.keys("enter")
	if b.m.dlg == nil || !b.m.dlg.mismatch {
		t.Fatalf("Enter without the word:\n%s", b.screen())
	}
	b.keys("y")
	b.keys("enter")
	b.see("That is not \"copy.db\". Nothing was sent.")
	b.keys("backspace")
	b.typeText("state.db") // the source's name is not the word
	b.keys("enter")
	if b.m.dlg == nil || b.m.dlg.kind != dlgPlan || !b.m.dlg.mismatch || len(b.m.jobs.List()) != 0 {
		t.Fatalf("something started without the word:\n%s", b.screen())
	}
	if len(b.srv.Requests()) != 0 || len(b.beta.Requests()) != 0 {
		t.Fatalf("requests before the word: %v / %v", b.srv.Requests(), b.beta.Requests())
	}
	for range "state.db" {
		b.keys("backspace")
	}
	b.typeText("copy.db")
	b.keys("enter")
	if b.m.dlg != nil {
		t.Fatalf("the dialog stayed open:\n%s", b.screen())
	}
	if j := b.job(); j.State != jobs.Succeeded {
		t.Fatalf("job %+v\n%s", j, strings.Join(j.Log, "\n"))
	}
	if f, ok := b.beta.ContainerFile(fcTarget, "/srv/data/copy.db"); !ok || len(f.Content) != 4096 {
		t.Fatal("the file is not on the target under the destination's name")
	}
}

func TestCopyFileConfirmationMustBeReadFirst(t *testing.T) {
	// The destination form is filled in already: an Enter typed ahead of it
	// submits nothing.
	f := newFileCopyBench(t, benchOpts{})
	f.form(fcState, fcTarget)
	f.m.opts.ArmDelay = 300 * time.Millisecond
	f.m.dlg.openedAt = time.Now()
	f.beta.ResetRequests()
	f.keys("enter")
	if f.m.dlg == nil || f.m.dlg.kind != dlgForm || f.m.dlg.formBusy || len(f.beta.Requests()) != 0 {
		t.Fatal("the destination form accepted an Enter typed ahead of it")
	}

	b := newFileCopyBench(t, benchOpts{})
	b.confirmation(fcState, "/srv/data/state.db")
	b.m.opts.ArmDelay = 300 * time.Millisecond
	b.m.dlg.openedAt = time.Now()
	b.typeText("state.db")
	b.keys("enter")
	if b.m.dlg == nil || b.puts() != 0 || len(b.m.jobs.List()) != 0 {
		t.Fatal("the confirmation accepted input typed ahead of it")
	}
}

// At 80x24 the confirmation still shows both ends, the prompt and the keys.
func TestCopyFileConfirmationFitsTheMinimumTerminal(t *testing.T) {
	b := newFileCopyBench(t, benchOpts{width: 80, height: 24})
	b.confirmation(fcState, "/srv/data/state.db")
	b.assertFrameGeometry()
	s := b.screen()
	for _, want := range []string{"from", "to", "beta", "shop-web-1", "stage-web", fcState, "/srv/data/state.db", "Type state.db and press Enter", "Enter proceed", "Esc cancel"} {
		if !strings.Contains(s, want) {
			t.Errorf("at 80x24 the confirmation lacks %q:\n%s", want, s)
		}
	}
	b.keys("esc")
	b.form(fcState, fcTarget)
	b.assertFrameGeometry()
	b.see("Destination path", "Enter read both daemons")
}

// With the longest endpoint a unix socket allows and a long context name,
// the prompt, the input and both ends are on screen at every size.
func TestCopyFileConfirmationFitsLongEndpoints(t *testing.T) {
	dir, err := os.MkdirTemp("", "dd-a-daemon-with-a-very-long-socket-directory-name-for-the-copy-dialog-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	long := fakeengine.New()
	long.Name = "longhost"
	long.AddContainer(fakeengine.ContainerSpec{Name: fcTarget, Image: "app:1"})
	long.SeedFiles(fcTarget, fakeengine.FileSpec{Path: "/srv/data", Mode: fs.ModeDir | 0o755})
	if err := long.Start(dir + "/docker.sock"); err != nil {
		t.Skipf("this system refuses the long socket path: %v", err)
	}
	t.Cleanup(long.Close)
	const ctxName = "a-context-with-quite-a-long-name-of-its-own"
	for _, size := range [][2]int{{80, 24}, {100, 30}, {140, 40}} {
		b := &fileCopyBench{multiBench: newMultiBench(t, benchOpts{width: size[0], height: size[1]})}
		b.context(ctxName, long.Host())
		b.target = b.add(ctxName, nil)
		b.beta = long
		b.form(fcState, fcTarget)
		b.assertFrameGeometry()
		word := fmt.Sprintf("state-%d.db", size[0])
		b.dest("/srv/data/" + word)
		if b.m.dlg == nil || b.m.dlg.kind != dlgPlan {
			t.Fatalf("%dx%d: no confirmation:\n%s", size[0], size[1], b.screen())
		}
		b.assertFrameGeometry()
		lines, _, h := b.m.renderDialog()
		if h > b.m.height-2 {
			t.Fatalf("%dx%d: the dialog is %d lines, the terminal has %d:\n%s", size[0], size[1], h, b.m.height, ansi.Strip(strings.Join(lines, "\n")))
		}
		text := b.dialogText()
		for _, want := range []string{"Type " + word + " and press Enter to proceed", "Enter proceed", "Esc cancel", "shop-web-1", fcState, fcTarget, "/srv/data/" + word,
			"a file of 4.1 kB", "nothing yet: it is created"} {
			if !strings.Contains(text, want) {
				t.Errorf("%dx%d: the confirmation lacks %q:\n%s", size[0], size[1], want, text)
			}
		}
		// Both endpoints and both names are there in full, however they wrap.
		inner := clamp(b.m.width-4, 40, dialogMaxWidth) - 4
		var ident strings.Builder
		for _, line := range b.m.fileCopyIdent(b.m.dlg.plan, inner, b.m.height-6-10) {
			if w := ansi.StringWidth(line); w > inner {
				t.Fatalf("%dx%d: an identity line is %d cells, the dialog has %d: %q", size[0], size[1], w, inner, ansi.Strip(line))
			}
			text := ansi.Strip(line)
			if len(text) > 11 {
				text = text[:11] + strings.TrimSpace(text[11:])
			}
			ident.WriteString(strings.TrimSpace(text))
		}
		for _, want := range []string{long.Host(), b.srv.Host(), ctxName} {
			if !strings.Contains(ident.String(), want) {
				t.Errorf("%dx%d: the identity lacks %q in full: %q", size[0], size[1], want, ident.String())
			}
		}
		b.keys("pgdown", "pgdown", "pgup")
		b.assertFrameGeometry()
		b.typeText(word)
		b.keys("enter")
		if j := b.job(); j.State != jobs.Succeeded {
			t.Fatalf("%dx%d: job %v %q", size[0], size[1], j.State, j.Err)
		}
		if _, ok := long.ContainerFile(fcTarget, "/srv/data/"+word); !ok {
			t.Fatalf("%dx%d: the file did not arrive", size[0], size[1])
		}
	}
}

// ---- 4.4 the job --------------------------------------------------------------------

func TestCopyFileJobCopiesThePath(t *testing.T) {
	b := newFileCopyBench(t, benchOpts{})
	before := b.srv.ContainerFiles(fcSource, "/")
	b.confirmation(fcState, "/srv/data/state.db")
	b.srv.ResetRequests()
	b.beta.ResetRequests()
	b.typeText("state.db")
	b.keys("enter")
	srcName := b.m.cur.Name()
	if !strings.Contains(b.m.status.text, "started: copy file between daemons /srv/data/state.db on stage-web to beta from "+srcName) {
		t.Fatalf("status %q", b.m.status.text)
	}
	j := b.job()
	log := strings.Join(j.Log, "\n")
	if j.State != jobs.Succeeded {
		t.Fatalf("job %+v\n%s", j, log)
	}
	// Recorded against both daemons, and named with both.
	if j.Daemon != b.target.Daemon() || j.From != b.m.cur.Daemon() {
		t.Fatalf("job daemons %q from %q", j.Daemon, j.From)
	}
	if jt := jobsText(b.bench); !strings.Contains(jt, "copy file between daemons /srv/data/state.db on stage-web on beta from "+srcName) {
		t.Fatalf("the Jobs pane: %q", jt)
	}
	for _, want := range []string{
		"from shop-web-1:" + fcState, "to   stage-web:/srv/data/state.db", "on beta (" + b.beta.Host() + ")",
		"✓ copy done: 4.1 kB (4096 bytes) in 1 file (1 entry)", "is a file of 4096 bytes, the size that was sent", plan.FileCopySourceNote,
	} {
		if !strings.Contains(log, want) {
			t.Errorf("the job's log lacks %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "SQLite format") {
		t.Fatal("file data reached the job's log")
	}
	// The file is on the target; the source is exactly as it was.
	want, _ := b.srv.ContainerFile(fcSource, fcState)
	if f, ok := b.beta.ContainerFile(fcTarget, "/srv/data/state.db"); !ok || !bytes.Equal(f.Content, want.Content) || f.Mode != 0o640 {
		t.Fatalf("the target's file: %v %+v", ok, f.Mode)
	}
	if m := b.srv.Mutations(); len(m) != 0 {
		t.Fatalf("the source received mutating requests: %v", m)
	}
	after := b.srv.ContainerFiles(fcSource, "/")
	if len(after) != len(before) {
		t.Fatal("the source container's tree changed")
	}
	for i := range after {
		if after[i].Path != before[i].Path || !bytes.Equal(after[i].Content, before[i].Content) || after[i].Mode != before[i].Mode {
			t.Fatalf("the source's %s changed", after[i].Path)
		}
	}
	if m := b.beta.Mutations(); len(m) != 1 || m[0].Method != http.MethodPut {
		t.Fatalf("the target's mutations: %v", m)
	}
	if b.gets() != 1 || b.puts() != 1 {
		t.Fatalf("%d archive GETs, %d PUTs", b.gets(), b.puts())
	}
	// The job's output names both daemons in full.
	b.keys("esc") // the Files view
	b.m.focus = PaneJobs
	b.keys("enter")
	b.see("on daemon "+b.target.Daemon(), "from daemon "+b.m.cur.Daemon())
}

func TestCopyFileJobMergesADirectory(t *testing.T) {
	b := newFileCopyBench(t, benchOpts{})
	b.confirmation("/etc/nginx", "/etc/nginx")
	b.typeText("nginx")
	b.keys("enter")
	j := b.job()
	if j.State != jobs.Succeeded {
		t.Fatalf("job %+v\n%s", j, strings.Join(j.Log, "\n"))
	}
	if f, _ := b.beta.ContainerFile(fcTarget, "/etc/nginx/nginx.conf"); !strings.Contains(string(f.Content), "worker_processes 4;") {
		t.Fatalf("the same-named file was not replaced: %q", f.Content)
	}
	if f, ok := b.beta.ContainerFile(fcTarget, "/etc/nginx/keep.conf"); !ok || string(f.Content) != "keep\n" {
		t.Fatal("another file at the destination was touched")
	}
	if f, ok := b.beta.ContainerFile(fcTarget, "/etc/nginx/current.conf"); !ok || f.Mode&fs.ModeSymlink == 0 || f.Link != "nginx.conf" {
		t.Fatal("the link did not arrive as a link")
	}
	if _, nested := b.beta.ContainerFile(fcTarget, "/etc/nginx/nginx"); nested {
		t.Fatal("the directory was nested inside the destination")
	}
	if log := strings.Join(j.Log, "\n"); !strings.Contains(log, "a byte-by-byte match is not claimed") || !strings.Contains(log, "is a directory") {
		t.Fatalf("log:\n%s", log)
	}
}

func TestCopyFileJobCancelAndHeldDaemons(t *testing.T) {
	b := newFileCopyBench(t, benchOpts{})
	gamma := b.daemon("gamma", nil)
	third := b.add("gamma", gamma)
	b.srv.ArchiveChunkDelay = 15 * time.Millisecond
	source := b.m.cur
	b.confirmation("/var/lib/nginx/big.bin", "/srv/data/big.bin")
	b.typeText("big.bin")
	b.keys("enter")
	var id int
	b.until("the stream to be under way", func() bool {
		for _, j := range b.m.jobs.List() {
			if j.Title == "copy file between daemons" && strings.HasPrefix(j.Status, "sent ") && j.Status != "sent 0 B · 0 entries" {
				id = j.ID
				return true
			}
		}
		return false
	})
	name := "copy file between daemons /srv/data/big.bin on stage-web"
	if jt := jobsText(b.bench); !strings.Contains(jt, name+" on beta from "+source.Name()) || !strings.Contains(jt, "sent ") {
		t.Fatalf("the Jobs pane during the copy: %q", jt)
	}
	// Neither daemon can be removed: the refusal names the copy.
	for _, mem := range []*session.Member{source, b.target} {
		_, err := b.m.sess.Remove(mem.ID())
		var refused *session.RefusedError
		if !errors.As(err, &refused) || !strings.Contains(err.Error(), name) {
			t.Fatalf("removing %s during the copy: %v", mem.Name(), err)
		}
	}
	if on := b.m.sess.RunningJobs(third); len(on) != 0 {
		t.Fatalf("the third daemon holds %v", on)
	}
	// Focus moves to a third daemon: the copy goes on, still named in full.
	b.keys("esc") // the Files view
	b.focusName("gamma")
	if j, _ := b.m.jobs.Get(id); j.State != jobs.Running {
		t.Fatalf("the copy is %v after a focus change", j.State)
	}
	if jt := jobsText(b.bench); !strings.Contains(jt, name+" on beta from "+source.Name()) {
		t.Fatalf("the Jobs pane after a focus change: %q", jt)
	}
	// Cancelled from the Jobs pane: both streams close.
	b.m.focus = PaneJobs
	b.m.jobSel = id
	b.keys("c")
	j := b.job()
	log := strings.Join(j.Log, "\n")
	if j.State != jobs.Cancelled || !strings.Contains(log, plan.FileCopyCancelledNote) || !strings.Contains(log, "had been sent before the cancel") || !strings.Contains(log, plan.FileCopySourceNote) {
		t.Fatalf("job %v %q\n%s", j.State, j.Err, log)
	}
	b.until("the target to see its request end", func() bool { return len(b.beta.Uploads()) == 1 })
	if up := b.beta.Uploads()[0]; up.Err == "" {
		t.Fatalf("the target after a cancel: %+v", up)
	}
	if _, ok := b.beta.ContainerFile(fcTarget, "/srv/data/big.bin"); ok {
		t.Fatal("a cancelled copy left a whole file")
	}
	if len(b.srv.Mutations()) != 0 {
		t.Fatalf("the source received %v", b.srv.Mutations())
	}
	b.see("cancelled: " + name + " on beta from " + source.Name())
	// Once it has ended, the daemons can leave.
	if _, err := b.m.sess.Remove(b.target.ID()); err != nil {
		t.Fatalf("removing the target after the copy: %v", err)
	}
}

// A target that is being removed when the confirmation is completed gets no
// job that runs.
func TestCopyFileNotStartedOnADaemonBeingRemoved(t *testing.T) {
	b := newFileCopyBench(t, benchOpts{})
	d := b.confirmation(fcState, "/srv/data/state.db")
	p := d.plan
	if running := b.m.jobs.CloseDaemon(b.target.Daemon()); running != nil {
		t.Fatal(running)
	}
	b.m.dlg = nil
	b.srv.ResetRequests()
	b.beta.ResetRequests()
	b.m.runPlan(p)
	b.settle()
	if !strings.Contains(b.m.status.text, "copy file between daemons") || !strings.Contains(b.m.status.text, "being removed") {
		t.Fatalf("status %q", b.m.status.text)
	}
	b.quiet("a daemon being removed")
}

func TestCopyFileFailureIsAnnouncedWithBothDaemons(t *testing.T) {
	b := newFileCopyBench(t, benchOpts{})
	b.confirmation(fcState, "/srv/data/state.db")
	b.beta.FailNext(http.MethodPut, archivePath, 500, "no space left on device\x1b[2J", 1)
	b.typeText("state.db")
	b.keys("enter")
	j := b.job()
	if j.State != jobs.Failed || !strings.Contains(j.Err, "the target beta") || !strings.Contains(j.Err, `no space left on device\x1b[2J`) {
		t.Fatalf("job %v %q", j.State, j.Err)
	}
	b.see("✗ copy file between daemons /srv/data/state.db on stage-web on beta from " + b.m.cur.Name())
	for _, s := range append(append([]string{}, j.Log...), j.Err, j.Status, b.screen()) {
		if strings.ContainsRune(s, 0x1b) {
			t.Fatalf("an escape sequence reached the screen or the job: %q", s)
		}
	}
}

// ---- 4.5 the footer, the help and the README ----------------------------------------

func TestCopyFileIsDocumented(t *testing.T) {
	b := newFileCopyBench(t, benchOpts{width: 200, height: 50})
	b.at(fcState)
	lines := b.screenLines()
	foot := lines[len(lines)-1]
	for _, k := range []string{"o copy out", "i copy in", "C copy to daemon"} {
		if !strings.Contains(foot, k) {
			t.Errorf("the Files footer lacks %q: %q", k, foot)
		}
	}
	// On an image the key is not offered.
	b.keys("esc")
	b.openFilesOn(KindImages, "nginx:1.27")
	lines = b.screenLines()
	if foot = lines[len(lines)-1]; strings.Contains(foot, "copy to daemon") {
		t.Fatalf("an image's footer offers the copy: %q", foot)
	}
	help := ansi.Strip(strings.Join(b.m.helpLines(120), "\n"))
	for _, want := range []string{
		"a container: copy the highlighted path to a container on another daemon (asks first)",
		"C copies the highlighted path — one path, never the marked set — between",
		"two containers on two daemons", "no file here, no registry, no",
		"same-named", "Set-id bits, ownership and", "The source is only read",
		"nothing is rolled back",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("the keys lack %q", want)
		}
	}
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	readme := string(data)
	for _, want := range []string{
		"`C` copies the highlighted path to a container on another connected daemon",
		"### Copy a path — from a container on one daemon to a container on another",
		"`GET /containers/{id}/archive`", "`PUT /containers/{id}/archive`",
		"no file on this machine", "type the destination's name",
		"same names are replaced", "read again", "nothing is rolled back", "Ownership does not",
		"a copy of an image or of a container path",
	} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.md does not say %q", want)
		}
	}
}
