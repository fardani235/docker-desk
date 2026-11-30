package ui

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/fakeengine"
	"github.com/fardani235/docker-desk/internal/files"
	"github.com/fardani235/docker-desk/internal/jobs"
)

// Copying a marked set out (copy-marked-paths, tasks 2.1–3.6), and what a
// hostile container or daemon can and cannot make of it.

// ---- helpers ----------------------------------------------------------------------

// archivePaths is the path of every archive GET so far, in order.
func (b *bench) archivePaths() []string {
	b.t.Helper()
	var out []string
	for _, r := range b.srv.Requests() {
		if r.Method != "GET" || !strings.HasSuffix(r.Path, "/archive") {
			continue
		}
		q, err := url.ParseQuery(r.Query)
		if err != nil {
			b.t.Fatalf("query %q: %v", r.Query, err)
		}
		out = append(out, q.Get("path"))
	}
	return out
}

// setForm marks the paths and presses o.
func (b *bench) setForm(paths ...string) *dialog {
	b.t.Helper()
	b.webMarks(paths...)
	b.keys("o")
	if b.m.dlg == nil || b.m.dlg.kind != dlgForm || b.m.dlg.form != formCopyOut || !b.m.dlg.cp.set {
		b.t.Fatalf("o with %d marks opened no set form:\n%s", len(paths), b.screen())
	}
	return b.m.dlg
}

// copySet marks the paths, names the folder and starts the job.
func (b *bench) copySet(folder string, paths ...string) int {
	b.t.Helper()
	b.setForm(paths...)
	b.typeText(folder)
	b.keys("enter")
	if b.m.dlg != nil {
		b.t.Fatalf("the set form stayed open: %s", b.m.dlg.formErr)
	}
	return b.lastJob().ID
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

// ---- 2.1 which form o opens ---------------------------------------------------------

func TestCopySetFormOpensFromTheMarks(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	b.exportHome()
	b.openFilesOn(KindContainers, "shop-web-1")
	b.until("the change list", func() bool { return b.m.fs.chgRead })
	b.srv.ResetRequests()

	// No marks: today's form, for the highlighted path.
	d := b.copyForm("o", "/etc/nginx/nginx.conf")
	if d.cp.set || d.cp.path != "/etc/nginx/nginx.conf" || len(d.cp.sources) != 0 {
		t.Fatalf("o without marks: %+v", d.cp)
	}
	b.see("Copy out of the container", "Local destination")
	b.keys("esc")

	// Marks: the set form, in mark order, whatever is highlighted.
	want := []string{"/var/lib/nginx/state.db", "/etc/nginx/nginx.conf", "/run/nginx.pid"}
	b.webMarks(want...)
	b.filesGo("/etc")
	b.keys("o")
	d = b.m.dlg
	if d == nil || d.form != formCopyOut || !d.cp.set || d.cp.containerName != "shop-web-1" {
		t.Fatalf("o with marks: %+v", d)
	}
	if got := d.cp.sourcePaths(); !reflect.DeepEqual(got, want) {
		t.Fatalf("the form's paths %q, want %q", got, want)
	}
	if len(d.cp.left) != 0 || len(d.fields) != 1 || d.formText() != "" {
		t.Fatalf("left %v, %d fields, text %q", d.cp.left, len(d.fields), d.formText())
	}
	b.see("Copy the marked paths out of the container", "3 marked paths to copy", "New local folder")
	// A single mark is a set too: the rule does not change with the count.
	b.keys("esc")
	for _, p := range want[1:] {
		b.filesGo(p)
		b.keys(" ")
	}
	b.keys("o")
	if d = b.m.dlg; d == nil || !d.cp.set || len(d.cp.sources) != 1 {
		t.Fatalf("o with one mark: %+v", d)
	}
	b.see("1 marked path to copy")
	b.keys("esc")
	// The marks are the operator's: closing a form keeps them.
	if got := b.marked(); !reflect.DeepEqual(got, want[:1]) {
		t.Fatalf("closing the form changed the marks: %q", got)
	}
	// i is of the highlighted path, marks or not.
	d = b.copyForm("i", "/etc/nginx")
	if d.form != formCopyIn || d.cp.set {
		t.Fatalf("i with marks: %+v", d.cp)
	}
	b.keys("esc")
	if n := b.archiveReads() + b.uploads(); n != 0 {
		t.Fatalf("opening the forms sent %d archive requests", n)
	}
	b.noMutations("opening the set form")
}

func TestCopySetOnAnImageOpensNothing(t *testing.T) {
	b := newBench(t, benchOpts{})
	b.openFilesOn(KindImages, "nginx:1.27")
	b.m.fs.marks.toggle("/etc/nginx") // a mark an image cannot have
	b.keys("o")
	if b.m.dlg != nil {
		t.Fatal("o opened a form on an image")
	}
	b.see("Copies are between a container and this machine")
}

// ---- 2.2 the form, drawn ------------------------------------------------------------

func TestCopySetFormScreens(t *testing.T) {
	for _, size := range []struct{ w, h int }{{100, 30}, {80, 24}} {
		t.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(t *testing.T) {
			b := newBench(t, benchOpts{width: size.w, height: size.h})
			home := b.exportHome()
			b.openFilesOn(KindContainers, "shop-web-1")
			b.until("the change list", func() bool { return b.m.fs.chgRead })
			b.readArchive() // types: a directory and a symlink are known
			_, ix := b.m.filesView()
			link := ""
			var find func(n *files.Node)
			find = func(n *files.Node) {
				for _, k := range n.Children() {
					if link == "" && k.Type == files.TypeSymlink && k.Change != files.Deleted && copyDeletedAbove(ix, k.Path) == "" && k.Name != "nginx" && k.Name != "state.db" {
						link = k.Path
					}
					find(k)
				}
			}
			find(ix.Root)
			if link == "" {
				t.Fatal("the demo image has no symlink")
			}
			d := b.setForm("/etc/nginx", link, "/var/lib/nginx/state.db")
			b.assertFrameGeometry()
			text := b.dialogText()
			for _, want := range []string{
				"Copy the marked paths out of the container", "container shop-web-1", "daemon " + b.srv.Host(),
				"3 marked paths to copy", "New local folder", "name a folder that does not exist", "Enter copy 3 paths", "Esc cancel",
			} {
				if !strings.Contains(text, want) {
					t.Errorf("the set form lacks %q:\n%s", want, b.screen())
				}
			}
			b.typeText("~/dump")
			b.assertFrameGeometry()
			b.dump(fmt.Sprintf("set form %dx%d", size.w, size.h))
			if text = b.dialogText(); !strings.Contains(text, "will create "+filepath.Join(home, "dump")) {
				t.Errorf("the resolved folder is not shown:\n%s", b.screen())
			}
			// The whole middle, read through its window: every source beside
			// the absolute path it will be written at, and the two notes.
			var all []string
			for i := 0; i < 40; i++ {
				all = append(all, b.dialogText())
				off := d.cp.mapOff
				b.keys("pgdown")
				b.assertFrameGeometry()
				_ = b.dialogText() // the drawing clamps the window
				if d.cp.mapOff == off {
					break
				}
			}
			whole := strings.Join(all, " ")
			for _, want := range []string{
				"/etc/nginx", filepath.Join(home, "dump", "nginx"),
				files.Escape(link), filepath.Join(home, "dump", filepath.Base(link)),
				"/var/lib/nginx/state.db", filepath.Join(home, "dump", "state.db"),
				"a symlink: the link is copied, and its target is not read",
				"a directory: read from the container's current filesystem, so it may hold paths the tree does not show",
				"The folder is created by the copy and must not exist", "nothing is replaced",
				"the paths already copied are kept",
			} {
				if !strings.Contains(whole, want) {
					t.Errorf("the set form never shows %q:\n%s", want, whole)
				}
			}
			// The field, the keys and the top stay put wherever the window is.
			if text = b.dialogText(); !strings.Contains(text, "> ~/dump") || !strings.Contains(text, "Enter copy 3 paths") || !strings.Contains(text, "container shop-web-1") {
				t.Errorf("scrolled, the form lost its field or keys:\n%s", b.screen())
			}
			if n := b.archiveReads(); n != 0 {
				t.Fatalf("the form read the archive %d times", n)
			}
		})
	}
}

// ---- 2.3 the refusals ---------------------------------------------------------------

func TestCopySetConflicts(t *testing.T) {
	for _, c := range []struct {
		name  string
		paths []string
		want  []string // "" alone: accepted
	}{
		{"siblings", []string{"/var/log/nginx", "/var/log/app"}, nil},
		{"three apart", []string{"/var/log/nginx", "/var/log/app.log", "/etc/nginx/nginx.conf"}, nil},
		{"a prefix that is not a parent", []string{"/var/log", "/var/logs", "/var/log2/x"}, nil},
		{"one", []string{"/etc/hostname"}, nil},
		{"the same base", []string{"/etc/nginx", "/var/log/nginx"}, []string{"/etc/nginx", "/var/log/nginx", "would both be written as nginx"}},
		{"the same base, files", []string{"/a/x.conf", "/b/c/x.conf", "/d"}, []string{"/a/x.conf", "/b/c/x.conf"}},
		{"inside, parent first", []string{"/var/log", "/var/log/nginx"}, []string{"/var/log/nginx is inside /var/log", "copied twice"}},
		{"inside, child first", []string{"/var/log/nginx/access.log", "/etc/x", "/var/log"}, []string{"/var/log/nginx/access.log is inside /var/log"}},
		{"the same path", []string{"/etc/x", "/etc/x"}, []string{"/etc/x is marked twice"}},
		{"the root", []string{"/etc/x", "/"}, []string{"not its whole root"}},
		{"empty", []string{""}, []string{"not its whole root"}},
		{"relative", []string{"etc/passwd"}, []string{"etc/passwd is not an absolute path"}},
		{"climbing", []string{"/etc/../../home"}, []string{"is not a plain path"}},
		{"ends in ..", []string{"/etc/.."}, []string{"is not a plain path"}},
		{"ends in .", []string{"/etc/."}, []string{"is not a plain path"}},
		{"a trailing slash", []string{"/etc/nginx/"}, []string{"is not a plain path"}},
		{"a doubled slash", []string{"/etc//nginx"}, []string{"is not a plain path"}},
		{"a NUL", []string{"/etc/a\x00b"}, []string{"holds a NUL byte", `\x00`}},
	} {
		got := copySetConflict(c.paths)
		if len(c.want) == 0 {
			if got != "" {
				t.Errorf("%s: refused: %s", c.name, got)
			}
			continue
		}
		if got == "" {
			t.Errorf("%s: %q was accepted", c.name, c.paths)
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: the refusal lacks %q: %s", c.name, w, got)
			}
		}
	}
	// A refusal names a hostile path as text: no control character of it
	// reaches the form.
	got := copySetConflict([]string{"/a/x\x1b[31m", "/b/x\x1b[31m"})
	if got == "" || strings.ContainsAny(got, "\x1b\n\r") || !strings.Contains(got, `\x1b`) {
		t.Fatalf("a hostile name in the refusal: %q", got)
	}
}

func TestCopySetDestStaysInTheFolder(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "dump")
	for _, base := range []string{"", ".", "..", "a/b", "../x", "/abs", "a\x00b", "x/..", "./x"} {
		if dest, err := copySetDest(folder, base); err == nil {
			t.Errorf("base %q was given the destination %q", base, dest)
		}
	}
	for _, base := range []string{"nginx", "app.log", "...", "..x", "a b", "-rf", "~", "x\x1b[2J", "ünï"} {
		dest, err := copySetDest(folder, base)
		if err != nil {
			t.Errorf("base %q refused: %v", base, err)
			continue
		}
		if filepath.Dir(dest) != folder || filepath.Base(dest) != base {
			t.Errorf("base %q went to %q", base, dest)
		}
	}
}

func TestCopySetFormRefusesBeforeAnyRequest(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	home := b.exportHome()
	if err := os.WriteFile(filepath.Join(home, "taken"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "dir", "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "dir"), filepath.Join(home, "link")); err != nil {
		t.Fatal(err)
	}
	b.openFilesOn(KindContainers, "shop-web-1")
	b.until("the change list", func() bool { return b.m.fs.chgRead })
	b.srv.ResetRequests()
	b.setForm("/etc/nginx/nginx.conf", "/var/lib/nginx/state.db")
	for _, c := range []struct{ typed, want string }{
		{"", "No path was given"},
		{"~/taken", filepath.Join(home, "taken") + " already exists: a copy never replaces a path"},
		{"~/dir", filepath.Join(home, "dir") + " already exists"},
		{"~/link", filepath.Join(home, "link") + " already exists"}, // a link to a folder is not a new folder
		{"~/dir/inner", filepath.Join(home, "dir", "inner") + " already exists"},
		{"~/none/dump", filepath.Join(home, "none") + " does not exist: the parent must exist"},
		{"~/taken/dump", filepath.Join(home, "taken") + " is not a folder"},
		{"~someone/x", "Only ~/ is expanded"},
		{"/", "already exists"},
	} {
		b.m.dlg.fields[0].rows[0].SetValue(c.typed)
		b.keys("enter")
		if b.m.dlg == nil || !b.m.dlg.cp.set || !strings.Contains(b.m.dlg.formErr, c.want) {
			t.Fatalf("%q: dialog %v, error %q", c.typed, b.m.dlg != nil, b.m.dlg.formErr)
		}
	}
	b.see("already exists")
	if body, _ := os.ReadFile(filepath.Join(home, "taken")); string(body) != "keep" {
		t.Fatal("the existing file was touched")
	}
	if got := listTree(t, home); len(got) != 5 { // ., dir, dir/inner, link, taken
		t.Fatalf("a refused set changed this machine: %q", got)
	}
	b.keys("esc")

	// Names that would be ambiguous: said when the form opens, and Enter
	// starts nothing whatever folder is named.
	b.filesGo("/etc/nginx")
	b.keys(" ") // /etc/nginx holds the marked /etc/nginx/nginx.conf
	b.keys("o")
	text := b.dialogText()
	if !strings.Contains(text, "/etc/nginx/nginx.conf is inside /etc/nginx, which is marked too") {
		t.Fatalf("the conflict is not said when the form opens:\n%s", b.screen())
	}
	b.typeText("~/fresh")
	b.keys("enter")
	if b.m.dlg == nil || !strings.Contains(b.m.dlg.formErr, "is inside /etc/nginx") {
		t.Fatalf("a nested set was accepted: %+v", b.m.dlg)
	}
	if exists(filepath.Join(home, "fresh")) {
		t.Fatal("a refused set made its folder")
	}
	b.keys("esc")
	if n := b.archiveReads(); n != 0 {
		t.Fatalf("refused sets read the archive %d times", n)
	}
	if len(b.m.jobs.List()) != 0 {
		t.Fatal("a refused set started a job")
	}
	b.noMutations("refused sets")
}

// ---- 2.4 deleted marks --------------------------------------------------------------

func TestCopySetLeavesOutDeletedMarks(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	home := b.exportHome()
	b.openFilesOn(KindContainers, "shop-web-1")
	b.until("the change list", func() bool { return b.m.fs.chgRead })
	b.readArchive() // deleted paths are drawn once the image's tree is read
	b.srv.ResetRequests()
	d := b.setForm("/etc/nginx/nginx.conf", "/tmp/seed", "/var/lib/nginx/state.db")
	if got := d.cp.sourcePaths(); !reflect.DeepEqual(got, []string{"/etc/nginx/nginx.conf", "/var/lib/nginx/state.db"}) {
		t.Fatalf("sources %q", got)
	}
	if len(d.cp.left) != 1 || d.cp.left[0].path != "/tmp/seed" {
		t.Fatalf("left out %+v", d.cp.left)
	}
	text := b.dialogText()
	for _, want := range []string{"2 marked paths to copy · 1 left out", "/tmp/seed — deleted by the container: there is nothing to copy", "Enter copy 2 paths"} {
		if !strings.Contains(text, want) {
			t.Errorf("the form lacks %q:\n%s", want, b.screen())
		}
	}
	b.typeText("~/dump")
	b.keys("enter")
	j := b.waitJob(b.lastJob().ID)
	if j.State != jobs.Succeeded || j.Title != "copy out of 2 paths" {
		t.Fatalf("job %+v", j)
	}
	if got := b.archivePaths(); !reflect.DeepEqual(got, []string{"/etc/nginx/nginx.conf", "/var/lib/nginx/state.db"}) {
		t.Fatalf("requests %q: the deleted path must not be asked for", got)
	}
	if log := jobLog(j); !strings.Contains(log, "left out /tmp/seed: deleted by the container") {
		t.Fatalf("the job does not say what was left out:\n%s", log)
	}
	if exists(filepath.Join(home, "dump", "seed")) {
		t.Fatal("a deleted path was written")
	}
}

func TestCopySetWithEveryMarkDeleted(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	home := b.exportHome()
	b.openFilesOn(KindContainers, "shop-web-1")
	b.until("the change list", func() bool { return b.m.fs.chgRead })
	b.readArchive()
	b.srv.ResetRequests()
	jobsBefore := len(b.m.jobs.List()) // the image's archive read was one
	d := b.setForm("/tmp/seed")
	if len(d.cp.sources) != 0 || len(d.cp.left) != 1 {
		t.Fatalf("form %+v", d.cp)
	}
	b.see("0 marked paths to copy · 1 left out", "Every marked path was left out: there is nothing to copy")
	b.typeText("~/dump")
	b.keys("enter")
	if b.m.dlg == nil || !strings.Contains(b.m.dlg.formErr, "Every marked path was left out") {
		t.Fatalf("Enter with nothing to copy: %+v", b.m.dlg)
	}
	if len(b.m.jobs.List()) != jobsBefore || b.archiveReads() != 0 || exists(filepath.Join(home, "dump")) {
		t.Fatalf("%d jobs, %d reads, folder %v", len(b.m.jobs.List()), b.archiveReads(), exists(filepath.Join(home, "dump")))
	}
}

// A path beneath a directory the container deleted is left out too.
func TestCopySetLeavesOutWhatIsBeneathADeletedPath(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50, seed: func(s *fakeengine.Server) {
		s.SeedDemo()
		cs := append(fakeengine.DemoChanges(), fakeengine.Deleted("/etc/nginx/conf.d"))
		s.SetChanges("shop-web-1", cs...)
	}})
	b.exportHome()
	b.openFilesOn(KindContainers, "shop-web-1")
	b.until("the change list", func() bool { return b.m.fs.chgRead })
	b.readArchive()
	_, ix := b.m.filesView()
	under := ""
	if n := ix.Lookup("/etc/nginx/conf.d"); n != nil && len(n.Children()) > 0 {
		under = n.Children()[0].Path
	}
	if under == "" {
		t.Skip("the demo image holds nothing beneath /etc/nginx/conf.d")
	}
	d := b.setForm(under, "/var/lib/nginx/state.db")
	if len(d.cp.left) != 1 || d.cp.left[0].path != under || !strings.Contains(d.cp.left[0].why, "beneath /etc/nginx/conf.d, which the container deleted") {
		t.Fatalf("left out %+v", d.cp.left)
	}
	if got := d.cp.sourcePaths(); !reflect.DeepEqual(got, []string{"/var/lib/nginx/state.db"}) {
		t.Fatalf("sources %q", got)
	}
}

// ---- 2.5 a long mapping --------------------------------------------------------------

func TestCopySetFormScrollsALongMapping(t *testing.T) {
	var specs []fakeengine.FileSpec
	var changes []fakeengine.Change
	var paths []string
	changes = append(changes, fakeengine.Changed("/srv"))
	for i := 0; i < 24; i++ {
		p := fmt.Sprintf("/srv/log-%02d.txt", i)
		specs = append(specs, fakeengine.FileSpec{Path: p, Mode: 0o644, Content: []byte("x")})
		changes = append(changes, fakeengine.Added(p))
		paths = append(paths, p)
	}
	b := newBench(t, benchOpts{width: 80, height: 24, seed: func(s *fakeengine.Server) {
		s.SeedDemo()
		s.SetChanges("shop-web-1", changes...)
		s.SeedFiles("shop-web-1", specs...)
	}})
	home := b.exportHome()
	d := b.setForm(paths...)
	b.typeText("~/logs")
	b.assertFrameGeometry()
	pinned := func(when string) {
		t.Helper()
		b.assertFrameGeometry()
		text := b.dialogText()
		for _, want := range []string{"container shop-web-1", "24 marked paths to copy", "> ~/logs", "will create " + filepath.Join(home, "logs"), "Enter copy 24 paths", "PgUp PgDn scroll", "Esc cancel"} {
			if !strings.Contains(text, want) {
				t.Fatalf("%s: the form lacks %q:\n%s", when, want, b.screen())
			}
		}
	}
	pinned("at the top")
	if text := b.dialogText(); !strings.Contains(text, "/srv/log-00.txt") || strings.Contains(text, "/srv/log-23.txt") || !strings.Contains(text, "lines 1–") {
		t.Fatalf("the first window:\n%s", b.screen())
	}
	// PgDn moves the window; the last source comes into view.
	seen := false
	for i := 0; i < 60 && !seen; i++ {
		off := d.cp.mapOff
		b.keys("pgdown")
		pinned("after PgDn")
		seen = strings.Contains(b.dialogText(), "/srv/log-23.txt")
		if d.cp.mapOff == off && !seen {
			t.Fatalf("PgDn stopped at line %d before the last source:\n%s", off, b.screen())
		}
	}
	if !seen || d.cp.mapOff == 0 {
		t.Fatal("PgDn never reached the last source")
	}
	// PgDn at the end stays there; PgUp goes back to the first.
	for i := 0; i < 5; i++ {
		b.keys("pgdown")
	}
	pinned("past the end")
	end := d.cp.mapOff
	b.keys("pgdown")
	_ = b.dialogText()
	if d.cp.mapOff != end {
		t.Fatalf("PgDn at the end moved from %d to %d", end, d.cp.mapOff)
	}
	for i := 0; i < 60 && d.cp.mapOff > 0; i++ {
		b.keys("pgup")
		pinned("after PgUp")
	}
	b.keys("pgup") // and no further
	_ = b.dialogText()
	if d.cp.mapOff != 0 || !strings.Contains(b.dialogText(), "/srv/log-00.txt") {
		t.Fatalf("PgUp did not return to the top: line %d", d.cp.mapOff)
	}
	// The page keys are not typed into the folder.
	if d.formText() != "~/logs" {
		t.Fatalf("the folder field holds %q", d.formText())
	}
	// A conflict's sentence stays in view above the keys while the list scrolls.
	b.keys("esc")
	b.m.fs.marks.toggle("/srv")
	b.keys("o")
	b.assertFrameGeometry()
	if text := b.dialogText(); !strings.Contains(text, "is inside /srv, which is marked too") || !strings.Contains(text, "Esc cancel") {
		t.Fatalf("the conflict is not pinned:\n%s", b.screen())
	}
}

// ---- 2.6 Enter and Esc ----------------------------------------------------------------

func TestCopySetEscSendsNothing(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	home := b.exportHome()
	b.openFilesOn(KindContainers, "shop-web-1")
	b.until("the change list", func() bool { return b.m.fs.chgRead })
	b.srv.ResetRequests()
	b.setForm("/etc/nginx/nginx.conf", "/var/lib/nginx/state.db")
	b.typeText("~/dump")
	// Letters are the folder's name, not consent: only Enter starts.
	b.typeText("y")
	if b.m.dlg == nil || b.m.dlg.formText() != "~/dumpy" || len(b.m.jobs.List()) != 0 {
		t.Fatalf("y in the set form: text %q, %d jobs", b.m.dlg.formText(), len(b.m.jobs.List()))
	}
	b.keys("esc")
	b.run(100 * time.Millisecond)
	if b.m.dlg != nil {
		t.Fatal("Esc left the form open")
	}
	if n := len(b.m.jobs.List()); n != 0 {
		t.Fatalf("Esc started %d jobs", n)
	}
	if n := b.archiveReads(); n != 0 {
		t.Fatalf("Esc sent %d archive requests", n)
	}
	if exists(filepath.Join(home, "dump")) || exists(filepath.Join(home, "dumpy")) {
		t.Fatal("Esc made the folder")
	}
	b.noMutations("a cancelled set form")
	if !b.m.fs.open || len(b.marked()) != 2 {
		t.Fatalf("after Esc: view open %v, marks %q", b.m.fs.open, b.marked())
	}
}

// ---- 3.1, 3.2 the job -----------------------------------------------------------------

func TestCopySetJob(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	home := b.exportHome()
	b.openFilesOn(KindContainers, "shop-web-1")
	b.until("the change list", func() bool { return b.m.fs.chgRead })
	b.srv.ResetRequests()
	marks := []string{"/var/lib/nginx/state.db", "/etc/nginx", "/run/nginx.pid"}
	id := b.copySet("~/dump", marks...)
	b.see("started: copy out of 3 paths from shop-web-1 into the new folder " + filepath.Join(home, "dump"))
	j := b.waitJob(id)
	if j.State != jobs.Succeeded || j.Title != "copy out of 3 paths" || j.Target != "shop-web-1: 3 paths" {
		t.Fatalf("job %+v", j)
	}
	if j.Fraction >= 0 {
		t.Fatalf("a set job reported a fraction: %v", j.Fraction)
	}
	// One GET per path, in mark order — not the tree's order.
	if got := b.archivePaths(); !reflect.DeepEqual(got, marks) {
		t.Fatalf("archive requests %q, want %q", got, marks)
	}
	dump := filepath.Join(home, "dump")
	want := []string{
		". drwxr-xr-x",
		"nginx drwxr-xr-x", "nginx.pid -rw-r--r--",
		"nginx/conf.d drwxr-xr-x", "nginx/conf.d/default.conf -rw-r--r--",
		"nginx/current.conf Lrwxrwxrwx -> nginx.conf", "nginx/nginx.conf -rw-r--r--",
		"state.db -rw-r-----",
	}
	if got := listTree(t, dump); !reflect.DeepEqual(got, want) {
		t.Fatalf("the local tree:\n%q\nwant\n%q", got, want)
	}
	if body, _ := os.ReadFile(filepath.Join(dump, "nginx", "nginx.conf")); !strings.Contains(string(body), "worker_processes 4;") {
		t.Fatalf("nginx.conf holds %q", body)
	}
	// Nothing beside the folder was written.
	if got := listTree(t, home); len(got) != 1+len(want) {
		t.Fatalf("this machine holds more than the folder: %q", got)
	}
	log := jobLog(j)
	for _, w := range []string{
		"from shop-web-1 — 3 paths", "to the new folder " + dump,
		"copied /var/lib/nginx/state.db to " + filepath.Join(dump, "state.db") + " — 4.1kB, 1 file",
		"copied /etc/nginx to " + filepath.Join(dump, "nginx") + " — ",
		"copied /run/nginx.pid to " + filepath.Join(dump, "nginx.pid") + " — 2B, 1 file",
		"kept 3 of 3 sources in " + dump,
		"nothing was changed on the daemon: its archives were only read (GET)",
	} {
		if !strings.Contains(log, w) {
			t.Errorf("the job's output lacks %q:\n%s", w, log)
		}
	}
	if strings.Contains(log, "failed") || strings.Contains(log, "cancelled") {
		t.Errorf("a clean set speaks of a failure:\n%s", log)
	}
	// The results are listed in mark order.
	if a, c := strings.Index(log, "copied /var/lib/nginx/state.db"), strings.Index(log, "copied /run/nginx.pid"); a < 0 || c < a {
		t.Errorf("the sources are not listed in mark order:\n%s", log)
	}
	// Names and counts only: no byte of a file.
	for _, secret := range []string{"worker_processes", "SQLite", "listen 80"} {
		if strings.Contains(log, secret) || strings.Contains(j.Status, secret) || strings.Contains(j.Title+j.Target, secret) {
			t.Fatalf("the job holds a file's contents (%q):\n%s", secret, log)
		}
	}
	if !strings.Contains(j.Status, "kept 3 of 3") {
		t.Errorf("status %q", j.Status)
	}
	b.noMutations("a set copy")
	// The marks are still the operator's, and the same folder is refused now.
	if got := b.marked(); !reflect.DeepEqual(got, marks) {
		t.Fatalf("the job changed the marks: %q", got)
	}
	b.keys("o")
	b.typeText("~/dump")
	b.keys("enter")
	if b.m.dlg == nil || !strings.Contains(b.m.dlg.formErr, dump+" already exists") {
		t.Fatalf("a second copy into the same folder: %+v", b.m.dlg)
	}
	if n := b.archiveReads(); n != 3 {
		t.Fatalf("%d archive reads after the refused second copy", n)
	}
}

// A FIFO beneath a marked directory is skipped and named, as for one path.
func TestCopySetJobNamesWhatItSkips(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	home := b.exportHome()
	j := b.waitJob(b.copySet("~/dump", "/run", "/var/lib/nginx/state.db"))
	log := jobLog(j)
	if j.State != jobs.Succeeded || !strings.Contains(log, "skipped run/nginx.fifo: not a regular file, directory or symlink") {
		t.Fatalf("%v\n%s", j.State, log)
	}
	if exists(filepath.Join(home, "dump", "run", "nginx.fifo")) {
		t.Fatal("a FIFO was made")
	}
}

// ---- 3.3 a failed source --------------------------------------------------------------

func TestCopySetOneSourceFails(t *testing.T) {
	// The change list names a log the container has since rotated away:
	// the daemon answers 404 when its turn comes.
	b := newBench(t, benchOpts{width: 140, height: 50, seed: func(s *fakeengine.Server) {
		s.SeedDemo()
		s.SetChanges("shop-web-1", append(fakeengine.DemoChanges(), fakeengine.Added("/var/lib/nginx/rotated.log"))...)
	}})
	home := b.exportHome()
	b.openFilesOn(KindContainers, "shop-web-1")
	b.until("the change list", func() bool { return b.m.fs.chgRead })
	b.srv.ResetRequests()
	marks := []string{"/run/nginx.pid", "/var/lib/nginx/state.db", "/var/lib/nginx/rotated.log", "/etc/nginx"}
	j := b.waitJob(b.copySet("~/dump", marks...))
	if j.State != jobs.Succeeded {
		t.Fatalf("a set with one failed source: %v %q", j.State, j.Err)
	}
	if got := b.archivePaths(); !reflect.DeepEqual(got, marks) {
		t.Fatalf("requests %q: the sources after the failed one must still be asked for", got)
	}
	dump := filepath.Join(home, "dump")
	for _, p := range []string{"nginx.pid", "state.db", "nginx/nginx.conf"} {
		if !exists(filepath.Join(dump, p)) {
			t.Errorf("%s was not kept", p)
		}
	}
	if exists(filepath.Join(dump, "rotated.log")) {
		t.Fatal("the failed source left a path")
	}
	log := jobLog(j)
	for _, w := range []string{
		"copied /run/nginx.pid", "copied /var/lib/nginx/state.db", "copied /etc/nginx",
		"failed /var/lib/nginx/rotated.log: ", "nothing of it was written",
		"kept 3 of 4 sources in " + dump, "1 failed and left nothing",
	} {
		if !strings.Contains(log, w) {
			t.Errorf("the job's output lacks %q:\n%s", w, log)
		}
	}
	if !strings.Contains(j.Status, "kept 3 of 4") || !strings.Contains(j.Status, "1 failed") {
		t.Errorf("status %q", j.Status)
	}
}

func TestCopySetEverySourceFails(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	home := b.exportHome()
	b.srv.FailNext("GET", `/containers/.+/archive$`, 404, "Could not find the file in container shop-web-1", -1)
	j := b.waitJob(b.copySet("~/dump", "/run/nginx.pid", "/var/lib/nginx/state.db"))
	if j.State != jobs.Failed || !strings.Contains(j.Err, "no source was copied") || !strings.Contains(j.Err, "/run/nginx.pid") || !strings.Contains(j.Err, "Could not find the file") {
		t.Fatalf("job %v %q", j.State, j.Err)
	}
	if exists(filepath.Join(home, "dump")) {
		t.Fatalf("the folder was left: %q", listTree(t, filepath.Join(home, "dump")))
	}
	if got := listTree(t, home); len(got) != 1 {
		t.Fatalf("a failed set left %q", got)
	}
	log := jobLog(j)
	for _, w := range []string{"failed /run/nginx.pid: ", "failed /var/lib/nginx/state.db: ", "removed the new folder " + filepath.Join(home, "dump") + ": no source was kept", "kept 0 of 2 sources; 2 failed"} {
		if !strings.Contains(log, w) {
			t.Errorf("the job's output lacks %q:\n%s", w, log)
		}
	}
	if n := b.archiveReads(); n != 2 {
		t.Fatalf("%d archive requests: every source is tried", n)
	}
}

// The folder appearing between the form's check and the job: the job fails
// before any request, and what is there is not touched.
func TestCopySetFolderAppearsBeforeTheJob(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	home := b.exportHome()
	b.openFilesOn(KindContainers, "shop-web-1")
	b.until("the change list", func() bool { return b.m.fs.chgRead })
	b.srv.ResetRequests()
	d := b.setForm("/run/nginx.pid")
	dump := filepath.Join(home, "dump")
	if err := os.Mkdir(dump, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dump, "theirs"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Past the form, as if the folder had appeared just after its check.
	b.m.dlg = nil
	j := b.waitJob(b.m.startCopySet(d.cp, dump))
	if j.State != jobs.Failed || !strings.Contains(j.Err, dump+" already exists: nothing is replaced") {
		t.Fatalf("job %v %q", j.State, j.Err)
	}
	if got := listTree(t, dump); !reflect.DeepEqual(got, []string{". drwx------", "theirs -rw-------"}) {
		t.Fatalf("the folder that appeared was changed: %q", got)
	}
	if n := b.archiveReads(); n != 0 {
		t.Fatalf("%d archive requests for a folder that exists", n)
	}
}

// ---- 3.4 cancel -----------------------------------------------------------------------

func bigFileBench(t *testing.T) (*bench, string) {
	t.Helper()
	b := newBench(t, benchOpts{width: 140, height: 50, seed: func(s *fakeengine.Server) {
		s.SeedDemo()
		s.SeedFiles("shop-web-1", fakeengine.FileSpec{Path: "/var/lib/nginx/big.db", Mode: 0o600, Content: make([]byte, 512<<10)})
		s.SetChanges("shop-web-1", append(fakeengine.DemoChanges(), fakeengine.Added("/var/lib/nginx/big.db"))...)
	}})
	b.srv.ArchiveChunkDelay = 5 * time.Second
	return b, b.exportHome()
}

func TestCopySetCancelKeepsFinishedSources(t *testing.T) {
	b, home := bigFileBench(t)
	dump := filepath.Join(home, "dump")
	marks := []string{"/run/nginx.pid", "/etc/nginx", "/var/lib/nginx/big.db", "/var/lib/nginx/state.db"}
	b.openFilesOn(KindContainers, "shop-web-1")
	b.until("the change list", func() bool { return b.m.fs.chgRead })
	b.srv.ResetRequests()
	id := b.copySet("~/dump", marks...)
	b.until("the third source to be in flight", func() bool { return exists(filepath.Join(dump, "big.db")) })
	b.m.jobs.Cancel(id)
	j := b.waitJob(id)
	if j.State != jobs.Cancelled {
		t.Fatalf("job %v %q", j.State, j.Err)
	}
	want := []string{
		". drwxr-xr-x", "nginx drwxr-xr-x", "nginx.pid -rw-r--r--",
		"nginx/conf.d drwxr-xr-x", "nginx/conf.d/default.conf -rw-r--r--",
		"nginx/current.conf Lrwxrwxrwx -> nginx.conf", "nginx/nginx.conf -rw-r--r--",
	}
	if got := listTree(t, dump); !reflect.DeepEqual(got, want) {
		t.Fatalf("after the cancel:\n%q\nwant\n%q", got, want)
	}
	// The source in flight was stopped, and no other was started.
	if got := b.archivePaths(); !reflect.DeepEqual(got, marks[:3]) {
		t.Fatalf("requests %q, want %q", got, marks[:3])
	}
	log := jobLog(j)
	for _, w := range []string{
		"copied /run/nginx.pid", "copied /etc/nginx",
		"cancelled /var/lib/nginx/big.db: removed what it wrote (1 path)",
		"not started /var/lib/nginx/state.db: the job was cancelled",
		"kept 2 of 4 sources in " + dump, "cancelled with 2 not copied",
	} {
		if !strings.Contains(log, w) {
			t.Errorf("the job's output lacks %q:\n%s", w, log)
		}
	}
}

func TestCopySetCancelDuringTheFirstSourceLeavesNothing(t *testing.T) {
	b, home := bigFileBench(t)
	dump := filepath.Join(home, "dump")
	id := b.copySet("~/dump", "/var/lib/nginx/big.db", "/run/nginx.pid")
	b.until("the first source to be in flight", func() bool { return exists(filepath.Join(dump, "big.db")) })
	b.m.jobs.Cancel(id)
	j := b.waitJob(id)
	if j.State != jobs.Cancelled {
		t.Fatalf("job %v %q", j.State, j.Err)
	}
	if exists(dump) {
		t.Fatalf("the cancelled set left %q", listTree(t, dump))
	}
	if got := listTree(t, home); len(got) != 1 {
		t.Fatalf("this machine holds %q", got)
	}
	log := jobLog(j)
	for _, w := range []string{"cancelled /var/lib/nginx/big.db: removed what it wrote", "not started /run/nginx.pid", "removed the new folder " + dump + ": no source was kept"} {
		if !strings.Contains(log, w) {
			t.Errorf("the job's output lacks %q:\n%s", w, log)
		}
	}
}

// ---- 3.6 read-only --------------------------------------------------------------------

func TestCopySetInReadOnlyMode(t *testing.T) {
	b := newBench(t, benchOpts{readOnly: true, width: 140, height: 50})
	home := b.exportHome()
	b.openFilesOn(KindContainers, "shop-web-1")
	b.until("the change list", func() bool { return b.m.fs.chgRead })
	b.srv.ResetRequests()
	j := b.waitJob(b.copySet("~/dump", "/etc/nginx/nginx.conf", "/var/lib/nginx/state.db"))
	if j.State != jobs.Succeeded {
		t.Fatalf("read-only set copy: %v %s", j.State, j.Err)
	}
	for _, p := range []string{"nginx.conf", "state.db"} {
		if !exists(filepath.Join(home, "dump", p)) {
			t.Errorf("%s was not copied", p)
		}
	}
	if log := jobLog(j); !strings.Contains(log, "nothing was changed on the daemon: its archives were only read (GET), as read-only mode allows") {
		t.Fatalf("log:\n%s", log)
	}
	if n := b.archiveReads(); n != 2 {
		t.Fatalf("%d archive reads", n)
	}
	// Only GETs, and of the archive route alone, once the form was open.
	for _, r := range b.srv.Requests() {
		if r.Mutating() {
			t.Fatalf("a read-only set copy sent %s", r)
		}
	}
	b.noMutations("a read-only set copy")
}

// ---- the job against a hostile daemon --------------------------------------------------

// fakeArchives answers CopyFromContainer from a table, and records the asks.
type fakeArchives struct {
	asked []string
	reply map[string]func() (engine.Archive, error)
}

func (f *fakeArchives) CopyFromContainer(_ context.Context, _ string, p string) (engine.Archive, error) {
	f.asked = append(f.asked, p)
	if r, ok := f.reply[p]; ok {
		return r()
	}
	return engine.Archive{}, errors.New("no such path")
}

type setTarEntry struct {
	name, body, link string
	typ              byte
	mode             int64
}

func setTarOf(t *testing.T, entries ...setTarEntry) io.ReadCloser {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Typeflag: e.typ, Mode: e.mode, Linkname: e.link, Size: int64(len(e.body))}
		if h.Typeflag == 0 {
			h.Typeflag = tar.TypeReg
		}
		if h.Mode == 0 {
			h.Mode = 0o644
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	return io.NopCloser(&buf)
}

func setArchiveOf(t *testing.T, statName string, entries ...setTarEntry) func() (engine.Archive, error) {
	return func() (engine.Archive, error) {
		return engine.Archive{Content: setTarOf(t, entries...), Stat: engine.PathStat{Name: statName, Mode: 0o644}}, nil
	}
}

// runSet runs the set job's body as a job, without a desk around it.
func runSet(t *testing.T, eng copySetEngine, folder string, paths ...string) jobs.Job {
	t.Helper()
	var srcs []copySetSource
	for _, p := range paths {
		srcs = append(srcs, copySetSource{path: p, base: filepath.Base(p)})
	}
	return runSetSources(t, eng, folder, srcs)
}

func runSetSources(t *testing.T, eng copySetEngine, folder string, srcs []copySetSource) jobs.Job {
	t.Helper()
	m := jobs.NewManager()
	t.Cleanup(m.Close)
	id := m.Start("copy out", "test", textJob(func(ctx context.Context, r *jobs.Run) error {
		return runCopySet(ctx, r, eng, copySetJob{container: "c", id: "id", folder: folder, sources: srcs})
	}))
	m.Wait()
	j, _ := m.Get(id)
	return j
}

func TestCopySetHostileArchives(t *testing.T) {
	root := t.TempDir()
	// What an escape would reach: a sibling of the folder, and the folder's parent.
	if err := os.WriteFile(filepath.Join(root, "victim"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(root, "dump")
	eng := &fakeArchives{reply: map[string]func() (engine.Archive, error){
		"/ok/first": setArchiveOf(t, "first", setTarEntry{name: "first", body: "1"}),
		// Climbs out of its own destination.
		"/evil/climb": setArchiveOf(t, "climb", setTarEntry{name: "climb/", typ: tar.TypeDir, mode: 0o755}, setTarEntry{name: "climb/../../victim", body: "pwned"}),
		// Absolute name.
		"/evil/abs": setArchiveOf(t, "abs", setTarEntry{name: filepath.Join(root, "victim"), body: "pwned"}),
		// The stat says one name and the archive another source's.
		"/evil/other": setArchiveOf(t, "first", setTarEntry{name: "first", body: "pwned"}),
		// A second top-level entry aimed at a finished source.
		"/evil/two": setArchiveOf(t, "two", setTarEntry{name: "two", body: "2"}, setTarEntry{name: "first", body: "pwned"}),
		// A symlink out of the folder, then a write through it.
		"/evil/through": setArchiveOf(t, "through", setTarEntry{name: "through/", typ: tar.TypeDir, mode: 0o755},
			setTarEntry{name: "through/out", typ: tar.TypeSymlink, link: root}, setTarEntry{name: "through/out/victim", body: "pwned"}),
		// A hard link to a file outside what this source wrote.
		"/evil/hard": setArchiveOf(t, "hard", setTarEntry{name: "hard/", typ: tar.TypeDir, mode: 0o755}, setTarEntry{name: "hard/l", typ: tar.TypeLink, link: "../first"}),
		// A top-level symlink is a link, and is never followed.
		"/ok/link": setArchiveOf(t, "link", setTarEntry{name: "link", typ: tar.TypeSymlink, link: filepath.Join(root, "victim")}),
		"/ok/last": setArchiveOf(t, "last", setTarEntry{name: "last", body: "9"}),
	}}
	order := []string{"/ok/first", "/evil/climb", "/evil/abs", "/evil/other", "/evil/two", "/evil/through", "/evil/hard", "/ok/link", "/ok/last"}
	j := runSet(t, eng, folder, order...)
	if j.State != jobs.Succeeded {
		t.Fatalf("job %v %q\n%s", j.State, j.Err, jobLog(j))
	}
	if !reflect.DeepEqual(eng.asked, order) {
		t.Fatalf("asked %q", eng.asked)
	}
	want := []string{". drwxr-xr-x", "first -rw-r--r--", "last -rw-r--r--", "link Lrwxrwxrwx -> " + filepath.Join(root, "victim")}
	if got := listTree(t, folder); !reflect.DeepEqual(got, want) {
		t.Fatalf("the folder holds\n%q\nwant\n%q\n%s", got, want, jobLog(j))
	}
	if body, _ := os.ReadFile(filepath.Join(root, "victim")); string(body) != "mine" {
		t.Fatalf("a path outside the folder was written: %q", body)
	}
	if body, _ := os.ReadFile(filepath.Join(folder, "first")); string(body) != "1" {
		t.Fatalf("a finished source was replaced: %q", body)
	}
	if got := listTree(t, root); len(got) != 2+len(want) { // root, victim, the folder's
		t.Fatalf("this machine holds %q", got)
	}
	log := jobLog(j)
	for _, w := range []string{
		"failed /evil/climb: ", "climbs out of the destination",
		"failed /evil/abs: ", "an absolute name",
		"failed /evil/other: the daemon answered for first, not other",
		"failed /evil/two: ", "more than one top-level entry",
		"failed /evil/through: ", "beneath its own symlink",
		"failed /evil/hard: ", "kept 3 of 9 sources", "6 failed and left nothing",
	} {
		if !strings.Contains(log, w) {
			t.Errorf("the job's output lacks %q:\n%s", w, log)
		}
	}
	if strings.Contains(log, "pwned") || strings.Contains(log, "mine") {
		t.Fatalf("the job's output holds contents:\n%s", log)
	}
}

// A source whose name was not checked by any form still cannot leave the
// folder: the job's own gate refuses it before any request.
func TestCopySetJobRefusesABaseThatWouldEscape(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "dump")
	asked := &fakeArchives{reply: map[string]func() (engine.Archive, error){
		"/a/..": setArchiveOf(t, "..", setTarEntry{name: "..", body: "pwned"}),
		"/a/b":  setArchiveOf(t, "x/../../escape", setTarEntry{name: "escape", body: "pwned"}),
	}}
	j := runSetSources(t, asked, folder, []copySetSource{
		{path: "/a/..", base: ".."}, {path: "/a/b", base: "../escape"}, {path: "/a/c", base: "sub/c"}, {path: "/a/d", base: ""},
	})
	if j.State != jobs.Failed || !strings.Contains(j.Err, "no source was copied") {
		t.Fatalf("job %v %q", j.State, j.Err)
	}
	if len(asked.asked) != 0 {
		t.Fatalf("the daemon was asked for %q", asked.asked)
	}
	if got := listTree(t, root); len(got) != 1 {
		t.Fatalf("this machine holds %q", got)
	}
}

// Names are the container's: escaped wherever the job writes them.
func TestCopySetJobEscapesNames(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "dump")
	evil := "x\x1b[31m\nforged line"
	eng := &fakeArchives{reply: map[string]func() (engine.Archive, error){
		"/a/" + evil: setArchiveOf(t, evil, setTarEntry{name: evil, body: "1"}),
		"/b/gone\x1b[2J": func() (engine.Archive, error) {
			return engine.Archive{}, &engine.Error{Msg: "no such \x1b]0;title\x07 path\nforged"}
		},
		"/c/wrong": setArchiveOf(t, "other\x1b[0m", setTarEntry{name: "wrong", body: "1"}),
	}}
	j := runSet(t, eng, folder, "/a/"+evil, "/b/gone\x1b[2J", "/c/wrong")
	if j.State != jobs.Succeeded {
		t.Fatalf("job %v %q", j.State, j.Err)
	}
	for _, line := range append(append([]string{}, j.Log...), j.Status, j.Err) {
		if strings.ContainsAny(line, "\x1b\x07\n\r") {
			t.Fatalf("a control character reached the job's text: %q", line)
		}
	}
	log := jobLog(j)
	for _, w := range []string{`copied /a/x\x1b[31m\nforged line`, `failed /b/gone\x1b[2J: `, `no such \x1b]0;title\x07 path\nforged`, `the daemon answered for other\x1b[0m, not wrong`} {
		if !strings.Contains(log, w) {
			t.Errorf("the job's output lacks %q:\n%s", w, log)
		}
	}
	// The file itself has the container's name, inside the folder.
	if _, err := os.Lstat(filepath.Join(folder, evil)); err != nil {
		t.Fatalf("the hostile-named file was not written in the folder: %v", err)
	}
	// All fail with a daemon message: the job's error is escaped too.
	j = runSet(t, eng, filepath.Join(root, "dump2"), "/b/gone\x1b[2J")
	if j.State != jobs.Failed || strings.ContainsAny(j.Err, "\x1b\x07\n\r") || !strings.Contains(j.Err, `\x1b]0;title\x07`) {
		t.Fatalf("job %v %q", j.State, j.Err)
	}
}

// A source that cannot be removed again is said, and the folder is left
// rather than forced.
func TestCopySetNeverRemovesAFolderThatHoldsSomething(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "dump")
	eng := &fakeArchives{reply: map[string]func() (engine.Archive, error){
		"/a/x": func() (engine.Archive, error) {
			// Someone puts a file of their own into the new folder while
			// the set runs; the source then fails.
			if err := os.WriteFile(filepath.Join(folder, "theirs"), []byte("keep"), 0o600); err != nil {
				t.Error(err)
			}
			return engine.Archive{}, errors.New("refused")
		},
	}}
	j := runSet(t, eng, folder, "/a/x")
	if j.State != jobs.Failed {
		t.Fatalf("job %v", j.State)
	}
	if body, _ := os.ReadFile(filepath.Join(folder, "theirs")); string(body) != "keep" {
		t.Fatalf("a file the copy did not write was removed: %q", body)
	}
	if log := jobLog(j); !strings.Contains(log, "the folder "+folder+" was left: ") || strings.Contains(log, "removed the new folder") {
		t.Fatalf("log:\n%s", log)
	}
}

// A file source already in place is never replaced by a later source: the
// extractor's own refusal is the second gate behind the form's.
func TestCopySetSecondGateRefusesAnExistingName(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "dump")
	eng := &fakeArchives{reply: map[string]func() (engine.Archive, error){
		"/a/name": setArchiveOf(t, "name", setTarEntry{name: "name", body: "first"}),
		"/b/name": setArchiveOf(t, "name", setTarEntry{name: "name", body: "second"}),
	}}
	j := runSet(t, eng, folder, "/a/name", "/b/name") // the form would have refused this set
	if j.State != jobs.Succeeded {
		t.Fatalf("job %v %q", j.State, j.Err)
	}
	if body, _ := os.ReadFile(filepath.Join(folder, "name")); string(body) != "first" {
		t.Fatalf("the first source was replaced: %q", body)
	}
	if log := jobLog(j); !strings.Contains(log, "failed /b/name: ") || !strings.Contains(log, "already exists: nothing is replaced") {
		t.Fatalf("log:\n%s", log)
	}
	if fi, err := os.Lstat(filepath.Join(folder, "name")); err != nil || fi.Mode()&fs.ModeType != 0 {
		t.Fatalf("name: %v %v", fi, err)
	}
}

// A top-level symlink a source left in the folder is never written through
// by a later source of the same name: the name exists, and that is refused.
func TestCopySetNeverWritesThroughAnEarlierSymlink(t *testing.T) {
	root := t.TempDir()
	victim := filepath.Join(root, "victim")
	if err := os.Mkdir(victim, 0o755); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(root, "dump")
	eng := &fakeArchives{reply: map[string]func() (engine.Archive, error){
		"/a/name": setArchiveOf(t, "name", setTarEntry{name: "name", typ: tar.TypeSymlink, link: victim}),
		"/b/name": setArchiveOf(t, "name", setTarEntry{name: "name/", typ: tar.TypeDir, mode: 0o755}, setTarEntry{name: "name/pwned", body: "x"}),
		"/c/name": setArchiveOf(t, "name", setTarEntry{name: "name", body: "x"}),
	}}
	j := runSet(t, eng, folder, "/a/name", "/b/name", "/c/name")
	if j.State != jobs.Succeeded {
		t.Fatalf("job %v %q", j.State, j.Err)
	}
	if es, _ := os.ReadDir(victim); len(es) != 0 {
		t.Fatalf("a later source wrote through the symlink: %d entries in its target", len(es))
	}
	if to, err := os.Readlink(filepath.Join(folder, "name")); err != nil || to != victim {
		t.Fatalf("the first source's link was replaced: %q %v", to, err)
	}
	if log := jobLog(j); strings.Count(log, "already exists: nothing is replaced") != 2 || !strings.Contains(log, "kept 1 of 3 sources") {
		t.Fatalf("log:\n%s", log)
	}
}

// failingReader serves its bytes, then runs a hook and fails.
type failingReader struct {
	r    io.Reader
	hook func()
}

func (f *failingReader) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if err == io.EOF {
		f.hook()
		return n, errors.New("the stream broke")
	}
	return n, err
}

func (f *failingReader) Close() error { return nil }

// What a failed source wrote and could not remove again is named, and the
// job does not say that nothing was left.
func TestCopySetSaysWhatItCouldNotRemove(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root removes anything")
	}
	root := t.TempDir()
	folder := filepath.Join(root, "dump")
	t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Name: "stuck", Typeflag: tar.TypeReg, Mode: 0o644, Size: 1 << 20})
	_, _ = tw.Write(make([]byte, 4096)) // the stream ends inside the file
	eng := &fakeArchives{reply: map[string]func() (engine.Archive, error){
		"/a/kept": setArchiveOf(t, "kept", setTarEntry{name: "kept", body: "1"}),
		"/a/stuck": func() (engine.Archive, error) {
			body := &failingReader{r: bytes.NewReader(buf.Bytes()), hook: func() { _ = os.Chmod(folder, 0o555) }}
			return engine.Archive{Content: body, Stat: engine.PathStat{Name: "stuck"}}, nil
		},
	}}
	j := runSet(t, eng, folder, "/a/kept", "/a/stuck")
	if j.State != jobs.Succeeded {
		t.Fatalf("job %v %q", j.State, j.Err)
	}
	stuck := filepath.Join(folder, "stuck")
	if !exists(stuck) {
		t.Skip("this filesystem let the partial file be removed")
	}
	log := jobLog(j)
	if !strings.Contains(log, "failed /a/stuck: ") || !strings.Contains(log, "could not all be removed: "+stuck+" is left, incomplete") {
		t.Fatalf("the leftover is not named:\n%s", log)
	}
	if strings.Contains(log, "left nothing") || !strings.Contains(log, "1 incomplete source could not be removed and is named above") {
		t.Fatalf("the summary:\n%s", log)
	}
}

// ---- what the independent review found (DECISIONS MK26) ---------------------------------

// hostile is a name with everything a terminal obeys: a clear-screen, a
// title change with its BEL, a colour, a reordering character and a newline.
const hostile = "e\x1b[2J\x1b]0;pwn\x07\x1b[41m\u202e\nx"

func assertNoControls(t *testing.T, what, s string) {
	t.Helper()
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == 0x202e || (r >= 0x80 && r < 0xa0) {
			t.Fatalf("%s holds the raw character %U: %q", what, r, s)
		}
	}
}

// A local error that carries an archive entry's name inside the
// extractor's own sentence is text by the time the job holds it.
func TestCopyErrTextEscapesWrappedLocalErrors(t *testing.T) {
	pe := &fs.PathError{Op: "write", Path: "/home/u/dump/d/" + hostile, Err: errors.New("file too large")}
	for name, err := range map[string]error{
		"bare":            pe,
		"wrapped":         fmt.Errorf("writing %s: %w", "escaped-already", pe),
		"by value, twice": fmt.Errorf("%w; and what was written could not all be removed: %v", fmt.Errorf("the stream broke"), pe),
		"a link error":    &os.LinkError{Op: "link", Old: "/a/" + hostile, New: "/b/" + hostile, Err: errors.New("no")},
		"the daemon":      &engine.Error{Msg: "no such " + hostile},
		"invalid UTF-8":   errors.New("bad \xff\xfe name"),
	} {
		got := copyErrText(err)
		assertNoControls(t, name, got)
		if name != "invalid UTF-8" && !strings.Contains(got, `\x1b[2J`) {
			t.Errorf("%s: the name is not shown as text: %q", name, got)
		}
		if name == "invalid UTF-8" && got != `bad \xff\xfe name` {
			t.Errorf("invalid bytes: %q", got)
		}
	}
	// Text that is already escaped is not escaped twice.
	if got := copyVisible(`a\x1b[2J \\ plain — é`); got != `a\x1b[2J \\ plain — é` {
		t.Fatalf("clean text was changed: %q", got)
	}
}

// The same through the job: a write that fails on a hostile-named entry of
// a marked directory.
func TestCopySetJobEscapesALocalWriteError(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes anywhere")
	}
	root := t.TempDir()
	folder := filepath.Join(root, "dump")
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(folder, "d"), 0o755); _ = os.Chmod(folder, 0o755) })
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Name: "d/", Typeflag: tar.TypeDir, Mode: 0o755})
	_ = tw.WriteHeader(&tar.Header{Name: "d/first", Typeflag: tar.TypeReg, Mode: 0o644, Size: 1})
	_, _ = tw.Write([]byte("1"))
	n1 := buf.Len()
	_ = tw.WriteHeader(&tar.Header{Name: "d/" + hostile, Typeflag: tar.TypeReg, Mode: 0o644, Size: 1, Format: tar.FormatPAX})
	_, _ = tw.Write([]byte("2"))
	_ = tw.Close()
	all := buf.Bytes()
	eng := &fakeArchives{reply: map[string]func() (engine.Archive, error){
		"/a/d": func() (engine.Archive, error) {
			// After the first file is written, the directory stops taking
			// new files: creating the hostile-named one fails locally.
			body := io.MultiReader(bytes.NewReader(all[:n1]), &hookReader{hook: func() { _ = os.Chmod(filepath.Join(folder, "d"), 0o555) }}, bytes.NewReader(all[n1:]))
			return engine.Archive{Content: io.NopCloser(body), Stat: engine.PathStat{Name: "d"}}, nil
		},
	}}
	j := runSet(t, eng, folder, "/a/d")
	if j.State != jobs.Failed {
		t.Fatalf("job %v %q\n%s", j.State, j.Err, jobLog(j))
	}
	for _, line := range append(append([]string{}, j.Log...), j.Status, j.Err) {
		assertNoControls(t, "the job's text", line)
	}
	if !strings.Contains(jobLog(j), `\x1b[2J`) || !strings.Contains(j.Err, `\x1b[2J`) {
		t.Fatalf("the failing name is not in the job as text: %q\n%s", j.Err, jobLog(j))
	}
}

// hookReader runs a hook once, when it is first read, and holds no bytes.
type hookReader struct{ hook func() }

func (h *hookReader) Read([]byte) (int, error) {
	if h.hook != nil {
		h.hook()
		h.hook = nil
	}
	return 0, io.EOF
}

// The single-path job has the same sentence to keep.
func TestCopyOutJobEscapesALocalError(t *testing.T) {
	b := newBench(t, benchOpts{seed: func(s *fakeengine.Server) {
		s.SeedDemo()
		s.SeedFiles("shop-web-1", fakeengine.FileSpec{Path: "/etc/nginx/" + hostile + "/" + strings.Repeat("n", 300), Mode: 0o644, Content: []byte("x")})
	}})
	b.exportHome()
	b.copyForm("o", "/etc/nginx")
	b.typeText("~/out")
	b.keys("enter")
	j := b.waitJob(b.lastJob().ID)
	// A 300-byte file name cannot be created here: a local error, with the
	// hostile directory's name in its path.
	if j.State != jobs.Failed {
		t.Skipf("this filesystem took the name: %v", j.State)
	}
	assertNoControls(t, "the job's error", j.Err)
	for _, l := range j.Log {
		assertNoControls(t, "the job's output", l)
	}
}

// A source that failed for a reason of its own while the cancel arrived
// keeps its reason: it is a failed source, not a cancelled one.
func TestCopySetFailureDuringACancelKeepsItsReason(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "dump")
	m := jobs.NewManager()
	t.Cleanup(m.Close)
	var id int
	eng := &fakeArchives{reply: map[string]func() (engine.Archive, error){
		"/a/one": setArchiveOf(t, "one", setTarEntry{name: "one", body: "1"}),
		"/a/gone": func() (engine.Archive, error) {
			m.Cancel(id) // the cancel arrives while the daemon is refusing
			return engine.Archive{}, &engine.Error{Msg: "Could not find the file /a/gone"}
		},
	}}
	started := make(chan struct{})
	id = m.Start("copy out", "test", textJob(func(ctx context.Context, r *jobs.Run) error {
		<-started
		return runCopySet(ctx, r, eng, copySetJob{container: "c", id: "id", folder: folder, sources: []copySetSource{
			{path: "/a/one", base: "one"}, {path: "/a/gone", base: "gone"},
		}})
	}))
	close(started)
	m.Wait()
	j, _ := m.Get(id)
	log := jobLog(j)
	if !strings.Contains(log, "failed /a/gone: ") || !strings.Contains(log, "Could not find the file /a/gone") || strings.Contains(log, "cancelled /a/gone") {
		t.Fatalf("the daemon's reason was lost:\n%s", log)
	}
	// Every source was tried and none was stopped: the cancel stopped nothing.
	if j.State != jobs.Succeeded || !strings.Contains(log, "kept 1 of 2 sources") {
		t.Fatalf("job %v %q\n%s", j.State, j.Err, log)
	}
}

// A partial tree the job cannot even look at is not called removed.
func TestCopySetLeftoverItCannotSee(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root sees everything")
	}
	root := t.TempDir()
	folder := filepath.Join(root, "dump")
	t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Name: "stuck", Typeflag: tar.TypeReg, Mode: 0o644, Size: 1 << 20})
	_, _ = tw.Write(make([]byte, 4096))
	eng := &fakeArchives{reply: map[string]func() (engine.Archive, error){
		"/a/stuck": func() (engine.Archive, error) {
			body := &failingReader{r: bytes.NewReader(buf.Bytes()), hook: func() { _ = os.Chmod(folder, 0o000) }}
			return engine.Archive{Content: body, Stat: engine.PathStat{Name: "stuck"}}, nil
		},
	}}
	j := runSet(t, eng, folder, "/a/stuck")
	_ = os.Chmod(folder, 0o755)
	if !exists(filepath.Join(folder, "stuck")) {
		t.Skip("this filesystem let the partial file be removed")
	}
	log := jobLog(j)
	if j.State != jobs.Failed || strings.Contains(log, "removed what it wrote") || strings.Contains(log, "removed the new folder") || !strings.Contains(log, "is left, incomplete") {
		t.Fatalf("job %v\n%s", j.State, log)
	}
	if !strings.Contains(j.Status, "could not be removed") {
		t.Fatalf("status %q", j.Status)
	}
}

// A job that kept nothing does not end on a status that says it wrote.
func TestCopySetStatusWhenNothingIsKept(t *testing.T) {
	b, home := bigFileBench(t)
	id := b.copySet("~/dump", "/var/lib/nginx/big.db", "/run/nginx.pid")
	b.until("the first source to be in flight", func() bool { return exists(filepath.Join(home, "dump", "big.db")) })
	b.m.jobs.Cancel(id)
	j := b.waitJob(id)
	if j.State != jobs.Cancelled || strings.Contains(j.Status, "wrote") || !strings.Contains(j.Status, "kept 0 of 2 · nothing of the copy is on this machine") {
		t.Fatalf("job %v, status %q", j.State, j.Status)
	}
}

// A directory of devices does not push the other sources' results out of
// the job's bounded output.
func TestCopySetBoundsSkippedLines(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "dump")
	devs := []setTarEntry{{name: "dev/", typ: tar.TypeDir, mode: 0o755}}
	for i := 0; i < 600; i++ {
		devs = append(devs, setTarEntry{name: fmt.Sprintf("dev/tty%d", i), typ: tar.TypeChar})
	}
	eng := &fakeArchives{reply: map[string]func() (engine.Archive, error){
		"/a/dev": setArchiveOf(t, "dev", devs...),
	}}
	j := runSet(t, eng, folder, "/a/first", "/a/dev")
	log := jobLog(j)
	if j.State != jobs.Succeeded || j.LogDropped != 0 {
		t.Fatalf("job %v, %d lines dropped", j.State, j.LogDropped)
	}
	for _, w := range []string{"from c — 2 paths", "failed /a/first: ", "copied /a/dev to ", "skipped dev/tty0: ", "skipped 580 more of /a/dev, not listed", "600 skipped", "kept 1 of 2 sources"} {
		if !strings.Contains(log, w) {
			t.Errorf("the job's output lacks %q:\n%s", w, log)
		}
	}
	if n := strings.Count(log, "\nskipped dev/tty"); n != copySkippedShown {
		t.Fatalf("%d skipped entries are listed by name", n)
	}
}

// Every archive body is closed, whatever became of its source.
type closeCounter struct {
	io.Reader
	closed *int
}

func (c closeCounter) Close() error { *c.closed++; return nil }

func TestCopySetClosesEveryArchive(t *testing.T) {
	root := t.TempDir()
	closed := 0
	counted := func(statName string, entries ...setTarEntry) func() (engine.Archive, error) {
		return func() (engine.Archive, error) {
			return engine.Archive{Content: closeCounter{setTarOf(t, entries...), &closed}, Stat: engine.PathStat{Name: statName}}, nil
		}
	}
	eng := &fakeArchives{reply: map[string]func() (engine.Archive, error){
		"/a/ok":    counted("ok", setTarEntry{name: "ok", body: "1"}),
		"/a/wrong": counted("other", setTarEntry{name: "wrong", body: "1"}),
		"/a/climb": counted("climb", setTarEntry{name: "../x", body: "1"}),
		"/a/empty": counted("empty"),
	}}
	j := runSet(t, eng, filepath.Join(root, "dump"), "/a/ok", "/a/wrong", "/a/climb", "/a/empty")
	if j.State != jobs.Succeeded || closed != 4 {
		t.Fatalf("job %v: %d of 4 archive bodies were closed", j.State, closed)
	}
}

// Hostile names in the form, the left-out list, the status line and the
// job's title and target: text everywhere.
func TestCopySetFormEscapesNames(t *testing.T) {
	evilPath := "/srv/" + hostile
	b := newBench(t, benchOpts{width: 120, height: 40, seed: func(s *fakeengine.Server) {
		s.SeedDemo()
		s.SetChanges("shop-web-1", append(fakeengine.DemoChanges(), fakeengine.Changed("/srv"), fakeengine.Added(evilPath))...)
		s.SeedFiles("shop-web-1", fakeengine.FileSpec{Path: evilPath, Mode: 0o644, Content: []byte("x")})
	}})
	home := b.exportHome()
	b.openFilesOn(KindContainers, "shop-web-1")
	b.until("the change list", func() bool { return b.m.fs.chgRead })
	b.m.fs.containerName = "web-" + hostile // a daemon can call a container anything
	frame := func(what string) {
		t.Helper()
		b.m.dirty = true
		raw := b.m.View()
		for _, bad := range []string{"\x1b[2J", "\x1b]0;", "\x07", "\x1b[41m", "\u202e"} {
			if strings.Contains(raw, bad) {
				t.Fatalf("%s: the frame holds %q", what, bad)
			}
		}
	}
	d := b.setForm(evilPath, "/var/lib/nginx/state.db")
	d.cp.left = append(d.cp.left, copySetLeft{path: "/gone/" + hostile, why: "deleted by the container: there is nothing to copy"})
	frame("the set form")
	text := b.dialogText()
	for _, want := range []string{`/srv/e\x1b[2J\x1b]0;pwn\x07`, `web-e\x1b[2J`, `/gone/e\x1b[2J`} {
		if !strings.Contains(text, want) {
			t.Errorf("the form does not show %q as text:\n%s", want, text)
		}
	}
	b.typeText("~/dump")
	for i := 0; i < 6; i++ {
		frame("the set form, scrolled")
		b.keys("pgdown")
	}
	b.keys("enter")
	frame("the status line after the start")
	if !strings.Contains(b.m.status.text, `web-e\x1b[2J`) {
		t.Fatalf("status %q", b.m.status.text)
	}
	j := b.waitJob(b.lastJob().ID)
	for _, line := range append(append([]string{}, j.Log...), j.Status, j.Err, j.Title, j.Target) {
		assertNoControls(t, "the job's text", line)
	}
	if j.State != jobs.Succeeded || !strings.Contains(j.Target, `web-e\x1b[2J`) || !strings.Contains(jobLog(j), `from web-e\x1b[2J`) {
		t.Fatalf("job %v target %q\n%s", j.State, j.Target, jobLog(j))
	}
	if !exists(filepath.Join(home, "dump", hostile)) {
		t.Fatal("the hostile-named file is not in the folder under its own name")
	}
	frame("the desk after the job")
}

// A refusal naming very long paths still leaves the keys on screen.
func TestCopySetLongConflictKeepsTheKeys(t *testing.T) {
	a, c := "/srv/"+strings.Repeat("L", 1500)+"/same", "/srv/"+strings.Repeat("M", 1500)+"/same"
	why := copySetConflict([]string{a, c})
	if len([]rune(why)) > 400 || !strings.Contains(why, "/srv/LLLL") || !strings.Contains(why, "MMMM/same") || !strings.Contains(why, "would both be written as same") {
		t.Fatalf("the refusal (%d runes): %s", len([]rune(why)), why)
	}
	b := newBench(t, benchOpts{width: 80, height: 24, seed: func(s *fakeengine.Server) {
		s.SeedDemo()
		s.SetChanges("shop-web-1", fakeengine.Changed("/srv"), fakeengine.Added(a), fakeengine.Added(c))
	}})
	b.exportHome()
	b.setForm(a, c)
	b.assertFrameGeometry()
	lines, _, h := b.m.renderDialog()
	if h > b.m.height || len(lines) > b.m.height {
		t.Fatalf("the dialog is %d lines in a terminal of %d", len(lines), b.m.height)
	}
	if text := b.dialogText(); !strings.Contains(text, "would both be written as same") || !strings.Contains(text, "Esc cancel") || !strings.Contains(text, "New local folder") {
		t.Fatalf("the form lost the refusal, the field or the keys:\n%s", b.screen())
	}
	// Any long refusal is cut to its place: the keys stay on screen.
	b.m.dlg.formErr = strings.Repeat("a long refusal ", 200)
	lines, _, _ = b.m.renderDialog()
	if len(lines) > b.m.height || !strings.Contains(b.dialogText(), "Esc cancel") {
		t.Fatalf("with a long refusal the dialog is %d lines:\n%s", len(lines), b.screen())
	}
}
