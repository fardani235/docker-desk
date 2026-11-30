package forensics

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/klauspost/compress/zstd"
)

// zstdUndecodable is the reason for a zstd layer the decoder refuses for
// anything but its window.
const zstdUndecodable = "the layer is marked zstd but does not decompress"

// errZstdDecoder stands for a decoder that panicked on the bytes it was
// given. It is the desk's own text: what the panic said is dropped.
var errZstdDecoder = errors.New("the zstd decoder stopped")

// zstdFrameMagic begins a zstd data frame (0xFD2FB528, little endian).
const zstdFrameMagic = "\x28\xb5\x2f\xfd"

// zstdHeaderMax is the longest frame header: the magic, the descriptor, a
// window byte, four bytes of dictionary ID and eight of content size.
const zstdHeaderMax = 18

// zstdWindow is the window bound the decoder is given: the limit, kept
// inside the range the decoder accepts so that building it cannot fail on
// a caller's number.
func zstdWindow(limit int64) int64 {
	if limit <= 0 {
		limit = DefaultLimits().ZstdWindow
	}
	return min(max(limit, zstd.MinWindowSize), zstd.MaxWindowSize)
}

// zstdSource is what the decoder reads the layer's stored bytes through.
// It keeps the last few bytes the decoder took, so that a refused frame
// header can be read again (zstdReader.reason), and it knows when a read
// of the archive is under way, so that a panic from beneath the decoder is
// not taken for one of the decoder's.
type zstdSource struct {
	r       io.Reader
	tail    []byte // the last zstdHeaderMax bytes read, oldest first
	reading bool
}

func (s *zstdSource) Read(p []byte) (int, error) {
	s.reading = true
	n, err := s.r.Read(p)
	s.reading = false
	if n >= zstdHeaderMax {
		s.tail = append(s.tail[:0], p[n-zstdHeaderMax:n]...)
	} else if n > 0 {
		s.tail = append(s.tail, p[:n]...)
		if over := len(s.tail) - zstdHeaderMax; over > 0 {
			s.tail = append(s.tail[:0], s.tail[over:]...)
		}
	}
	return n, err
}

// zstdHeaderWindow reads b as one whole zstd frame header and returns the
// window the frame asks a decoder for: its window field, or, for a frame
// of one segment, its content size. ok is false when b is not exactly a
// frame header.
func zstdHeaderWindow(b []byte) (window uint64, ok bool) {
	if len(b) < 6 || string(b[:4]) != zstdFrameMagic {
		return 0, false
	}
	desc := b[4]
	single := desc&0x20 != 0
	fcs := [4]int{0, 2, 4, 8}[desc>>6]
	if single && fcs == 0 {
		fcs = 1
	}
	at := 5
	if !single {
		exp, mantissa := uint(b[at]>>3), uint64(b[at]&7)
		base := uint64(1) << (10 + exp)
		window = base + base/8*mantissa
		at++
	}
	at += [4]int{0, 1, 2, 4}[desc&3] // the dictionary ID
	if len(b) != at+fcs {
		return 0, false
	}
	if single {
		switch fcs {
		case 1:
			window = uint64(b[at])
		case 2:
			window = uint64(binary.LittleEndian.Uint16(b[at:])) + 256
		case 4:
			window = uint64(binary.LittleEndian.Uint32(b[at:]))
		case 8:
			window = binary.LittleEndian.Uint64(b[at:])
		}
	}
	return window, true
}

// zstdReader decompresses one layer as it streams and remembers the first
// failure that is not the stream's end. The failure surfaces inside the tar
// walk, which knows only that its input broke off; the layer asks this
// reader afterwards why. No text of the decoder's errors is kept or passed
// on: they are matched by identity and answered in the desk's words.
type zstdReader struct {
	ctx     context.Context
	dec     *zstd.Decoder
	src     *zstdSource
	bound   int64
	err     error
	faulted bool // the decoder panicked: it is not used again
}

// zstdReader starts the analysis's decoder on r. There is one decoder for
// the whole archive, reset for each layer: a single stream decoded on the
// calling goroutine, in the decoder's low-memory mode, whose window may not
// pass Limits.ZstdWindow. Its memory is then about one window, whatever a
// frame says and however many layers there are — a decoder of its own for
// each layer would allocate a window again for every few bytes of archive
// that ask for one.
func (a *analyser) zstdReader(r io.Reader) (*zstdReader, error) {
	bound := zstdWindow(a.lim.ZstdWindow)
	src := &zstdSource{r: r, tail: make([]byte, 0, 2*zstdHeaderMax)}
	if a.zdec == nil {
		dec, err := zstd.NewReader(nil,
			zstd.WithDecoderConcurrency(1),
			zstd.WithDecoderLowmem(true),
			zstd.WithDecoderMaxWindow(uint64(bound)),
		)
		if err != nil {
			return nil, err
		}
		a.zdec = dec
	}
	if err := a.zdec.Reset(src); err != nil {
		return nil, err
	}
	return &zstdReader{ctx: a.ctx, dec: a.zdec, src: src, bound: bound}, nil
}

// zstdDone gives the decoder back after a layer: it lets go of the layer's
// reader, and a decoder that panicked is dropped, not reused.
func (a *analyser) zstdDone(z *zstdReader) {
	if z.faulted {
		a.zdec = nil
		return
	}
	_ = z.dec.Reset(nil)
}

// zstdClose releases the decoder when the analysis ends.
func (a *analyser) zstdClose() {
	if a.zdec != nil {
		a.zdec.Close()
		a.zdec = nil
	}
}

func (z *zstdReader) Read(p []byte) (n int, err error) {
	if z.err != nil {
		return 0, z.err
	}
	// A few bytes of zstd can decode to gigabytes, so the archive's own
	// reader may not be asked for a long while: cancellation is looked at
	// here as well.
	if err := z.ctx.Err(); err != nil {
		return 0, err
	}
	defer func() {
		// The decoder reads bytes nobody vouches for. A fault in it costs
		// this layer, not the analysis. A fault beneath it — in reading
		// the archive — is not its own, and goes on up as it would for
		// any other layer.
		if r := recover(); r != nil {
			if z.src.reading {
				z.faulted = true // mid-read: the decoder is not reused either
				panic(r)
			}
			z.err, z.faulted = errZstdDecoder, true
			n, err = 0, z.err
		}
	}()
	n, err = z.dec.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		z.err = err
	}
	return n, err
}

// reason says why the layer was not decoded; "" when it was.
func (z *zstdReader) reason() string {
	switch {
	case z.err == nil:
		return ""
	case errors.Is(z.err, zstd.ErrWindowSizeExceeded), errors.Is(z.err, zstd.ErrDecoderSizeExceeded):
		// The first is a frame header declaring more than the bound; the
		// second is what the single-stream decoder answers when a frame
		// with no window field of its own (one segment) is that large.
		// The decoder gives the first for a damaged block as well, so the
		// header is read again: it is the last thing the decoder took
		// when it is the header that was refused.
		if z.refusedHeader() {
			return fmt.Sprintf("the layer's zstd stream needs a window above the %s the desk allows", humanSize(z.bound))
		}
	}
	return zstdUndecodable
}

// refusedHeader reports whether the bytes the decoder took last are a
// frame header asking for more than the bound.
func (z *zstdReader) refusedHeader() bool {
	tail := z.src.tail
	for i := 0; i+6 <= len(tail); i++ {
		if w, ok := zstdHeaderWindow(tail[i:]); ok && w > uint64(z.bound) {
			return true
		}
	}
	return false
}
