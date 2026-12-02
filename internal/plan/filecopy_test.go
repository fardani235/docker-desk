package plan

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/fakeengine"
	"github.com/fardani235/docker-desk/internal/jobs"
)

// A file copy between two daemons (openspec change
// copy-file-between-daemons, tasks 3.1–3.5).

var (
	fcSrcID = strings.Repeat("a", 64)
	fcDstID = strings.Repeat("b", 64)
)

func fcSource(p string, st engine.PathStat) FileCopySource {
	return FileCopySource{Daemon: copySrcDaemon, ContainerID: fcSrcID, ContainerName: "shop-db-1", Path: p, Stat: st}
}

// fcDest is a destination whose parent exists and is a directory.
func fcDest(p string) FileCopyDestination {
	return FileCopyDestination{Daemon: copyDstDaemon, ContainerID: fcDstID, ContainerName: "stage-db-1", Path: p,
		Parent: engine.PathStat{Name: "data", Mode: fs.ModeDir | 0o755}}
}

func effects(p Plan) string { return strings.Join(p.Effects, "\n") }

// ---- 3.1 the plan -------------------------------------------------------------------

func TestCopyFileBetweenPlan(t *testing.T) {
	file := engine.PathStat{Name: "state.db", Size: 4_100_000, Mode: 0o640}
	p, err := CopyFileBetween(fcSource("/var/lib/app/state.db", file), fcDest("/srv/data/state.db"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Tier != TierTyped || p.Word != "state.db" || !p.Runnable() || len(p.Warnings) != 0 || len(p.Blockers) != 0 {
		t.Fatalf("tier %v word %q runnable %v warnings %v blockers %v", p.Tier, p.Word, p.Runnable(), p.Warnings, p.Blockers)
	}
	if len(p.Steps) != 1 || p.Steps[0].Op != OpCopyFile || p.Steps[0].ID != fcDstID || p.Steps[0].Kind != "container" {
		t.Fatalf("steps %+v", p.Steps)
	}
	c := p.FileCopy
	if c == nil || c.Source != copySrcDaemon || c.Target != copyDstDaemon || c.SourceID != fcSrcID || c.TargetID != fcDstID ||
		c.SourcePath != "/var/lib/app/state.db" || c.DestPath != "/srv/data/state.db" || c.Stat != file || c.DestExists {
		t.Fatalf("spec %+v", c)
	}
	if p.JobTitle != "copy file between daemons" || p.JobTarget != "/srv/data/state.db on stage-db-1" || p.ImageCopy != nil {
		t.Fatalf("job %q %q", p.JobTitle, p.JobTarget)
	}
	all := effects(p)
	for _, s := range []string{
		"Copies shop-db-1:/var/lib/app/state.db — a file of 4.1 MB (4100000 bytes) — on laptop to stage-db-1:/srv/data/state.db on staging.",
		"no file is written on this machine, no registry is contacted and no container is created",
		"/srv/data/state.db does not exist in stage-db-1: the file is created there.",
		"The path is the destination itself",
		"Files with the same names there are replaced; other files are left alone",
		"A directory is not replaced by a file, nor a file by a directory",
		"Ownership is the target daemon's default; set-id bits and extended attributes are not sent",
		"Symlinks are sent as links and never followed",
		"dropped, and the job names each",
		"the source is read again: if it is gone, is no longer a file, or is no longer 4100000 bytes, nothing is sent",
		"it must be a file of the size that was sent",
		"The source is only read",
		"neither can be removed from the session",
		"the target keeps what it already accepted, and nothing is rolled back",
	} {
		if !strings.Contains(all, s) {
			t.Errorf("effects lack %q:\n%s", s, all)
		}
	}

	// A file over an existing file: replaced, said so, and recorded.
	d := fcDest("/srv/data/state.db")
	d.Exists, d.Stat = true, engine.PathStat{Name: "state.db", Size: 9, Mode: 0o600}
	p, err = CopyFileBetween(fcSource("/var/lib/app/state.db", file), d)
	if err != nil || !p.Runnable() || !p.FileCopy.DestExists || p.FileCopy.DestMode.IsDir() ||
		!strings.Contains(effects(p), "/srv/data/state.db already exists in stage-db-1 as a file: it is replaced by the file") {
		t.Fatalf("over a file: %v %v\n%s", err, p.Blockers, effects(p))
	}

	// The destination's name is the word, whatever the source is called, and
	// the paths are cleaned.
	p, err = CopyFileBetween(fcSource("/var/lib/app/../app/state.db", file), fcDest("/srv/data//copy.db/"))
	if err != nil || p.Word != "copy.db" || p.FileCopy.DestPath != "/srv/data/copy.db" || p.FileCopy.SourcePath != "/var/lib/app/state.db" {
		t.Fatalf("renamed: %v %+v", err, p.FileCopy)
	}
}

func TestCopyFileBetweenPlanDirectory(t *testing.T) {
	dir := engine.PathStat{Name: "assets", Size: 4096, Mode: fs.ModeDir | 0o755}
	p, err := CopyFileBetween(fcSource("/srv/assets", dir), fcDest("/srv/data/assets"))
	if err != nil || !p.Runnable() || p.Word != "assets" {
		t.Fatalf("%v %+v", err, p)
	}
	all := effects(p)
	for _, s := range []string{
		"shop-db-1:/srv/assets — a directory, with everything beneath it —",
		"the directory is created there",
		"if it is gone or is no longer a directory, nothing is sent",
		"A directory's contents are not counted here: the job reports the entries and bytes it actually sent",
		"it must be a directory. A byte-by-byte match is not claimed",
	} {
		if !strings.Contains(all, s) {
			t.Errorf("effects lack %q:\n%s", s, all)
		}
	}
	// No entry count and no total size is claimed for a directory: the
	// stat's 4096 is not a size of anything.
	if strings.Contains(all, "4096") || strings.Contains(all, "4.1 kB") || strings.Contains(all, "entries,") {
		t.Fatalf("a directory's confirmation claims a size or a count:\n%s", all)
	}

	// It exists as a directory: the merge rule, recorded.
	d := fcDest("/srv/data/assets")
	d.Exists, d.Stat = true, engine.PathStat{Name: "assets", Mode: fs.ModeDir | 0o700}
	p, err = CopyFileBetween(fcSource("/srv/assets", dir), d)
	if err != nil || !p.Runnable() || !p.FileCopy.DestExists || !p.FileCopy.DestMode.IsDir() ||
		!strings.Contains(effects(p), "already exists in stage-db-1 as a directory: the copy merges into it. Files there with the same names are replaced; other files there are left alone.") {
		t.Fatalf("merge: %v %v\n%s", err, p.Blockers, effects(p))
	}
}

func TestCopyFileBetweenPlanSymlink(t *testing.T) {
	link := engine.PathStat{Name: "current", Mode: fs.ModeSymlink | 0o777, LinkTarget: "/etc/passwd\x1b[2J"}
	p, err := CopyFileBetween(fcSource("/srv/current", link), fcDest("/srv/data/current"))
	if err != nil || !p.Runnable() {
		t.Fatalf("%v %+v", err, p.Blockers)
	}
	all := effects(p)
	for _, s := range []string{
		`a symlink to /etc/passwd\x1b[2J, sent as a link`,
		"the symlink is created there",
		"if it is gone or is no longer a symlink, nothing is sent",
		"it must be a symlink to the same target",
	} {
		if !strings.Contains(all, s) {
			t.Errorf("effects lack %q:\n%s", s, all)
		}
	}
	if strings.ContainsRune(all, 0x1b) {
		t.Fatal("the link's target reached the plan raw")
	}
}

func TestCopyFileBetweenPlanInsecureLinks(t *testing.T) {
	file := engine.PathStat{Name: "state.db", Size: 10, Mode: 0o640}
	dst := fcDest("/srv/data/state.db")
	dst.Daemon.Insecure, dst.Daemon.LinkLabel = true, "REMOTE tcp, no TLS"
	p, err := CopyFileBetween(fcSource("/var/lib/app/state.db", file), dst)
	if err != nil || !p.Runnable() || len(p.Warnings) != 1 ||
		!strings.Contains(p.Warnings[0], "The connection to staging is not secured (REMOTE tcp, no TLS): the path's contents are written to it") {
		t.Fatalf("an insecure target: %v %q", err, p.Warnings)
	}
	src := fcSource("/var/lib/app/state.db", file)
	src.Daemon.Insecure, src.Daemon.LinkLabel = true, "REMOTE tcp, no TLS"
	p, err = CopyFileBetween(src, dst)
	if err != nil || len(p.Warnings) != 2 || !strings.Contains(p.Warnings[0], "The connection to laptop is not secured") || !strings.Contains(p.Warnings[0], "read from it") {
		t.Fatalf("both insecure: %v %q", err, p.Warnings)
	}
}

func TestCopyFileBetweenPlanRefusals(t *testing.T) {
	file := engine.PathStat{Name: "state.db", Size: 10, Mode: 0o640}
	for name, tc := range map[string]struct {
		src  FileCopySource
		dst  FileCopyDestination
		want string
	}{
		"the container's root":       {fcSource("/", engine.PathStat{Name: "/", Mode: fs.ModeDir | 0o755}), fcDest("/srv/x"), "not its whole root"},
		"a relative source":          {fcSource("var/state.db", file), fcDest("/srv/x"), "must be absolute"},
		"a NUL in the source":        {fcSource("/var/a\x00b/state.db", file), fcDest("/srv/x"), "NUL byte"},
		"a relative destination":     {fcSource("/var/state.db", file), fcDest("srv/x"), "must be absolute"},
		"the root as destination":    {fcSource("/var/state.db", file), fcDest("/"), "container's root"},
		"a NUL in the destination":   {fcSource("/var/state.db", file), fcDest("/srv/a\x00b"), "NUL byte"},
		"a stat for another name":    {fcSource("/var/state.db", engine.PathStat{Name: "other.db", Mode: 0o600}), fcDest("/srv/x"), "answered for other.db, not state.db"},
		"a FIFO":                     {fcSource("/run/pipe", engine.PathStat{Name: "pipe", Mode: fs.ModeNamedPipe | 0o600}), fcDest("/srv/x"), "is a FIFO: there is nothing to copy"},
		"a device":                   {fcSource("/dev/null", engine.PathStat{Name: "null", Mode: fs.ModeDevice | fs.ModeCharDevice | 0o666}), fcDest("/srv/x"), "is a device: there is nothing to copy"},
		"a socket":                   {fcSource("/run/s", engine.PathStat{Name: "s", Mode: fs.ModeSocket | 0o600}), fcDest("/srv/x"), "is a socket"},
		"a negative size":            {fcSource("/var/state.db", engine.PathStat{Name: "state.db", Size: -1, Mode: 0o600}), fcDest("/srv/x"), "negative size"},
		"an odd source container id": {FileCopySource{Daemon: copySrcDaemon, ContainerID: "../../images/x", Path: "/var/state.db", Stat: file}, fcDest("/srv/x"), "not a container ID"},
		"an odd target container id": {fcSource("/var/state.db", file), FileCopyDestination{Daemon: copyDstDaemon, ContainerID: "web/../x", Path: "/srv/x"}, "not a container ID"},
	} {
		p, err := CopyFileBetween(tc.src, tc.dst)
		var na *NotApplicable
		if !errors.As(err, &na) || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "nothing was sent") {
			t.Errorf("%s: %v (plan %+v)", name, err, p.FileCopy)
		}
		if strings.ContainsRune(errString(err), 0) {
			t.Errorf("%s: the refusal carries a raw NUL", name)
		}
	}
	// No daemon named is not a plan at all.
	src := fcSource("/var/state.db", file)
	src.Daemon.Key = ""
	if _, err := CopyFileBetween(src, fcDest("/srv/x")); err == nil || !strings.Contains(err.Error(), "internal error") {
		t.Fatalf("no key: %v", err)
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// ---- 3.2 the blockers ---------------------------------------------------------------

func TestCopyFileBetweenBlockers(t *testing.T) {
	file := engine.PathStat{Name: "state.db", Size: 10, Mode: 0o640}
	dir := engine.PathStat{Name: "assets", Mode: fs.ModeDir | 0o755}
	for name, tc := range map[string]struct {
		src  FileCopySource
		dst  func(d *FileCopyDestination)
		want string
	}{
		"the same daemon": {fcSource("/var/state.db", file), func(d *FileCopyDestination) { d.Daemon = copySrcDaemon },
			"A copy needs two different daemons: laptop (unix:///src.sock) is the one the path is on"},
		"the container is gone": {fcSource("/var/state.db", file), func(d *FileCopyDestination) { d.ContainerGone = true },
			"The container is gone: staging no longer has stage-db-1 (bbbbbbbbbbbb)"},
		"the container is unreadable": {fcSource("/var/state.db", file), func(d *FileCopyDestination) { d.ContainerErr = "context deadline exceeded\x1b[0m" },
			`The container stage-db-1 on staging could not be read (context deadline exceeded\x1b[0m)`},
		"a missing parent": {fcSource("/var/state.db", file), func(d *FileCopyDestination) { d.ParentMissing = true },
			"/srv/data does not exist in stage-db-1: the destination's parent must already exist"},
		"an unreadable parent": {fcSource("/var/state.db", file), func(d *FileCopyDestination) { d.ParentErr = "boom" },
			"The destination's parent, /srv/data, could not be read in stage-db-1 (boom)"},
		"a parent that is a file": {fcSource("/var/state.db", file), func(d *FileCopyDestination) { d.Parent = engine.PathStat{Name: "data", Mode: 0o644} },
			"/srv/data is a file in stage-db-1, not a directory"},
		"a parent that is a symlink": {fcSource("/var/state.db", file), func(d *FileCopyDestination) {
			d.Parent = engine.PathStat{Name: "data", Mode: fs.ModeSymlink | 0o777, LinkTarget: "/etc"}
		}, "/srv/data is a symlink in stage-db-1, not a directory: the destination's parent must be a directory itself, not a link to one"},
		"an unreadable destination": {fcSource("/var/state.db", file), func(d *FileCopyDestination) { d.Err = "boom" },
			"could not be read in stage-db-1 (boom): whether the copy would replace something there is not known"},
		"a file onto a directory": {fcSource("/var/state.db", file), func(d *FileCopyDestination) {
			d.Exists, d.Stat = true, engine.PathStat{Name: "x", Mode: fs.ModeDir | 0o755}
		}, "already exists in stage-db-1 as a directory: a file does not replace a directory, and is not put inside it"},
		"a directory onto a file": {fcSource("/srv/assets", dir), func(d *FileCopyDestination) {
			d.Exists, d.Stat = true, engine.PathStat{Name: "x", Mode: 0o644}
		}, "already exists in stage-db-1 as a file: a directory is not put in the place of one"},
		"a directory onto a symlink": {fcSource("/srv/assets", dir), func(d *FileCopyDestination) {
			d.Exists, d.Stat = true, engine.PathStat{Name: "x", Mode: fs.ModeSymlink | 0o777, LinkTarget: "/etc"}
		}, "already exists in stage-db-1 as a symlink: a directory is not put in the place of one"},
		"an unprintable name": {fcSource("/var/state.db", file), func(d *FileCopyDestination) { d.Path = "/srv/data/a\x1b[2Jb" },
			`The destination's name, a\x1b[2Jb, holds a control or invisible character`},
		"an invisible character in the name": {fcSource("/var/state.db", file), func(d *FileCopyDestination) { d.Path = "/srv/data/a\u202eb" },
			`The destination's name, a\u202eb, holds a control or invisible character`},
	} {
		d := fcDest("/srv/data/x")
		tc.dst(&d)
		p, err := CopyFileBetween(tc.src, d)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		all := strings.Join(p.Blockers, "\n")
		if p.Runnable() || !strings.Contains(all, tc.want) || !strings.Contains(all, "Nothing was sent.") {
			t.Errorf("%s: runnable %v, blockers:\n%s", name, p.Runnable(), all)
		}
		if strings.ContainsAny(all, "\x1b\x00") {
			t.Errorf("%s: a blocker carries a raw control character", name)
		}
		// And a blocked plan is refused where the requests would be made.
		if _, err := checkFileCopyPlan(p); err == nil {
			t.Errorf("%s: a blocked plan passed its check", name)
		}
	}
}

func TestTypeableAndDestCheck(t *testing.T) {
	for name, ok := range map[string]bool{
		"state.db": true, "my file (1).txt": true, "naïve-ü.txt": true, `back\slash`: true, "日本語": true,
		"": false, "a\nb": false, "a\tb": false, "a\x7fb": false, "a\u0085b": false, "a\u200bb": false, "a\u202eb": false, "a\xffb": false, "\ufeffx": false,
	} {
		if Typeable(name) != ok {
			t.Errorf("Typeable(%q) = %v", name, !ok)
		}
	}
	for in, want := range map[string]string{
		"/srv/data/state.db": "/srv/data/state.db", "/srv//data/./state.db/": "/srv/data/state.db", "/srv/../etc/x": "/etc/x",
	} {
		if got, err := CheckFileCopyDest(in); err != nil || got != want {
			t.Errorf("CheckFileCopyDest(%q) = %q, %v", in, got, err)
		}
	}
	for in, want := range map[string]string{
		"state.db": "must be absolute", "": "must be absolute", "./x": "must be absolute", "~/x": "must be absolute",
		"/": "the container's root cannot be replaced", "/.": "the container's root cannot be replaced", "/srv/..": "the container's root cannot be replaced",
		"/srv/a\x00b": "NUL byte", "/srv/a\x07b": "the confirmation asks you to type that name", "/srv/a\u202eb": "cannot ask for this one",
	} {
		if _, err := CheckFileCopyDest(in); err == nil || !strings.Contains(err.Error(), want) || strings.ContainsAny(err.Error(), "\x00\x07") {
			t.Errorf("CheckFileCopyDest(%q): %v", in, err)
		}
	}
}

// ---- the rig: two fake daemons ------------------------------------------------------

const (
	fcApp = "shop-db-1"  // the source container
	fcWeb = "stage-db-1" // the target container
)

type fileCopyRig struct {
	t              *testing.T
	src, dst       *rig
	jm             *jobs.Manager
	srcEng, dstEng engine.Engine
	srcID, dstID   string
}

func bigBody(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i * 7)
	}
	return b
}

// newFileCopyRig starts two fake daemons. The source's container holds a
// database file, an assets tree with a link, a FIFO and a large file; the
// target's holds /srv/data, an older assets tree and a few odd paths.
func newFileCopyRig(t *testing.T) *fileCopyRig {
	t.Helper()
	dir := func(p string) fakeengine.FileSpec { return fakeengine.FileSpec{Path: p, Mode: fs.ModeDir | 0o755} }
	src := newRig(t, func(s *fakeengine.Server) {
		s.AddContainer(fakeengine.ContainerSpec{Name: fcApp, Image: "app:1"})
		s.SeedFiles(fcApp,
			fakeengine.FileSpec{Path: "/var/lib/app/state.db", Mode: 0o640, Content: bigBody(4100)},
			dir("/srv/assets"), dir("/srv/assets/css"),
			fakeengine.FileSpec{Path: "/srv/assets/app.js", Mode: 0o644, Content: []byte("new js\n")},
			fakeengine.FileSpec{Path: "/srv/assets/css/site.css", Mode: 0o600, Content: []byte("body{}\n")},
			fakeengine.FileSpec{Path: "/srv/assets/passwd", Mode: fs.ModeSymlink | 0o777, Link: "/etc/passwd"},
			fakeengine.FileSpec{Path: "/srv/assets/queue", Mode: fs.ModeNamedPipe | 0o600},
			fakeengine.FileSpec{Path: "/srv/current", Mode: fs.ModeSymlink | 0o777, Link: "assets"},
			fakeengine.FileSpec{Path: "/srv/big.bin", Mode: 0o644, Content: bigBody(1 << 20)},
			fakeengine.FileSpec{Path: "/etc/passwd", Mode: 0o644, Content: []byte("root:x:0:0\n")},
		)
	})
	dst := newRig(t, func(s *fakeengine.Server) {
		s.AddContainer(fakeengine.ContainerSpec{Name: fcWeb, Image: "app:1"})
		s.SeedFiles(fcWeb,
			dir("/srv/data"), dir("/srv/assets"),
			fakeengine.FileSpec{Path: "/srv/assets/app.js", Mode: 0o644, Content: []byte("old js\n")},
			fakeengine.FileSpec{Path: "/srv/assets/keep.txt", Mode: 0o644, Content: []byte("keep me\n")},
			fakeengine.FileSpec{Path: "/srv/data/old.db", Mode: 0o600, Content: []byte("old")},
			fakeengine.FileSpec{Path: "/etc/passwd", Mode: 0o644, Content: []byte("target's own\n")},
		)
	})
	return &fileCopyRig{t: t, src: src, dst: dst, jm: src.jm, srcEng: src.eng, dstEng: dst.eng,
		srcID: src.srv.ContainerID(fcApp), dstID: dst.srv.ContainerID(fcWeb)}
}

// plan makes the reads the dialog makes — the source's stat, the target
// container, the destination and its parent — and builds the plan.
func (c *fileCopyRig) plan(from, to string) Plan {
	c.t.Helper()
	p, err := c.tryPlan(from, to)
	if err != nil {
		c.t.Fatal(err)
	}
	return p
}

func (c *fileCopyRig) tryPlan(from, to string) (Plan, error) {
	c.t.Helper()
	ctx := context.Background()
	st, err := c.src.eng.StatContainerPath(ctx, c.srcID, from)
	if err != nil {
		c.t.Fatal(err)
	}
	source := FileCopySource{Daemon: copySrcDaemon, ContainerID: c.srcID, ContainerName: fcApp, Path: from, Stat: st}
	dest := FileCopyDestination{Daemon: copyDstDaemon, ContainerID: c.dstID, ContainerName: fcWeb, Path: to}
	if _, err := c.dst.eng.InspectContainer(ctx, c.dstID); err != nil {
		dest.ContainerGone = engine.IsNotFound(err)
		dest.ContainerErr = err.Error()
	}
	switch there, err := c.dst.eng.StatContainerPath(ctx, c.dstID, to); {
	case err == nil:
		dest.Exists, dest.Stat = true, there
	case !engine.IsNotFound(err):
		dest.Err = err.Error()
	}
	switch parent, err := c.dst.eng.StatContainerPath(ctx, c.dstID, parentOf(to)); {
	case err == nil:
		dest.Parent = parent
	case engine.IsNotFound(err):
		dest.ParentMissing = true
	default:
		dest.ParentErr = err.Error()
	}
	p, err := CopyFileBetween(source, dest)
	c.src.srv.ResetRequests()
	c.dst.srv.ResetRequests()
	return p, err
}

func parentOf(p string) string {
	if i := strings.LastIndexByte(strings.TrimRight(p, "/"), '/'); i > 0 {
		return p[:i]
	}
	return "/"
}

func (c *fileCopyRig) start(p Plan) int {
	c.t.Helper()
	id, err := c.jm.StartOnPair(copyDstDaemon.Key, copySrcDaemon.Key, p.JobTitle, p.JobTarget, func(ctx context.Context, run *jobs.Run) error {
		return ExecuteFileCopy(ctx, c.srcEng, c.dstEng, p, run)
	})
	if err != nil {
		c.t.Fatal(err)
	}
	return id
}

func (c *fileCopyRig) run(p Plan) jobs.Job {
	c.t.Helper()
	id := c.start(p)
	c.jm.Wait()
	j, _ := c.jm.Get(id)
	return j
}

func (c *fileCopyRig) gets() int {
	return c.src.srv.CountRequests(http.MethodGet, `^/containers/[^/]+/archive$`)
}
func (c *fileCopyRig) puts() int {
	return c.dst.srv.CountRequests(http.MethodPut, `^/containers/[^/]+/archive$`)
}

// sourceFiles is the source container's whole tree, as text.
func (c *fileCopyRig) sourceFiles() string { return filesText(c.src.srv.ContainerFiles(fcApp, "/")) }

func filesText(fs []fakeengine.FileSpec) string {
	var sb strings.Builder
	for _, f := range fs {
		sb.WriteString(f.Path + " " + f.Mode.String() + " " + f.Link + " " + string(f.Content) + "\n")
	}
	return sb.String()
}

// sourceUntouched fails the test if the source received anything but GETs
// and HEADs, or if any path of its container differs from before.
func (c *fileCopyRig) sourceUntouched(before string) {
	c.t.Helper()
	if m := c.src.srv.Mutations(); len(m) != 0 {
		c.t.Fatalf("the source received mutating requests: %v", m)
	}
	if c.sourceFiles() != before {
		c.t.Fatal("a path in the source container was created, changed or removed")
	}
}

func (c *fileCopyRig) targetFile(p string) (fakeengine.FileSpec, bool) {
	return c.dst.srv.ContainerFile(fcWeb, p)
}

func logLines(t *testing.T, j jobs.Job, subs ...string) {
	t.Helper()
	log := logText(j)
	for _, s := range subs {
		if !strings.Contains(log, s) {
			t.Errorf("log lacks %q:\n%s", s, log)
		}
	}
}

// ---- 3.3 Execute refuses a file copy, and a malformed one is refused ----------------

func TestExecuteRefusesAFileCopyPlan(t *testing.T) {
	c := newFileCopyRig(t)
	p := c.plan("/var/lib/app/state.db", "/srv/data/state.db")
	if !p.Runnable() {
		t.Fatalf("the plan should be runnable: %v", p.Blockers)
	}
	for name, eng := range map[string]*rig{"the source": c.src, "the target": c.dst} {
		id := c.jm.Start("x", "y", func(ctx context.Context, run *jobs.Run) error { return Execute(ctx, eng.eng, p, run) })
		c.jm.Wait()
		j, _ := c.jm.Get(id)
		if j.State != jobs.Failed || !strings.Contains(j.Err, "two daemons") || !strings.Contains(j.Err, "ExecuteFileCopy") || !strings.Contains(j.Err, "nothing was sent") {
			t.Fatalf("%s: %v %q", name, j.State, j.Err)
		}
	}
	// The image copy's executor does not take it either.
	id := c.jm.Start("x", "y", func(ctx context.Context, run *jobs.Run) error { return ExecuteCopy(ctx, c.srcEng, c.dstEng, p, run) })
	c.jm.Wait()
	if j, _ := c.jm.Get(id); j.State != jobs.Failed || !strings.Contains(j.Err, "internal error") {
		t.Fatalf("ExecuteCopy took a file copy: %+v", j)
	}
	// A file copy step smuggled into another plan is refused too, and such
	// a plan is not runnable in the first place; nor is a plan marked twice.
	smuggled := Plan{Steps: []Step{{Op: OpStop, Kind: "container", ID: c.dstID}, p.Steps[0]}}
	if smuggled.Runnable() {
		t.Fatal("a plan with a stray file copy step is runnable")
	}
	id = c.jm.Start("x", "y", func(ctx context.Context, run *jobs.Run) error { return Execute(ctx, c.dst.eng, smuggled, run) })
	c.jm.Wait()
	if j, _ := c.jm.Get(id); j.State != jobs.Failed || !strings.Contains(j.Err, "two daemons") {
		t.Fatalf("smuggled: %+v", j)
	}
	twice := p
	twice.ImageCopy = &ImageCopySpec{}
	if twice.Runnable() {
		t.Fatal("a plan marked as both copies is runnable")
	}
	bare := Plan{Steps: []Step{p.Steps[0]}, Tier: TierTyped, Word: "x"}
	if bare.Runnable() {
		t.Fatal("a file copy step without its specification is runnable")
	}
	if len(c.src.srv.Requests()) != 0 || len(c.dst.srv.Requests()) != 0 {
		t.Fatalf("requests were sent: %v / %v", c.src.srv.Requests(), c.dst.srv.Requests())
	}
}

func TestExecuteFileCopyRefusesAMalformedPlan(t *testing.T) {
	c := newFileCopyRig(t)
	good := c.plan("/var/lib/app/state.db", "/srv/data/state.db")
	spec := func(p *Plan) *FileCopySpec {
		cp := *p.FileCopy
		p.FileCopy = &cp
		return &cp
	}
	for name, mut := range map[string]func(p *Plan){
		"no spec":                 func(p *Plan) { p.FileCopy = nil },
		"blocked":                 func(p *Plan) { p.Blockers = []string{"no"} },
		"two steps":               func(p *Plan) { p.Steps = append(p.Steps, p.Steps[0]) },
		"another op":              func(p *Plan) { p.Steps = []Step{{Op: OpStop, ID: c.dstID}} },
		"the same daemon":         func(p *Plan) { spec(p).Target.Key = p.FileCopy.Source.Key },
		"no source daemon":        func(p *Plan) { spec(p).Source.Key = "" },
		"odd source container":    func(p *Plan) { spec(p).SourceID = "x/../../images/json?" },
		"odd target container":    func(p *Plan) { spec(p).TargetID = "stage-db-1" },
		"step names another":      func(p *Plan) { p.Steps = []Step{p.Steps[0]}; p.Steps[0].ID = strings.Repeat("c", 64) },
		"a relative source":       func(p *Plan) { spec(p).SourcePath = "var/lib/app/state.db" },
		"the root as source":      func(p *Plan) { spec(p).SourcePath = "/" },
		"an unclean source":       func(p *Plan) { spec(p).SourcePath = "/var/lib/app/../app/state.db" },
		"a relative destination":  func(p *Plan) { spec(p).DestPath = "srv/data/state.db" },
		"the root as destination": func(p *Plan) { spec(p).DestPath = "/" },
		"an unclean destination":  func(p *Plan) { spec(p).DestPath = "/srv/data/../../etc/state.db" },
		"a NUL in a path":         func(p *Plan) { spec(p).DestPath = "/srv/da\x00ta/state.db" },
		"a stat for another name": func(p *Plan) { spec(p).Stat.Name = "other" },
		"a special source":        func(p *Plan) { spec(p).Stat.Mode = fs.ModeNamedPipe | 0o600 },
		"a negative size":         func(p *Plan) { spec(p).Stat.Size = -5 },
		"a file onto a directory": func(p *Plan) { s := spec(p); s.DestExists, s.DestMode = true, fs.ModeDir },
		"not typed":               func(p *Plan) { p.Tier = TierConfirm },
		"no word":                 func(p *Plan) { p.Word = "" },
		"another word":            func(p *Plan) { p.Word = "y" },
		"a word that is not the destination's name": func(p *Plan) {
			spec(p).DestPath = "/srv/data/other.db"
		},
		"an untypeable word": func(p *Plan) { spec(p).DestPath = "/srv/data/a\x1bb"; p.Word = "a\x1bb" },
	} {
		p := good
		p.Steps = append([]Step(nil), good.Steps...)
		mut(&p)
		id := c.jm.Start("x", "y", func(ctx context.Context, run *jobs.Run) error {
			return ExecuteFileCopy(ctx, c.srcEng, c.dstEng, p, run)
		})
		c.jm.Wait()
		j, _ := c.jm.Get(id)
		if j.State != jobs.Failed || !strings.Contains(j.Err, "internal error") || !strings.Contains(j.Err, "nothing was sent") {
			t.Errorf("%s: %v %q", name, j.State, j.Err)
		}
	}
	if len(c.src.srv.Requests()) != 0 || len(c.dst.srv.Requests()) != 0 {
		t.Fatalf("a malformed plan sent requests: %v / %v", c.src.srv.Requests(), c.dst.srv.Requests())
	}
	// The same engine twice is not two daemons, and no engine is none.
	for name, engs := range map[string][2]engine.Engine{"one engine": {c.srcEng, c.srcEng}, "no source": {nil, c.dstEng}, "no target": {c.srcEng, nil}} {
		id := c.jm.Start("x", "y", func(ctx context.Context, run *jobs.Run) error {
			return ExecuteFileCopy(ctx, engs[0], engs[1], good, run)
		})
		c.jm.Wait()
		if j, _ := c.jm.Get(id); j.State != jobs.Failed || !strings.Contains(j.Err, "two different daemons") || len(c.src.srv.Requests()) != 0 {
			t.Fatalf("%s: %+v", name, j)
		}
	}
}

func TestExecuteFileCopyReadOnly(t *testing.T) {
	for name, wrap := range map[string]func(c *fileCopyRig){
		"target": func(c *fileCopyRig) { c.dstEng = engine.ReadOnly(c.dst.eng) },
		"source": func(c *fileCopyRig) { c.srcEng = engine.ReadOnly(c.src.eng) },
	} {
		c := newFileCopyRig(t)
		p := c.plan("/var/lib/app/state.db", "/srv/data/state.db")
		wrap(c)
		j := c.run(p)
		if j.State != jobs.Failed || !strings.Contains(j.Err, "read-only") {
			t.Fatalf("%s: %v %q", name, j.State, j.Err)
		}
		if len(c.src.srv.Requests()) != 0 || len(c.dst.srv.Requests()) != 0 {
			t.Fatalf("%s: read-only sent %v / %v", name, c.src.srv.Requests(), c.dst.srv.Requests())
		}
	}
}

// ---- 3.4 the executor ---------------------------------------------------------------

func TestExecuteFileCopyAFile(t *testing.T) {
	c := newFileCopyRig(t)
	before := c.sourceFiles()
	p := c.plan("/var/lib/app/state.db", "/srv/data/state.db")
	j := c.run(p)
	if j.State != jobs.Succeeded {
		t.Fatalf("job %v %q\n%s", j.State, j.Err, logText(j))
	}
	f, ok := c.targetFile("/srv/data/state.db")
	if !ok || !bytes.Equal(f.Content, bigBody(4100)) || f.Mode != 0o640 {
		t.Fatalf("the target's file: %v mode %v, %d bytes", ok, f.Mode, len(f.Content))
	}
	// A file at the path, not a directory holding it.
	if _, nested := c.targetFile("/srv/data/state.db/state.db"); nested {
		t.Fatal("the file was put inside a directory of its name")
	}
	if old, ok := c.targetFile("/srv/data/old.db"); !ok || string(old.Content) != "old" {
		t.Fatal("another file at the destination's parent was touched")
	}
	logLines(t, j,
		"from shop-db-1:/var/lib/app/state.db (container "+c.srcID[:12]+") on laptop (unix:///src.sock)",
		"to   stage-db-1:/srv/data/state.db (container "+c.dstID[:12]+") on staging (tcp://10.0.0.5:2376)",
		"the source is a file of 4.1 kB (4100 bytes)",
		"streaming: GET /containers/…/archive on the source → PUT /containers/…/archive on the target",
		"✓ copy done: 4.1 kB (4100 bytes) in 1 file (1 entry)",
		"checked on the target: stage-db-1:/srv/data/state.db is a file of 4100 bytes, the size that was sent",
		FileCopySourceNote,
	)
	if j.Status != "copied 4.1 kB · 1 entry" || j.Fraction != 1 || j.Daemon != copyDstDaemon.Key || j.From != copySrcDaemon.Key {
		t.Fatalf("status %q fraction %v on %q from %q", j.Status, j.Fraction, j.Daemon, j.From)
	}
	// Paths and counts, never contents.
	if strings.Contains(logText(j), string(bigBody(64)[1:32])) {
		t.Fatal("file data reached the job's log")
	}
	c.sourceUntouched(before)
	noControl(t, j)

	// The same copy again replaces the file: the confirmation says so.
	p = c.plan("/var/lib/app/state.db", "/srv/data/old.db")
	if !p.FileCopy.DestExists || !strings.Contains(effects(p), "as a file: it is replaced") {
		t.Fatalf("over a file:\n%s", effects(p))
	}
	j = c.run(p)
	if f, _ := c.targetFile("/srv/data/old.db"); j.State != jobs.Succeeded || len(f.Content) != 4100 {
		t.Fatalf("replace: %v %q", j.State, j.Err)
	}
	logLines(t, j, "the destination is a file already: it is replaced")
}

func TestExecuteFileCopyADirectoryMerges(t *testing.T) {
	c := newFileCopyRig(t)
	before := c.sourceFiles()
	p := c.plan("/srv/assets", "/srv/assets")
	if !p.Runnable() || !p.FileCopy.DestExists {
		t.Fatalf("plan %v", p.Blockers)
	}
	j := c.run(p)
	if j.State != jobs.Succeeded {
		t.Fatalf("job %v %q\n%s", j.State, j.Err, logText(j))
	}
	got := filesText(c.dst.srv.ContainerFiles(fcWeb, "/srv/assets"))
	want := "/srv/assets drwxr-xr-x  \n" +
		"/srv/assets/app.js -rw-r--r--  new js\n\n" +
		"/srv/assets/css drwxr-xr-x  \n" +
		"/srv/assets/css/site.css -rw-------  body{}\n\n" +
		"/srv/assets/keep.txt -rw-r--r--  keep me\n\n" +
		"/srv/assets/passwd Lrwxrwxrwx /etc/passwd \n"
	if got != want {
		t.Fatalf("the target's tree:\n%s\nwant:\n%s", got, want)
	}
	// The link arrived as a link: what it points at was not read, and the
	// target's own file of that name is its own still.
	if f, _ := c.targetFile("/etc/passwd"); string(f.Content) != "target's own\n" {
		t.Fatal("the target's /etc/passwd changed")
	}
	logLines(t, j,
		"the source is a directory, with everything beneath it",
		"the destination is a directory already: same-named files there are replaced, the others are left alone",
		"dropped assets/queue: not a regular file, directory or symlink",
		"✓ copy done: 14 B (14 bytes) in 2 files, 2 directories, 1 symlink (5 entries)",
		"checked on the target: stage-db-1:/srv/assets is a directory. 2 files, 2 directories, 1 symlink (5 entries) were sent into it; a byte-by-byte match is not claimed",
		"1 entry was dropped and not on the target",
	)
	if j.Fraction == 1 && j.Status != "copied 14 B · 5 entries" {
		t.Fatalf("status %q", j.Status)
	}
	ups := c.dst.srv.Uploads()
	if len(ups) != 1 || ups[0].Path != "/srv" || strings.Join(ups[0].Entries, ",") != "assets/,assets/app.js,assets/css/,assets/css/site.css,assets/passwd" {
		t.Fatalf("uploads %+v", ups)
	}
	c.sourceUntouched(before)
	noControl(t, j)
}

func TestExecuteFileCopyRenamesTheTopEntry(t *testing.T) {
	c := newFileCopyRig(t)
	p := c.plan("/srv/assets", "/srv/data/site")
	j := c.run(p)
	if j.State != jobs.Succeeded {
		t.Fatalf("job %v %q\n%s", j.State, j.Err, logText(j))
	}
	ups := c.dst.srv.Uploads()
	if len(ups) != 1 || ups[0].Path != "/srv/data" || strings.Join(ups[0].Entries, ",") != "site/,site/app.js,site/css/,site/css/site.css,site/passwd" {
		t.Fatalf("uploads %+v", ups)
	}
	if _, nested := c.targetFile("/srv/data/site/assets"); nested {
		t.Fatal("the source's name was nested under the destination")
	}
	if f, ok := c.targetFile("/srv/data/site/css/site.css"); !ok || string(f.Content) != "body{}\n" {
		t.Fatal("the tree did not arrive under the new name")
	}
}

func TestExecuteFileCopyASymlink(t *testing.T) {
	c := newFileCopyRig(t)
	p := c.plan("/srv/current", "/srv/data/current")
	j := c.run(p)
	if j.State != jobs.Succeeded {
		t.Fatalf("job %v %q\n%s", j.State, j.Err, logText(j))
	}
	f, ok := c.targetFile("/srv/data/current")
	if !ok || f.Mode&fs.ModeSymlink == 0 || f.Link != "assets" {
		t.Fatalf("the link on the target: %+v %v", f, ok)
	}
	logLines(t, j, "the source is a symlink to assets, sent as a link", "is a symlink to assets, as sent. What it points at was not read")
}

func TestExecuteFileCopySourceChanged(t *testing.T) {
	for name, tc := range map[string]struct {
		from   string
		change func(s *fakeengine.Server)
		want   string
		status string
	}{
		"the size": {"/var/lib/app/state.db", func(s *fakeengine.Server) {
			s.SeedFiles(fcApp, fakeengine.FileSpec{Path: "/var/lib/app/state.db", Mode: 0o640, Content: bigBody(9000)})
		}, "the source changed: it was 4100 bytes when the confirmation was read and is 9000 bytes now", "not started: the source changed"},
		"gone": {"/var/lib/app/state.db", func(s *fakeengine.Server) { s.RemoveContainer(fcApp) },
			"the source is gone: shop-db-1:/var/lib/app/state.db no longer exists on laptop (unix:///src.sock)", "not started: the source is gone"},
		"a file became a directory": {"/var/lib/app/state.db", func(s *fakeengine.Server) {
			s.SeedFiles(fcApp, fakeengine.FileSpec{Path: "/var/lib/app/state.db", Mode: fs.ModeDir | 0o755})
		}, "the source changed: it was a file when the confirmation was read and is a directory now", "not started: the source changed"},
		"a directory became a file": {"/srv/assets", func(s *fakeengine.Server) {
			s.SeedFiles(fcApp, fakeengine.FileSpec{Path: "/srv/assets", Mode: 0o644, Content: []byte("x")})
		}, "the source changed: it was a directory when the confirmation was read and is a file now", "not started: the source changed"},
		"a link's target": {"/srv/current", func(s *fakeengine.Server) {
			s.SeedFiles(fcApp, fakeengine.FileSpec{Path: "/srv/current", Mode: fs.ModeSymlink | 0o777, Link: "/etc"})
		}, "the symlink pointed at assets when the confirmation was read and points at /etc now", "not started: the source changed"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newFileCopyRig(t)
			p := c.plan(tc.from, "/srv/data/x")
			tc.change(c.src.srv)
			c.src.srv.ResetRequests()
			targetBefore := filesText(c.dst.srv.ContainerFiles(fcWeb, "/"))
			j := c.run(p)
			if j.State != jobs.Failed || !strings.Contains(j.Err, tc.want) || !strings.Contains(j.Err, "nothing was copied") || j.Status != tc.status {
				t.Fatalf("job %v %q status %q\n%s", j.State, j.Err, j.Status, logText(j))
			}
			// Nothing was streamed: no archive request on either side.
			if c.gets() != 0 || c.puts() != 0 || len(c.dst.srv.Mutations()) != 0 || len(c.src.srv.Mutations()) != 0 {
				t.Fatalf("requests: %v / %v", c.src.srv.Requests(), c.dst.srv.Requests())
			}
			if filesText(c.dst.srv.ContainerFiles(fcWeb, "/")) != targetBefore {
				t.Fatal("the target changed")
			}
			logLines(t, j, "✗ before the stream", "nothing was sent to the target", FileCopySourceNote)
		})
	}
}

// A file added inside the source directory after the confirmation does not
// stop the copy: the job reports what it actually sent.
func TestExecuteFileCopyADirectoryThatGrew(t *testing.T) {
	c := newFileCopyRig(t)
	p := c.plan("/srv/assets", "/srv/data/assets")
	c.src.srv.SeedFiles(fcApp, fakeengine.FileSpec{Path: "/srv/assets/late.txt", Mode: 0o644, Content: []byte("late\n")})
	j := c.run(p)
	if j.State != jobs.Succeeded {
		t.Fatalf("job %v %q", j.State, j.Err)
	}
	if f, ok := c.targetFile("/srv/data/assets/late.txt"); !ok || string(f.Content) != "late\n" {
		t.Fatal("the late file did not arrive")
	}
	logLines(t, j, "✓ copy done: 19 B (19 bytes) in 3 files, 2 directories, 1 symlink (6 entries)")
}

// The destination is checked again before the stream: what the
// confirmation said about it must still be true.
func TestExecuteFileCopyTargetChangedFromTheDialog(t *testing.T) {
	for name, tc := range map[string]struct {
		to     string
		change func(s *fakeengine.Server)
		want   string
	}{
		"it appeared": {"/srv/data/state.db", func(s *fakeengine.Server) {
			s.SeedFiles(fcWeb, fakeengine.FileSpec{Path: "/srv/data/state.db", Mode: 0o600, Content: []byte("precious")})
		}, "the target changed: stage-db-1:/srv/data/state.db did not exist when the confirmation was read and is a file now"},
		"it became a link": {"/srv/data/old.db", func(s *fakeengine.Server) {
			s.SeedFiles(fcWeb, fakeengine.FileSpec{Path: "/srv/data/old.db", Mode: fs.ModeSymlink | 0o777, Link: "/etc/passwd"})
		}, "was a file when the confirmation was read and is a symlink now"},
		"the container went": {"/srv/data/old.db", func(s *fakeengine.Server) { s.RemoveContainer(fcWeb) },
			"stage-db-1:/srv/data was a directory when the confirmation was read and is not there now (or its container is gone)"},
		"it went": {"/srv/data/old.db", func(s *fakeengine.Server) {
			s.SeedFiles(fcWeb, fakeengine.FileSpec{Path: "/srv/data/old.db", Mode: fs.ModeDir | 0o755})
		}, "stage-db-1:/srv/data/old.db was a file when the confirmation was read and is a directory now"},
		// The parent became a link: the upload would go where it points.
		"the parent became a link": {"/srv/data/state.db", func(s *fakeengine.Server) {
			s.SeedFiles(fcWeb, fakeengine.FileSpec{Path: "/srv/data", Mode: fs.ModeSymlink | 0o777, Link: "/etc"})
		}, "stage-db-1:/srv/data was a directory when the confirmation was read and is a symlink now"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newFileCopyRig(t)
			before := c.sourceFiles()
			p := c.plan("/var/lib/app/state.db", tc.to)
			tc.change(c.dst.srv)
			c.dst.srv.ResetRequests()
			j := c.run(p)
			if j.State != jobs.Failed || !strings.Contains(j.Err, tc.want) || j.Status != "not started: the target changed" {
				t.Fatalf("job %v %q status %q", j.State, j.Err, j.Status)
			}
			if c.gets() != 0 || c.puts() != 0 || len(c.dst.srv.Mutations()) != 0 {
				t.Fatalf("requests: %v / %v", c.src.srv.Requests(), c.dst.srv.Requests())
			}
			if f, ok := c.targetFile("/srv/data/state.db"); ok && string(f.Content) != "precious" {
				t.Fatal("what appeared at the destination was replaced")
			}
			if f, ok := c.targetFile("/etc/passwd"); ok && string(f.Content) != "target's own\n" {
				t.Fatal("the target's /etc changed")
			}
			if _, ok := c.targetFile("/etc/state.db"); ok {
				t.Fatal("the copy went through the parent's link")
			}
			c.sourceUntouched(before)
		})
	}
}

func TestExecuteFileCopyTargetRefuses(t *testing.T) {
	c := newFileCopyRig(t)
	before := c.sourceFiles()
	p := c.plan("/srv/big.bin", "/srv/data/big.bin")
	c.dst.srv.FailNext(http.MethodPut, `^/containers/[^/]+/archive$`, 500, "no space left on device\x1b[31m", 1)
	j := c.run(p)
	if j.State != jobs.Failed || !strings.Contains(j.Err, "the target staging (tcp://10.0.0.5:2376) refused or failed the upload after") ||
		!strings.Contains(j.Err, `no space left on device\x1b[31m`) {
		t.Fatalf("job %v %q\n%s", j.State, j.Err, logText(j))
	}
	logLines(t, j, "the source's stream was closed", "had been sent. What was written is not known: the target keeps what it already accepted", FileCopySourceNote)
	if _, ok := c.targetFile("/srv/data/big.bin"); ok {
		t.Fatal("a refused upload wrote the file")
	}
	if strings.Contains(logText(j), "✓") {
		t.Fatal("a refused copy claimed success")
	}
	c.sourceUntouched(before)
	noControl(t, j)
}

// staleTarget is a target that answers "not there" for the destination until
// its upload: what the daemon itself then refuses is the job's failure.
type staleTarget struct {
	engine.Engine
	hide     string
	uploaded atomic.Bool
	// after replaces the stat made once the upload has ended.
	after func(st engine.PathStat, err error) (engine.PathStat, error)
}

func (s *staleTarget) StatContainerPath(ctx context.Context, id, p string) (engine.PathStat, error) {
	st, err := s.Engine.StatContainerPath(ctx, id, p)
	switch {
	case !s.uploaded.Load() && p == s.hide:
		return engine.PathStat{}, &engine.Error{Kind: engine.KindNotFound, Op: "stat container path", Msg: "not found"}
	case s.uploaded.Load() && s.after != nil:
		return s.after(st, err)
	}
	return st, err
}

func (s *staleTarget) CopyToContainer(ctx context.Context, id, dest string, content io.Reader) error {
	err := s.Engine.CopyToContainer(ctx, id, dest, content)
	s.uploaded.Store(err == nil)
	return err
}

// A file onto a directory of that name: the daemon's refusal is reported and
// the copy does not force it.
func TestExecuteFileCopyATypeThatCannotReplace(t *testing.T) {
	c := newFileCopyRig(t)
	c.dst.srv.SeedFiles(fcWeb, fakeengine.FileSpec{Path: "/srv/data/state.db", Mode: fs.ModeDir | 0o755},
		fakeengine.FileSpec{Path: "/srv/data/state.db/inner", Mode: 0o644, Content: []byte("inner")})
	// The plan blocks it, when the dialog sees the directory.
	if p := c.plan("/var/lib/app/state.db", "/srv/data/state.db"); p.Runnable() || !strings.Contains(strings.Join(p.Blockers, " "), "a file does not replace a directory") {
		t.Fatalf("blockers %v", p.Blockers)
	}
	// And when neither the dialog nor the job's check saw it, the daemon
	// does: noOverwriteDirNonDir is always sent.
	stale := &staleTarget{Engine: c.dst.eng, hide: "/srv/data/state.db"}
	c.dstEng = stale
	st, _ := c.src.eng.StatContainerPath(context.Background(), c.srcID, "/var/lib/app/state.db")
	p, err := CopyFileBetween(
		FileCopySource{Daemon: copySrcDaemon, ContainerID: c.srcID, ContainerName: fcApp, Path: "/var/lib/app/state.db", Stat: st},
		FileCopyDestination{Daemon: copyDstDaemon, ContainerID: c.dstID, ContainerName: fcWeb, Path: "/srv/data/state.db", Parent: engine.PathStat{Mode: fs.ModeDir | 0o755}})
	if err != nil || !p.Runnable() {
		t.Fatal(err, p.Blockers)
	}
	c.dst.srv.ResetRequests()
	j := c.run(p)
	if j.State != jobs.Failed || !strings.Contains(j.Err, "the target staging (tcp://10.0.0.5:2376) refused or failed the upload") || !strings.Contains(j.Err, "cannot overwrite directory") {
		t.Fatalf("job %v %q\n%s", j.State, j.Err, logText(j))
	}
	if f, ok := c.targetFile("/srv/data/state.db/inner"); !ok || string(f.Content) != "inner" {
		t.Fatal("the directory was replaced")
	}
	var q string
	for _, r := range c.dst.srv.Requests() {
		if r.Method == http.MethodPut {
			q = r.Query
		}
	}
	if !strings.Contains(q, "noOverwriteDirNonDir=true") || strings.Contains(q, "copyUIDGID") {
		t.Fatalf("the upload's query: %q", q)
	}
}

func TestExecuteFileCopyResultCheck(t *testing.T) {
	notFound := &engine.Error{Kind: engine.KindNotFound, Op: "stat container path", Msg: "not found"}
	for name, tc := range map[string]struct {
		from  string
		after func(st engine.PathStat, err error) (engine.PathStat, error)
		want  string
	}{
		"nothing there": {"/var/lib/app/state.db", func(engine.PathStat, error) (engine.PathStat, error) { return engine.PathStat{}, notFound },
			"the destination is not there: the target staging (tcp://10.0.0.5:2376) ended its upload without an error and has no stage-db-1:/srv/data/x"},
		"a symlink": {"/var/lib/app/state.db", func(st engine.PathStat, err error) (engine.PathStat, error) {
			st.Mode, st.LinkTarget = fs.ModeSymlink|0o777, "/etc/shadow"
			return st, err
		}, "the destination is of another type: stage-db-1:/srv/data/x is a symlink on the target, where a file was sent"},
		"a device": {"/var/lib/app/state.db", func(st engine.PathStat, err error) (engine.PathStat, error) {
			st.Mode = fs.ModeDevice | 0o600
			return st, err
		}, "is a device on the target, where a file was sent"},
		"a file where a directory was sent": {"/srv/assets", func(st engine.PathStat, err error) (engine.PathStat, error) {
			st.Mode = 0o644
			return st, err
		}, "is a file on the target, where a directory was sent"},
		"another size": {"/var/lib/app/state.db", func(st engine.PathStat, err error) (engine.PathStat, error) {
			st.Size = 12
			return st, err
		}, "the destination is of another size: stage-db-1:/srv/data/x is 12 bytes on the target, where 4100 bytes were sent"},
		"another link": {"/srv/current", func(st engine.PathStat, err error) (engine.PathStat, error) {
			st.LinkTarget = "/etc\x1b[0m"
			return st, err
		}, `points at /etc\x1b[0m on the target, where a link to assets was sent`},
		"unreadable": {"/var/lib/app/state.db", func(engine.PathStat, error) (engine.PathStat, error) {
			return engine.PathStat{}, &engine.Error{Kind: engine.KindUnavailable, Op: "stat container path", Msg: "connection refused"}
		}, "could not be read after the upload (connection refused): the copy may have completed, and nothing is claimed"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newFileCopyRig(t)
			p := c.plan(tc.from, "/srv/data/x")
			c.dstEng = &staleTarget{Engine: c.dst.eng, after: tc.after}
			j := c.run(p)
			if j.State != jobs.Failed || !strings.Contains(j.Err, tc.want) {
				t.Fatalf("job %v %q\n%s", j.State, j.Err, logText(j))
			}
			if strings.Contains(logText(j), "✓") || j.Fraction == 1 {
				t.Fatalf("an unverified copy claimed success:\n%s", logText(j))
			}
			logLines(t, j, "✗ after the upload", FileCopySourceNote)
			noControl(t, j)
		})
	}
}

func TestExecuteFileCopyCancel(t *testing.T) {
	c := newFileCopyRig(t)
	before := c.sourceFiles()
	c.src.srv.ArchiveChunkDelay = 15 * time.Millisecond
	p := c.plan("/srv/big.bin", "/srv/data/big.bin")
	id := c.start(p)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if j, _ := c.jm.Get(id); strings.HasPrefix(j.Status, "sent ") && j.Status != "sent 0 B · 0 entries" {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !c.jm.Cancel(id) {
		t.Fatal("the job was not running")
	}
	c.jm.Wait()
	j, _ := c.jm.Get(id)
	log := logText(j)
	if j.State != jobs.Cancelled || !strings.Contains(log, FileCopyCancelledNote) || !strings.Contains(log, "had been sent before the cancel") || !strings.Contains(log, FileCopySourceNote) {
		t.Fatalf("job %v %q\n%s", j.State, j.Err, log)
	}
	if !strings.HasPrefix(j.Status, "cancelled after ") || j.Fraction >= 1 {
		t.Fatalf("status %q fraction %v", j.Status, j.Fraction)
	}
	// Both streams are closed: the target's request ended without the whole
	// archive, and the fake — which applies only a whole upload — has no file.
	for len(c.dst.srv.Uploads()) == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	ups := c.dst.srv.Uploads()
	if len(ups) != 1 || ups[0].Err == "" {
		t.Fatalf("the target after a cancel: %+v", ups)
	}
	if _, ok := c.targetFile("/srv/data/big.bin"); ok {
		t.Fatal("a cancelled copy left a whole file")
	}
	if c.gets() != 1 || c.puts() != 1 {
		t.Fatalf("%d GETs, %d PUTs", c.gets(), c.puts())
	}
	if strings.Contains(log, "✓") || strings.Contains(log, "checked on the target") {
		t.Fatalf("a cancelled copy claimed success:\n%s", log)
	}
	c.sourceUntouched(before)
}

// The target daemon stops while it reads the archive: the job names the
// target and says what may have been written.
func TestExecuteFileCopyTargetDisconnects(t *testing.T) {
	c := newFileCopyRig(t)
	c.src.srv.ArchiveChunkDelay = 15 * time.Millisecond
	p := c.plan("/srv/big.bin", "/srv/data/big.bin")
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for c.puts() == 0 && time.Now().Before(deadline) {
			time.Sleep(2 * time.Millisecond)
		}
		time.Sleep(40 * time.Millisecond)
		c.dst.srv.Stop()
	}()
	j := c.run(p)
	if j.State != jobs.Failed || !strings.Contains(j.Err, "the target staging (tcp://10.0.0.5:2376)") || !strings.Contains(j.Err, "were sent") {
		t.Fatalf("job %v %q\n%s", j.State, j.Err, logText(j))
	}
	logLines(t, j, "What was written is not known: the target keeps what it already accepted")
}

// hostileSource is a source daemon whose archive is not what a daemon sends
// for the path that was asked for.
type hostileSource struct {
	engine.Engine
	archive func(st engine.PathStat) []byte
	fails   error // the stream breaks with this after `after` bytes
	after   int
}

func (h *hostileSource) CopyFromContainer(ctx context.Context, id, p string) (engine.Archive, error) {
	a, err := h.Engine.CopyFromContainer(ctx, id, p)
	if err != nil {
		return a, err
	}
	if h.archive != nil {
		_ = a.Content.Close()
		a.Content = io.NopCloser(bytes.NewReader(h.archive(a.Stat)))
	}
	if h.fails != nil {
		a.Content = &failingReader{rc: a.Content, left: int64(h.after), fails: h.fails}
	}
	return a, nil
}

func tarOf(t *testing.T, hdrs ...*tar.Header) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, h := range hdrs {
		h.Format = tar.FormatPAX
		body := []byte(nil)
		if h.Typeflag == tar.TypeReg {
			body = bytes.Repeat([]byte("x"), int(h.Size))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExecuteFileCopyHostileArchive(t *testing.T) {
	d := func(name string) *tar.Header { return &tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0o755} }
	f := func(name string, size int64) *tar.Header {
		return &tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: size}
	}
	for name, tc := range map[string]struct {
		from string
		hdrs []*tar.Header
		want string
	}{
		"a traversal":         {"/srv/assets", []*tar.Header{d("assets/"), f("assets/ok", 2), f("assets/../../etc/passwd", 4)}, `climbs out of the destination, assets/../../etc/passwd`},
		"an absolute name":    {"/srv/assets", []*tar.Header{d("assets/"), f("assets//etc/passwd", 4)}, "absolute name beneath its top-level entry"},
		"another top entry":   {"/srv/assets", []*tar.Header{d("assets/"), f("etc/passwd", 4)}, "which is not assets or beneath it"},
		"beneath a symlink":   {"/srv/assets", []*tar.Header{d("assets/"), {Name: "assets/bin", Typeflag: tar.TypeSymlink, Linkname: "/etc"}, f("assets/bin/passwd", 4)}, "beneath its own symlink assets/bin"},
		"an unlisted parent":  {"/srv/assets", []*tar.Header{d("assets/"), f("assets/css/evil", 4)}, "before the directory it lies in"},
		"another path's name": {"/var/lib/app/state.db", []*tar.Header{f("shadow", 4)}, "which is not state.db or beneath it"},
		"an escape sequence":  {"/srv/assets", []*tar.Header{d("assets/"), f("assets/../\x1b[2J", 1)}, `assets/../\x1b[2J`},
		"more than the file":  {"/var/lib/app/state.db", []*tar.Header{f("state.db", 4100+fileCopySlack+4096)}, "where one of 4100 bytes was confirmed"},
		"a little more":       {"/var/lib/app/state.db", []*tar.Header{f("state.db", 4101)}, "holds state.db as a file of 4101 bytes, where one of 4100 bytes was confirmed"},
		"less than the file":  {"/var/lib/app/state.db", []*tar.Header{f("state.db", 12)}, "holds state.db as a file of 12 bytes, where one of 4100 bytes was confirmed"},
		"a link for a file":   {"/var/lib/app/state.db", []*tar.Header{{Name: "state.db", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}}, "holds state.db as a symlink, where a file was confirmed"},
		"a file for a tree":   {"/srv/assets", []*tar.Header{f("assets", 4)}, "holds assets as a file, where a directory was confirmed"},
		"a link for a tree":   {"/srv/assets", []*tar.Header{{Name: "assets", Typeflag: tar.TypeSymlink, Linkname: "/etc"}}, "holds assets as a symlink, where a directory was confirmed"},
		"another link":        {"/srv/current", []*tar.Header{{Name: "current", Typeflag: tar.TypeSymlink, Linkname: "/etc/shadow"}}, "as a symlink to /etc/shadow, where a link to assets was confirmed"},
		"a second entry":      {"/var/lib/app/state.db", []*tar.Header{f("state.db", 4100), f("state.db/more", 4)}, "before the directory it lies in"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newFileCopyRig(t)
			before := c.sourceFiles()
			targetBefore := filesText(c.dst.srv.ContainerFiles(fcWeb, "/"))
			p := c.plan(tc.from, "/srv/data/x")
			c.srcEng = &hostileSource{Engine: c.src.eng, archive: func(engine.PathStat) []byte { return tarOf(t, tc.hdrs...) }}
			j := c.run(p)
			if j.State != jobs.Failed || !strings.Contains(j.Err, "the source laptop (unix:///src.sock): the copy stopped after") || !strings.Contains(j.Err, tc.want) {
				t.Fatalf("job %v %q\n%s", j.State, j.Err, logText(j))
			}
			logLines(t, j, "the target's request was closed", "the target keeps what it already accepted", FileCopySourceNote)
			// The archive the target was given never ended: the fake, which
			// applies only a whole upload, changed nothing — and nothing
			// landed outside the destination.
			if got := filesText(c.dst.srv.ContainerFiles(fcWeb, "/")); got != targetBefore {
				t.Fatalf("the target changed:\n%s", got)
			}
			for _, up := range c.dst.srv.Uploads() {
				for _, e := range up.Entries {
					if strings.Contains(e, "..") || strings.HasPrefix(e, "/") || strings.Contains(e, "etc") || strings.Contains(e, "bin/") || strings.Contains(e, "evil") {
						t.Fatalf("the target was sent %q", e)
					}
				}
			}
			c.sourceUntouched(before)
			noControl(t, j)
		})
	}
}

// What the source sends in place of the confirmed file never reaches the
// destination: an existing file there is not replaced by a link, by a file
// of another size, or by a sparse entry that would grow on the target.
func TestExecuteFileCopyDoesNotReplaceWithWhatWasNotConfirmed(t *testing.T) {
	sparse := func() []byte {
		// A PAX sparse entry: a few hundred bytes that claim to be 1 TiB of
		// a file whose confirmed size is 4100 bytes.
		rec := func(k, v string) string {
			body := " " + k + "=" + v + "\n"
			n := len(body) + 1
			for len(strconv.Itoa(n))+len(body) != n {
				n = len(strconv.Itoa(n)) + len(body)
			}
			return strconv.Itoa(n) + body
		}
		pax := rec("GNU.sparse.major", "0") + rec("GNU.sparse.minor", "0") + rec("GNU.sparse.size", "4100") +
			rec("GNU.sparse.numblocks", "1") + rec("GNU.sparse.map", "0,0")
		// Written by hand: the tar writer does not encode an extended
		// header it is handed.
		var buf bytes.Buffer
		block := func(name string, typ byte, size int) {
			var b [512]byte
			copy(b[0:100], name)
			copy(b[100:108], "0000644")
			copy(b[108:116], "0000000")
			copy(b[116:124], "0000000")
			copy(b[124:136], fmt.Sprintf("%011o", size))
			copy(b[136:148], "00000000000")
			copy(b[148:156], "        ")
			b[156] = typ
			copy(b[257:263], "ustar\x00")
			copy(b[263:265], "00")
			sum := 0
			for _, c := range b {
				sum += int(c)
			}
			copy(b[148:156], fmt.Sprintf("%06o\x00 ", sum))
			buf.Write(b[:])
		}
		block("PaxHeaders.0/state.db", tar.TypeXHeader, len(pax))
		buf.WriteString(pax)
		buf.Write(make([]byte, (512-len(pax)%512)%512))
		block("state.db", tar.TypeReg, 0)
		buf.Write(make([]byte, 1024))
		return buf.Bytes()
	}
	for name, tc := range map[string]struct {
		archive func(t *testing.T) []byte
		want    string
	}{
		"a symlink": {func(t *testing.T) []byte {
			return tarOf(t, &tar.Header{Name: "state.db", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
		}, "as a symlink, where a file was confirmed"},
		"a larger file": {func(t *testing.T) []byte {
			return tarOf(t, &tar.Header{Name: "state.db", Typeflag: tar.TypeReg, Mode: 0o644, Size: 9000})
		}, "as a file of 9000 bytes, where one of 4100 bytes was confirmed"},
		"a sparse file of the right size": {func(*testing.T) []byte { return sparse() }, "sparse entry, state.db: refused"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newFileCopyRig(t)
			p := c.plan("/var/lib/app/state.db", "/srv/data/old.db")
			c.srcEng = &hostileSource{Engine: c.src.eng, archive: func(engine.PathStat) []byte { return tc.archive(t) }}
			j := c.run(p)
			if j.State != jobs.Failed || !strings.Contains(j.Err, tc.want) || !strings.Contains(j.Err, "the source laptop") {
				t.Fatalf("job %v %q\n%s", j.State, j.Err, logText(j))
			}
			// Not one byte of an entry reached the target: its file is the
			// one it had.
			if f, ok := c.targetFile("/srv/data/old.db"); !ok || string(f.Content) != "old" || f.Mode&fs.ModeSymlink != 0 {
				t.Fatalf("the destination was replaced: %+v", f)
			}
			deadline := time.Now().Add(5 * time.Second)
			for len(c.dst.srv.Uploads()) == 0 && time.Now().Before(deadline) {
				time.Sleep(2 * time.Millisecond)
			}
			if ups := c.dst.srv.Uploads(); len(ups) != 1 || len(ups[0].Entries) != 0 || ups[0].Err == "" {
				t.Fatalf("the target was sent entries: %+v", ups)
			}
			if strings.Contains(logText(j), "✓") {
				t.Fatal("claimed success")
			}
			noControl(t, j)
		})
	}
}

// The cap on what is read from the source for a one-file copy does not
// overflow for a size near the largest there is.
func TestCappedReader(t *testing.T) {
	c := &cappedReader{r: strings.NewReader("abcdefgh"), left: 5}
	got, err := io.ReadAll(c)
	if string(got) != "abcde" || !errors.Is(err, errSourceTooLong) {
		t.Fatalf("%q %v", got, err)
	}
	c = &cappedReader{r: strings.NewReader("abc"), left: 5}
	if got, err = io.ReadAll(c); string(got) != "abc" || err != nil {
		t.Fatalf("%q %v", got, err)
	}
}

func TestExecuteFileCopyHardLinksAndDrops(t *testing.T) {
	c := newFileCopyRig(t)
	p := c.plan("/srv/assets", "/srv/data/site")
	c.srcEng = &hostileSource{Engine: c.src.eng, archive: func(engine.PathStat) []byte {
		return tarOf(t,
			&tar.Header{Name: "assets/", Typeflag: tar.TypeDir, Mode: 0o755},
			&tar.Header{Name: "assets/a", Typeflag: tar.TypeReg, Mode: 0o4755, Size: 3, Uid: 1000, Gid: 1000},
			&tar.Header{Name: "assets/inside", Typeflag: tar.TypeLink, Linkname: "assets/a"},
			&tar.Header{Name: "assets/outside", Typeflag: tar.TypeLink, Linkname: "etc/passwd"},
			&tar.Header{Name: "assets/fifo\x1b[2J", Typeflag: tar.TypeFifo},
			&tar.Header{Name: "assets/null", Typeflag: tar.TypeChar, Devmajor: 1, Devminor: 3},
		)
	}}
	j := c.run(p)
	if j.State != jobs.Succeeded {
		t.Fatalf("job %v %q\n%s", j.State, j.Err, logText(j))
	}
	ups := c.dst.srv.Uploads()
	if len(ups) != 1 || strings.Join(ups[0].Entries, ",") != "site/,site/a,site/inside" {
		t.Fatalf("uploads %+v", ups)
	}
	// The data is at the entry that holds it; the set-id bit did not cross.
	if a, ok := c.targetFile("/srv/data/site/a"); !ok || string(a.Content) != "xxx" || a.Mode != 0o755 {
		t.Fatalf("site/a: %+v %v", a, ok)
	}
	if in, ok := c.targetFile("/srv/data/site/inside"); !ok || string(in.Content) != "xxx" {
		t.Fatalf("site/inside: %+v %v", in, ok)
	}
	for _, gone := range []string{"/srv/data/site/outside", "/srv/data/site/null"} {
		if _, ok := c.targetFile(gone); ok {
			t.Fatalf("%s was recreated", gone)
		}
	}
	logLines(t, j,
		"dropped assets/outside: a hard link to etc/passwd, which is not a file this copy sent before it; the link is not recreated",
		`dropped assets/fifo\x1b[2J: not a regular file, directory or symlink`,
		"dropped assets/null: not a regular file, directory or symlink",
		"3 entries were dropped and not on the target",
	)
	noControl(t, j)
}

func TestExecuteFileCopyCountsEveryDrop(t *testing.T) {
	c := newFileCopyRig(t)
	p := c.plan("/srv/assets", "/srv/data/site")
	const drops = 600
	c.srcEng = &hostileSource{Engine: c.src.eng, archive: func(engine.PathStat) []byte {
		hdrs := []*tar.Header{{Name: "assets/", Typeflag: tar.TypeDir, Mode: 0o755}}
		for i := 0; i < drops; i++ {
			hdrs = append(hdrs, &tar.Header{Name: fmt.Sprintf("assets/f%d", i), Typeflag: tar.TypeFifo, Mode: 0o644})
		}
		return tarOf(t, hdrs...)
	}}
	j := c.run(p)
	if j.State != jobs.Succeeded {
		t.Fatalf("job %v %q\n%s", j.State, j.Err, logText(j))
	}
	log := logText(j)
	logLines(t, j,
		"600 entries were dropped and not on the target",
		"and 400 more dropped entries, not listed here",
	)
	if got := strings.Count(log, "  dropped assets/f"); got != maxLoggedDrops {
		t.Fatalf("%d dropped entries named, want %d:\n%s", got, maxLoggedDrops, log)
	}
}

func TestExecuteFileCopySourceFailsMidStream(t *testing.T) {
	c := newFileCopyRig(t)
	before := c.sourceFiles()
	p := c.plan("/srv/big.bin", "/srv/data/big.bin")
	c.srcEng = &hostileSource{Engine: c.src.eng, after: 300_000, fails: errors.New("unexpected EOF\x1b[31m from the daemon")}
	j := c.run(p)
	if j.State != jobs.Failed || !strings.Contains(j.Err, "the source laptop (unix:///src.sock): the copy stopped after") || !strings.Contains(j.Err, `unexpected EOF\x1b[31m from the daemon`) {
		t.Fatalf("job %v %q\n%s", j.State, j.Err, logText(j))
	}
	logLines(t, j, "the target's request was closed", "had been sent. the target keeps what it already accepted", FileCopySourceNote)
	if _, ok := c.targetFile("/srv/data/big.bin"); ok {
		t.Fatal("a broken stream produced a file on the target")
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(c.dst.srv.Uploads()) == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	ups := c.dst.srv.Uploads()
	if len(ups) != 1 || ups[0].Err == "" {
		t.Fatalf("the target's request was not closed with an error: %+v", ups)
	}
	c.sourceUntouched(before)
	noControl(t, j)
}

// The daemons' own strings — a container's name, a path — reach the log as
// text.
func TestExecuteFileCopyEscapesNames(t *testing.T) {
	c := newFileCopyRig(t)
	c.src.srv.SeedFiles(fcApp, fakeengine.FileSpec{Path: "/srv/od\x1b[2Jd/file\nname", Mode: 0o644, Content: []byte("x")})
	st, err := c.src.eng.StatContainerPath(context.Background(), c.srcID, "/srv/od\x1b[2Jd/file\nname")
	if err != nil {
		t.Fatal(err)
	}
	p, err := CopyFileBetween(
		FileCopySource{Daemon: copySrcDaemon, ContainerID: c.srcID, ContainerName: "evil\x1b]0;x\x07", Path: "/srv/od\x1b[2Jd/file\nname", Stat: st},
		FileCopyDestination{Daemon: copyDstDaemon, ContainerID: c.dstID, ContainerName: "web\r\n✓ done", Path: "/srv/da\x1bta/copy", ParentMissing: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range append(append(append([]string{p.JobTarget, p.Steps[0].Name, p.Steps[0].Detail}, p.Effects...), p.Blockers...), p.Warnings...) {
		if strings.ContainsAny(s, "\x1b\r\n\x07") {
			t.Fatalf("a control character reached the plan's text: %q", s)
		}
	}
	// And a runnable one, executed: the log and the error are text.
	p, err = CopyFileBetween(
		FileCopySource{Daemon: copySrcDaemon, ContainerID: c.srcID, ContainerName: "evil\x1b]0;x\x07", Path: "/srv/od\x1b[2Jd/file\nname", Stat: st},
		FileCopyDestination{Daemon: copyDstDaemon, ContainerID: c.dstID, ContainerName: "web\r\n✓ done", Path: "/srv/data/copy", Parent: engine.PathStat{Mode: fs.ModeDir | 0o755}})
	if err != nil || !p.Runnable() {
		t.Fatal(err, p.Blockers)
	}
	j := c.run(p)
	if j.State != jobs.Succeeded {
		t.Fatalf("job %v %q\n%s", j.State, j.Err, logText(j))
	}
	noControl(t, j)
	logLines(t, j, `from evil\x1b]0;x\x07:/srv/od\x1b[2Jd/file\nname`, `to   web\x0d\n✓ done:/srv/data/copy`)
}

// A directory has no total: bytes and entries are reported as they pass and
// no fraction is shown. A file's size is known, and its fraction stays below
// one until the upload has ended and been checked.
func TestExecuteFileCopyProgress(t *testing.T) {
	for name, tc := range map[string]struct {
		from     string
		fraction bool
	}{"a file": {"/srv/big.bin", true}, "a directory": {"/srv", false}} {
		t.Run(name, func(t *testing.T) {
			c := newFileCopyRig(t)
			c.src.srv.ArchiveChunkDelay = 10 * time.Millisecond
			p := c.plan(tc.from, "/srv/data/x")
			id := c.start(p)
			var seen jobs.Job
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				j, _ := c.jm.Get(id)
				if j.State != jobs.Running {
					break
				}
				if strings.HasPrefix(j.Status, "sent ") && j.Status != "sent 0 B · 0 entries" {
					seen = j
					if !tc.fraction || j.Fraction > 0 {
						break
					}
				}
				time.Sleep(2 * time.Millisecond)
			}
			c.jm.Wait()
			if !strings.Contains(seen.Status, " · ") || !strings.Contains(seen.Status, "entr") {
				t.Fatalf("no progress was seen: %q", seen.Status)
			}
			switch {
			case tc.fraction && (seen.Fraction <= 0 || seen.Fraction >= 1):
				t.Fatalf("a file's fraction while it streams: %v (%q)", seen.Fraction, seen.Status)
			case !tc.fraction && seen.Fraction >= 0:
				t.Fatalf("a directory was given a fraction while it streams: %v (%q)", seen.Fraction, seen.Status)
			}
			if j, _ := c.jm.Get(id); j.State != jobs.Succeeded || j.Fraction != 1 {
				t.Fatalf("job %v %q fraction %v", j.State, j.Err, j.Fraction)
			}
		})
	}
}

// No file is created on this machine when a copy fails or is cancelled
// either: the home, the temporary directory and the working directory are
// as they were.
func TestExecuteFileCopyLeavesNoFileWhenItDoesNotComplete(t *testing.T) {
	for name, arm := range map[string]func(c *fileCopyRig) (cancel bool){
		"the target refuses": func(c *fileCopyRig) bool {
			c.dst.srv.FailNext(http.MethodPut, `^/containers/[^/]+/archive$`, 500, "no space left on device", 1)
			return false
		},
		"the source breaks": func(c *fileCopyRig) bool {
			c.srcEng = &hostileSource{Engine: c.src.eng, after: 200_000, fails: errors.New("unexpected EOF")}
			return false
		},
		"cancelled": func(c *fileCopyRig) bool {
			c.src.srv.ArchiveChunkDelay = 15 * time.Millisecond
			return true
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := newFileCopyRig(t)
			p := c.plan("/srv/big.bin", "/srv/data/big.bin")
			cancel := arm(c)
			home, tmp := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("TMPDIR", tmp)
			cwd, _ := os.Getwd()
			before, _ := os.ReadDir(cwd)
			id := c.start(p)
			if cancel {
				deadline := time.Now().Add(5 * time.Second)
				for time.Now().Before(deadline) {
					if j, _ := c.jm.Get(id); strings.HasPrefix(j.Status, "sent ") && j.Status != "sent 0 B · 0 entries" {
						break
					}
					time.Sleep(2 * time.Millisecond)
				}
				c.jm.Cancel(id)
			}
			c.jm.Wait()
			if j, _ := c.jm.Get(id); j.State == jobs.Succeeded || j.State == jobs.Running {
				t.Fatalf("job %v", j.State)
			}
			for what, dir := range map[string]string{"HOME": home, "TMPDIR": tmp} {
				if es, _ := os.ReadDir(dir); len(es) != 0 {
					t.Fatalf("%s holds %d entries", what, len(es))
				}
			}
			if after, _ := os.ReadDir(cwd); len(after) != len(before) {
				t.Fatal("the working directory changed")
			}
		})
	}
}

// ---- 3.5 the request set ------------------------------------------------------------

func TestExecuteFileCopyRequestSet(t *testing.T) {
	for _, from := range []string{"/var/lib/app/state.db", "/srv/assets"} {
		c := newFileCopyRig(t)
		before := c.sourceFiles()
		p := c.plan(from, "/srv/data/x")
		// This machine: an empty home and an empty temporary directory,
		// set once both daemons are up.
		home, tmp := t.TempDir(), t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("TMPDIR", tmp)
		cwd, _ := os.Getwd()
		cwdBefore, _ := os.ReadDir(cwd)

		j := c.run(p)
		if j.State != jobs.Succeeded {
			t.Fatalf("%s: job %v %q\n%s", from, j.State, j.Err, logText(j))
		}
		type req struct{ method, path string }
		summary := func(s *fakeengine.Server, id string) []req {
			var out []req
			for _, r := range s.Requests() {
				out = append(out, req{r.Method, strings.TrimPrefix(strings.Replace(r.Path, id, "{id}", 1), "/v1.56")})
			}
			return out
		}
		src, dst := summary(c.src.srv, c.srcID), summary(c.dst.srv, c.dstID)
		archive := "/containers/{id}/archive"
		wantSrc := []req{{"HEAD", archive}, {"GET", archive}}
		// The parent and the destination before the stream, the upload,
		// and the destination after it.
		wantDst := []req{{"HEAD", archive}, {"HEAD", archive}, {"PUT", archive}, {"HEAD", archive}}
		same := func(a, b []req) bool {
			if len(a) != len(b) {
				return false
			}
			for i := range a {
				if a[i].method != b[i].method || !strings.HasSuffix(a[i].path, b[i].path) {
					return false
				}
			}
			return true
		}
		if !same(src, wantSrc) {
			t.Fatalf("%s: the source received %v, want %v", from, src, wantSrc)
		}
		if !same(dst, wantDst) {
			t.Fatalf("%s: the target received %v, want %v", from, dst, wantDst)
		}
		if m := c.dst.srv.Mutations(); len(m) != 1 || m[0].Method != http.MethodPut {
			t.Fatalf("%s: the target's mutations: %v", from, m)
		}
		c.sourceUntouched(before)
		// No file here: the home, the temporary directory and the working
		// directory are as they were.
		for name, dir := range map[string]string{"HOME": home, "TMPDIR": tmp} {
			if es, _ := os.ReadDir(dir); len(es) != 0 {
				t.Fatalf("%s: %s holds %d entries after the copy", from, name, len(es))
			}
		}
		if cwdAfter, _ := os.ReadDir(cwd); len(cwdAfter) != len(cwdBefore) {
			t.Fatalf("%s: the working directory changed", from)
		}
	}
}
