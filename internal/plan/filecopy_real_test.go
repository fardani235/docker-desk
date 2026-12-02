package plan

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"os"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/jobs"
	"github.com/fardani235/docker-desk/internal/transfer"
)

// TestRealDaemonFileCopyReadOnly is the source half of a copy between
// daemons against a real daemon, through the read-only engine (whose HTTP
// hook refuses anything but GET and HEAD before it is sent): one path of one
// container is stat-ed (HEAD) and its archive read (GET) through
// transfer.Rebase, as the job would, into a reader that checks every header
// the target would be given. It shows that a real daemon's archive has the
// shape the rewriter requires — the top-level entry first, every directory
// before what lies in it, no name twice, hard links named beneath the
// top-level entry — and that nothing but a name, a type, permission bits, a
// time and a link target comes out the other side.
//
// The target half is a mutation. The test guard refuses, for every test, to
// open a real daemon read-write, so no upload is sent here: the read-only
// engine's refusal of the whole job is asserted instead, and the upload is
// proven against the fake.
//
//	DOCKER_DESK_REAL_HOST=unix:///var/run/docker.sock \
//	DOCKER_DESK_REAL_COPY_CONTAINER=<name> [DOCKER_DESK_REAL_COPY_PATH=/etc] \
//	go test ./internal/plan/ -run TestRealDaemonFileCopyReadOnly -v
func TestRealDaemonFileCopyReadOnly(t *testing.T) {
	host := os.Getenv("DOCKER_DESK_REAL_HOST")
	name := os.Getenv("DOCKER_DESK_REAL_COPY_CONTAINER")
	if host == "" || name == "" {
		t.Skip("set DOCKER_DESK_REAL_HOST and DOCKER_DESK_REAL_COPY_CONTAINER to run the read-only file copy check against a real daemon")
	}
	src := os.Getenv("DOCKER_DESK_REAL_COPY_PATH")
	if src == "" {
		src = "/etc"
	}
	eng, err := engine.New(engine.Options{Host: host, ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	if !engine.IsReadOnly(eng) {
		t.Fatal("the engine is not read-only")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	d, err := eng.InspectContainer(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	st, err := eng.StatContainerPath(ctx, d.ID, src)
	if err != nil {
		t.Fatal(err)
	}
	if st.Name != path.Base(src) {
		t.Fatalf("the daemon's stat is for %q, the path's name is %q", st.Name, path.Base(src))
	}
	if _, err := eng.StatContainerPath(ctx, d.ID, "/no-such-path-docker-desk"); !engine.IsNotFound(err) {
		t.Fatalf("a missing path: %v", err)
	}
	a, err := eng.CopyFromContainer(ctx, d.ID, src)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Content.Close()
	if diff := sameSource(st, a.Stat); diff != "" {
		t.Fatalf("the archive's stat and the HEAD's differ: %s", diff)
	}

	pr, pw := io.Pipe()
	type result struct {
		tree transfer.Tree
		err  error
	}
	done := make(chan result, 1)
	go func() {
		tree, err := transfer.Rebase(ctx, pw, a.Content, st.Name, "renamed", nil)
		_ = pw.CloseWithError(err)
		done <- result{tree, err}
	}()
	// What the target would be given, header by header.
	entries, links, hard := 0, 0, 0
	tr := tar.NewReader(pr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("after %d entries: %v", entries, err)
		}
		entries++
		if h.Name != "renamed" && h.Name != "renamed/" && !strings.HasPrefix(h.Name, "renamed/") {
			t.Fatalf("an entry outside the destination's name: %q", h.Name)
		}
		if h.Uid != 0 || h.Gid != 0 || h.Uname != "" || h.Gname != "" || h.Mode&^0o777 != 0 || h.Devmajor != 0 || h.Devminor != 0 {
			t.Fatalf("an entry carries more than a name, a mode and a time: mode %o uid %d gid %d", h.Mode, h.Uid, h.Gid)
		}
		// The writer's own records for a long name or link target are the
		// only extended records there may be: no attribute of the source.
		for k := range h.PAXRecords {
			if k != "path" && k != "linkpath" && k != "size" && k != "mtime" {
				t.Fatalf("an entry carries the extended record %q", k)
			}
		}
		switch h.Typeflag {
		case tar.TypeSymlink:
			links++
		case tar.TypeLink:
			hard++
			if !strings.HasPrefix(h.Linkname, "renamed/") {
				t.Fatalf("a hard link's target is outside the destination's name")
			}
		case tar.TypeDir, tar.TypeReg:
		default:
			t.Fatalf("an entry of type %q was passed on", h.Typeflag)
		}
	}
	r := <-done
	if r.err != nil {
		t.Fatalf("the rewriter refused a real daemon's archive: %v", r.err)
	}
	if r.tree.Entries != entries || entries == 0 {
		t.Fatalf("the rewriter counts %d entries, %d arrived", r.tree.Entries, entries)
	}
	// Counts only: the names and contents are the container's own.
	t.Logf("%s of the container: %s, %d bytes, %d symlinks, %d hard links kept, %d entries dropped",
		src, scanWords(r.tree), r.tree.Bytes, links, hard, len(r.tree.Skipped))

	// The whole job, on read-only engines: refused before any request. (Both
	// ends are this daemon, opened twice: nothing is sent to either.)
	other, err := engine.New(engine.Options{Host: host, ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	p, err := CopyFileBetween(
		FileCopySource{Daemon: copySrcDaemon, ContainerID: d.ID, ContainerName: d.Name, Path: src, Stat: st},
		FileCopyDestination{Daemon: copyDstDaemon, ContainerID: d.ID, ContainerName: d.Name, Path: "/tmp/docker-desk-never-written",
			Parent: engine.PathStat{Name: "tmp", Mode: os.ModeDir | 0o755}})
	if err != nil || !p.Runnable() {
		t.Fatal(err, p.Blockers)
	}
	jm := jobs.NewManager()
	defer jm.Close()
	id := jm.Start("x", "y", func(ctx context.Context, run *jobs.Run) error { return ExecuteFileCopy(ctx, eng, other, p, run) })
	jm.Wait()
	if j, _ := jm.Get(id); j.State != jobs.Failed || !strings.Contains(j.Err, "read-only") {
		t.Fatalf("a file copy on read-only engines: %v %q", j.State, j.Err)
	}
	if err := other.CopyToContainer(ctx, d.ID, "/tmp/docker-desk-never-written", strings.NewReader("")); !errors.Is(err, engine.ErrReadOnly) {
		t.Fatalf("an upload on the read-only engine: %v", err)
	}
}
