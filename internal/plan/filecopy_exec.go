package plan

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"path"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/fardani235/docker-desk/internal/engine"
	"github.com/fardani235/docker-desk/internal/escape"
	"github.com/fardani235/docker-desk/internal/jobs"
	"github.com/fardani235/docker-desk/internal/transfer"
)

// fileCopySlack is how much more than a regular file's own bytes its archive
// may be: the tar's headers, padding and end. A source that sends more than
// the confirmed size and this is cut off (cappedReader). It bounds what is
// read from the source; what is written to the target is bounded by the
// rewriter, which holds the one entry to the confirmed size and refuses a
// sparse one (transfer.RebaseTop).
const fileCopySlack = 1 << 20

// maxLoggedDrops is how many dropped entries the job lists by name. The
// true total comes from transfer.Tree.Dropped.
const maxLoggedDrops = 200

// errSourceTooLong ends the source's stream when it sends more than the
// file the confirmation showed.
var errSourceTooLong = errors.New("the source sent more than the file that was confirmed")

// cappedReader hands on at most left bytes and then fails: a one-file copy
// is never larger than the file that was confirmed, whatever the source
// daemon sends.
type cappedReader struct {
	r    io.Reader
	left int64
}

func (c *cappedReader) Read(p []byte) (int, error) {
	if c.left <= 0 {
		return 0, errSourceTooLong
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	return n, err
}

// uploadWriter is the pipe the target's request reads, as the rewriter
// writes to it. A write fails only when that request has gone away —
// refused, broken, or ended — whatever error the transport closed the pipe
// with: it is reported as errUploadEnded, so that the target's failure is
// never taken for the source's.
type uploadWriter struct{ w io.Writer }

func (u uploadWriter) Write(p []byte) (int, error) {
	n, err := u.w.Write(p)
	if err != nil {
		err = fmt.Errorf("%w (%v)", errUploadEnded, err)
	}
	return n, err
}

// visible shows every control character, invalid byte and invisible
// reordering character of s as an escape and leaves the rest — a backslash
// included — as it is: text whose names were escaped already is not escaped
// twice, and whatever a wrapped error carried raw cannot act on a terminal.
func visible(s string) string {
	clean := true
	for i := 0; i < len(s) && clean; i++ {
		clean = s[i] >= 0x20 && s[i] < 0x7f
	}
	if clean {
		return s
	}
	var sb strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && n <= 1:
			fmt.Fprintf(&sb, `\x%02x`, s[i])
		case r == '\n':
			sb.WriteString(`\n`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&sb, `\x%02x`, r)
		case unicode.IsControl(r) || escape.Reorders(r):
			sb.WriteString(escape.Rune(r))
		default:
			sb.WriteString(s[i : i+n])
		}
		i += n
	}
	return sb.String()
}

// fileCopyStat is one bounded stat.
func fileCopyStat(ctx context.Context, eng engine.Engine, id, p string) (engine.PathStat, error) {
	sctx, cancel := context.WithTimeout(ctx, copyCheckTimeout)
	defer cancel()
	return eng.StatContainerPath(sctx, id, p)
}

// sameSource compares a stat of the source with the one the confirmation
// showed, and says what differs ("" when nothing that can be compared does):
// the name, the type, a regular file's size, a symlink's target.
func sameSource(shown, now engine.PathStat) string {
	switch {
	case now.Name != shown.Name:
		return fmt.Sprintf("the source daemon now answers for %s, not %s", escape.Name(clipName(now.Name)), escape.Name(shown.Name))
	case now.Mode.Type() != shown.Mode.Type():
		return fmt.Sprintf("the source changed: it was %s when the confirmation was read and is %s now", PathKind(shown.Mode), PathKind(now.Mode))
	case shown.Mode.IsRegular() && now.Size != shown.Size:
		return fmt.Sprintf("the source changed: it was %d bytes when the confirmation was read and is %d bytes now", shown.Size, now.Size)
	case shown.Mode&fs.ModeSymlink != 0 && now.LinkTarget != shown.LinkTarget:
		return fmt.Sprintf("the source changed: the symlink pointed at %s when the confirmation was read and points at %s now",
			escape.Name(clipName(shown.LinkTarget)), escape.Name(clipName(now.LinkTarget)))
	}
	return ""
}

// sentWords is what a stream carried, for the log.
func sentWords(t transfer.Tree) string {
	return fmt.Sprintf("%s (%d bytes) in %s", humanBytes(t.Bytes), t.Bytes, scanWords(t))
}

// ExecuteFileCopy runs a file copy plan between two daemons: src is only
// read, dst receives one archive upload. It is the only place in the desk
// where a container's files cross from one daemon to another.
//
// In order: read-only is refused before any request; the source path is
// stat-ed again and must still be what the confirmation showed — there, of
// the same type, and for a regular file of the same size; the destination is
// stat-ed and must still be what the confirmation showed — absent, or there
// with the same type; then the archive CopyFromContainer returns is
// rewritten entry by entry (transfer.Rebase) into a pipe that is the body
// CopyToContainer sends — no file, no buffer of the whole, and no entry that
// fails a check; and finally the destination is stat-ed and must be of the
// type that was sent, and for a regular file of the size that was sent.
// Cancelling ctx closes both streams. Nothing is rolled back: the target
// keeps what its daemon had already extracted, and the job says so.
//
// Every string of either daemon is escaped before it is logged, the log
// names paths and counts and never a byte of a file, and the error returned
// is plain text the Jobs pane may draw.
func ExecuteFileCopy(ctx context.Context, src, dst engine.Engine, p Plan, run *jobs.Run) error {
	c, err := checkFileCopyPlan(p)
	if err != nil {
		return err
	}
	if src == nil || dst == nil || src == dst {
		return errors.New("internal error: a file copy needs the engines of two different daemons; nothing was sent")
	}
	// Read-only: no request at all, to either daemon.
	if engine.IsReadOnly(dst) || engine.IsReadOnly(src) {
		run.Logf("✗ %s", engine.ErrReadOnly.Error())
		return engine.ErrReadOnly
	}

	from, to := daemonWords(c.Source), daemonWords(c.Target)
	srcAt := escape.Name(c.SourceName) + ":" + escape.Name(c.SourcePath)
	dstAt := escape.Name(c.TargetName) + ":" + escape.Name(c.DestPath)
	isFile, isDir := c.Stat.Mode.IsRegular(), c.Stat.Mode.IsDir()
	run.Logf("from %s (container %s) on %s", srcAt, shortID(c.SourceID), from)
	run.Logf("to   %s (container %s) on %s", dstAt, shortID(c.TargetID), to)
	run.Logf("the source is %s, by its daemon's stat", sourceWords(c.Stat))

	notSent := func(status, msg string) error {
		run.Logf("✗ before the stream: %s; nothing was sent to the target", msg)
		run.Logf("%s", FileCopySourceNote)
		run.Status("not started: " + status)
		return fmt.Errorf("%s; nothing was copied", msg)
	}
	cancelledBefore := func() error {
		run.Logf("cancelled before the stream: nothing was sent to the target")
		run.Logf("%s", FileCopySourceNote)
		return context.Canceled
	}

	// ---- the pin: what the source path is now ------------------------------
	run.Status("checking the source path")
	now, err := fileCopyStat(ctx, src, c.SourceID, c.SourcePath)
	switch {
	case err != nil && ctx.Err() != nil:
		return cancelledBefore()
	case err != nil && engine.IsNotFound(err):
		return notSent("the source is gone", fmt.Sprintf("the source is gone: %s no longer exists on %s", srcAt, from))
	case err != nil:
		return notSent("the source could not be read", fmt.Sprintf("the source %s could not be read: %s", from, escape.Name(daemonMessage(err))))
	}
	if diff := sameSource(c.Stat, now); diff != "" {
		return notSent("the source changed", diff)
	}

	// ---- the target: the parent, and what is at the destination now --------
	// The confirmation was built on a parent that is a directory itself. It
	// is read again: an upload goes to parent(dest), and a parent that has
	// become a link since would take it somewhere the dialog did not name.
	run.Status("checking the destination")
	parentAt := escape.Name(c.TargetName) + ":" + escape.Name(path.Dir(c.DestPath))
	up, err := fileCopyStat(ctx, dst, c.TargetID, path.Dir(c.DestPath))
	switch {
	case err != nil && ctx.Err() != nil:
		return cancelledBefore()
	case err != nil && engine.IsNotFound(err):
		return notSent("the target changed", fmt.Sprintf("the target changed: %s was a directory when the confirmation was read and is not there now (or its container is gone)", parentAt))
	case err != nil:
		return notSent("the target could not be read", fmt.Sprintf("the target %s could not be read: %s", to, escape.Name(daemonMessage(err))))
	case !up.Mode.IsDir():
		return notSent("the target changed", fmt.Sprintf("the target changed: %s was a directory when the confirmation was read and is %s now", parentAt, PathKind(up.Mode)))
	}
	there, err := fileCopyStat(ctx, dst, c.TargetID, c.DestPath)
	switch {
	case err != nil && ctx.Err() != nil:
		return cancelledBefore()
	case err != nil && engine.IsNotFound(err):
		if c.DestExists {
			return notSent("the target changed", fmt.Sprintf("the target changed: %s was %s when the confirmation was read and is not there now (or its container is gone)",
				dstAt, PathKind(c.DestMode)))
		}
	case err != nil:
		return notSent("the target could not be read", fmt.Sprintf("the target %s could not be read: %s", to, escape.Name(daemonMessage(err))))
	case !c.DestExists:
		return notSent("the target changed", fmt.Sprintf("the target changed: %s did not exist when the confirmation was read and is %s now", dstAt, PathKind(there.Mode)))
	case there.Mode.Type() != c.DestMode.Type():
		return notSent("the target changed", fmt.Sprintf("the target changed: %s was %s when the confirmation was read and is %s now",
			dstAt, PathKind(c.DestMode), PathKind(there.Mode)))
	}
	if c.DestExists && isDir {
		run.Logf("the destination is a directory already: same-named files there are replaced, the others are left alone")
	} else if c.DestExists {
		run.Logf("the destination is %s already: it is replaced", PathKind(c.DestMode))
	}

	// ---- the stream --------------------------------------------------------
	// One context for both requests: ending it closes the source's answer
	// and the target's request, whichever way this function is left.
	sctx, stop := context.WithCancel(ctx)
	defer stop()
	run.Status("asking the source for the archive")
	a, err := src.CopyFromContainer(sctx, c.SourceID, c.SourcePath)
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return cancelledBefore()
		case engine.IsNotFound(err):
			return notSent("the source is gone", fmt.Sprintf("the source is gone: %s no longer exists on %s", srcAt, from))
		}
		return notSent("the source refused", fmt.Sprintf("the source %s did not give the archive: %s", from, escape.Name(daemonMessage(err))))
	}
	defer a.Content.Close()
	// The archive comes with its own stat: it is what is about to be read.
	if diff := sameSource(c.Stat, a.Stat); diff != "" {
		return notSent("the source changed", diff)
	}
	var content io.Reader = a.Content
	// What the archive's top-level entry must be: what was confirmed. The
	// rewriter refuses anything else before a byte of it reaches the
	// target, so the destination is never replaced by something the
	// confirmation did not show.
	top := transfer.Top{Kind: transfer.TopDir}
	switch {
	case isFile:
		top = transfer.Top{Kind: transfer.TopFile, Size: c.Stat.Size}
		// And, whatever the archive's headers say, the source's stream is
		// cut off at the file's size and the tar's own framing.
		limit := int64(math.MaxInt64)
		if c.Stat.Size <= math.MaxInt64-fileCopySlack {
			limit = c.Stat.Size + fileCopySlack
		}
		content = &cappedReader{r: a.Content, left: limit}
	case c.Stat.Mode&fs.ModeSymlink != 0:
		top = transfer.Top{Kind: transfer.TopLink, Link: c.Stat.LinkTarget}
	}

	var mu sync.Mutex // the status line is written from the rewriter's goroutine
	var last time.Time
	ended := false
	progress := func(t transfer.Tree) {
		mu.Lock()
		defer mu.Unlock()
		if ended {
			return
		}
		if at := time.Now(); at.Sub(last) >= 100*time.Millisecond {
			last = at
			run.Status(fmt.Sprintf("sent %s · %s", humanBytes(t.Bytes), plural(t.Entries, "entry", "entries")))
			if isFile && c.Stat.Size > 0 {
				run.Fraction(min(float64(t.Bytes)/float64(c.Stat.Size), 0.99))
			}
		}
	}
	run.Logf("streaming: GET /containers/…/archive on the source → PUT /containers/…/archive on the target")
	pr, pw := io.Pipe()
	var sent transfer.Tree
	var rebErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		sent, rebErr = transfer.RebaseTop(sctx, uploadWriter{pw}, content, c.Stat.Name, path.Base(c.DestPath), top, progress)
		_ = pw.CloseWithError(rebErr) // nil: the request reads EOF
	}()
	putErr := dst.CopyToContainer(sctx, c.TargetID, c.DestPath, pr)
	// Both streams end here, on every path.
	_ = pr.CloseWithError(errUploadEnded)
	stop()
	_ = a.Content.Close()
	<-done
	mu.Lock()
	ended = true
	mu.Unlock()

	// Each dropped entry by name, up to a bound: the job's log is finite,
	// and its first lines — the two ends — must stay in it. The true total
	// comes from Tree.Dropped, never from the list's length.
	logged := 0
	for _, s := range sent.Skipped {
		if logged == maxLoggedDrops {
			break
		}
		run.Logf("  dropped %s", s) // transfer's own text: names escaped there
		logged++
	}
	if sent.Dropped > logged {
		run.Logf("  and %d more dropped entries, not listed here", sent.Dropped-logged)
	}
	// The rewriter stopped because the upload did — its writes failed, or
	// the stream's context was ended above once the upload had returned —
	// and not because of anything the source sent. (A cancel by the
	// operator is the first case below.)
	uploadEnded := rebErr != nil && (errors.Is(rebErr, errUploadEnded) || errors.Is(rebErr, context.Canceled))
	kept := "the target keeps what it already accepted: entries its daemon had extracted stay where they are, and nothing is rolled back"
	howFar := fmt.Sprintf("%s had been sent", sentWords(sent))
	switch {
	case ctx.Err() != nil && rebErr == nil && putErr == nil:
		// The cancel came after the whole archive was accepted.
		run.Logf("cancelled after the target's upload ended and before the destination was checked: %s were sent, and whether %s is there as sent is not known",
			sentWords(sent), dstAt)
		run.Logf("%s", FileCopySourceNote)
		run.Status("cancelled after the upload ended")
		return context.Canceled
	case ctx.Err() != nil:
		run.Logf("%s", FileCopyCancelledNote)
		run.Logf("%s before the cancel", howFar)
		run.Logf("%s", FileCopySourceNote)
		run.Status("cancelled after " + humanBytes(sent.Bytes))
		return context.Canceled
	case rebErr != nil && !uploadEnded:
		// The archive was refused or stopped arriving: the source's side,
		// whatever the target then said about the request it lost.
		why := visible(rebErr.Error())
		var de *engine.Error
		switch {
		case errors.Is(rebErr, errSourceTooLong):
			why = fmt.Sprintf("it sent more than the %d bytes of the file that was confirmed", c.Stat.Size)
		case errors.As(rebErr, &de):
			why = escape.Name(de.Msg)
		}
		run.Logf("✗ the source %s: the copy stopped — %s", from, why)
		run.Logf("the target's request was closed; %s. %s", howFar, kept)
		run.Logf("%s", FileCopySourceNote)
		run.Status("failed: the source's archive stopped after " + humanBytes(sent.Bytes))
		return fmt.Errorf("the source %s: the copy stopped after %s: %s. The target keeps what it already accepted", from, humanBytes(sent.Bytes), why)
	case putErr != nil:
		msg := escape.Name(daemonMessage(putErr))
		what := "refused or failed the upload"
		if engine.IsUnavailable(putErr) {
			what = "became unreachable during the upload"
		}
		run.Logf("✗ the target %s %s — %s", to, what, msg)
		run.Logf("the source's stream was closed; %s. What was written is not known: %s", howFar, kept)
		run.Logf("%s", FileCopySourceNote)
		run.Status("failed: the target " + what + " after " + humanBytes(sent.Bytes))
		return fmt.Errorf("the target %s %s after %s were sent: %s", to, what, humanBytes(sent.Bytes), msg)
	case rebErr != nil:
		// The target answered before it had the archive whole.
		run.Logf("✗ the target %s ended the upload without an error before the archive was all sent; %s. %s", to, howFar, kept)
		run.Logf("%s", FileCopySourceNote)
		run.Status("failed: the target ended the upload early")
		return fmt.Errorf("the target %s ended the upload before the archive was all sent: %s", to, howFar)
	}
	run.Logf("the target's upload ended: %s were sent", sentWords(sent))

	// A one-file copy sends exactly the file that was confirmed.
	if isFile && sent.Bytes != c.Stat.Size {
		msg := fmt.Sprintf("the source %s sent %d bytes for a file confirmed as %d bytes: it changed while it was read. %s is on the target as sent, not as confirmed",
			from, sent.Bytes, c.Stat.Size, dstAt)
		run.Logf("✗ after the upload: %s", msg)
		run.Logf("%s", FileCopySourceNote)
		run.Status("failed: the source changed while it was read")
		return errors.New(msg)
	}

	// ---- the result: what is at the destination now ------------------------
	run.Status("checking the destination on the target")
	got, err := fileCopyStat(ctx, dst, c.TargetID, c.DestPath)
	unverified := func(status, msg string) error {
		run.Logf("✗ after the upload: %s", msg)
		run.Logf("%s", FileCopySourceNote)
		run.Status("failed: " + status)
		return errors.New(msg)
	}
	switch {
	case err != nil && ctx.Err() != nil:
		run.Logf("cancelled after the target's upload ended and before the destination was checked: whether %s is there as sent is not known", dstAt)
		run.Logf("%s", FileCopySourceNote)
		return context.Canceled
	case err != nil && engine.IsNotFound(err):
		return unverified("the destination is not there",
			fmt.Sprintf("the destination is not there: the target %s ended its upload without an error and has no %s", to, dstAt))
	case err != nil:
		return unverified("the target could not be read after the upload",
			fmt.Sprintf("the target %s could not be read after the upload (%s): the copy may have completed, and nothing is claimed — look at the target when it answers", to, escape.Name(daemonMessage(err))))
	case got.Mode.Type() != c.Stat.Mode.Type():
		return unverified("the destination is of another type",
			fmt.Sprintf("the destination is of another type: %s is %s on the target, where %s was sent", dstAt, PathKind(got.Mode), PathKind(c.Stat.Mode)))
	case isFile && got.Size != sent.Bytes:
		return unverified("the destination is of another size",
			fmt.Sprintf("the destination is of another size: %s is %d bytes on the target, where %d bytes were sent", dstAt, got.Size, sent.Bytes))
	case c.Stat.Mode&fs.ModeSymlink != 0 && got.LinkTarget != c.Stat.LinkTarget:
		return unverified("the destination is another link",
			fmt.Sprintf("the destination is another link: %s points at %s on the target, where a link to %s was sent",
				dstAt, escape.Name(clipName(got.LinkTarget)), escape.Name(clipName(c.Stat.LinkTarget))))
	}

	run.Logf("✓ copy done: %s", sentWords(sent))
	switch {
	case isFile:
		run.Logf("  checked on the target: %s is a file of %d bytes, the size that was sent. Its contents were not read back", dstAt, got.Size)
	case isDir:
		run.Logf("  checked on the target: %s is a directory. %s were sent into it; a byte-by-byte match is not claimed",
			dstAt, strings.ToUpper(scanWords(sent)[:1])+scanWords(sent)[1:])
	default:
		run.Logf("  checked on the target: %s is a symlink to %s, as sent. What it points at was not read", dstAt, escape.Name(clipName(got.LinkTarget)))
	}
	if sent.Dropped > 0 {
		run.Logf("  %s dropped and not on the target: see above", plural(sent.Dropped, "entry was", "entries were"))
	}
	run.Logf("  source %s on %s", srcAt, from)
	run.Logf("  target %s on %s", dstAt, to)
	run.Logf("%s", FileCopySourceNote)
	run.Status(fmt.Sprintf("copied %s · %s", humanBytes(sent.Bytes), plural(sent.Entries, "entry", "entries")))
	run.Fraction(1)
	return nil
}
