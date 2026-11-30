package forensics

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/fardani235/docker-desk/internal/forensics/fixture"
)

// swapEntry rewrites an archive with one entry's bytes replaced. The entry
// keeps its name: the analyser reads a blob for what its bytes are.
func swapEntry(t *testing.T, archive []byte, name string, body []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	tr := tar.NewReader(bytes.NewReader(archive))
	tw := tar.NewWriter(&out)
	found := false
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		var src io.Reader = tr
		if h.Name == name {
			found = true
			h.Size, src = int64(len(body)), bytes.NewReader(body)
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(tw, src); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatalf("the archive holds no %s", name)
	}
	return out.Bytes()
}

// entryBody returns the bytes the archive stores for one entry.
func entryBody(t testing.TB, archive []byte, name string) []byte {
	t.Helper()
	tr := tar.NewReader(bytes.NewReader(archive))
	for {
		h, err := tr.Next()
		if err != nil {
			t.Fatalf("the archive holds no %s: %v", name, err)
		}
		if h.Name == name {
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
	}
}

func sha256Of(b []byte) []byte {
	sum := sha256.Sum256(b)
	return sum[:]
}

// manifestsOf returns every JSON document of the archive, one after another.
func manifestsOf(t *testing.T, archive []byte) string {
	t.Helper()
	var out strings.Builder
	tr := tar.NewReader(bytes.NewReader(archive))
	for {
		_, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out.String()
		}
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		if len(b) > 0 && b[0] == '{' {
			out.Write(b)
		}
	}
}

// zstdOf compresses b as one stream of windowed frames.
func zstdOf(t *testing.T, b []byte, opts ...zstd.EOption) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw, err := zstd.NewWriter(&buf, append([]zstd.EOption{zstd.WithEncoderConcurrency(1)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := zw.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// threeLayers is a plain layer, a zstd layer and a gzip layer: the middle
// one is what each test replaces or reads.
func threeLayers() fixture.Image {
	return fixture.Image{Layers: []fixture.Layer{
		{Files: []fixture.File{{Path: "etc/os-release", Body: []byte("ID=demo")}}},
		{Zstd: true, Files: []fixture.File{
			{Path: "opt/app/", Type: tar.TypeDir},
			{Path: "opt/app/run", Body: []byte("#!/bin/sh\nexec app\n"), Mode: 0o755},
			{Path: "opt/app/su", Body: []byte("not really su"), Mode: 0o4755},
			{Path: "root/.aws/credentials", Body: []byte("[default]\naws_access_key_id = " + fixture.DemoAWSKeyID + "\naws_secret_access_key = " + fixture.DemoAWSSecret + "\n")},
		}},
		{Gzip: true, Files: []fixture.File{{Path: "opt/app/config", Body: []byte("y")}, {Path: "opt/app/data", Body: []byte("z")}}},
	}}
}

// libraryWords are fragments of the decoder's and the standard library's
// error texts. None may reach a report: the reasons are the desk's own.
var libraryWords = []string{
	"window size exceeded", "exceeds configured limit", "magic number", "invalid input", "CRC", "unexpected EOF",
	"zstd:", "klauspost", "corrupt", "reserved block", "frame size", "block size", "decoder stopped",
}

func saysNothingOfTheLibrary(t *testing.T, rep *Report) {
	t.Helper()
	text := fmt.Sprintf("%+v\n%s", rep.Layers, strings.Join(rep.Notes, "\n"))
	if rep.Files != nil {
		text += fmt.Sprintf("\n%+v", rep.Files.Unread())
	}
	if rep.Packages != nil {
		text += fmt.Sprintf("\n%+v", rep.Packages.DBs)
	}
	for _, w := range libraryWords {
		if strings.Contains(text, w) {
			t.Errorf("the report carries the library's words (%q):\n%s", w, text)
		}
	}
}

// unreadMiddle analyses the three layers with the middle blob replaced and
// returns that layer, having checked that the other two are complete.
func unreadMiddle(t *testing.T, blob []byte, opts Options) (*Report, Layer) {
	t.Helper()
	b := fixture.OCI(threeLayers())
	opts.Mode = ModeBoth
	rep := analyse(t, fixture.Built{Archive: swapEntry(t, b.Archive, b.LayerPaths[1], blob), ID: b.ID}, opts)
	if len(rep.Layers) != 3 {
		t.Fatalf("layers: %+v", rep.Layers)
	}
	for _, i := range []int{0, 2} {
		if l := rep.Layers[i]; l.Unreadable != "" || !l.Verified {
			t.Errorf("layer %d beside the unread one: %+v", i+1, l)
		}
	}
	if n := len(rep.Files.Layers[0].Entries) + len(rep.Files.Layers[2].Entries); n != 3 {
		t.Errorf("the layers beside the unread one list %d entries, want 3", n)
	}
	l := rep.Layers[1]
	if l.Compression != "zstd" {
		t.Fatalf("the blob was not taken for zstd: %+v", l)
	}
	if l.Unreadable == "" || l.Verified || l.DiffID != "" {
		t.Fatalf("the layer reads as complete: %+v", l)
	}
	un := rep.Files.Unread()
	if len(un) != 1 || un[0].Index != 2 || un[0].Unread != l.Unreadable {
		t.Errorf("the listing's unread layers: %+v", un)
	}
	if !strings.Contains(strings.Join(rep.Notes, "\n"), "layer 2 could not be walked: "+l.Unreadable) {
		t.Errorf("notes: %v", rep.Notes)
	}
	saysNothingOfTheLibrary(t, rep)
	return rep, l
}

// TestZstdLayerIsWalkedAndVerified is task 2.1: a zstd layer is decoded as
// it streams, its diff ID is the decompressed tar's, and the rules and the
// secret scan read its files like any other layer's.
func TestZstdLayerIsWalkedAndVerified(t *testing.T) {
	img := threeLayers()
	b := fixture.OCI(img)
	rep := analyse(t, b, Options{Mode: ModeBoth})
	if len(rep.Layers) != 3 {
		t.Fatalf("layers: %+v", rep.Layers)
	}
	l := rep.Layers[1]
	stored := entryBody(t, b.Archive, b.LayerPaths[1])
	if l.Compression != "zstd" || l.Unreadable != "" {
		t.Fatalf("layer 2: %+v", l)
	}
	if l.Stored != int64(len(stored)) || l.Digest == l.DiffID {
		t.Errorf("stored: %d bytes, digest %s; the archive holds %d", l.Stored, l.Digest, len(stored))
	}
	if l.Size != img.Layers[1].ContentSize() || l.Files != 3 || l.Dirs != 1 {
		t.Errorf("content: %d bytes in %d files and %d directories, want %d in 3 and 1", l.Size, l.Files, l.Dirs, img.Layers[1].ContentSize())
	}
	if !l.Verified || l.DiffID != img.Layers[1].DiffID() {
		t.Errorf("diff ID %s (verified %v), want the tar's %s", l.DiffID, l.Verified, img.Layers[1].DiffID())
	}
	if un := rep.Files.Unread(); len(un) != 0 {
		t.Errorf("unread: %+v", un)
	}
	if got := names(rep.Files.Layers[1].Entries); len(got) != 4 {
		t.Errorf("layer 2 lists %v", got)
	}
	// What is inside is read: a mode, and a credential.
	if f := one(t, rep, "fs.setuid", "/opt/app/su"); f.Layer != 2 {
		t.Errorf("setuid: %+v", f)
	}
	secrets := 0
	for _, f := range rep.Findings {
		if f.Path == "/root/.aws/credentials" && f.Layer == 2 {
			secrets++
		}
	}
	if secrets == 0 {
		t.Errorf("no secret found in the zstd layer:\n%s", dump(rep))
	}
	for _, n := range rep.Notes {
		if strings.Contains(n, "could not be walked") || strings.Contains(n, "diff_id") {
			t.Errorf("note: %s", n)
		}
	}
}

// TestZstdImageFindsWhatGzipFinds: the compression changes how the bytes
// are packed, not what the rules see in them.
func TestZstdImageFindsWhatGzipFinds(t *testing.T) {
	keys := func(z bool) string {
		img := fixture.Demo()
		for i := range img.Layers {
			img.Layers[i].Gzip, img.Layers[i].Zstd = !z, z
		}
		rep := analyse(t, fixture.OCI(img), Options{})
		var out []string
		for _, f := range rep.Findings {
			out = append(out, f.Key())
		}
		for _, l := range rep.Layers {
			want := "gzip"
			if z {
				want = "zstd"
			}
			if l.Compression != want || !l.Verified || l.Unreadable != "" {
				t.Errorf("%s layer %d: %+v", want, l.Index, l)
			}
		}
		if len(out) == 0 {
			t.Fatal("the demo image has no finding")
		}
		return strings.Join(out, "\n")
	}
	if g, z := keys(false), keys(true); g != z {
		t.Fatalf("gzip:\n%s\nzstd:\n%s", g, z)
	}
}

// TestZstdSkippableFrameIsRecognised is task 2.2: a blob whose first frame
// is one a decoder skips is still a zstd layer, whichever of the sixteen
// skippable magic numbers it starts with.
func TestZstdSkippableFrameIsRecognised(t *testing.T) {
	img := threeLayers()
	b := fixture.OCI(img)
	data := entryBody(t, b.Archive, b.LayerPaths[1])
	for _, nibble := range []byte{0x0, 0x7, 0xf} {
		skip := append([]byte{0x50 | nibble, 0x2a, 0x4d, 0x18, 5, 0, 0, 0}, "hello"...)
		rep := analyse(t, fixture.Built{Archive: swapEntry(t, b.Archive, b.LayerPaths[1], append(skip, data...)), ID: b.ID}, Options{Mode: ModeBoth})
		if len(rep.Layers) != 3 {
			t.Fatalf("0x5%x: the blob is not a layer: %+v", nibble, rep.Layers)
		}
		l := rep.Layers[1]
		if l.Compression != "zstd" || l.Unreadable != "" || !l.Verified || l.Files != 3 {
			t.Errorf("0x5%x: %+v", nibble, l)
		}
		if l.Stored != int64(len(skip)+len(data)) {
			t.Errorf("0x5%x: stored %d, want %d", nibble, l.Stored, len(skip)+len(data))
		}
		if len(rep.Files.Unread()) != 0 {
			t.Errorf("0x5%x: unread %+v", nibble, rep.Files.Unread())
		}
	}
	// A skippable frame after the data — where zstd:chunked keeps its table
	// of contents — is passed over too, and the diff ID still covers the tar.
	tail := append(append([]byte{}, data...), 0x50, 0x2a, 0x4d, 0x18, 3, 0, 0, 0, 'a', 'b', 'c')
	rep := analyse(t, fixture.Built{Archive: swapEntry(t, b.Archive, b.LayerPaths[1], tail), ID: b.ID}, Options{})
	if l := rep.Layers[1]; l.Unreadable != "" || !l.Verified {
		t.Errorf("trailing skippable frame: %+v", l)
	}
	// The magic alone decides nothing else: bytes one off are not a layer.
	for _, not := range [][]byte{{0x60, 0x2a, 0x4d, 0x18}, {0x4f, 0x2a, 0x4d, 0x18}, {0x50, 0x2a, 0x4d}, {0x28, 0xb5, 0x2f}, nil} {
		if zstdMagic(not) {
			t.Errorf("% x is taken for zstd", not)
		}
	}
}

// frameHeader is a zstd frame header declaring a window of 1<<log bytes
// and nothing after it: six bytes that ask a decoder for that much memory.
func frameHeader(log uint) []byte {
	return []byte{0x28, 0xb5, 0x2f, 0xfd, 0x00, byte(log-10) << 3}
}

// TestZstdWindowBoundIsSaid is task 2.3: a frame that asks for a window
// above the bound is refused before the window is allocated, and the
// reason names the bound in the desk's words.
func TestZstdWindowBoundIsSaid(t *testing.T) {
	if DefaultLimits().ZstdWindow != 64<<20 {
		t.Fatal("the bound the reasons and the documents state has changed")
	}
	// The desk's default bound, and six hostile bytes asking for 128 MiB,
	// then for the largest window the format can name.
	for _, log := range []uint{27, 41} {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		_, l := unreadMiddle(t, frameHeader(log), Options{})
		runtime.ReadMemStats(&after)
		if l.Unreadable != "the layer's zstd stream needs a window above the 67.1MB the desk allows" {
			t.Errorf("window 1<<%d: %q", log, l.Unreadable)
		}
		if got := after.TotalAlloc - before.TotalAlloc; got > 16<<20 {
			t.Errorf("window 1<<%d: the analysis allocated %s for a frame it refused", log, humanSize(int64(got)))
		}
	}
	// A real stream written with a 1 MiB window, under a 64 KiB bound.
	lim := DefaultLimits()
	lim.ZstdWindow = 64 << 10
	tarBytes := bytes.Repeat([]byte{0}, 4<<20)
	_, l := unreadMiddle(t, zstdOf(t, tarBytes, zstd.WithWindowSize(1<<20)), Options{Limits: lim})
	if l.Unreadable != "the layer's zstd stream needs a window above the 65.5kB the desk allows" {
		t.Errorf("windowed frame: %q", l.Unreadable)
	}
	// A frame of one segment carries no window field: its content size is
	// its window, and the same bound refuses it.
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	single := enc.EncodeAll(bytes.Repeat([]byte("0123456789abcdef"), 16<<10), nil) // 256 KiB
	if single[4]&0x20 == 0 {
		t.Fatal("the encoder did not write a single-segment frame; the case is not tested")
	}
	_, l = unreadMiddle(t, single, Options{Limits: lim})
	if l.Unreadable != "the layer's zstd stream needs a window above the 65.5kB the desk allows" {
		t.Errorf("single-segment frame: %q", l.Unreadable)
	}
	// A frame after the first is held to the same bound, and said the same.
	good := entryBody(t, fixture.OCI(threeLayers()).Archive, fixture.OCI(threeLayers()).LayerPaths[1])
	_, l = unreadMiddle(t, append(append([]byte{}, good...), frameHeader(27)...), Options{})
	if l.Unreadable != "the layer's zstd stream needs a window above the 67.1MB the desk allows" {
		t.Errorf("a second frame above the bound: %q", l.Unreadable)
	}
	// The decoder answers a damaged block with the same error as a large
	// window. These frames declare one kilobyte: they are damaged, not
	// large, and are not said to need a window the desk does not allow.
	for name, block := range map[string][]byte{
		"a run-length block longer than its window": {0x83, 0x3e, 0x00, 0x00},
		"a raw block longer than its window":        {0x41, 0x9c, 0x00},
	} {
		_, l = unreadMiddle(t, append(frameHeader(10), block...), Options{})
		if l.Unreadable != zstdUndecodable {
			t.Errorf("%s: %q", name, l.Unreadable)
		}
	}
	// The header is read as the format writes it.
	for _, c := range []struct {
		header []byte
		window uint64
		ok     bool
	}{
		{frameHeader(27), 1 << 27, true},
		{[]byte{0x28, 0xb5, 0x2f, 0xfd, 0x00, 0x0f}, 2048 + 7*256, true},              // exponent 1, mantissa 7
		{[]byte{0x28, 0xb5, 0x2f, 0xfd, 0x20, 0x09}, 9, true},                         // one segment, one byte of size
		{[]byte{0x28, 0xb5, 0x2f, 0xfd, 0x60, 0x00, 0x01}, 512, true},                 // two bytes of size, plus 256
		{[]byte{0x28, 0xb5, 0x2f, 0xfd, 0xa0, 0x00, 0x00, 0x00, 0x10}, 1 << 28, true}, // four bytes of size
		{[]byte{0x28, 0xb5, 0x2f, 0xfd, 0x03, 0x88, 1, 2, 3, 4}, 1 << 27, true},       // a dictionary ID between
		{[]byte{0x28, 0xb5, 0x2f, 0xfd, 0x00, 0x88, 0x00}, 0, false},                  // a byte too many
		{[]byte{0x28, 0xb5, 0x2f, 0xfd, 0xa0, 0x00}, 0, false},                        // a size cut short
		{[]byte{0x50, 0x2a, 0x4d, 0x18, 0x00, 0x88}, 0, false},                        // not a data frame
	} {
		if w, ok := zstdHeaderWindow(c.header); w != c.window || ok != c.ok {
			t.Errorf("% x: window %d (%v), want %d (%v)", c.header, w, ok, c.window, c.ok)
		}
	}
	// The same streams are read when the bound allows them.
	lim.ZstdWindow = 1 << 20
	b := fixture.OCI(threeLayers())
	rep := analyse(t, fixture.Built{Archive: swapEntry(t, b.Archive, b.LayerPaths[1], zstdOf(t, tarBytes, zstd.WithWindowSize(1<<20))), ID: b.ID}, Options{Limits: lim})
	if l := rep.Layers[1]; l.Unreadable != "" || l.DiffID == "" {
		t.Errorf("a window at the bound: %+v", l)
	}
}

// TestLimitsKeepTheZstdWindowInRange: a caller's number cannot make the
// decoder fail to start, and zero is the default.
func TestLimitsKeepTheZstdWindowInRange(t *testing.T) {
	for in, want := range map[int64]int64{0: 64 << 20, -5: 64 << 20, 1: 1 << 10, 1 << 20: 1 << 20, 1 << 50: 1 << 29} {
		if got := zstdWindow(in); got != want {
			t.Errorf("zstdWindow(%d) = %d, want %d", in, got, want)
		}
		lim := DefaultLimits()
		lim.ZstdWindow = in
		a := newAnalyser(context.Background(), Options{Limits: lim}, nil)
		zr, err := a.zstdReader(bytes.NewReader(nil))
		if err != nil || zr.bound != want {
			t.Fatalf("limit %d: the decoder did not start with a bound of %d: %v", in, want, err)
		}
		a.zstdDone(zr)
		a.zstdClose()
	}
	// A caller that sets other bounds and leaves this one keeps reading zstd.
	lim := DefaultLimits()
	lim.ZstdWindow = 0
	rep := analyse(t, fixture.OCI(threeLayers()), Options{Limits: lim})
	if l := rep.Layers[1]; l.Unreadable != "" || !l.Verified {
		t.Errorf("zero bound: %+v", l)
	}
}

// TestZstdStreamThatDoesNotDecodeIsUnread is task 2.3: whatever is wrong
// with the stream, the layer is unread with one sentence of the desk's, and
// the layers around it are complete.
func TestZstdStreamThatDoesNotDecodeIsUnread(t *testing.T) {
	img := threeLayers()
	b := fixture.OCI(img)
	good := entryBody(t, b.Archive, b.LayerPaths[1])
	flipped := append([]byte{}, good...)
	flipped[len(flipped)-1] ^= 0xff // the frame's checksum
	middle := append([]byte{}, good...)
	middle[len(middle)/2] ^= 0xff
	cases := map[string][]byte{
		"magic and nothing":      {0x28, 0xb5, 0x2f, 0xfd},
		"magic then a tar":       append([]byte{0x28, 0xb5, 0x2f, 0xfd}, bytes.Repeat([]byte("not zstd at all "), 64)...),
		"truncated":              good[:len(good)/2],
		"checksum":               flipped,
		"a byte inside":          middle,
		"bytes after the frame":  append(append([]byte{}, good...), "trailing bytes that are no frame"...),
		"an unknown dictionary":  {0x28, 0xb5, 0x2f, 0xfd, 0x01, 0x00, 0x07, 0x00, 0x00, 0x00},
		"a skippable frame only": {0x50, 0x2a, 0x4d, 0x18, 0xff, 0xff, 0xff, 0xff, 1, 2, 3},
		"a reserved block":       append(frameHeader(17), 0x07, 0x00, 0x00),
	}
	for name, blob := range cases {
		t.Run(name, func(t *testing.T) {
			_, l := unreadMiddle(t, blob, Options{})
			if l.Unreadable != zstdUndecodable {
				t.Errorf("reason %q", l.Unreadable)
			}
		})
	}
	if zstdUndecodable != "the layer is marked zstd but does not decompress" {
		t.Error("the sentence the documents quote has changed")
	}
	// A stream that decodes to something that is no tar is the tar's fault,
	// in the sentence a damaged tar always had.
	_, l := unreadMiddle(t, zstdOf(t, bytes.Repeat([]byte("this is not a tar archive. "), 400)), Options{})
	if !strings.Contains(l.Unreadable, "tar stream is damaged") {
		t.Errorf("a zstd stream of something else: %q", l.Unreadable)
	}
}

// TestZstdOutputIsNotHeld: four kilobytes that decode to 256 MiB pass
// through the walk without being kept, and the result is a layer like any
// other. The decoded size is not bounded — a layer may honestly be that
// large — so what protects the desk is that nothing of it is held.
func TestZstdOutputIsNotHeld(t *testing.T) {
	const blocks = 2048
	blob := zstdBomb(blocks)
	b := fixture.OCI(threeLayers())
	archive := swapEntry(t, b.Archive, b.LayerPaths[1], blob)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	rep := analyse(t, fixture.Built{Archive: archive, ID: b.ID}, Options{})
	runtime.ReadMemStats(&after)
	l := rep.Layers[1]
	if l.Unreadable != "" || l.DiffID == "" || l.Verified || l.Files != 0 {
		t.Fatalf("the layer of zeros: %+v", l)
	}
	if got := after.TotalAlloc - before.TotalAlloc; got > 32<<20 {
		t.Errorf("decoding %s allocated %s", humanSize(blocks*128<<10), humanSize(int64(got)))
	}
}

// zstdBomb is a frame of n run-length blocks: four bytes each, 128 KiB of
// zeros each.
func zstdBomb(n int) []byte {
	blob := frameHeader(17)
	for i := 0; i < n; i++ {
		last := byte(0)
		if i == n-1 {
			last = 1
		}
		blob = append(blob, 0x02|last, 0x00, 0x10, 0x00)
	}
	return blob
}

// hookReader calls at, once, when the read that reaches offset has been
// made.
type hookReader struct {
	r      io.Reader
	n      int
	offset int
	at     func()
}

func (h *hookReader) Read(p []byte) (int, error) {
	n, err := h.r.Read(p)
	before := h.n
	h.n += n // counted first: a hook that panics is still called once
	if before < h.offset && h.n >= h.offset {
		h.at()
	}
	return n, err
}

// TestZstdReaderStopsOnCancellation: the decoder can produce output for a
// long while without asking the archive for a byte, so the decoded side
// looks at the context itself — and a cancellation is not taken for a
// stream that does not decode.
func TestZstdReaderStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	a := newAnalyser(ctx, Options{Limits: DefaultLimits()}, nil)
	defer a.zstdClose()
	zr, err := a.zstdReader(bytes.NewReader(zstdOf(t, bytes.Repeat([]byte("abcdefgh"), 1<<16))))
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1024)
	if n, err := zr.Read(buf); n == 0 || err != nil {
		t.Fatalf("first read: %d, %v", n, err)
	}
	cancel()
	if n, err := zr.Read(buf); n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("after cancellation: %d, %v", n, err)
	}
	if why := zr.reason(); why != "" {
		t.Errorf("a cancelled read is called a failure of the stream: %q", why)
	}

	// Through the analysis: 32 kB that decode to a gibibyte, all of them
	// delivered in the read that cancels. Nothing more is asked of the
	// archive, so only the decoded side can notice — and it ends as
	// cancelled, at once, not as a report after seconds of decoding.
	b := fixture.OCI(threeLayers())
	blob := zstdBomb(8192)
	archive := swapEntry(t, b.Archive, b.LayerPaths[1], blob)
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	start := time.Now()
	_, err = Analyse(ctx, &hookReader{r: bytes.NewReader(archive), offset: bytes.Index(archive, blob) + len(blob), at: cancel}, Options{}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("a cancelled analysis went on decoding for %v", d)
	}
}

// TestZstdDecoderFaultCostsOneLayer: a decoder that panics on its input is
// answered in the desk's words, nothing the panic said is kept, and the
// decoder is not used for the next layer. A panic from beneath the decoder
// — from reading the archive — is not the decoder's, and fails the analysis
// as it does for any other layer.
func TestZstdDecoderFaultCostsOneLayer(t *testing.T) {
	a := newAnalyser(context.Background(), Options{Limits: DefaultLimits()}, nil)
	zr, err := a.zstdReader(bytes.NewReader(nil))
	if err != nil {
		t.Fatal(err)
	}
	zr.dec = nil // the next read dereferences nil: a fault inside the decoder
	n, err := zr.Read(make([]byte, 16))
	if n != 0 || !errors.Is(err, errZstdDecoder) {
		t.Fatalf("read: %d, %v", n, err)
	}
	if _, again := zr.Read(make([]byte, 16)); !errors.Is(again, errZstdDecoder) {
		t.Errorf("the reader went on after a fault: %v", again)
	}
	if why := zr.reason(); why != zstdUndecodable {
		t.Errorf("reason %q", why)
	}
	a.zstdDone(zr)
	if a.zdec != nil {
		t.Error("a decoder that panicked is kept for the next layer")
	}
	next, err := a.zstdReader(bytes.NewReader(zstdOf(t, []byte("the next layer"))))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(next); err != nil || string(got) != "the next layer" {
		t.Errorf("the layer after a fault: %q, %v", got, err)
	}
	a.zstdDone(next)
	a.zstdClose()

	// Beneath the decoder: the archive's reader panics while the decoder
	// is reading a layer through it.
	body := make([]byte, 400<<10)
	rng := rand.New(rand.NewPCG(7, 7))
	for i := range body {
		body[i] = byte(rng.IntN(256))
	}
	img := threeLayers()
	img.Layers[1].Files = append(img.Layers[1].Files, fixture.File{Path: "opt/app/blob", Body: body})
	b := fixture.OCI(img)
	blob := entryBody(t, b.Archive, b.LayerPaths[1])
	hook := &hookReader{r: bytes.NewReader(b.Archive), offset: bytes.Index(b.Archive, blob) + 200<<10, at: func() { panic("the archive's reader: " + fixture.DemoAWSSecret) }}
	_, err = Analyse(context.Background(), hook, Options{}, nil)
	if err == nil || err.Error() != "internal error while reading the archive" {
		t.Fatalf("a panic beneath the decoder: %v", err)
	}
}

// TestZstdDecoderIsOnePerArchive: 300 blobs of nine bytes, each asking for
// a 64 MiB window, cost one window between them — a decoder for each would
// allocate 19 GiB for 300 kB of archive — and a layer that fails leaves
// the decoder fit for the next.
func TestZstdDecoderIsOnePerArchive(t *testing.T) {
	b := fixture.OCI(threeLayers())
	var out bytes.Buffer
	out.Write(b.Archive[:len(b.Archive)-1024]) // before the end-of-archive blocks
	tw := tar.NewWriter(&out)
	small := append(frameHeader(26), 0x01, 0x00, 0x00) // one empty last block
	for i := 0; i < 300; i++ {
		if err := tw.WriteHeader(&tar.Header{Name: fmt.Sprintf("blobs/sha256/extra-%03d", i), Typeflag: tar.TypeReg, Size: int64(len(small)), Mode: 0o644}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(small); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	var last Progress
	rep, err := Analyse(context.Background(), bytes.NewReader(out.Bytes()), Options{ImageID: b.ID}, func(p Progress) { last = p })
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	if last.Layers != 303 {
		t.Fatalf("%d layer blobs were read, want 303: the extra blobs were not decoded", last.Layers)
	}
	if got := after.TotalAlloc - before.TotalAlloc; got > 160<<20 {
		t.Errorf("300 small frames allocated %s", humanSize(int64(got)))
	}
	for _, l := range rep.Layers {
		if !l.Verified {
			t.Errorf("layer %d beside 300 stray blobs: %+v", l.Index, l)
		}
	}

	// A layer that does not decode, then a zstd layer that does.
	img := threeLayers()
	img.Layers[2].Gzip, img.Layers[2].Zstd = false, true
	b = fixture.OCI(img)
	bad := entryBody(t, b.Archive, b.LayerPaths[1])
	bad[len(bad)/2] ^= 0xff
	rep = analyse(t, fixture.Built{Archive: swapEntry(t, b.Archive, b.LayerPaths[1], bad), ID: b.ID}, Options{})
	if l := rep.Layers[1]; l.Unreadable != zstdUndecodable {
		t.Errorf("the damaged layer: %+v", l)
	}
	if l := rep.Layers[2]; l.Compression != "zstd" || !l.Verified || l.Unreadable != "" || l.Files != 2 {
		t.Errorf("the zstd layer after a damaged one: %+v", l)
	}
}

// TestZstdFixtureVerifies is task 3.1: the fixture's zstd layer is a real
// stream — the library's own decoder returns the layer's tar — and its
// diff ID, computed from the tar, is the one the analysis arrives at.
func TestZstdFixtureVerifies(t *testing.T) {
	img := fixture.Image{Layers: []fixture.Layer{{Zstd: true, Files: []fixture.File{
		{Path: "usr/bin/app", Body: bytes.Repeat([]byte("app "), 5000), Mode: 0o755},
		{Path: "etc/app.conf", Body: []byte("listen = 8080\n")},
	}}}}
	b := fixture.OCI(img)
	stored := entryBody(t, b.Archive, b.LayerPaths[0])
	if !bytes.HasPrefix(stored, []byte{0x28, 0xb5, 0x2f, 0xfd}) {
		t.Fatalf("the blob starts % x", stored[:4])
	}
	dec, err := zstd.NewReader(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	plain, err := dec.DecodeAll(stored, nil)
	if err != nil {
		t.Fatalf("the fixture's blob is not zstd: %v", err)
	}
	if got := "sha256:" + fmt.Sprintf("%x", sha256Of(plain)); got != img.Layers[0].DiffID() {
		t.Fatalf("the blob decodes to %s, the layer's tar is %s", got, img.Layers[0].DiffID())
	}
	if len(stored) >= len(plain) {
		t.Errorf("the blob (%d bytes) is not smaller than its tar (%d)", len(stored), len(plain))
	}
	rep := analyse(t, b, Options{})
	l := rep.Layers[0]
	if l.Compression != "zstd" || !l.Verified || l.DiffID != img.Layers[0].DiffID() || l.Unreadable != "" || l.Files != 2 {
		t.Errorf("%+v", l)
	}
	if strings.Contains(string(entryBody(t, b.Archive, "blobs/sha256/"+strings.TrimPrefix(b.ConfigDigest, "sha256:"))), "zstd") {
		t.Error("the config names a compression")
	}
	// The legacy layout stores layers uncompressed whatever the option.
	if l := analyse(t, fixture.Legacy(img), Options{}).Layers[0]; l.Compression != "none" || !l.Verified {
		t.Errorf("legacy: %+v", l)
	}
}

// TestDamagedFixtureIsUnread is task 3.1: the fixture's damaged layer is
// the one the desk cannot read — gzip by its media type and its first
// bytes, and not a gzip stream.
func TestDamagedFixtureIsUnread(t *testing.T) {
	img := fixture.Image{Layers: []fixture.Layer{
		{Files: []fixture.File{{Path: "etc/os-release", Body: []byte("ID=demo")}}},
		{Damaged: true, Zstd: true, Files: []fixture.File{{Path: "opt/app/run", Body: []byte("x")}}},
	}}
	b := fixture.OCI(img)
	rep := analyse(t, b, Options{Mode: ModeBoth})
	l := rep.Layers[1]
	if l.Compression != "gzip" || l.Unreadable != "the layer is marked gzip but does not decompress" || l.Verified || l.DiffID != "" || l.Files != 0 {
		t.Errorf("%+v", l)
	}
	if l.Stored != int64(len(entryBody(t, b.Archive, b.LayerPaths[1]))) {
		t.Errorf("stored %d", l.Stored)
	}
	if un := rep.Files.Unread(); len(un) != 1 || un[0].Index != 2 {
		t.Errorf("unread: %+v", un)
	}
	if !rep.Layers[0].Verified {
		t.Errorf("layer 1: %+v", rep.Layers[0])
	}
	man := string(entryBody(t, b.Archive, "index.json")) + manifestsOf(t, b.Archive)
	if !strings.Contains(man, "tar+gzip") || strings.Contains(man, "tar+zstd") {
		t.Errorf("the damaged layer's media type is not gzip's")
	}
}

// FuzzZstdLayer feeds the decode path bytes nobody vouches for: whatever
// they are, the analysis ends with a report, the layer is either read or
// unread in one of the desk's sentences, and nothing of the library's is
// said.
func FuzzZstdLayer(f *testing.F) {
	b := fixture.OCI(threeLayers())
	good := entryBody(f, b.Archive, b.LayerPaths[1])
	f.Add(good)
	f.Add(good[:len(good)/2])
	f.Add(frameHeader(27))
	f.Add(append(frameHeader(17), 0x03, 0x00, 0x10, 0x00))
	f.Add([]byte{0x50, 0x2a, 0x4d, 0x18, 4, 0, 0, 0, 1, 2, 3, 4, 0x28, 0xb5, 0x2f, 0xfd, 0x20, 0x00, 0x01, 0x00, 0x00})
	f.Add([]byte{0x28, 0xb5, 0x2f, 0xfd, 0xe4, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, blob []byte) {
		if len(blob) > 2<<10 {
			// A run-length block turns four bytes into 128 KiB: longer
			// inputs only spend the run decoding zeros.
			t.Skip()
		}
		checkHostileZstd(t, b, blob, ModeBoth)
	})
}

// checkHostileZstd analyses the three layers with the middle one replaced
// by blob, under a 1 MiB window bound (so a frame's honest allocation stays
// small), and holds the result to what must be true of any bytes at all.
// It reports whether the layer was read.
func checkHostileZstd(t *testing.T, b fixture.Built, blob []byte, mode Mode) bool {
	t.Helper()
	lim := DefaultLimits()
	lim.ZstdWindow = 1 << 20
	if !zstdMagic(blob) {
		blob = append([]byte{0x28, 0xb5, 0x2f, 0xfd}, blob...)
	}
	archive := swapEntry(t, b.Archive, b.LayerPaths[1], blob)
	rep, err := Analyse(context.Background(), bytes.NewReader(archive), Options{ImageID: b.ID, Mode: mode, Limits: lim}, nil)
	if err != nil {
		t.Fatalf("the analysis failed on % x…: %v", blob[:min(len(blob), 24)], err)
	}
	if len(rep.Layers) != 3 || !rep.Layers[0].Verified || !rep.Layers[2].Verified {
		t.Fatalf("layers: %+v", rep.Layers)
	}
	l := rep.Layers[1]
	switch {
	case l.Unreadable == "":
		if l.DiffID == "" {
			t.Fatalf("read, with no diff ID: %+v", l)
		}
	case l.Unreadable == zstdUndecodable,
		l.Unreadable == "the layer's zstd stream needs a window above the 1.0MB the desk allows",
		strings.HasPrefix(l.Unreadable, "the layer's tar stream "):
		if l.DiffID != "" || l.Verified {
			t.Fatalf("unread, with a diff ID: %+v", l)
		}
	default:
		t.Fatalf("a reason that is not the desk's: %q", l.Unreadable)
	}
	saysNothingOfTheLibrary(t, rep)
	return l.Unreadable == ""
}

// TestMutatedZstdLayerCostsOnlyItself: 4,000 damaged copies of a real
// stream — bytes flipped, cut, inserted and repeated, from a fixed seed —
// each analysed to a report whose other layers are whole. Whatever the
// decoder makes of them, it is one layer's reason, in the desk's words.
func TestMutatedZstdLayerCostsOnlyItself(t *testing.T) {
	b := fixture.OCI(threeLayers())
	good := entryBody(t, b.Archive, b.LayerPaths[1])
	rng := rand.New(rand.NewPCG(31, 64))
	read, unread := 0, 0
	for i := 0; i < 4000; i++ {
		blob := append([]byte{}, good...)
		for n := 1 + rng.IntN(3); n > 0; n-- {
			at := rng.IntN(len(blob))
			switch rng.IntN(5) {
			case 0:
				blob[at] ^= byte(1 << rng.IntN(8))
			case 1:
				blob[at] = byte(rng.IntN(256))
			case 2:
				blob = blob[:max(at, 5)]
			case 3:
				ins := make([]byte, 1+rng.IntN(8))
				for k := range ins {
					ins[k] = byte(rng.IntN(256))
				}
				blob = append(blob[:at], append(ins, blob[at:]...)...)
			case 4:
				blob = append(blob, blob[at:]...)
			}
		}
		mode := ModeFiles
		if i%8 == 0 {
			mode = ModeBoth // the rules and the secret scan read the decoded bytes too
		}
		if checkHostileZstd(t, b, blob, mode) {
			read++
		} else {
			unread++
		}
		if t.Failed() {
			t.Fatalf("mutation %d", i)
		}
	}
	// Both outcomes occur: a mutation set that only ever broke the stream,
	// or never did, would prove less than it looks.
	if read == 0 || unread == 0 {
		t.Fatalf("%d mutations were read and %d were unread", read, unread)
	}
}
