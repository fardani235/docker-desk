package ui

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestBuckets(t *testing.T) {
	ramp := make([]float64, 120)
	for i := range ramp {
		ramp[i] = float64(i)
	}
	burst := make([]float64, 120)
	burst[61] = 400 // one sample, in the middle of the third bucket of five
	nan := math.NaN()
	for _, tc := range []struct {
		name   string
		values []float64
		n      int
		want   []float64
	}{
		{"empty series", nil, 5, nil},
		{"empty, not nil", []float64{}, 5, nil},
		{"no cells", []float64{1, 2, 3}, 0, nil},
		{"negative cells", []float64{1, 2, 3}, -4, nil},
		{"fewer samples than cells", []float64{3, 1, 2}, 5, []float64{3, 1, 2}},
		{"as many samples as cells", []float64{1, 2, 3, 4, 5}, 5, []float64{1, 2, 3, 4, 5}},
		{"more samples than cells", ramp, 5, []float64{23, 47, 71, 95, 119}},
		{"uneven buckets lose nothing", []float64{1, 2, 3, 4, 5, 6, 7}, 5, []float64{1, 2, 4, 5, 7}},
		{"one more sample than cells", []float64{1, 2, 3, 4, 5, 9}, 5, []float64{1, 2, 3, 4, 9}},
		{"a burst in one bucket", burst, 5, []float64{0, 0, 400, 0, 0}},
		{"one cell is the maximum", []float64{4, 9, 2}, 1, []float64{9}},
		{"a NaN does not hide a number", []float64{nan, 7, nan, 3}, 2, []float64{7, 3}},
		{"a number after a NaN wins", []float64{2, nan, nan, 5}, 2, []float64{2, 5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := buckets(tc.values, tc.n); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("buckets(%d samples, %d) = %v, want %v", len(tc.values), tc.n, got, tc.want)
			}
		})
	}
	// Every sample lands in exactly one bucket, whatever the sizes: the
	// maximum of the buckets is the maximum of the series.
	for size := 1; size <= 130; size++ {
		vs := make([]float64, size)
		for i := range vs {
			vs[i] = float64((i*37)%101 + 1)
		}
		for n := 1; n <= 12; n++ {
			got := buckets(vs, n)
			if len(got) != min(size, n) {
				t.Fatalf("buckets(%d samples, %d) has %d cells", size, n, len(got))
			}
			if peakOf(got) != peakOf(vs) {
				t.Fatalf("buckets(%d samples, %d) lost the peak: %v of %v", size, n, peakOf(got), peakOf(vs))
			}
		}
	}
}

func TestSparkline(t *testing.T) {
	nan, inf := math.NaN(), math.Inf(1)
	for _, tc := range []struct {
		name    string
		values  []float64
		w       int
		ceiling float64
		want    string
	}{
		// The fixed axis.
		{"zero is blank", []float64{0}, 1, 100, " "},
		{"half the axis", []float64{50}, 1, 100, "▄"},
		{"the axis itself", []float64{100}, 1, 100, "█"},
		{"twice the axis", []float64{200}, 1, 100, "█"},
		{"empty series", nil, 5, 100, "     "},
		{"a quarter and a half differ", []float64{25, 50}, 2, 100, "▂▄"},
		{"any positive value shows", []float64{0.01}, 1, 100, "▁"},
		{"just under the axis is not full", []float64{99.9}, 1, 100, "▇"},
		{"right-aligned, newest on the right", []float64{50, 100}, 5, 100, "   ▄█"},
		{"the newest values win the width", []float64{100, 0, 50, 100}, 2, 100, "▄█"},
		{"negative is blank", []float64{-5}, 1, 100, " "},
		{"NaN is blank", []float64{nan}, 1, 100, " "},
		{"infinity is full", []float64{inf}, 1, 100, "█"},
		{"an enormous value is full", []float64{math.MaxFloat64}, 1, 100, "█"},
		{"no cells", []float64{50}, 0, 100, ""},
		{"negative width", []float64{50}, -3, 100, ""},
		// The series' own scale.
		{"auto: the largest value is full", []float64{1, 2, 4}, 3, 0, "▂▄█"},
		{"auto: zero is blank", []float64{0, 8}, 2, 0, " █"},
		{"auto: all zero", []float64{0, 0, 0}, 3, 0, "   "},
		{"auto: empty series", nil, 3, 0, "   "},
		{"auto: an infinity does not flatten the rest", []float64{inf, 4, 2}, 3, 0, "██▄"},
		{"auto: NaN is blank", []float64{nan, 4}, 2, 0, " █"},
		{"a NaN ceiling falls back to the series", []float64{2, 4}, 2, nan, "▄█"},
		{"an infinite ceiling falls back to the series", []float64{2, 4}, 2, inf, "▄█"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := sparkline(tc.values, tc.w, tc.ceiling)
			if got != tc.want {
				t.Errorf("sparkline(%v, %d, %v) = %q, want %q", tc.values, tc.w, tc.ceiling, got, tc.want)
			}
			if w := ansi.StringWidth(got); w != max(tc.w, 0) {
				t.Errorf("sparkline(%v, %d, %v) is %d cells wide", tc.values, tc.w, tc.ceiling, w)
			}
		})
	}
	// The fixed axis never depends on the neighbours: the same value draws
	// the same block whatever else is in the series.
	alone := sparkline([]float64{25}, 1, 100)
	if beside := sparkline([]float64{25, 900}, 2, 100); !strings.HasPrefix(beside, alone) {
		t.Errorf("25%% draws %q alone and %q beside a busy sample", alone, beside)
	}
}
