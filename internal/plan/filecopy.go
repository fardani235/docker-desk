package plan

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/escape"
)

// Copying one path from a container on one daemon of the session into a
// container on another, from Files (openspec change
// copy-file-between-daemons, D1–D15). With the image copy it is one of the
// two plans that name two daemons: the archive GET /containers/{id}/archive
// returns on the source is rewritten as it passes (transfer.Rebase) into the
// body of PUT /containers/{id}/archive on the target. No file, no registry,
// no helper container; the source is only read.

// FileCopySource is the path to copy, as the source daemon described it when
// the destination was named.
type FileCopySource struct {
	Daemon CopyDaemon
	// ContainerID and ContainerName are the container the Files view is on.
	ContainerID, ContainerName string
	// Path is the highlighted path: absolute, inside the container.
	Path string
	// Stat is the source daemon's stat of Path: the pin.
	Stat engine.PathStat
}

// FileCopyDestination is the target container, the path the copy becomes
// there, and what the target daemon answered about both before the dialog.
type FileCopyDestination struct {
	Daemon                     CopyDaemon
	ContainerID, ContainerName string
	// Path is the destination itself: absolute, inside the target container.
	Path string
	// ContainerGone is set when the target daemon no longer has the
	// container; ContainerErr is why it could not be inspected otherwise.
	ContainerGone bool
	ContainerErr  string
	// Exists is set when Path is there now; Stat is then its stat. Err is
	// why that could not be read ("" when it was, or when it is absent).
	Exists bool
	Stat   engine.PathStat
	Err    string
	// ParentMissing is set when the parent of Path does not exist; Parent
	// is its stat when it does, and ParentErr why it could not be read.
	ParentMissing bool
	Parent        engine.PathStat
	ParentErr     string
}

// FileCopySpec is what a file copy plan was confirmed on. It holds
// identifiers and display text only — never an engine, never a byte of a
// file.
type FileCopySpec struct {
	Source, Target CopyDaemon
	// The two containers: the IDs are sent, the names are shown.
	SourceID, SourceName string
	TargetID, TargetName string
	// SourcePath and DestPath are absolute and cleaned. DestPath is the
	// destination itself.
	SourcePath, DestPath string
	// Stat is the source's stat when the dialog was built: its name, type
	// and, for a regular file, size are checked again before the stream.
	Stat engine.PathStat
	// DestExists and DestMode are what the target held at DestPath then: the
	// job refuses to stream if that has changed.
	DestExists bool
	DestMode   fs.FileMode
}

// Notes a file copy's log ends with.
const (
	FileCopyCancelledNote = "cancelled: both streams were closed. The target keeps what it already accepted: entries it had extracted stay where they are, and nothing is rolled back"
	FileCopySourceNote    = "the source was only read: no path in its container was created, changed or removed"
)

// containerIDForm is a container ID as a daemon lists it: what a file copy
// puts into its requests' paths.
var containerIDForm = regexp.MustCompile(`^[0-9a-f]{12,64}$`)

// PathKind names what a stat says a path is, in the words the confirmation
// and the job use.
func PathKind(m fs.FileMode) string {
	switch {
	case m.IsDir():
		return "a directory"
	case m&fs.ModeSymlink != 0:
		return "a symlink"
	case m&fs.ModeNamedPipe != 0:
		return "a FIFO"
	case m&fs.ModeSocket != 0:
		return "a socket"
	case m&(fs.ModeDevice|fs.ModeCharDevice) != 0:
		return "a device"
	case m.IsRegular():
		return "a file"
	}
	return "something that is not a file, a directory or a symlink"
}

// copyable reports whether a path of this type can be the source of a copy.
func copyable(m fs.FileMode) bool {
	return m.IsDir() || m.IsRegular() || m.Type() == fs.ModeSymlink
}

// Typeable reports whether a name can be the word of a typed confirmation:
// valid UTF-8 with no control character and no character that reorders or
// hides what is drawn around it. The confirmation cannot ask anyone to type
// those.
func Typeable(name string) bool {
	if name == "" || !utf8.ValidString(name) {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f || r >= 0x80 && r <= 0x9f || escape.Reorders(r) {
			return false
		}
	}
	return true
}

// CleanContainerPath checks a path typed or listed as one inside a
// container and returns it cleaned: it must be absolute, hold no NUL, and
// not be the container's root. what names the path in the refusal.
func CleanContainerPath(what, p string) (string, error) {
	switch {
	case strings.IndexByte(p, 0) >= 0:
		return "", fmt.Errorf("the %s holds a NUL byte: no path can", what)
	case !path.IsAbs(p):
		return "", fmt.Errorf("the %s must be absolute (start with /), not %s", what, quoted(p))
	}
	clean := path.Clean(p)
	if clean == "/" {
		return "", fmt.Errorf("the %s is the container's root: name a path inside it", what)
	}
	return clean, nil
}

// quoted is what was typed, as text between quotes: clipped and escaped
// once, the quotes the desk's own.
func quoted(p string) string { return `"` + escape.Name(clipName(p)) + `"` }

// CheckFileCopyDest is the destination form's own check, before any request:
// the path must be absolute, not the root, and end in a name the typed
// confirmation can ask for. It returns the path cleaned.
func CheckFileCopyDest(p string) (string, error) {
	clean, err := CleanContainerPath("destination path", p)
	if err != nil {
		if path.IsAbs(p) && strings.IndexByte(p, 0) < 0 {
			return "", errors.New("the destination path is the destination itself, and the container's root cannot be replaced: name a path inside it")
		}
		return "", err
	}
	if !Typeable(path.Base(clean)) {
		return "", fmt.Errorf("the destination's name, %s, holds a control or invisible character: the confirmation asks you to type that name, and it cannot ask for this one. o and i copy such a path through this machine", escape.Name(path.Base(clean)))
	}
	return clean, nil
}

// sourceWords describes the source as its stat gives it: the type, a
// regular file's size, a symlink's target. Never a count of a directory.
func sourceWords(st engine.PathStat) string {
	switch {
	case st.Mode.IsDir():
		return "a directory, with everything beneath it"
	case st.Mode&fs.ModeSymlink != 0:
		return "a symlink to " + escape.Name(clipName(st.LinkTarget)) + ", sent as a link"
	case st.Mode.IsRegular():
		return fmt.Sprintf("a file of %s (%d bytes)", humanBytes(st.Size), st.Size)
	}
	return PathKind(st.Mode)
}

// FileCopySourceWords is sourceWords, for the confirmation's identity block.
func FileCopySourceWords(st engine.PathStat) string { return sourceWords(st) }

// CopyFileBetween plans copying source.Path, in a container on one daemon,
// to destination.Path in a container on another. source.Stat and the
// destination's fields are the reads made for the dialog. Nothing here sends
// anything, and the plan carries no engine.
//
// The plan is typed: the word is the destination's base name. A request that
// makes no sense — the container's root, a special file, a path the daemon
// answered for under another name — is an error and opens no dialog. What
// the target's answers rule out is a blocker, so the dialog says why:
// the same daemon on both ends, a target container that is gone or could not
// be read, a parent that is missing or not a directory, a destination of a
// type that cannot receive the source's, and a name that cannot be typed.
func CopyFileBetween(source FileCopySource, destination FileCopyDestination) (Plan, error) {
	src, dst := source.Daemon, destination.Daemon
	if src.Key == "" || dst.Key == "" {
		return Plan{}, errors.New("internal error: a copy needs both daemons named; nothing was sent")
	}
	if !containerIDForm.MatchString(source.ContainerID) || !containerIDForm.MatchString(destination.ContainerID) {
		return Plan{}, na("a daemon lists one of the copy's containers under an ID that is not a container ID: it cannot be named exactly; nothing was sent")
	}
	srcPath, err := CleanContainerPath("source path", source.Path)
	if err != nil {
		if path.IsAbs(source.Path) && path.Clean(source.Path) == "/" {
			return Plan{}, na("a copy takes one path inside the container, not its whole root: move to one first; nothing was sent")
		}
		return Plan{}, na("%s; nothing was sent", err.Error())
	}
	st := source.Stat
	if st.Name != path.Base(srcPath) {
		return Plan{}, na("the source daemon answered for %s, not %s; nothing was sent", escape.Name(clipName(st.Name)), escape.Name(path.Base(srcPath)))
	}
	if !copyable(st.Mode) {
		return Plan{}, na("%s is %s: there is nothing to copy; nothing was sent", escape.Name(srcPath), PathKind(st.Mode))
	}
	if st.Mode.IsRegular() && st.Size < 0 {
		return Plan{}, na("the source daemon gave %s a negative size; nothing was sent", escape.Name(srcPath))
	}
	destPath, err := CleanContainerPath("destination path", destination.Path)
	if err != nil {
		return Plan{}, na("%s; nothing was sent", err.Error())
	}
	word := path.Base(destPath)

	from, to := daemonShort(src), daemonShort(dst)
	srcName, dstName := escape.Name(source.ContainerName), escape.Name(destination.ContainerName)
	srcShown, destShown := escape.Name(srcPath), escape.Name(destPath)
	spec := &FileCopySpec{
		Source: src, Target: dst,
		SourceID: source.ContainerID, SourceName: source.ContainerName,
		TargetID: destination.ContainerID, TargetName: destination.ContainerName,
		SourcePath: srcPath, DestPath: destPath, Stat: st,
	}
	p := Plan{
		Title:     "Copy path to another daemon",
		JobTitle:  "copy file between daemons",
		JobTarget: destShown + " on " + dstName,
		Steps:     []Step{{Op: OpCopyFile, Kind: "container", ID: destination.ContainerID, Name: dstName, Detail: destShown, IDFrom: -1}},
		Tier:      TierTyped,
		Word:      word,
		FileCopy:  spec,
	}
	what := "file"
	switch {
	case st.Mode.IsDir():
		what = "directory"
	case st.Mode&fs.ModeSymlink != 0:
		what = "symlink"
	}
	p.Effects = append(p.Effects,
		fmt.Sprintf("Copies %s:%s — %s — on %s to %s:%s on %s.", srcName, srcShown, sourceWords(st), from, dstName, destShown, to),
		"The archive streams directly from the source daemon into the target daemon, through this desk's memory only: no file is written on this machine, no registry is contacted and no container is created.",
	)

	// ---- what the target answered ------------------------------------------
	block := func(format string, args ...any) {
		p.Blockers = append(p.Blockers, fmt.Sprintf(format, args...))
	}
	if src.Key == dst.Key {
		block("A copy needs two different daemons: %s is the one the path is on. Nothing was sent.", daemonWords(src))
	}
	if !Typeable(word) {
		block("The destination's name, %s, holds a control or invisible character: the confirmation cannot ask you to type it. Nothing was sent.", escape.Name(word))
	}
	switch {
	case destination.ContainerGone:
		block("The container is gone: %s no longer has %s (%s). Nothing was sent.", to, dstName, shortID(destination.ContainerID))
	case destination.ContainerErr != "":
		block("The container %s on %s could not be read (%s): what the copy would do there is not known. Nothing was sent.",
			dstName, to, escape.Name(destination.ContainerErr))
	case destination.ParentMissing:
		block("%s does not exist in %s: the destination's parent must already exist; no directory is created above the destination. Nothing was sent.",
			escape.Name(path.Dir(destPath)), dstName)
	case destination.ParentErr != "":
		block("The destination's parent, %s, could not be read in %s (%s). Nothing was sent.",
			escape.Name(path.Dir(destPath)), dstName, escape.Name(destination.ParentErr))
	case !destination.Parent.Mode.IsDir():
		block("%s is %s in %s, not a directory: the destination's parent must be a directory itself, not a link to one. Nothing was sent.",
			escape.Name(path.Dir(destPath)), PathKind(destination.Parent.Mode), dstName)
	case destination.Err != "":
		block("%s could not be read in %s (%s): whether the copy would replace something there is not known. Nothing was sent.",
			destShown, dstName, escape.Name(destination.Err))
	case !destination.Exists:
		p.Effects = append(p.Effects, fmt.Sprintf("%s does not exist in %s: the %s is created there.", destShown, dstName, what))
	default:
		spec.DestExists, spec.DestMode = true, destination.Stat.Mode.Type()
		there := PathKind(destination.Stat.Mode)
		switch {
		case st.Mode.IsDir() && !destination.Stat.Mode.IsDir():
			block("%s already exists in %s as %s: a directory is not put in the place of one. Nothing was sent.", destShown, dstName, there)
		case !st.Mode.IsDir() && destination.Stat.Mode.IsDir():
			block("%s already exists in %s as a directory: a %s does not replace a directory, and is not put inside it — the path is the destination itself. Nothing was sent.",
				destShown, dstName, what)
		case st.Mode.IsDir():
			p.Effects = append(p.Effects, fmt.Sprintf("%s already exists in %s as a directory: the copy merges into it. Files there with the same names are replaced; other files there are left alone.",
				destShown, dstName))
		default:
			p.Effects = append(p.Effects, fmt.Sprintf("%s already exists in %s as %s: it is replaced by the %s. Nothing else there is touched.",
				destShown, dstName, there, what))
		}
	}

	p.Effects = append(p.Effects,
		"The path is the destination itself — the copy is written there, not inside it. Files with the same names there are replaced; other files are left alone. A directory is not replaced by a file, nor a file by a directory.",
		"Contents, permission bits and times are sent. Ownership is the target daemon's default; set-id bits and extended attributes are not sent. Symlinks are sent as links and never followed. Devices, FIFOs, sockets and hard links that point outside the copied path are dropped, and the job names each.",
	)
	if st.Mode.IsRegular() {
		p.Effects = append(p.Effects,
			fmt.Sprintf("Immediately before the stream the source is read again: if it is gone, is no longer a file, or is no longer %d bytes, nothing is sent.", st.Size),
			"Afterwards the destination is stat-ed on the target: it must be a file of the size that was sent.")
	} else {
		p.Effects = append(p.Effects,
			fmt.Sprintf("Immediately before the stream the source is read again: if it is gone or is no longer %s, nothing is sent.", PathKind(st.Mode)))
		if st.Mode.IsDir() {
			p.Effects = append(p.Effects,
				"A directory's contents are not counted here: the job reports the entries and bytes it actually sent. Afterwards the destination is stat-ed on the target: it must be a directory. A byte-by-byte match is not claimed.")
		} else {
			p.Effects = append(p.Effects, "Afterwards the destination is stat-ed on the target: it must be a symlink to the same target.")
		}
	}
	p.Effects = append(p.Effects,
		"The source is only read: no path in its container is created, changed or removed.",
		"It runs as one background job that holds both daemons: neither can be removed from the session until it ends. Cancelling closes both streams; the target keeps what it already accepted, and nothing is rolled back.",
	)
	for _, d := range []struct {
		end  CopyDaemon
		what string
	}{{src, "read from"}, {dst, "written to"}} {
		if d.end.Insecure {
			p.Warnings = append(p.Warnings, fmt.Sprintf("The connection to %s is not secured (%s): the path's contents are %s it where others on that network can read or alter them.",
				daemonShort(d.end), escape.Name(d.end.LinkLabel), d.what))
		}
	}
	return p, nil
}

// checkFileCopyPlan refuses a file copy plan that is not exactly what
// CopyFileBetween builds: every identifier and path that will be sent is
// validated again, here, where the requests are made.
func checkFileCopyPlan(p Plan) (*FileCopySpec, error) {
	bad := func(what string) (*FileCopySpec, error) {
		return nil, errors.New("internal error: " + what + "; nothing was sent")
	}
	c := p.FileCopy
	if c == nil {
		return bad("not a file copy plan")
	}
	cleanPath := func(s string) bool {
		clean, err := CleanContainerPath("path", s)
		return err == nil && clean == s
	}
	switch {
	case !p.Runnable():
		return bad("tried to execute a file copy plan that is not runnable")
	case len(p.Steps) != 1 || p.Steps[0].Op != OpCopyFile:
		return bad("a file copy plan has exactly one step")
	case c.Source.Key == "" || c.Target.Key == "" || c.Source.Key == c.Target.Key:
		return bad("a file copy needs two different daemons")
	case !containerIDForm.MatchString(c.SourceID) || !containerIDForm.MatchString(c.TargetID):
		return bad("a file copy whose containers are not named by container IDs")
	case p.Steps[0].ID != c.TargetID:
		return bad("a file copy whose step does not name the container that was confirmed")
	case !cleanPath(c.SourcePath) || !cleanPath(c.DestPath):
		return bad("a file copy whose paths are not absolute, cleaned paths inside a container")
	case c.Stat.Name != path.Base(c.SourcePath):
		return bad("a file copy whose source stat is for another name")
	case !copyable(c.Stat.Mode) || c.Stat.Size < 0:
		return bad("a file copy of something that is not a file, a directory or a symlink")
	case c.DestExists && (c.Stat.Mode.IsDir() != c.DestMode.IsDir()):
		return bad("a file copy between a directory and something that is not one")
	case p.Tier != TierTyped || p.Word == "" || p.Word != path.Base(c.DestPath) || !Typeable(p.Word):
		return bad("a file copy that was not confirmed by the destination's name")
	}
	return c, nil
}
