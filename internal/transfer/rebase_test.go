package transfer

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Rebase: the stream-to-stream path (openspec change
// copy-file-between-daemons, tasks 2.1–2.3).

// listing reads a tar back as one line per entry: name, type, mode, and the
// link target or the contents.
func listing(t *testing.T, r io.Reader) []string {
	t.Helper()
	var out []string
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatalf("the rewritten archive cannot be read: %v (after %q)", err, out)
		}
		line := fmt.Sprintf("%s %c %04o", h.Name, h.Typeflag, h.Mode)
		switch h.Typeflag {
		case tar.TypeSymlink, tar.TypeLink:
			line += " -> " + h.Linkname
		case tar.TypeReg:
			body, err := io.ReadAll(tr)
			must(t, err)
			line += " " + string(body)
		}
		// Nothing of the source's identity or attributes crosses.
		if h.Uid != 0 || h.Gid != 0 || h.Uname != "" || h.Gname != "" || h.Mode&^0o777 != 0 || h.Devmajor != 0 || h.Devminor != 0 {
			t.Errorf("an entry carries more than a name, a mode and a time: mode %o uid %d gid %d", h.Mode, h.Uid, h.Gid)
		}
		// The writer's own records for a long name or link target are the
		// only extended records there may be: no attribute of the source.
		for k := range h.PAXRecords {
			if k != "path" && k != "linkpath" {
				t.Errorf("an entry carries the extended record %q", k)
			}
		}
		out = append(out, line)
	}
}

func rebase(t *testing.T, in io.Reader, oldRoot, newRoot string) ([]string, Tree, error) {
	t.Helper()
	var out bytes.Buffer
	tree, err := Rebase(context.Background(), &out, in, oldRoot, newRoot, nil)
	if err != nil {
		return nil, tree, err
	}
	return listing(t, &out), tree, nil
}

func TestRebaseRenamesTheTopEntry(t *testing.T) {
	// One file: one entry, under the new name.
	got, tree, err := rebase(t, archive(t, entry{name: "state.db", body: "sqlite", typ: tar.TypeReg, mode: 0o640}), "state.db", "copy.db")
	must(t, err)
	if want := []string{"copy.db 0 0640 sqlite"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	if tree.Entries != 1 || tree.Files != 1 || tree.Bytes != 6 || len(tree.Skipped) != 0 {
		t.Fatalf("tree %+v", tree)
	}

	// A directory tree: data/… arrives as srv/…, with no nested data/.
	got, tree, err = rebase(t, archive(t,
		dir("data/"), file("data/app.js", "js"), dir("data/sub/"),
		entry{name: "data/sub/run.sh", body: "#!", typ: tar.TypeReg, mode: 0o755},
		symlink("data/passwd", "/etc/passwd"), symlink("data/sub/up", "../app.js"),
		dir("data/data/"), file("data/data/x", "x"),
	), "data", "srv")
	must(t, err)
	want := []string{
		"srv/ 5 0755", "srv/app.js 0 0644 js", "srv/sub/ 5 0755", "srv/sub/run.sh 0 0755 #!",
		"srv/passwd 2 0777 -> /etc/passwd", "srv/sub/up 2 0777 -> ../app.js",
		"srv/data/ 5 0755", "srv/data/x 0 0644 x",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%q\nwant\n%q", got, want)
	}
	if tree.Entries != 8 || tree.Dirs != 3 || tree.Files != 3 || tree.Links != 2 || tree.Bytes != 5 {
		t.Fatalf("tree %+v", tree)
	}

	// The same name on both sides is still rewritten entry by entry.
	got, _, err = rebase(t, archive(t, dir("a"), file("a/b", "1")), "a", "a")
	must(t, err)
	if want := []string{"a/ 5 0755", "a/b 0 0644 1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestRebaseDropsWhatIsNotContent(t *testing.T) {
	// Set-id and sticky bits, ownership, user names, device numbers and
	// extended attributes (a file capability) do not cross.
	var in bytes.Buffer
	tw := tar.NewWriter(&in)
	must(t, tw.WriteHeader(&tar.Header{Name: "bin", Typeflag: tar.TypeDir, Mode: 0o1777, Uid: 1000, Gid: 1000, Format: tar.FormatPAX}))
	must(t, tw.WriteHeader(&tar.Header{Name: "bin/su", Typeflag: tar.TypeReg, Mode: 0o6755, Size: 2, Uid: 1000, Gid: 50, Uname: "eve", Gname: "staff",
		PAXRecords: map[string]string{"SCHILY.xattr.security.capability": "\x01\x00\x00\x02"}, Format: tar.FormatPAX}))
	_, err := tw.Write([]byte("su"))
	must(t, err)
	must(t, tw.Close())
	got, _, err := rebase(t, &in, "bin", "bin")
	must(t, err)
	if want := []string{"bin/ 5 0777", "bin/su 0 0755 su"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestRebaseRefusesHostileNames(t *testing.T) {
	for _, tc := range []struct {
		what    string
		entries []entry
		want    string
		written []string // what had already been written when it stopped
	}{
		{"a traversal", []entry{dir("d/"), file("d/ok", "1"), file("d/../../etc/passwd", "x")}, "climbs out of the destination", []string{"n/", "n/ok"}},
		{"a traversal at the top", []entry{file("../../etc/passwd", "x")}, "not d or beneath it", nil},
		{"an absolute name", []entry{file("/etc/passwd", "x")}, "not d or beneath it", nil},
		{"an absolute name beneath the top", []entry{dir("d/"), file("d//etc/passwd", "x")}, "absolute name beneath its top-level entry", []string{"n/"}},
		{"a NUL", []entry{dir("d/"), file("d/a\x00b", "x")}, "could not be read", []string{"n/"}},
		{"another top-level entry", []entry{dir("d/"), file("e", "x")}, "not d or beneath it", []string{"n/"}},
		{"a name that only starts like the top", []entry{dir("d/"), file("dd/x", "x")}, "not d or beneath it", []string{"n/"}},
		{"an entry with no name", []entry{dir("d/"), dir("d/./")}, "no name of its own", []string{"n/"}},
		{"a child first", []entry{file("d/x", "x")}, "starts with d/x, not with d itself", nil},
		{"beneath a written symlink", []entry{dir("d/"), symlink("d/bin", "/usr/bin"), file("d/bin/sh", "x")}, "beneath its own symlink d/bin", []string{"n/", "n/bin"}},
		{"deep beneath a written symlink", []entry{dir("d/"), symlink("d/l", "/"), dir("d/l/etc/"), file("d/l/etc/passwd", "x")}, "beneath its own symlink d/l", []string{"n/", "n/l"}},
		{"beneath a top-level symlink", []entry{symlink("d", "/etc"), file("d/passwd", "x")}, "beneath its own symlink d", []string{"n"}},
		{"a parent that was not sent", []entry{dir("d/"), file("d/sub/x", "x")}, "before the directory it lies in", []string{"n/"}},
		{"a parent that is a file", []entry{dir("d/"), file("d/f", "1"), file("d/f/x", "x")}, "before the directory it lies in", []string{"n/", "n/f"}},
		{"a name twice", []entry{dir("d/"), file("d/f", "1"), symlink("d/f", "/etc/passwd")}, "names d/f twice", []string{"n/", "n/f"}},
		{"the top twice", []entry{dir("d/"), dir("d/")}, "names d/ twice", []string{"n/"}},
		{"a symlink target with a NUL", []entry{dir("d/"), symlink("d/l", "a\x00b")}, "could not be read", []string{"n/"}},
	} {
		in := rawArchive(t, tc.entries...)
		var out bytes.Buffer
		tree, err := Rebase(context.Background(), &out, in, "d", "n", nil)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want %q", tc.what, err, tc.want)
			continue
		}
		if strings.ContainsAny(err.Error(), "\x00\n") {
			t.Errorf("%s: the error carries a raw control character: %q", tc.what, err.Error())
		}
		// Nothing that failed a check was written, and the archive was not
		// closed: its reader sees a stream that broke off.
		var names []string
		tr := tar.NewReader(bytes.NewReader(out.Bytes()))
		var rerr error
		for {
			h, err := tr.Next()
			if err != nil {
				rerr = err
				break
			}
			names = append(names, h.Name)
		}
		if !reflect.DeepEqual(names, tc.written) {
			t.Errorf("%s: written %q, want %q", tc.what, names, tc.written)
		}
		if len(tc.written) > 0 && rerr == io.EOF && bytes.HasSuffix(out.Bytes(), make([]byte, 1024)) {
			t.Errorf("%s: the refused archive was terminated as if it were whole", tc.what)
		}
		if tree.Entries != len(tc.written) {
			t.Errorf("%s: the tree counts %d entries, %d were written", tc.what, tree.Entries, len(tc.written))
		}
	}
}

// A NUL in a name is refused twice over: the tar reader refuses the record
// that would carry it (the cases above), and Rebase's own check does not
// depend on that.
func TestRebaseRefusesANULItself(t *testing.T) {
	x := &rebaser{oldRoot: "d", newRoot: "n"}
	if _, err := x.relName("d/a\x00b"); err == nil || !strings.Contains(err.Error(), "NUL byte") || strings.ContainsRune(err.Error(), 0) {
		t.Fatalf("a NUL in a name: %v", err)
	}
	if _, ok := x.linkTarget("d/a\x00b"); ok {
		t.Fatal("a NUL in a hard link's target was accepted")
	}
}

// rawArchive is archive without the tar writer's own name checks: a NUL in
// a name is written as the bytes a hostile daemon would send.
func rawArchive(t *testing.T, entries ...entry) *bytes.Buffer {
	t.Helper()
	for _, e := range entries {
		if strings.ContainsRune(e.name+e.link, 0) {
			// A NUL cannot go into a ustar field (it ends it) nor through
			// the writer's PAX check: the record is written by hand.
			return nulArchive(t, entries...)
		}
	}
	return archive(t, entries...)
}

// nulArchive writes entries with PAX "path"/"linkpath" records by hand, so
// that a name can hold any byte.
func nulArchive(t *testing.T, entries ...entry) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	block := func(name string, typ byte, size int, mode int64) {
		var b [512]byte
		copy(b[0:100], name)
		copy(b[100:108], fmt.Sprintf("%07o", mode))
		copy(b[108:116], "0000000")
		copy(b[116:124], "0000000")
		copy(b[124:136], fmt.Sprintf("%011o", size))
		copy(b[136:148], "00000000000")
		b[156] = typ
		copy(b[257:263], "ustar\x00")
		copy(b[263:265], "00")
		copy(b[148:156], "        ")
		sum := 0
		for _, c := range b {
			sum += int(c)
		}
		copy(b[148:156], fmt.Sprintf("%06o\x00 ", sum))
		buf.Write(b[:])
	}
	record := func(k, v string) string {
		body := " " + k + "=" + v + "\n"
		n := len(body) + 1
		for len(fmt.Sprint(n))+len(body) != n {
			n = len(fmt.Sprint(n)) + len(body)
		}
		return fmt.Sprint(n) + body
	}
	for _, e := range entries {
		pax := record("path", e.name)
		if e.link != "" {
			pax += record("linkpath", e.link)
		}
		for _, kv := range e.pax {
			pax += record(kv[0], kv[1])
		}
		block("PaxHeaders.0/x", tar.TypeXHeader, len(pax), 0o644)
		buf.WriteString(pax)
		buf.Write(make([]byte, (512-len(pax)%512)%512))
		size := 0
		if e.typ == tar.TypeReg {
			size = len(e.body)
		}
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		block("x", e.typ, size, mode)
		if size > 0 {
			buf.WriteString(e.body)
			buf.Write(make([]byte, (512-size%512)%512))
		}
	}
	buf.Write(make([]byte, 1024))
	return &buf
}

// A sparse entry's size on the target is not the bytes it takes in the
// stream: a few kilobytes could become terabytes there. It is refused before
// its header is written, whatever its declared size.
func TestRebaseRefusesSparseEntries(t *testing.T) {
	sparse := entry{name: "d/hole", typ: tar.TypeReg, pax: [][2]string{
		{"GNU.sparse.major", "0"}, {"GNU.sparse.minor", "0"},
		{"GNU.sparse.size", "1099511627776"}, {"GNU.sparse.numblocks", "1"}, {"GNU.sparse.map", "0,0"},
	}}
	in := nulArchive(t, dir("d/"), sparse, file("d/after", "x"))
	if in.Len() > 8<<10 {
		t.Fatalf("the test's archive is %d bytes", in.Len())
	}
	var out bytes.Buffer
	tree, err := Rebase(context.Background(), &out, in, "d", "n", nil)
	if err == nil || !strings.Contains(err.Error(), "sparse entry, d/hole: refused") {
		t.Fatalf("a sparse entry: %v", err)
	}
	if tree.Entries != 1 || tree.Bytes != 0 || out.Len() > 2048 || bytes.Contains(out.Bytes(), []byte("n/hole")) {
		t.Fatalf("a sparse entry was passed on: %+v, %d bytes written", tree, out.Len())
	}
}

// A name or a link target longer than a path can be is refused, and no
// refusal or dropped entry's line quotes more than a few hundred bytes of a
// name: megabytes of name are only there to be remembered, logged and drawn.
func TestRebaseBoundsNames(t *testing.T) {
	// Just under what the tar reader itself accepts in one extended header
	// (1 MiB): the reader's own refusal is not what is being tested.
	long := strings.Repeat("\x01", 900<<10)
	for what, entries := range map[string][]entry{
		"a long name":            {dir("d/"), file("d/"+long, "x")},
		"a long dropped name":    {dir("d/"), {name: "d/" + long, typ: tar.TypeFifo}},
		"a long link target":     {dir("d/"), symlink("d/l", long)},
		"a long hard link":       {dir("d/"), {name: "d/h", link: "d/" + long, typ: tar.TypeLink}},
		"a long name at the top": {file(long, "x")},
	} {
		var out bytes.Buffer
		tree, err := Rebase(context.Background(), &out, nulArchive(t, entries...), "d", "n", nil)
		if err == nil || !strings.Contains(err.Error(), "refused") {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if len(err.Error()) > 2000 || len(strings.Join(tree.Skipped, "")) > 2000 || out.Len() > 4096 {
			t.Errorf("%s: an error of %d bytes, %d bytes of dropped lines, %d bytes written", what, len(err.Error()), len(strings.Join(tree.Skipped, "")), out.Len())
		}
	}
	// A name a path can hold is passed on whole, and quoted clipped.
	name := strings.Repeat("n", 1000)
	got, tree, err := rebase(t, archive(t, dir("d/"), file("d/"+name, "x"), entry{name: "d/" + name + "-pipe", typ: tar.TypeFifo}), "d", "n")
	must(t, err)
	if len(got) != 2 || !strings.HasPrefix(got[1], "n/"+name+" ") {
		t.Fatalf("a 1000-byte name was not passed on whole: %d entries", len(got))
	}
	if len(tree.Skipped) != 1 || len(tree.Skipped[0]) > 400 || !strings.Contains(tree.Skipped[0], "… (1007 bytes): "+skipReason) {
		t.Fatalf("the dropped entry's line: %q", tree.Skipped)
	}
	// The same bound holds for the roots.
	if _, err := Rebase(context.Background(), io.Discard, archive(t), "d", strings.Repeat("n", maxNameLen+1), nil); err == nil || len(err.Error()) > 1000 {
		t.Fatalf("a long root: %v", err)
	}
}

// RebaseTop holds the top-level entry to what was confirmed, before its
// header is written: the destination receives the confirmed kind, or
// nothing.
func TestRebaseTopPinsTheFirstEntry(t *testing.T) {
	for what, tc := range map[string]struct {
		top     Top
		entries []entry
		want    string
	}{
		"a symlink for a file":      {Top{Kind: TopFile, Size: 4}, []entry{symlink("d", "/etc/passwd")}, "holds d as a symlink, where a file was confirmed"},
		"a directory for a file":    {Top{Kind: TopFile, Size: 4}, []entry{dir("d/"), file("d/x", "data")}, "holds d/ as a directory, where a file was confirmed"},
		"a larger file":             {Top{Kind: TopFile, Size: 4}, []entry{file("d", "12345678")}, "holds d as a file of 8 bytes, where one of 4 bytes was confirmed"},
		"a smaller file":            {Top{Kind: TopFile, Size: 4}, []entry{file("d", "1")}, "holds d as a file of 1 bytes, where one of 4 bytes was confirmed"},
		"a file for a directory":    {Top{Kind: TopDir}, []entry{file("d", "data")}, "holds d as a file, where a directory was confirmed"},
		"a symlink for a directory": {Top{Kind: TopDir}, []entry{symlink("d", "/etc")}, "holds d as a symlink, where a directory was confirmed"},
		"another link target":       {Top{Kind: TopLink, Link: "assets"}, []entry{symlink("d", "/etc")}, "holds d as a symlink to /etc, where a link to assets was confirmed"},
		"a file for a symlink":      {Top{Kind: TopLink, Link: "assets"}, []entry{file("d", "x")}, "holds d as a file, where a symlink was confirmed"},
		"a FIFO for a file":         {Top{Kind: TopFile, Size: 0}, []entry{{name: "d", typ: tar.TypeFifo}}, "something that is not a file, a directory or a symlink, where a file was confirmed"},
		"a hard link for a file":    {Top{Kind: TopFile, Size: 0}, []entry{{name: "d", link: "d", typ: tar.TypeLink}}, "where a file was confirmed"},
	} {
		var out bytes.Buffer
		tree, err := RebaseTop(context.Background(), &out, archive(t, tc.entries...), "d", "n", tc.top, nil)
		if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "nothing was sent") {
			t.Errorf("%s: %v", what, err)
		}
		if out.Len() != 0 || tree.Entries != 0 {
			t.Errorf("%s: %d bytes were written before the refusal", what, out.Len())
		}
	}
	// What was confirmed passes, and a file copy is that one entry.
	var out bytes.Buffer
	if tree, err := RebaseTop(context.Background(), &out, archive(t, file("d", "data")), "d", "n", Top{Kind: TopFile, Size: 4}, nil); err != nil || tree.Bytes != 4 {
		t.Fatalf("the confirmed file: %v %+v", err, tree)
	}
	if _, err := RebaseTop(context.Background(), io.Discard, archive(t, file("d", "data"), file("d/more", "x")), "d", "n", Top{Kind: TopFile, Size: 4}, nil); err == nil {
		t.Fatal("a second entry after a confirmed file was accepted")
	}
	if _, err := RebaseTop(context.Background(), io.Discard, archive(t, symlink("d", "assets")), "d", "n", Top{Kind: TopLink, Link: "assets"}, nil); err != nil {
		t.Fatalf("the confirmed link: %v", err)
	}
	if _, err := RebaseTop(context.Background(), io.Discard, archive(t, dir("d"), file("d/x", "1")), "d", "n", Top{Kind: TopDir}, nil); err != nil {
		t.Fatalf("the confirmed directory: %v", err)
	}
}

func TestRebaseDropsSpecialFilesAndNamesThem(t *testing.T) {
	got, tree, err := rebase(t, archive(t,
		dir("d/"), file("d/a", "1"),
		entry{name: "d/pipe", typ: tar.TypeFifo}, entry{name: "d/null", typ: tar.TypeChar}, entry{name: "d/sda", typ: tar.TypeBlock},
		entry{name: "d/evil\x1b[2Jname", typ: tar.TypeFifo},
		file("d/b", "2"),
	), "d", "n")
	must(t, err)
	if want := []string{"n/ 5 0755", "n/a 0 0644 1", "n/b 0 0644 2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	want := []string{
		"d/pipe: " + skipReason, "d/null: " + skipReason, "d/sda: " + skipReason,
		`d/evil\x1b[2Jname: ` + skipReason,
	}
	if !reflect.DeepEqual(tree.Skipped, want) || tree.Entries != 3 || tree.Dropped != 4 {
		t.Fatalf("tree %+v", tree)
	}

	// A source that is itself a special file sends nothing, and says so.
	_, tree, err = rebase(t, archive(t, entry{name: "pipe", typ: tar.TypeFifo}), "pipe", "pipe")
	if err == nil || !strings.Contains(err.Error(), "nothing was sent: pipe is "+skipReason) || len(tree.Skipped) != 1 || tree.Dropped != 1 {
		t.Fatalf("a FIFO alone: %v %+v", err, tree)
	}
	// And so does an empty archive.
	if _, _, err = rebase(t, archive(t), "d", "n"); err == nil || !strings.Contains(err.Error(), "archive was empty") {
		t.Fatalf("an empty archive: %v", err)
	}
}

func TestRebaseHardLinks(t *testing.T) {
	hard := func(name, to string) entry { return entry{name: name, link: to, typ: tar.TypeLink} }
	got, tree, err := rebase(t, archive(t,
		dir("d/"), file("d/a", "data"), dir("d/sub/"),
		hard("d/sub/inside", "d/a"),           // inside the tree, already written: kept, renamed
		hard("d/outside", "etc/passwd"),       // not beneath the top-level entry
		hard("d/abs", "/etc/shadow"),          // absolute
		hard("d/climb", "d/../../etc/shadow"), // climbs out
		hard("d/early", "d/later"),            // a file not written yet
		hard("d/todir", "d/sub"),              // a directory
		hard("d/chain", "d/sub/inside"),       // another hard link
		file("d/later", "x"),
	), "d", "n")
	must(t, err)
	want := []string{"n/ 5 0755", "n/a 0 0644 data", "n/sub/ 5 0755", "n/sub/inside 1 0644 -> n/a", "n/later 0 0644 x"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%q", got)
	}
	if len(tree.Skipped) != 6 || tree.Files != 3 || tree.Entries != 5 {
		t.Fatalf("tree %+v", tree)
	}
	for i, name := range []string{"d/outside", "d/abs", "d/climb", "d/early", "d/todir", "d/chain"} {
		if !strings.HasPrefix(tree.Skipped[i], name+": a hard link to ") || !strings.Contains(tree.Skipped[i], "the link is not recreated") {
			t.Errorf("dropped %q", tree.Skipped[i])
		}
	}
}

func TestRebaseRefusesBadRoots(t *testing.T) {
	for _, roots := range [][2]string{{"", "n"}, {"d", ""}, {"/", "n"}, {"d", "/"}, {"d", ".."}, {"d", "."}, {"d", "a/b"}, {"a/b", "n"}, {"d", "n/"}, {"d", "a\x00b"}} {
		var out bytes.Buffer
		_, err := Rebase(context.Background(), &out, archive(t, dir("d/")), roots[0], roots[1], nil)
		if err == nil || !strings.Contains(err.Error(), "not a single name") || out.Len() != 0 {
			t.Errorf("roots %q: %v, %d bytes written", roots, err, out.Len())
		}
	}
}

func TestRebaseBoundsTheNamedDrops(t *testing.T) {
	entries := []entry{dir("d/")}
	for i := 0; i < maxNamedDrops+40; i++ {
		entries = append(entries, entry{name: fmt.Sprintf("d/p%d", i), typ: tar.TypeFifo})
	}
	_, tree, err := rebase(t, archive(t, entries...), "d", "n")
	must(t, err)
	if len(tree.Skipped) != maxNamedDrops || tree.Dropped != maxNamedDrops+40 {
		t.Fatalf("%d named, %d counted, want %d named of %d", len(tree.Skipped), tree.Dropped, maxNamedDrops, maxNamedDrops+40)
	}
}

// ---- 2.2 it streams ---------------------------------------------------------------

func TestRebaseStreams(t *testing.T) {
	whole := archive(t, dir("d/"), file("d/a", strings.Repeat("a", 3000)), file("d/b", "b")).Bytes()
	// The input: the directory's header and the first file, whole — and
	// then nothing, until the test lets go.
	cut := 512 + 512 + 3072
	pr, pw := io.Pipe()
	release := make(chan struct{})
	go func() {
		_, _ = pw.Write(whole[:cut])
		<-release
		_, _ = pw.Write(whole[cut:])
		_ = pw.Close()
	}()
	outR, outW := io.Pipe()
	type result struct {
		tree Tree
		err  error
	}
	done := make(chan result, 1)
	go func() {
		tree, err := Rebase(context.Background(), outW, pr, "d", "n", nil)
		_ = outW.CloseWithError(err)
		done <- result{tree, err}
	}()
	// The first two entries arrive, complete, while the input is blocked.
	tr := tar.NewReader(outR)
	h, err := tr.Next()
	if err != nil || h.Name != "n/" {
		t.Fatalf("first entry %v %v", h, err)
	}
	h, err = tr.Next()
	if err != nil || h.Name != "n/a" {
		t.Fatalf("second entry %v %v", h, err)
	}
	body, err := io.ReadAll(tr)
	if err != nil || len(body) != 3000 {
		t.Fatalf("the first file: %d bytes, %v", len(body), err)
	}
	select {
	case r := <-done:
		t.Fatalf("Rebase returned before its input ended: %+v", r)
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	if h, err = tr.Next(); err != nil || h.Name != "n/b" {
		t.Fatalf("third entry %v %v", h, err)
	}
	if _, err = tr.Next(); err != io.EOF {
		t.Fatalf("after the last entry: %v", err)
	}
	_, _ = io.Copy(io.Discard, outR)
	if r := <-done; r.err != nil || r.tree.Entries != 3 || r.tree.Bytes != 3001 {
		t.Fatalf("result %+v", r)
	}
}

// ---- 2.3 cancellation and an error mid-stream -------------------------------------

func TestRebaseStopsWhenCancelled(t *testing.T) {
	in := archive(t, dir("d/"), entry{name: "d/pipe", typ: tar.TypeFifo}, file("d/a", "1"),
		file("d/big", strings.Repeat("b", 256<<10)), file("d/never", "x"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out bytes.Buffer
	var seen []Tree
	// Cancelled while the big file's bytes pass.
	tree, err := Rebase(ctx, &out, &cancelAt{r: in, n: 512*4 + 64<<10, cancel: cancel}, "d", "n", func(t Tree) { seen = append(seen, t) })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v", err)
	}
	if tree.Entries != 2 || tree.Dirs != 1 || tree.Files != 1 || tree.Bytes <= 1 || tree.Bytes >= 256<<10 {
		t.Fatalf("the tree counts what passed: %+v", tree)
	}
	if len(tree.Skipped) != 1 || tree.Skipped[0] != "d/pipe: "+skipReason {
		t.Fatalf("what was dropped is named: %q", tree.Skipped)
	}
	if len(seen) == 0 || seen[len(seen)-1].Bytes != tree.Bytes {
		t.Fatalf("progress saw %d reports, the last %+v", len(seen), seen)
	}
	if bytes.Contains(out.Bytes(), []byte("n/never")) {
		t.Fatal("an entry after the cancel was written")
	}
	// Cancelled before anything: nothing is written.
	out.Reset()
	tree, err = Rebase(ctx, &out, archive(t, dir("d/")), "d", "n", nil)
	if !errors.Is(err, context.Canceled) || out.Len() != 0 || tree.Entries != 0 {
		t.Fatalf("already cancelled: %v, %d bytes, %+v", err, out.Len(), tree)
	}
}

type breakAfter struct {
	r   io.Reader
	n   int
	err error
}

func (b *breakAfter) Read(p []byte) (int, error) {
	if b.n <= 0 {
		return 0, b.err
	}
	if len(p) > b.n {
		p = p[:b.n]
	}
	n, err := b.r.Read(p)
	b.n -= n
	return n, err
}

func TestRebaseStopsOnABrokenStream(t *testing.T) {
	boom := errors.New("connection reset by peer")
	in := archive(t, dir("d/"), entry{name: "d/sock", typ: tar.TypeFifo}, file("d/a", "1"), file("d/big", strings.Repeat("b", 64<<10)))
	// The source breaks inside the big file.
	var out bytes.Buffer
	tree, err := Rebase(context.Background(), &out, &breakAfter{r: in, n: 512*5 + 1000, err: boom}, "d", "n", nil)
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "broke off inside d/big") {
		t.Fatalf("error %v", err)
	}
	if tree.Entries != 2 || tree.Bytes != 1+1000 || len(tree.Skipped) != 1 {
		t.Fatalf("tree %+v", tree)
	}
	// Truncated between entries: the archive never ended.
	out.Reset()
	short := archive(t, dir("d/"), file("d/a", "1")).Bytes()
	_, err = Rebase(context.Background(), &out, bytes.NewReader(short[:512+100]), "d", "n", nil)
	if err == nil || !strings.Contains(err.Error(), "could not be read") {
		t.Fatalf("a truncated archive: %v", err)
	}
	// The writer fails: the target's request went away.
	gone := errors.New("the upload ended")
	pr, pw := io.Pipe()
	_ = pr.CloseWithError(gone)
	tree, err = Rebase(context.Background(), pw, archive(t, dir("d/"), file("d/a", "1")), "d", "n", nil)
	if !errors.Is(err, gone) || tree.Entries != 0 {
		t.Fatalf("a failed writer: %v %+v", err, tree)
	}
}
