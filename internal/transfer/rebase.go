package transfer

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/fardani235/docker-desk/internal/escape"
)

// maxNamedDrops bounds how many dropped entries Rebase names one by one: an
// archive made of nothing but FIFOs must not grow the list without limit.
// Tree.Dropped still counts every one.
const maxNamedDrops = 512

// maxNameLen is the longest entry name or link target Rebase passes on, in
// bytes: no path on the target can be longer (PATH_MAX), and a name of
// megabytes is only there to be remembered, logged and drawn.
const maxNameLen = 4096

// maxShownName is how much of a name a refusal or a dropped entry's line
// quotes: enough to find it, never a megabyte of it.
const maxShownName = 240

// shown is a name as a refusal or a drop's line quotes it: clipped, then
// escaped.
func shown(name string) string {
	if len(name) > maxShownName {
		return escape.Name(strings.ToValidUTF8(name[:maxShownName], "")) + "… (" + fmt.Sprint(len(name)) + " bytes)"
	}
	return escape.Name(name)
}

// TopKind is what an archive's top-level entry must be.
type TopKind uint8

const (
	TopAny  TopKind = iota // not pinned
	TopFile                // a regular file, of Top.Size bytes
	TopDir                 // a directory
	TopLink                // a symlink, to Top.Link
)

// Top pins the archive's top-level entry to what was confirmed for the path
// it was asked for: its type, a regular file's exact size, a symlink's
// target. The zero value pins nothing.
type Top struct {
	Kind TopKind
	Size int64
	Link string
}

func (k TopKind) String() string {
	switch k {
	case TopFile:
		return "a file"
	case TopDir:
		return "a directory"
	case TopLink:
		return "a symlink"
	}
	return "anything"
}

// What Rebase remembers about a name it wrote. Only a keyed hash of the
// name is kept (rebaser.seen): a few bytes per entry, whatever the length of
// the names and however large the files.
const (
	wroteDir uint8 = iota + 1
	wroteFile
	wroteLink // a symlink: nothing is written beneath it
	wroteHard // a hard link: its name is taken, and it is no link's target
)

// Rebase streams the tar r — a daemon's archive of one container path, whose
// single top-level entry is oldRoot — to w, with that top-level entry
// renamed to newRoot (openspec change copy-file-between-daemons, D4). It is
// the stream-to-stream path beside Tar and Extract: nothing is read from or
// written to this machine's filesystem, and no entry is held whole.
//
// The archive is another daemon's and is not trusted. Every entry is checked
// before its header is written, so nothing that fails a check reaches w:
//
//   - A name must be oldRoot itself or lie beneath it. What follows oldRoot
//     must not be absolute, hold a ".." component or a NUL, or be empty.
//   - The top-level entry comes first, and an entry's parent directory must
//     have been written, as a directory, by this stream before it: nothing is
//     written through a path the stream did not itself make a directory, and
//     never beneath a symlink the stream wrote. A name is written once.
//   - Regular files, directories and symlinks pass. A symlink's target is
//     kept as it is and never followed.
//   - A hard link passes, its target renamed with it, only when it names a
//     regular file this stream has already written; any other is dropped.
//   - A device, a FIFO, a socket or anything else is dropped.
//   - Every dropped entry is counted in Tree.Dropped and named in
//     Tree.Skipped, with the reason, up to maxNamedDrops.
//   - A sparse entry — whose size on the target is not the bytes it takes
//     in the stream — and a name or link target longer than a path can be
//     are refused: a daemon's archive of a path holds neither.
//
// RebaseTop holds the top-level entry, besides, to what was confirmed for
// the path — a file of an exact size, a directory, a symlink to one target —
// before its header is written: what arrives at the destination is then of
// the confirmed kind, or nothing arrives.
//
// A header that passes is written anew, not copied: the new name, the type,
// the permission bits (0777), the modification time, the size and the link
// target. Ownership, user names, set-id and sticky bits, device numbers and
// extended attributes — file capabilities among them — do not cross.
//
// A refused entry, a broken archive and a cancelled ctx stop the copy; the
// archive written to w is then left unterminated, so its reader sees a
// stream that broke off, not one that ended. The Tree returned counts what
// was written until then.
func Rebase(ctx context.Context, w io.Writer, r io.Reader, oldRoot, newRoot string, prog Progress) (Tree, error) {
	return RebaseTop(ctx, w, r, oldRoot, newRoot, Top{}, prog)
}

// RebaseTop is Rebase with the top-level entry pinned (see Rebase).
func RebaseTop(ctx context.Context, w io.Writer, r io.Reader, oldRoot, newRoot string, top Top, prog Progress) (Tree, error) {
	x := &rebaser{ctx: ctx, prog: prog, top: top, seen: map[uint64]uint8{}, seed: maphash.MakeSeed()}
	for _, root := range []string{oldRoot, newRoot} {
		clean, err := CheckName(root)
		if err != nil || clean != root || strings.Contains(root, "/") || len(root) > maxNameLen {
			return x.t, fmt.Errorf("%s is not a single name: an archive's top-level entry cannot be called that; nothing was sent", shown(root))
		}
	}
	x.oldRoot, x.newRoot = oldRoot, newRoot
	x.tw = tar.NewWriter(w)
	err := x.run(tar.NewReader(r))
	if err != nil {
		if ctx.Err() != nil && !errors.Is(err, ctx.Err()) {
			err = ctx.Err()
		}
		return x.t, err
	}
	return x.t, x.tw.Close()
}

type rebaser struct {
	ctx              context.Context
	tw               *tar.Writer
	prog             Progress
	t                Tree
	oldRoot, newRoot string
	top              Top

	seed maphash.Seed
	seen map[uint64]uint8 // what was written under each name, by its hash
}

func (x *rebaser) key(rel string) uint64 { return maphash.String(x.seed, rel) }

func (x *rebaser) drop(line string) {
	x.t.Dropped++
	if len(x.t.Skipped) < maxNamedDrops {
		x.t.Skipped = append(x.t.Skipped, line)
	}
}

func (x *rebaser) run(tr *tar.Reader) error {
	first := true
	for {
		if err := x.ctx.Err(); err != nil {
			return err
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("the source's archive could not be read: %w", err)
		}
		rel, err := x.relName(hdr.Name)
		if err != nil {
			return err
		}
		if err := x.plain(hdr); err != nil {
			return err
		}
		if first && rel != "" {
			return fmt.Errorf("the source's archive starts with %s, not with %s itself: refused", shown(hdr.Name), shown(x.oldRoot))
		}
		first = false
		if err := x.entry(tr, hdr, rel); err != nil {
			return err
		}
		x.prog.report(&x.t)
	}
	if first {
		return errors.New("the source's archive was empty: nothing was sent")
	}
	if x.t.Entries == 0 {
		return fmt.Errorf("nothing was sent: %s is %s", shown(x.oldRoot), skipReason)
	}
	return nil
}

// plain refuses what a daemon's archive of a path never holds and the
// counts could not be trusted with: a sparse entry (its size on the target
// is not the bytes it takes in the stream, so a few kilobytes could become
// terabytes there), and a link target longer than a path can be.
func (x *rebaser) plain(hdr *tar.Header) error {
	if hdr.Typeflag == tar.TypeGNUSparse {
		return fmt.Errorf("the source's archive holds a sparse entry, %s: refused, its size on the target would not be what the stream carries", shown(hdr.Name))
	}
	for k := range hdr.PAXRecords {
		if strings.HasPrefix(k, "GNU.sparse.") {
			return fmt.Errorf("the source's archive holds a sparse entry, %s: refused, its size on the target would not be what the stream carries", shown(hdr.Name))
		}
	}
	if len(hdr.Linkname) > maxNameLen {
		return fmt.Errorf("the source's archive holds a link, %s, whose target is %d bytes long: refused, no path is that long", shown(hdr.Name), len(hdr.Linkname))
	}
	return nil
}

// checkTop holds the top-level entry to what was confirmed for the path.
func (x *rebaser) checkTop(hdr *tar.Header) error {
	is := TopAny
	switch hdr.Typeflag {
	case tar.TypeReg, tar.TypeRegA:
		is = TopFile
	case tar.TypeDir:
		is = TopDir
	case tar.TypeSymlink:
		is = TopLink
	}
	switch {
	case x.top.Kind == TopAny:
		return nil
	case is != x.top.Kind:
		what := "something that is not a file, a directory or a symlink"
		if is != TopAny {
			what = is.String()
		}
		return fmt.Errorf("the source's archive holds %s as %s, where %s was confirmed: refused, nothing was sent", shown(hdr.Name), what, x.top.Kind)
	case is == TopFile && hdr.Size != x.top.Size:
		return fmt.Errorf("the source's archive holds %s as a file of %d bytes, where one of %d bytes was confirmed: refused, nothing was sent", shown(hdr.Name), hdr.Size, x.top.Size)
	case is == TopLink && hdr.Linkname != x.top.Link:
		return fmt.Errorf("the source's archive holds %s as a symlink to %s, where a link to %s was confirmed: refused, nothing was sent", shown(hdr.Name), shown(hdr.Linkname), shown(x.top.Link))
	}
	return nil
}

// relName checks an archive name and returns what follows the top-level
// entry, cleaned: "" for the top-level entry itself.
func (x *rebaser) relName(name string) (string, error) {
	if len(name) > maxNameLen {
		return "", fmt.Errorf("the source's archive holds a name of %d bytes (%s): refused, no path is that long", len(name), shown(name))
	}
	if strings.IndexByte(name, 0) >= 0 {
		return "", fmt.Errorf("the source's archive holds a name with a NUL byte (%s): refused", shown(name))
	}
	rest, ok := strings.CutPrefix(name, x.oldRoot)
	if !ok || rest != "" && rest[0] != '/' {
		return "", fmt.Errorf("the source's archive holds %s, which is not %s or beneath it: refused, the desk asked for one path", shown(name), shown(x.oldRoot))
	}
	if rest == "" || rest == "/" {
		return "", nil
	}
	rest = rest[1:]
	if strings.HasPrefix(rest, "/") {
		return "", fmt.Errorf("the source's archive holds an absolute name beneath its top-level entry, %s: refused, nothing is written outside the destination", shown(name))
	}
	for _, part := range strings.Split(rest, "/") {
		if part == ".." {
			return "", fmt.Errorf("the source's archive holds a name that climbs out of the destination, %s: refused", shown(name))
		}
	}
	clean := path.Clean(rest)
	if clean == "." {
		return "", fmt.Errorf("the source's archive holds an entry with no name of its own, %s: refused", shown(name))
	}
	return clean, nil
}

func (x *rebaser) newName(rel string) string { return joinRel(x.newRoot, rel) }

// place checks where an entry lands: beneath a directory this stream wrote
// (which is never one of its symlinks), under a name not yet written.
func (x *rebaser) place(hdr *tar.Header, rel string) error {
	if rel != "" {
		for a := parentRel(rel); ; a = parentRel(a) {
			if x.seen[x.key(a)] == wroteLink {
				return fmt.Errorf("the source's archive writes %s beneath its own symlink %s: refused, nothing is written through a link",
					shown(hdr.Name), shown(joinRel(x.oldRoot, a)))
			}
			if a == "" {
				break
			}
		}
		if x.seen[x.key(parentRel(rel))] != wroteDir {
			return fmt.Errorf("the source's archive writes %s before the directory it lies in: refused, nothing is written beneath a path the copy did not send as a directory",
				shown(hdr.Name))
		}
	}
	if x.seen[x.key(rel)] != 0 {
		return fmt.Errorf("the source's archive names %s twice: refused", shown(hdr.Name))
	}
	return nil
}

func (x *rebaser) entry(tr *tar.Reader, hdr *tar.Header, rel string) error {
	if rel == "" {
		if err := x.checkTop(hdr); err != nil {
			return err
		}
	}
	out := &tar.Header{
		Name:    x.newName(rel),
		Mode:    int64(fs.FileMode(hdr.Mode) & fs.ModePerm),
		ModTime: hdr.ModTime.Truncate(1e9),
		Format:  tar.FormatPAX,
	}
	switch hdr.Typeflag {
	case tar.TypeDir:
		if err := x.place(hdr, rel); err != nil {
			return err
		}
		out.Typeflag, out.Name = tar.TypeDir, out.Name+"/"
		if err := x.tw.WriteHeader(out); err != nil {
			return err
		}
		x.seen[x.key(rel)] = wroteDir
		x.t.Dirs++
	case tar.TypeReg, tar.TypeRegA:
		if err := x.place(hdr, rel); err != nil {
			return err
		}
		if hdr.Size < 0 {
			return fmt.Errorf("the source's archive gives %s a negative size: refused", shown(hdr.Name))
		}
		out.Typeflag, out.Size = tar.TypeReg, hdr.Size
		if err := x.tw.WriteHeader(out); err != nil {
			return err
		}
		x.seen[x.key(rel)] = wroteFile
		_, err := io.CopyN(x.tw, &ctxReader{ctx: x.ctx, r: tr, n: func(n int) {
			x.t.Bytes += int64(n)
			x.prog.report(&x.t)
		}}, hdr.Size)
		if err != nil {
			if x.ctx.Err() != nil {
				return x.ctx.Err()
			}
			return fmt.Errorf("the source's archive broke off inside %s: %w", shown(hdr.Name), err)
		}
		x.t.Files++
	case tar.TypeSymlink:
		if err := x.place(hdr, rel); err != nil {
			return err
		}
		if strings.IndexByte(hdr.Linkname, 0) >= 0 {
			return fmt.Errorf("the source's archive holds a symlink, %s, whose target has a NUL byte: refused", shown(hdr.Name))
		}
		out.Typeflag, out.Linkname, out.Mode = tar.TypeSymlink, hdr.Linkname, 0o777
		if err := x.tw.WriteHeader(out); err != nil {
			return err
		}
		x.seen[x.key(rel)] = wroteLink
		x.t.Links++
	case tar.TypeLink:
		target, ok := x.linkTarget(hdr.Linkname)
		if !ok {
			x.drop(fmt.Sprintf("%s: a hard link to %s, which is not a file this copy sent before it; the link is not recreated",
				shown(hdr.Name), shown(hdr.Linkname)))
			return nil
		}
		if err := x.place(hdr, rel); err != nil {
			return err
		}
		out.Typeflag, out.Linkname = tar.TypeLink, x.newName(target)
		if err := x.tw.WriteHeader(out); err != nil {
			return err
		}
		x.seen[x.key(rel)] = wroteHard
		x.t.Files++
	default:
		// A device, a FIFO, a socket, or anything newer: never sent.
		x.drop(shown(hdr.Name) + ": " + skipReason)
		return nil
	}
	x.t.Entries++
	// The entry is complete on the wire before the next one is read.
	return x.tw.Flush()
}

// linkTarget is a hard link's target as the path beneath the top-level
// entry, when it is a regular file this stream already wrote.
func (x *rebaser) linkTarget(linkname string) (string, bool) {
	rel, err := x.relName(linkname)
	if err != nil || x.seen[x.key(rel)] != wroteFile {
		return "", false
	}
	return rel, true
}
