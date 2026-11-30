package ui

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/fardani235/docker-desk/internal/fakeengine"
)

// Marks in the Files view (copy-marked-paths, tasks 1.1–1.5).

// ---- helpers ----------------------------------------------------------------------

// webMarks opens shop-web-1's Files view and marks the paths, in order, as
// the operator does: the cursor on each, then Space.
func (b *bench) webMarks(paths ...string) {
	b.t.Helper()
	if !b.m.fs.open {
		b.openFilesOn(KindContainers, "shop-web-1")
		b.until("the change list", func() bool { return b.m.fs.chgRead })
	}
	for _, p := range paths {
		b.filesGo(p)
		b.keys(" ")
	}
	b.settle()
}

func (b *bench) marked() []string { return b.m.fs.marks.list() }

// ---- 1.1 the set -------------------------------------------------------------------

func TestMarkSet(t *testing.T) {
	var s markSet
	if s.len() != 0 || s.has("/a") || len(s.list()) != 0 {
		t.Fatal("an empty set holds something")
	}
	s.drop("/a") // dropping what is not there is nothing
	for _, p := range []string{"/c", "/a", "/b"} {
		if !s.toggle(p) {
			t.Fatalf("toggle(%s) did not mark it", p)
		}
	}
	if got := s.list(); !reflect.DeepEqual(got, []string{"/c", "/a", "/b"}) {
		t.Fatalf("mark order %q", got)
	}
	// Toggling off, and on again: it goes to the end.
	if s.toggle("/a") || s.has("/a") || s.len() != 2 {
		t.Fatalf("toggling off left %q", s.list())
	}
	s.toggle("/a")
	if got := s.list(); !reflect.DeepEqual(got, []string{"/c", "/b", "/a"}) {
		t.Fatalf("after marking again %q", got)
	}
	// list is a copy: changing it does not change the set.
	l := s.list()
	l[0] = "/x"
	if !s.has("/c") || s.has("/x") {
		t.Fatal("list handed out the set's own slice")
	}
	s.drop("/b")
	if got := s.list(); !reflect.DeepEqual(got, []string{"/c", "/a"}) || s.has("/b") {
		t.Fatalf("after drop %q", got)
	}
	s.clear()
	if s.len() != 0 || s.has("/c") || len(s.list()) != 0 {
		t.Fatal("clear left a mark")
	}
	s.toggle("/z") // usable again after clear
	if !s.has("/z") {
		t.Fatal("no mark after clear")
	}
}

// ---- 1.2 Space ---------------------------------------------------------------------

func TestMarkSpaceOnAContainer(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	b.openFilesOn(KindContainers, "shop-web-1")
	b.until("the change list", func() bool { return b.m.fs.chgRead })
	b.srv.ResetRequests()
	b.filesGo("/etc/nginx/nginx.conf")
	b.keys(" ")
	if b.m.fs.cursor != "/etc/nginx/nginx.conf" {
		t.Fatalf("Space moved the cursor to %q", b.m.fs.cursor)
	}
	b.filesGo("/var/lib/nginx/state.db")
	b.keys(" ")
	if got := b.marked(); !reflect.DeepEqual(got, []string{"/etc/nginx/nginx.conf", "/var/lib/nginx/state.db"}) {
		t.Fatalf("marks %q", got)
	}
	// Both rows carry the gutter mark: beside the cursor, and without it.
	if l := b.lineWith("state.db"); !strings.Contains(l, "▸✓") {
		t.Errorf("the highlighted marked row has no gutter mark: %q", l)
	}
	if l := b.lineWith("nginx.conf"); !strings.Contains(l, " ✓") || strings.Contains(l, "▸") {
		t.Errorf("the other marked row: %q", l)
	}
	b.see("2 marked", "o copy 2 marked out")
	// A row that is not marked has none.
	if l := b.lineWith("nginx.pid"); strings.Contains(l, "✓") {
		t.Errorf("an unmarked row is drawn marked: %q", l)
	}
	// Unmarking: the mark leaves the row and the count drops.
	b.keys(" ")
	if got := b.marked(); !reflect.DeepEqual(got, []string{"/etc/nginx/nginx.conf"}) {
		t.Fatalf("after unmarking %q", got)
	}
	if l := b.lineWith("state.db"); strings.Contains(l, "✓") {
		t.Errorf("the unmarked row keeps its mark: %q", l)
	}
	b.see("1 marked", "o copy 1 marked out")
	b.keys(" ")
	b.filesGo("/etc/nginx/nginx.conf")
	b.keys(" ")
	b.filesGo("/var/lib/nginx/state.db")
	b.keys(" ")
	b.notSee("marked")
	b.see("o copy out")
	// Marking is the desk's own state: nothing was asked of the daemon.
	if n := b.archiveReads() + b.changeRequests(); n != 0 {
		t.Fatalf("marking sent %d requests", n)
	}
	b.noMutations("marking")
	b.assertFrameGeometry()
}

func TestMarkSpacePagesOnAnImage(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 30})
	b.openFilesOn(KindImages, "nginx:1.27")
	b.readArchive()
	b.keys("g", "j") // off the header, onto the first row
	before := b.m.fs.cursor
	b.keys(" ")
	if b.m.fs.marks.len() != 0 {
		t.Fatalf("Space on an image marked %q", b.marked())
	}
	after := b.m.fs.cursor
	if after == before {
		t.Fatalf("Space on an image did not page: the cursor stayed on %q", before)
	}
	// It is the page key it always was: PgDn from the same row ends on the same one.
	b.m.fs.cursor = before
	b.keys("pgdown")
	if b.m.fs.cursor != after {
		t.Fatalf("Space went to %q, PgDn to %q", after, b.m.fs.cursor)
	}
	b.notSee("marked")
	if strings.Contains(b.screenLines()[len(b.screenLines())-1], "Space mark") {
		t.Fatal("an image's footer offers marking")
	}
}

// ---- 1.3 a mark follows its path ----------------------------------------------------

func TestMarksSurviveTheFilter(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	b.webMarks("/etc/nginx/nginx.conf", "/var/lib/nginx/state.db")
	b.keys("/")
	b.typeText("state")
	b.keys("enter")
	if v, _ := b.m.filesView(); v.Has("/etc/nginx/nginx.conf") {
		t.Fatal("the filter did not hide nginx.conf")
	}
	if got := b.marked(); len(got) != 2 {
		t.Fatalf("the filter dropped a mark: %q", got)
	}
	b.see("2 marked", "o copy 2 marked out")
	b.keys("esc") // the filter, not the view
	if !b.m.fs.open || len(b.marked()) != 2 {
		t.Fatalf("clearing the filter: open %v, marks %q", b.m.fs.open, b.marked())
	}
	if l := b.lineWith("nginx.conf"); !strings.Contains(l, "✓") {
		t.Errorf("the hidden mark is not drawn once shown again: %q", l)
	}
}

func TestMarksSurviveTheOrder(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	b.webMarks("/var/lib/nginx/state.db", "/etc/nginx/nginx.conf")
	want := b.marked()
	b.keys("s")
	if got := b.marked(); !reflect.DeepEqual(got, want) {
		t.Fatalf("ordering changed the marks: %q", got)
	}
	b.keys("s", "h", "l") // back, and a directory closed and opened
	if got := b.marked(); !reflect.DeepEqual(got, want) {
		t.Fatalf("marks %q, want %q", got, want)
	}
	b.see("2 marked")
}

func TestMarksSurviveARefresh(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	b.webMarks("/var/lib/nginx/state.db", "/etc/nginx/nginx.conf")
	want := b.marked()
	before := b.changeRequests()
	b.keys("r")
	b.until("the change list read again", func() bool { return b.changeRequests() == before+1 && !b.m.fs.chgBusy })
	b.settle()
	if got := b.marked(); !reflect.DeepEqual(got, want) {
		t.Fatalf("a refresh changed the marks: %q", got)
	}
	// And the image's tree arriving under the changes keeps them too.
	b.keys("a")
	b.until("the archive to be read", func() bool { return b.m.filesBase() != nil && b.m.fs.run == nil })
	b.settle()
	if got := b.marked(); !reflect.DeepEqual(got, want) {
		t.Fatalf("reading the image changed the marks: %q", got)
	}
}

func TestMarkIsSweptWhenItsPathLeavesTheTree(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	b.webMarks("/var/lib/nginx/state.db", "/etc/nginx/nginx.conf")
	// The container no longer lists state.db: its path leaves the tree.
	var rest []fakeengine.Change
	for _, c := range fakeengine.DemoChanges() {
		if c.Path != "/var/lib/nginx/state.db" {
			rest = append(rest, c)
		}
	}
	b.srv.SetChanges("shop-web-1", rest...)
	before := b.changeRequests()
	b.keys("r")
	b.until("the change list read again", func() bool { return b.changeRequests() == before+1 && !b.m.fs.chgBusy })
	b.settle()
	// The sweep runs where the view is derived: the next drawing.
	b.see("1 marked", "o copy 1 marked out")
	if got := b.marked(); !reflect.DeepEqual(got, []string{"/etc/nginx/nginx.conf"}) {
		t.Fatalf("after the path left: %q", got)
	}
}

func TestMarksAreClearedOnClose(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	b.webMarks("/var/lib/nginx/state.db", "/etc/nginx/nginx.conf")
	b.keys("esc")
	if b.m.fs.open || b.m.fs.marks.len() != 0 {
		t.Fatalf("closed: open %v, marks %q", b.m.fs.open, b.marked())
	}
	// Opened again on the same container: none comes back.
	b.keys("F")
	b.settle()
	if !b.m.fs.open || b.m.fs.marks.len() != 0 {
		t.Fatalf("reopened: open %v, marks %q", b.m.fs.open, b.marked())
	}
	b.notSee("marked")
}

func TestMarksAreClearedOnAnotherContainer(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	b.webMarks("/var/lib/nginx/state.db")
	other := ""
	b.keys("esc")
	b.kind(KindContainers)
	for _, n := range b.rowNames() {
		if n != "shop-web-1" {
			other = n
			break
		}
	}
	if other == "" {
		t.Fatal("the demo has one container")
	}
	// Even a set that somehow outlived the close does not reach another
	// container: opening on another object clears it.
	b.m.fs.marks.toggle("/var/lib/nginx/state.db")
	b.openFilesOn(KindContainers, other)
	if b.m.fs.marks.len() != 0 {
		t.Fatalf("%s opened with marks %q", other, b.marked())
	}
	b.notSee("marked")
}

// ---- 1.4 hints, help, read-only ------------------------------------------------------

func TestMarkHintsAndHelp(t *testing.T) {
	b := newBench(t, benchOpts{width: 160, height: 50})
	b.openFilesOn(KindContainers, "shop-web-1")
	b.until("the change list", func() bool { return b.m.fs.chgRead })
	foot := func() string { return b.screenLines()[len(b.screenLines())-1] }
	for _, k := range []string{"Space mark", "o copy out"} {
		if !strings.Contains(foot(), k) {
			t.Errorf("the footer lacks %q: %q", k, foot())
		}
	}
	b.webMarks("/etc/nginx/nginx.conf", "/run/nginx.pid", "/var/lib/nginx/state.db")
	for _, k := range []string{"Space mark", "o copy 3 marked out"} {
		if !strings.Contains(foot(), k) {
			t.Errorf("the footer lacks %q: %q", k, foot())
		}
	}
	help := ansi.Strip(strings.Join(b.m.helpLines(200), "\n"))
	for _, want := range []string{
		"mark the highlighted path for a copy out, or unmark it",
		"one page; Ctrl+F and Ctrl+B too",
		"with paths marked: copy the marked paths out into one new folder",
		"copy the highlighted path out to a path on this machine",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("the help does not say %q", want)
		}
	}
	// The page keys still page on a container: Space no longer does.
	b.filesGo("/etc")
	b.keys("g")
	for _, k := range []string{"pgdown", "ctrl+f"} {
		b.keys("g")
		start := b.m.fs.cursor
		b.keys(k, k)
		if b.m.fs.cursor == start {
			t.Errorf("%s did not page on a container", k)
		}
	}
}

func TestMarkingInReadOnlyMode(t *testing.T) {
	b := newBench(t, benchOpts{readOnly: true, width: 160, height: 50})
	b.openFilesOn(KindContainers, "shop-web-1")
	b.until("the change list", func() bool { return b.m.fs.chgRead })
	b.srv.ResetRequests()
	b.webMarks("/etc/nginx/nginx.conf", "/var/lib/nginx/state.db")
	if got := b.marked(); len(got) != 2 {
		t.Fatalf("read-only mode refused a mark: %q", got)
	}
	b.see("2 marked", "Space mark", "o copy 2 marked out")
	if n := b.archiveReads() + b.changeRequests(); n != 0 {
		t.Fatalf("marking sent %d requests", n)
	}
	b.noMutations("marking in read-only mode")
}

// The root is not a row, and a view with nothing highlighted marks nothing.
func TestMarkNeedsAPath(t *testing.T) {
	b := newBench(t, benchOpts{width: 140, height: 50})
	b.openFilesOn(KindContainers, "shop-web-1")
	b.until("the change list", func() bool { return b.m.fs.chgRead })
	b.m.onFilesMarkKey(nil)
	if b.m.fs.marks.len() != 0 {
		t.Fatal("a mark with nothing highlighted")
	}
	v, ix := b.m.filesView()
	if len(v.Rows) == 0 {
		t.Fatal("no rows")
	}
	root := v.Rows[0]
	root.Node = ix.Root
	b.m.onFilesMarkKey(&root)
	if b.m.fs.marks.len() != 0 {
		t.Fatalf("the root was marked: %q", b.marked())
	}
}

// ---- 1.5 the documentation ----------------------------------------------------------

func TestMarkKeysAreDocumented(t *testing.T) {
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	readme := strings.Join(strings.Fields(string(data)), " ")
	for _, want := range []string{
		"`Space` marks the highlighted path",
		"`Space` no longer pages in a container's Files view",
		"`PgUp` `PgDn` `Ctrl+F` `Ctrl+B`",
		"**`o` with paths marked copies the set into one new folder.**",
		"docs/screens/100-copy-set-form.txt", "docs/screens/101-copy-set-job.txt",
	} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.md does not say %q", want)
		}
	}
}
