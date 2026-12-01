package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// fit returns s cut or padded to exactly w terminal cells. Escape sequences
// in s are preserved and never counted.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	sw := ansi.StringWidth(s)
	switch {
	case sw == w:
		return s
	case sw > w:
		if w == 1 {
			return ansi.Truncate(s, 1, "")
		}
		s = ansi.Truncate(s, w, "…")
		if d := w - ansi.StringWidth(s); d > 0 {
			s += strings.Repeat(" ", d)
		}
		return s
	default:
		return s + strings.Repeat(" ", w-sw)
	}
}

// fitRight right-aligns s in w cells.
func fitRight(s string, w int) string {
	sw := ansi.StringWidth(s)
	if sw >= w {
		return fit(s, w)
	}
	return strings.Repeat(" ", w-sw) + s
}

// wrapLine breaks one line into rows of at most w cells.
func wrapLine(s string, w int) []string {
	if w <= 0 {
		return nil
	}
	if ansi.StringWidth(s) <= w {
		return []string{s}
	}
	return strings.Split(ansi.Hardwrap(s, w, true), "\n")
}

// wrapWords breaks prose at word boundaries (hard-breaking only words that
// are longer than a row).
func wrapWords(s string, w int) []string {
	if w <= 0 {
		return nil
	}
	if ansi.StringWidth(s) <= w {
		return []string{s}
	}
	return strings.Split(ansi.Wrap(s, w, ""), "\n")
}

func humanBytes(n int64) string {
	if n < 0 {
		return "-"
	}
	const unit = 1000
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	v := float64(n) / float64(div)
	if v >= 100 {
		return fmt.Sprintf("%.0f%cB", v, "kMGTPE"[exp])
	}
	return fmt.Sprintf("%.1f%cB", v, "kMGTPE"[exp])
}

// humanIEC formats memory the way `docker stats` does (MiB, GiB).
func humanIEC(n uint64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}
	div, exp := uint64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	v := float64(n) / float64(div)
	if v >= 100 {
		return fmt.Sprintf("%.0f%ciB", v, "KMGTPE"[exp])
	}
	return fmt.Sprintf("%.1f%ciB", v, "KMGTPE"[exp])
}

func humanRate(bytesPerSec float64) string {
	// Clamped before the conversion: a rate beyond int64 (a daemon can
	// report a counter jump over a nanosecond) would convert to anything.
	if !(bytesPerSec > 0) {
		bytesPerSec = 0
	}
	if bytesPerSec >= math.MaxInt64 {
		return humanBytes(math.MaxInt64) + "/s"
	}
	return humanBytes(int64(bytesPerSec)) + "/s"
}

func humanAge(t time.Time, now time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := now.Sub(t)
	switch {
	case d < 0:
		return "now"
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	case d < 2*365*24*time.Hour:
		return fmt.Sprintf("%dmo", int(d.Hours()/24/30))
	default:
		return fmt.Sprintf("%dy", int(d.Hours()/24/365))
	}
}

func humanDuration(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Hour:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	default:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	}
}

func timeOrDash(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

// buckets reduces values to at most n cells, oldest first, each cell the
// maximum of the samples it covers: a burst anywhere in a bucket still shows.
// A series no longer than n is returned as it is.
func buckets(values []float64, n int) []float64 {
	if n <= 0 || len(values) == 0 {
		return nil
	}
	if len(values) <= n {
		return values
	}
	out := make([]float64, n)
	for i := range out {
		lo, hi := i*len(values)/n, (i+1)*len(values)/n
		top := values[lo]
		for _, v := range values[lo+1 : hi] {
			// Written so that a NaN never displaces a number, and a number
			// always displaces a NaN.
			if v > top || top != top {
				top = v
			}
		}
		out[i] = top
	}
	return out
}

// tail returns the newest n values: the window a sparkline n cells wide draws.
func tail(values []float64, n int) []float64 {
	if n <= 0 {
		return nil
	}
	if len(values) > n {
		return values[len(values)-n:]
	}
	return values
}

// peakOf is the largest value of a series, and 0 for an empty one.
func peakOf(values []float64) float64 {
	p := 0.0
	for _, v := range values {
		if v > p {
			p = v
		}
	}
	return p
}

// sparkline draws the newest w values as one row of block characters,
// right-aligned in w cells.
//
// With ceiling > 0 the axis is fixed: 0 to ceiling, the same for every series
// drawn with it, so two shapes compare. A value at or above the ceiling draws
// the full block. With ceiling <= 0 the series is scaled to its own largest
// value.
//
// Zero draws a space, not the smallest block: on a fixed axis the smallest
// block is an eighth of the height, and an idle series would look loaded.
// Whatever is not a positive number (a negative value, a NaN) draws a space
// too.
func sparkline(values []float64, w int, ceiling float64) string {
	if w <= 0 {
		return ""
	}
	runes := []rune("▁▂▃▄▅▆▇█")
	values = tail(values, w)
	if !(ceiling > 0) || math.IsInf(ceiling, 0) {
		ceiling = 0
		for _, v := range values {
			if v > ceiling && !math.IsInf(v, 0) {
				ceiling = v
			}
		}
	}
	var sb strings.Builder
	sb.WriteString(strings.Repeat(" ", w-len(values)))
	top := len(runes) - 1
	for _, v := range values {
		switch {
		case !(v > 0):
			sb.WriteByte(' ')
		case !(v < ceiling):
			sb.WriteRune(runes[top])
		default:
			sb.WriteRune(runes[clamp(int(v/ceiling*float64(top)), 0, top)])
		}
	}
	return sb.String()
}

// bar draws a horizontal gauge of w cells filled to fraction.
func bar(fraction float64, w int) string {
	if fraction < 0 {
		fraction = 0
	}
	if fraction > 1 {
		fraction = 1
	}
	full := int(fraction*float64(w) + 0.5)
	return strings.Repeat("█", full) + strings.Repeat("░", w-full)
}

func clamp(v, lo, hi int) int {
	if hi < lo {
		hi = lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
