package e2e

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/fardani235/docker-desk/internal/fakeengine"
	"github.com/fardani235/docker-desk/internal/ptyscreen"
)

const ctrlU = "\x15" // a text input's "delete to the start"

// launchHome starts the desk with HOME pointing at a fresh folder: what ~
// means in the copy forms.
func launchHome(t *testing.T, srv *fakeengine.Server, rows, cols int, args ...string) (*desk, string) {
	t.Helper()
	home := t.TempDir()
	term, err := ptyscreen.Start(rows, cols, []string{"DOCKER_HOST=" + srv.Host(), "HOME=" + home}, binary, args...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(term.Close)
	return &desk{t: t, srv: srv, term: term}, home
}

// webFiles opens shop-web-1's Files view and puts the cursor on the last
// row the filter finds.
func (d *desk) webFiles(filter string) {
	d.t.Helper()
	d.see("2 Containers (13)")
	d.keys("2", "/", "s", "h", "o", "p", "-", "w", "e", "b", ptyscreen.Enter)
	d.see("3 Details: shop-web-1")
	d.keys("F")
	d.see("15 listed by the daemon")
	d.keys("/")
	for _, r := range filter {
		d.keys(string(r))
	}
	d.keys(ptyscreen.Enter, "G")
}

// escThen presses Esc and lets it be read as Esc before the next key: a key
// that follows it within a few milliseconds is read by the terminal layer as
// Alt+key, and is lost — "/" then never opens the filter, and the letters
// meant for it reach the tree as keys.
func (d *desk) escThen(keys ...string) {
	d.t.Helper()
	d.keys(ptyscreen.Esc)
	time.Sleep(120 * time.Millisecond)
	d.keys(keys...)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(wait); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// TestCopyOut copies a file the container added out of shop-web-1 through
// the real binary, in read-only mode: the local file has the container's
// bytes and mode, and only GETs reached the daemon.
func TestCopyOut(t *testing.T) {
	srv := startFake(t, func(s *fakeengine.Server) { s.SeedDemo() })
	d, home := launchHome(t, srv, 40, 140, "--read-only")
	d.webFiles("state.db")
	d.see("▸", "state.db", "added")
	d.keys("o")
	d.see("Copy out of the container", "/var/lib/nginx/state.db", "Local destination")
	d.keys("~/state.db")
	dest := filepath.Join(home, "state.db")
	d.see("will write " + dest)
	d.keys(ptyscreen.Enter)
	// The status line says "started", then, a moment later, how the job
	// ended: the file itself is the witness.
	want, _ := srv.ContainerFile("shop-web-1", "/var/lib/nginx/state.db")
	waitFor(t, "the copied file", func() bool {
		fi, err := os.Lstat(dest)
		return err == nil && fi.Size() == int64(len(want.Content))
	})
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != string(want.Content) {
		t.Fatalf("the local file differs from the container's: %v", err)
	}
	if fi, _ := os.Lstat(dest); fi.Mode() != 0o640 {
		t.Fatalf("mode %v, the container's is 0640", fi.Mode())
	}
	d.keys(ptyscreen.Esc, ptyscreen.Esc, "5")
	d.see("copy out of container", "shop-web-1:/var/lib/nginx/state.db")
	for _, r := range srv.Requests() {
		if r.Mutating() {
			t.Fatalf("a copy out sent %s", r)
		}
	}
	if n := srv.CountRequests("GET", `/containers/[^/]+/archive$`); n != 1 {
		t.Fatalf("%d archive reads", n)
	}
	d.keys("q")
	d.quit()
}

// TestCopyIn copies a local directory into shop-web-1: the form, the
// confirmation (captured), y, the fake's tree, and the change list read
// again. Then an existing local destination for a copy out is refused
// before any archive request.
func TestCopyIn(t *testing.T) {
	srv := startFake(t, func(s *fakeengine.Server) { s.SeedDemo() })
	d, home := launchHome(t, srv, 42, 150)
	src := filepath.Join(home, "assets")
	_ = os.MkdirAll(filepath.Join(src, "js"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "index.html"), []byte("<h1>new front page</h1>\n"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "js", "app.js"), []byte("console.log('shop')\n"), 0o644)
	_ = os.Symlink("js/app.js", filepath.Join(src, "main.js"))

	d.webFiles("nginx.conf")
	d.see("▸", "nginx.conf")
	d.keys("i")
	d.see("Copy into the container", "Local source", "> /etc/nginx/nginx.conf")
	d.keys("~/assets", ptyscreen.Tab, ctrlU, "/srv/assets")
	d.see("will read "+src, "> /srv/assets")
	d.shot("56-copy-in-form")
	d.keys(ptyscreen.Enter)
	d.see("Copy into container", "2 files, 2", "1 symlink (5 entries), 44 B.", "Into the container at /srv/assets", "are replaced", "y proceed")
	d.shot("57-copy-in-confirm")
	if n := len(srv.Mutations()); n != 0 {
		t.Fatalf("the form and the confirmation sent %v", srv.Mutations())
	}
	changes := srv.CountRequests("GET", `/containers/[^/]+/changes$`)
	d.consent("y")
	d.see("Copied into shop-web-1; its change list was read again")
	if n := srv.CountRequests("GET", `/containers/[^/]+/changes$`); n != changes+1 {
		t.Fatalf("the change list was read %d more times", n-changes)
	}
	var tree []string
	for _, f := range srv.ContainerFiles("shop-web-1", "/srv/assets") {
		line := f.Path
		if f.Link != "" {
			line += " -> " + f.Link
		}
		tree = append(tree, line)
	}
	if got := strings.Join(tree, " | "); got != "/srv/assets | /srv/assets/index.html | /srv/assets/js | /srv/assets/js/app.js | /srv/assets/main.js -> js/app.js" {
		t.Fatalf("the container's tree: %s", got)
	}
	if f, _ := srv.ContainerFile("shop-web-1", "/srv/assets/js/app.js"); string(f.Content) != "console.log('shop')\n" {
		t.Fatalf("app.js holds %q", f.Content)
	}
	log := mutationPaths(srv)
	if !matchInOrder(log, `^PUT /containers/[0-9a-f]{64}/archive$`) {
		t.Fatalf("want one upload and nothing else; got %v", log)
	}
	if ups := srv.Uploads(); len(ups) != 1 || ups[0].Path != "/srv" {
		t.Fatalf("uploads %+v", ups)
	}
	// The view shows it: an added directory, its contents counted.
	d.escThen("/", "a", "s", "s", "e", "t", "s", ptyscreen.Enter, "G")
	d.see("assets/", "added")

	// Copy out to a path that exists: refused in the form, nothing read.
	d.escThen("/", "n", "g", "i", "n", "x", ".", "c", "o", "n", "f", ptyscreen.Enter, "G")
	d.keys("o")
	d.see("Copy out of the container")
	d.keys("~/assets", ptyscreen.Enter)
	d.see("already exists:", "Name one that does not exist.")
	if n := srv.CountRequests("GET", `/containers/[^/]+/archive$`); n != 0 {
		t.Fatalf("a refused copy out read the archive %d times", n)
	}
	d.keys(ptyscreen.Esc, ptyscreen.Esc, "q")
	d.quit()
}

// markFiltered clears the Files filter, finds one path with a new one and
// marks the last row it shows: what an operator does to mark a path deep in
// the tree.
func (d *desk) markFiltered(filter string, marked int) {
	d.t.Helper()
	d.escThen("/")
	for _, r := range filter {
		d.keys(string(r))
	}
	d.keys(ptyscreen.Enter, "G", " ")
	d.see(fmt.Sprintf("%d marked", marked), fmt.Sprintf("o copy %d marked out", marked))
}

// archiveAsks is the path of every archive GET the fake daemon received, in
// order.
func archiveAsks(t *testing.T, srv *fakeengine.Server) []string {
	t.Helper()
	var out []string
	for _, r := range srv.Requests() {
		if r.Method != "GET" || !strings.HasSuffix(r.Path, "/archive") {
			continue
		}
		q, err := url.ParseQuery(r.Query)
		if err != nil {
			t.Fatalf("query %q: %v", r.Query, err)
		}
		out = append(out, q.Get("path"))
	}
	return out
}

// localTree lists what is beneath root, one "path mode" a line, sorted.
func localTree(t *testing.T, root string) string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		fi, _ := e.Info()
		out = append(out, rel+" "+fi.Mode().String())
		return nil
	})
	sort.Strings(out)
	return strings.Join(out, " | ")
}

// TestCopyMarkedSet marks three paths of shop-web-1 — a file the container
// added, a directory it added and a file it changed — and copies them into
// one new folder through the real binary: the form (captured) lists where
// each lands before anything is sent, the job sends one archive GET per
// path in mark order, and the local tree is those three under their own
// names. The finished job is captured too.
func TestCopyMarkedSet(t *testing.T) {
	srv := startFake(t, func(s *fakeengine.Server) { s.SeedDemo() })
	d, home := launchHome(t, srv, 40, 140)
	d.webFiles("state.db")
	d.see("▸", "state.db", "added", "Space mark")
	d.keys(" ")
	d.see("▸✓", "1 marked", "o copy 1 marked out")
	d.markFiltered("client_temp", 2)
	d.markFiltered("nginx.conf", 3)
	d.escThen() // the filter: the marks it hid are still counted
	d.see("3 marked")
	if n := srv.CountRequests("GET", `/containers/[^/]+/archive$`); n != 0 {
		t.Fatalf("marking read the archive %d times", n)
	}

	d.keys("o")
	d.see("Copy the marked paths out of the container", "3 marked paths to copy", "New local folder")
	d.keys("~/dump")
	dump := filepath.Join(home, "dump")
	d.see("will create "+dump, filepath.Join(dump, "state.db"), filepath.Join(dump, "client_temp"), filepath.Join(dump, "nginx.conf"), "Enter copy 3 paths")
	d.shot("100-copy-set-form")
	if n := srv.CountRequests("GET", `/containers/[^/]+/archive$`); n != 0 {
		t.Fatalf("the set form read the archive %d times", n)
	}
	if _, err := os.Lstat(dump); err == nil {
		t.Fatal("the form made the folder")
	}
	d.keys(ptyscreen.Enter)
	d.see("copy out of 3 paths")
	want, _ := srv.ContainerFile("shop-web-1", "/etc/nginx/nginx.conf")
	waitFor(t, "the last source", func() bool {
		fi, err := os.Lstat(filepath.Join(dump, "nginx.conf"))
		return err == nil && fi.Size() == int64(len(want.Content))
	})
	// The finished job, read in the Jobs pane.
	d.escThen("5", ptyscreen.Enter)
	d.see("succeeded", "copy out of 3 paths", "shop-web-1: 3 paths",
		"copied /var/lib/nginx/state.db to", "copied /var/cache/nginx/client_temp to", "copied /etc/nginx/nginx.conf to",
		"kept 3 of 3 sources", "nothing was changed on the daemon")
	d.shot("101-copy-set-job")

	if got, want := localTree(t, dump), ". drwxr-xr-x | client_temp drwxr-xr-x | client_temp/00000001 -rw------- | nginx.conf -rw-r--r-- | state.db -rw-r-----"; got != want {
		t.Fatalf("the local tree:\n%s\nwant\n%s", got, want)
	}
	for local, in := range map[string]string{"state.db": "/var/lib/nginx/state.db", "nginx.conf": "/etc/nginx/nginx.conf", "client_temp/00000001": "/var/cache/nginx/client_temp/00000001"} {
		f, _ := srv.ContainerFile("shop-web-1", in)
		if got, err := os.ReadFile(filepath.Join(dump, local)); err != nil || string(got) != string(f.Content) {
			t.Fatalf("%s differs from the container's %s: %v", local, in, err)
		}
	}
	// One GET per path, in the order they were marked; nothing else written
	// on this machine, nothing changed on the daemon.
	if got, want := strings.Join(archiveAsks(t, srv), " "), "/var/lib/nginx/state.db /var/cache/nginx/client_temp /etc/nginx/nginx.conf"; got != want {
		t.Fatalf("archive requests %q, want %q", got, want)
	}
	if es, _ := os.ReadDir(home); len(es) != 1 {
		t.Fatalf("the home folder holds %d entries beside the new folder", len(es)-1)
	}
	for _, r := range srv.Requests() {
		if r.Mutating() {
			t.Fatalf("a set copy sent %s", r)
		}
	}
	d.keys(ptyscreen.Esc, "q")
	d.quit()
}

// TestCopyMarkedSetWithAMissingPath copies three marked paths in read-only
// mode when the first has gone by the time its archive is asked for: that
// source fails with the daemon's message and leaves nothing, the other two
// are copied, and the job succeeds and says which.
func TestCopyMarkedSetWithAMissingPath(t *testing.T) {
	srv := startFake(t, func(s *fakeengine.Server) { s.SeedDemo() })
	d, home := launchHome(t, srv, 40, 140, "--read-only")
	d.webFiles("nginx.pid")
	d.keys(" ")
	d.see("1 marked")
	d.markFiltered("state.db", 2)
	d.markFiltered("nginx.conf", 3)
	d.escThen("o")
	d.see("Copy the marked paths out of the container", "3 marked paths to copy")
	// The pid file goes away between the form and its request.
	srv.FailNext("GET", `/containers/[^/]+/archive$`, 404, "Could not find the file /run/nginx.pid in container shop-web-1", 1)
	d.keys("~/logs", ptyscreen.Enter)
	logs := filepath.Join(home, "logs")
	want, _ := srv.ContainerFile("shop-web-1", "/etc/nginx/nginx.conf")
	waitFor(t, "the last source", func() bool {
		fi, err := os.Lstat(filepath.Join(logs, "nginx.conf"))
		return err == nil && fi.Size() == int64(len(want.Content))
	})
	d.escThen("5", ptyscreen.Enter)
	d.see("succeeded", "copy out of 3 paths",
		"failed /run/nginx.pid:", "Could not find the file", "nothing of it was written",
		"copied /var/lib/nginx/state.db to", "copied /etc/nginx/nginx.conf to",
		"kept 2 of 3 sources", "1 failed and left nothing", "only read (GET)")
	if got, want := localTree(t, logs), ". drwxr-xr-x | nginx.conf -rw-r--r-- | state.db -rw-r-----"; got != want {
		t.Fatalf("the local tree:\n%s\nwant\n%s", got, want)
	}
	// Every source was asked for, the failed one included, and in order.
	if got, want := strings.Join(archiveAsks(t, srv), " "), "/run/nginx.pid /var/lib/nginx/state.db /etc/nginx/nginx.conf"; got != want {
		t.Fatalf("archive requests %q, want %q", got, want)
	}
	for _, r := range srv.Requests() {
		if r.Mutating() {
			t.Fatalf("a read-only set copy sent %s", r)
		}
	}
	d.keys(ptyscreen.Esc, "q")
	d.quit()
}
