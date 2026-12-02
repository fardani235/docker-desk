package e2e

import (
	"bytes"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fardani235/docker-desk/internal/fakeengine"
	"github.com/fardani235/docker-desk/internal/ptyscreen"
)

const archiveRoute = `^/containers/[^/]+/archive$`

// fileCopySession starts the demo daemon, a second daemon listed as the
// context "staging" whose container stage-web has /srv/data, and the real
// binary on the first with the second added from the picker. HOME and TMPDIR
// are a folder of the desk's own: a copy must leave it empty.
func fileCopySession(t *testing.T, rows, cols int, seedLocal, seedFar func(*fakeengine.Server), args ...string) (d *desk, local, far *fakeengine.Server, home string) {
	t.Helper()
	local = startFake(t, func(s *fakeengine.Server) {
		s.SeedDemo()
		if seedLocal != nil {
			seedLocal(s)
		}
	})
	far = fakeengine.New()
	far.Name = "staging-host"
	far.StatsInterval = 100 * time.Millisecond
	far.AddContainer(fakeengine.ContainerSpec{Name: "stage-web", Image: "nginx:1.27"})
	far.SeedFiles("stage-web",
		fakeengine.FileSpec{Path: "/srv/data", Mode: fs.ModeDir | 0o755},
		fakeengine.FileSpec{Path: "/srv/data/keep.txt", Mode: 0o644, Content: []byte("keep me\n")},
	)
	if seedFar != nil {
		seedFar(far)
	}
	cleanup, err := far.StartTemp()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	cfg := t.TempDir()
	writeContext(t, cfg, "staging", far.Host())
	home = t.TempDir()
	env := []string{"DOCKER_HOST=" + local.Host(), "DOCKER_CONFIG=" + cfg, "HOME=" + home, "TMPDIR=" + home}
	d = launchEnv(t, local, rows, cols, env, args...)
	d.see("Docker Desk", "2 Containers (13)")
	d.keys("M")
	d.see("Contexts on "+cfg, "staging")
	d.keys(ptyscreen.Down, ptyscreen.Down)
	d.consent(ptyscreen.Enter)
	d.see("staging  ● connected")
	d.keys(ptyscreen.Esc)
	d.see("2 staging ●")
	return d, local, far, home
}

func emptyDir(t *testing.T, what, dir string) {
	t.Helper()
	left, _ := os.ReadDir(dir)
	var names []string
	for _, e := range left {
		names = append(names, e.Name())
	}
	if len(names) != 0 {
		t.Fatalf("%s: files on this machine: %v", what, names)
	}
}

func treeText(files []fakeengine.FileSpec) string {
	var sb strings.Builder
	for _, f := range files {
		sb.WriteString(f.Path + " " + f.Mode.String() + " " + f.Link + " " + string(f.Content) + "\n")
	}
	return sb.String()
}

// TestCopyFileBetweenDaemons is one sitting with the real binary and two
// daemons: C on a directory in a container's Files view, the daemon chooser,
// the container chooser, the destination form and the typed confirmation
// that names both ends; then the job that streams the archive from one
// daemon into the other under a new name. The source receives one archive
// GET and no mutation, the target one archive PUT, this machine no file.
func TestCopyFileBetweenDaemons(t *testing.T) {
	d, local, far, home := fileCopySession(t, 46, 160, nil, nil)
	before := treeText(local.ContainerFiles("shop-web-1", "/"))
	d.webFiles("client_temp")
	d.see("▸", "client_temp/", "added")
	local.ResetRequests()
	far.ResetRequests()

	// --- the daemon chooser: nothing sent ------------------------------------
	d.keys("C")
	d.see("Copy path to another daemon", "Copy shop-web-1:/var/cache/nginx/client_temp from this daemon to a container on:",
		"staging", far.Host(), "engine staging-host", "list its containers")
	d.shot("111-copy-file-destination")
	if len(far.Requests()) != 0 || len(local.Requests()) != 0 {
		t.Fatalf("the chooser sent requests: %v / %v", local.Requests(), far.Requests())
	}

	// --- the container chooser: one read of the target's list ----------------
	d.consent(ptyscreen.Enter)
	d.see("Copy path to a container on staging", "into a container on staging", "stage-web", "image nginx:1.27", "name the destination path")
	d.shot("112-copy-file-container")

	// --- the destination form: filled with the source path -------------------
	d.consent(ptyscreen.Enter)
	d.see("Destination path", "> /var/cache/nginx/client_temp", "container  stage-web", "Nothing has been sent yet", "read both daemons, then confirm")
	d.shot("113-copy-file-form")
	if n := local.CountRequests(http.MethodGet, archiveRoute) + far.CountRequests(http.MethodPut, archiveRoute) + len(local.Mutations()) + len(far.Mutations()); n != 0 {
		t.Fatalf("opening the form sent archive requests or mutations: %v / %v", local.Requests(), far.Requests())
	}
	d.keys(ctrlU, "/srv/data/cache")
	d.see("> /srv/data/cache")
	d.consent(ptyscreen.Enter)

	// --- the confirmation: both ends, the effect, the typed word -------------
	d.see("Type cache and press Enter to proceed", "from", "to         staging", far.Host(), "(context staging)",
		"container  shop-web-1", "path       /var/cache/nginx/client_temp", "source     a directory, with everything beneath it",
		"container  stage-web", "path       /srv/data/cache", "there      nothing yet: it is created",
		"no file is written on this machine", "the directory is created there")
	d.shot("114-copy-file-confirm")
	// y is not consent, nor is Enter without the word.
	d.consent("y", ptyscreen.Enter)
	d.see(`That is not "cache". Nothing was sent.`)
	if len(far.Mutations())+len(local.Mutations()) != 0 || local.CountRequests(http.MethodGet, archiveRoute) != 0 {
		t.Fatal("something was sent before the word was typed")
	}
	d.keys("\x7f", "c", "a", "c", "h", "e", ptyscreen.Enter)

	// --- the job --------------------------------------------------------------
	if err := d.term.WaitFor(20*time.Second, "✓ copy file between daemons /srv/data/cache on stage-web on staging from"); err != nil {
		t.Fatal(err)
	}
	// The tree arrived under the new name, with nothing nested and nothing
	// else there touched.
	got := treeText(far.ContainerFiles("stage-web", "/srv/data"))
	want := "/srv/data drwxr-xr-x  \n" +
		"/srv/data/cache drwxr-xr-x  \n" +
		"/srv/data/cache/00000001 -rw-------  partial upload\n\n" +
		"/srv/data/keep.txt -rw-r--r--  keep me\n\n"
	if got != want {
		t.Fatalf("the target's tree:\n%s\nwant:\n%s", got, want)
	}
	if n := local.CountRequests(http.MethodGet, archiveRoute); n != 1 {
		t.Fatalf("%d archive GETs on the source", n)
	}
	if m := local.Mutations(); len(m) != 0 {
		t.Fatalf("the source received mutating requests: %v", m)
	}
	if treeText(local.ContainerFiles("shop-web-1", "/")) != before {
		t.Fatal("a path in the source container changed")
	}
	if m := far.Mutations(); len(m) != 1 || m[0].Method != http.MethodPut || far.CountRequests(http.MethodPut, archiveRoute) != 1 {
		t.Fatalf("the target's mutations: %v", m)
	}
	ups := far.Uploads()
	if len(ups) != 1 || ups[0].Path != "/srv/data" || strings.Join(ups[0].Entries, ",") != "cache/,cache/00000001" || ups[0].Err != "" {
		t.Fatalf("the upload: %+v", ups)
	}
	for _, srv := range []*fakeengine.Server{local, far} {
		for _, r := range srv.Requests() {
			if strings.Contains(r.Path, "/push") || strings.Contains(r.Path, "/distribution") || r.Path == "/images/create" || r.Path == "/auth" ||
				r.Path == "/containers/create" || strings.HasSuffix(r.Path, "/exec") {
				t.Fatalf("a registry request or a helper was made: %s", r)
			}
		}
	}
	emptyDir(t, "after the copy", home)

	// The job's own account, in full: both daemons, both paths, the counts.
	d.keys(ptyscreen.Esc)
	time.Sleep(120 * time.Millisecond)
	d.keys(ptyscreen.Esc, "5", ptyscreen.Enter)
	d.see("succeeded", "copy file between daemons /srv/data/cache on stage-web", "on daemon "+far.Host(), "from daemon "+local.Host(),
		"from shop-web-1:/var/cache/nginx/client_temp", "to   stage-web:/srv/data/cache",
		"streaming: GET /containers/…/archive on the source → PUT /containers/…/archive on",
		"✓ copy done: 15 B (15 bytes) in 1 file, 1 directory (2 entries)",
		"checked on the target: stage-web:/srv/data/cache is a directory.", "a byte-by-byte match is not claimed",
		"the source was only read")
	d.shot("115-copy-file-done")
	d.keys(ptyscreen.Esc)

	d.keys("q")
	if code := d.quit(); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	if left, _ := filepath.Glob(filepath.Join(home, "*")); len(left) != 0 {
		t.Fatalf("files left behind at exit: %v", left)
	}
}

// TestCopyFileRefusedExistsAndCancelled, at 80×24: the form refuses a
// relative path and a missing parent; the confirmation says the destination
// already holds a file, which is replaced; neither daemon can be removed
// while the copy runs; and a copy cancelled mid-stream claims nothing and
// leaves the target's file as it was.
func TestCopyFileRefusedExistsAndCancelled(t *testing.T) {
	big := make([]byte, 2<<20)
	for i := range big {
		big[i] = byte(i * 13)
	}
	d, local, far, home := fileCopySession(t, 24, 80,
		func(s *fakeengine.Server) {
			s.SeedFiles("shop-web-1", fakeengine.FileSpec{Path: "/var/lib/nginx/state.db", Mode: 0o640, Content: big})
		},
		func(s *fakeengine.Server) {
			s.SeedFiles("stage-web", fakeengine.FileSpec{Path: "/srv/data/state.db", Mode: 0o600, Content: []byte("the old state\n")})
		})
	// Slow enough to be cancelled: the fake sends the archive in pieces.
	local.ArchiveChunkDelay = 400 * time.Millisecond
	d.webFiles("state.db")
	d.see("▸", "state.db")
	d.keys("C")
	d.see("Copy path to another daemon")
	d.consent(ptyscreen.Enter)
	d.see("Copy path to a container on staging")
	d.consent(ptyscreen.Enter)
	d.see("Destination path")
	local.ResetRequests()
	far.ResetRequests()

	// --- the form's refusals: no request for a path that cannot be one -------
	d.keys(ctrlU, "state.db")
	d.consent(ptyscreen.Enter) // a form just opened ignores an Enter typed ahead of it
	d.see("must be absolute (start with /)", "Nothing was sent.")
	withinTerminal(t, d.shot("116-copy-file-refused-80x24"), 24, 80)
	if len(local.Requests())+len(far.Requests()) != 0 {
		t.Fatalf("a relative path sent requests: %v / %v", local.Requests(), far.Requests())
	}
	d.keys(ctrlU, "/", ptyscreen.Enter)
	d.see("root cannot be replaced")
	d.keys(ctrlU, "/srv/none/state.db", ptyscreen.Enter)
	d.see("/srv/none", "does not exist in")
	if len(local.Mutations())+len(far.Mutations()) != 0 || local.CountRequests(http.MethodGet, archiveRoute) != 0 {
		t.Fatal("a refused destination sent more than reads")
	}

	// --- the destination exists: said before anything is sent ----------------
	d.keys(ctrlU, "/srv/data/state.db", ptyscreen.Enter)
	d.see("Type state.db and press Enter to proceed", "there      a file already: it is replaced", "source     a file of 2.1 MB (2097152 bytes)")
	withinTerminal(t, d.shot("117-copy-file-exists-80x24"), 24, 80)
	// The sentence is in the part that scrolls on so small a terminal.
	d.keys(ptyscreen.PgDn)
	d.see("Nothing else there is touched.")
	d.consent("s", "t", "a", "t", "e", ".", "d", "b", ptyscreen.Enter)
	d.gone("Type state.db and press Enter")
	// The Files view covers the Jobs pane: Esc clears its filter, Esc again
	// closes it.
	d.keys(ptyscreen.Esc)
	time.Sleep(120 * time.Millisecond)
	d.keys(ptyscreen.Esc)
	time.Sleep(120 * time.Millisecond)
	d.see("1 running")

	// Neither daemon can be removed while the copy runs.
	d.keys("M")
	d.see("1 job is running on it — copy file between daemons")
	d.keys("d") // the picker opens on the focused daemon: the source
	d.see("Cannot remove", "copy file between daemons")
	d.keys(ptyscreen.Down, "d") // and the target
	d.see("Cannot remove staging")
	d.keys(ptyscreen.Esc)

	// Cancel it from the Jobs pane.
	d.keys("5", "c")
	if err := d.term.WaitFor(20*time.Second, "cancelled: copy file between daemons"); err != nil {
		t.Fatal(err)
	}
	d.keys(ptyscreen.Enter)
	d.see("cancelled", "both streams were closed", "The target keeps what it already")
	withinTerminal(t, d.shot("118-copy-file-cancelled-80x24"), 24, 80)
	d.keys(ptyscreen.Esc)

	// Both streams were closed: the target's request ended without the
	// whole archive, and its file is the one it had.
	waitFor(t, "the target to see its request end", func() bool { return len(far.Uploads()) == 1 })
	if up := far.Uploads()[0]; up.Err == "" {
		t.Fatalf("the target after a cancel: %+v", up)
	}
	if f, ok := far.ContainerFile("stage-web", "/srv/data/state.db"); !ok || string(f.Content) != "the old state\n" {
		t.Fatal("a cancelled copy replaced the target's file")
	}
	if m := local.Mutations(); len(m) != 0 {
		t.Fatalf("the source received %v", m)
	}
	if f, _ := local.ContainerFile("shop-web-1", "/var/lib/nginx/state.db"); !bytes.Equal(f.Content, big) {
		t.Fatal("the source's file changed")
	}
	if n := local.CountRequests(http.MethodGet, archiveRoute); n != 1 {
		t.Fatalf("%d archive GETs on the source", n)
	}
	emptyDir(t, "after the cancel", home)
	d.keys("q")
	if code := d.quit(); code != 0 {
		t.Fatalf("exit code %d", code)
	}
}

// TestCopyFileReadOnly: with --read-only the action is refused before the
// chooser, and neither daemon receives anything but the reads the desk makes
// anyway.
func TestCopyFileReadOnly(t *testing.T) {
	d, local, far, home := fileCopySession(t, 40, 140, nil, nil, "--read-only")
	d.webFiles("state.db")
	d.see("▸", "state.db")
	local.ResetRequests()
	far.ResetRequests()
	d.keys("C")
	d.see("Read-only mode: copying to another daemon writes to it, and is disabled. Nothing was sent to either daemon.")
	time.Sleep(200 * time.Millisecond)
	if s := d.term.Screen(); strings.Contains(s, "Copy path to another daemon") || strings.Contains(s, "C copy to daemon") {
		t.Fatalf("read-only opened the chooser, or offers the key:\n%s", s)
	}
	for _, srv := range []*fakeengine.Server{local, far} {
		for _, r := range srv.Requests() {
			if r.Mutating() || strings.HasSuffix(r.Path, "/archive") {
				t.Fatalf("read-only sent %s", r)
			}
		}
	}
	emptyDir(t, "read-only", home)
	d.keys("q")
	if code := d.quit(); code != 0 {
		t.Fatalf("exit code %d", code)
	}
}
